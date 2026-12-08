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
// that cap the 401 is still returned but the sleep is skipped, so a flood can
// temporarily weaken delay-based throttling while protecting the process from
// unbounded sleeping goroutines.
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
// correct credentials are still accepted (backoff applies only to failures).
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
		sleep:        time.Sleep,
		backoffSlots: make(chan struct{}, authFailMaxBackoffers),
	}
}

// Failure records a failed authentication attempt for username.
func (t *AuthThrottle) Failure(username string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	t.pruneLocked(now)

	state, ok := t.states[username]
	if !ok {
		if len(t.states) >= t.maxEntries {
			// Prefer dropping brand-new spray names over evicting established
			// (especially actively throttled) counters. That blocks an attacker
			// from flushing a victim's failure state via unique-username flood.
			if !t.evictColdLocked() {
				return
			}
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

// ApplyBackoff sleeps when username has exceeded the failure threshold.
// Concurrent sleeps are capped so unauthenticated traffic cannot pile up
// goroutines. If the cap is reached the 401 is still returned without waiting.
func (t *AuthThrottle) ApplyBackoff(username string) {
	delay := t.backoffDuration(username)
	if delay <= 0 {
		return
	}

	select {
	case t.backoffSlots <- struct{}{}:
		defer func() { <-t.backoffSlots }()
		t.sleep(delay)
	default:
		// Too many concurrent backoffs; skip sleep to bound resource use.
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

// evictColdLocked removes the oldest entry that is not yet past the throttle
// threshold. Returns false when only actively throttled entries remain.
func (t *AuthThrottle) evictColdLocked() bool {
	var coldKey string
	var coldTime time.Time
	found := false
	for username, state := range t.states {
		if state.failures > t.threshold {
			continue
		}
		if !found || state.updated.Before(coldTime) {
			coldKey = username
			coldTime = state.updated
			found = true
		}
	}
	if !found {
		return false
	}
	delete(t.states, coldKey)
	return true
}
