// Copyright © 2021 - 2026 KRUMWARE LLC
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//     http://www.apache.org/licenses/LICENSE-2.0
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package auth

import (
	"sync"
	"time"
)

// Basic-auth failure throttle defaults.
//
// Counters are in-memory and per process. With multiple server replicas the
// effective threshold scales with replica count (see helm values note on
// server.autoscaling.maxReplicas).
//
// authFailMaxBackoffers caps concurrent time.Sleep calls during backoff. Above
// that cap ApplyBackoff returns false without sleeping so callers can fail
// closed for throttled usernames without doing password work, while protecting
// the process from unbounded sleeping goroutines.
const (
	AuthFailThreshold = 3
	AuthBackoffBase   = 500 * time.Millisecond
	AuthBackoffMax    = 8 * time.Second

	authFailStateTTL      = 15 * time.Minute
	authFailMaxEntries    = 4096
	authFailMaxBackoffers = 32
)

// BasicAuthFailures tracks consecutive basic-auth failures per username.
// Successful authentication clears the entry. While a username is throttled,
// correct credentials are still accepted after the backoff delay when a slot
// is available (backoff runs before password verification).
var BasicAuthFailures = NewAuthThrottle(AuthFailThreshold, AuthBackoffBase, AuthBackoffMax)

// AuthThrottle applies exponential backoff after repeated auth failures for a username.
type AuthThrottle struct {
	mu           sync.Mutex
	states       map[string]*authFailState
	threshold    int
	base         time.Duration
	max          time.Duration
	stateTTL     time.Duration
	maxEntries   int
	now          func() time.Time
	sleep        func(time.Duration)
	backoffSlots chan struct{}
}

type authFailState struct {
	failures int
	updated  time.Time
}

// NewAuthThrottle builds a throttle with the given threshold and backoff window.
func NewAuthThrottle(threshold int, base, max time.Duration) *AuthThrottle {
	return &AuthThrottle{
		states:       map[string]*authFailState{},
		threshold:    threshold,
		base:         base,
		max:          max,
		stateTTL:     authFailStateTTL,
		maxEntries:   authFailMaxEntries,
		now:          time.Now,
		sleep:        time.Sleep,
		backoffSlots: make(chan struct{}, authFailMaxBackoffers),
	}
}

// SetSleep replaces the sleep function (for tests).
func (t *AuthThrottle) SetSleep(sleep func(time.Duration)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sleep = sleep
}

// SetNow replaces the clock (for tests).
func (t *AuthThrottle) SetNow(now func() time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.now = now
}

// SetMaxEntries overrides the tracked-username cap (for tests).
func (t *AuthThrottle) SetMaxEntries(max int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.maxEntries = max
}

// SetStateTTL overrides the per-entry TTL (for tests).
func (t *AuthThrottle) SetStateTTL(ttl time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stateTTL = ttl
}

// SetBackoffSlotCapacity replaces the concurrent-backoff semaphore (for tests).
func (t *AuthThrottle) SetBackoffSlotCapacity(n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n < 1 {
		n = 1
	}
	t.backoffSlots = make(chan struct{}, n)
}

// Failure records a failed authentication attempt for username.
func (t *AuthThrottle) Failure(username string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	t.pruneLocked(now)

	state, ok := t.states[username]
	if !ok {
		if len(t.states) >= t.maxEntries {
			// Always make room by dropping the oldest entry so new usernames
			// keep being throttled when the map is full.
			t.evictOldestLocked()
		}
		state = &authFailState{}
		t.states[username] = state
	}
	state.failures++
	state.updated = now
}

// Success clears failure state after a successful authentication.
func (t *AuthThrottle) Success(username string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.states, username)
}

// IsThrottled reports whether username has already exceeded the failure threshold.
func (t *AuthThrottle) IsThrottled(username string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	state, ok := t.states[username]
	return ok && state.failures > t.threshold
}

// ApplyBackoff sleeps when username has exceeded the failure threshold.
// It returns true when no delay was needed or the delay completed. It returns
// false when a delay was required but all backoff slots were busy; callers can
// then reject throttled usernames without doing password work.
func (t *AuthThrottle) ApplyBackoff(username string) bool {
	delay := t.backoffDuration(username)
	if delay <= 0 {
		return true
	}

	select {
	case t.backoffSlots <- struct{}{}:
		defer func() { <-t.backoffSlots }()
		t.sleep(delay)
		return true
	default:
		return false
	}
}

// Failures returns the recorded consecutive failure count (for tests).
func (t *AuthThrottle) Failures(username string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if state, ok := t.states[username]; ok {
		return state.failures
	}
	return 0
}

// Size returns how many usernames are currently tracked (for tests).
func (t *AuthThrottle) Size() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.states)
}

// Reset clears all tracked failures (for tests).
func (t *AuthThrottle) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.states = map[string]*authFailState{}
}

func (t *AuthThrottle) backoffDuration(username string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()

	state, ok := t.states[username]
	if !ok || state.failures <= t.threshold {
		return 0
	}

	steps := state.failures - t.threshold - 1
	delay := t.base
	for i := 0; i < steps; i++ {
		if delay >= t.max/2 {
			return t.max
		}
		delay *= 2
	}
	if delay > t.max {
		return t.max
	}
	return delay
}

func (t *AuthThrottle) pruneLocked(now time.Time) {
	for username, state := range t.states {
		if now.Sub(state.updated) > t.stateTTL {
			delete(t.states, username)
		}
	}
}

// evictOldestLocked removes the least-recently-updated entry. Caller must hold t.mu.
func (t *AuthThrottle) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	found := false
	for username, state := range t.states {
		if !found || state.updated.Before(oldestTime) {
			oldestKey = username
			oldestTime = state.updated
			found = true
		}
	}
	if found {
		delete(t.states, oldestKey)
	}
}
