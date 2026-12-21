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

// userListCacheTTL bounds how long GetUserByUsername may reuse a listed user set
// (including negative lookups) instead of issuing another Kubernetes LIST.
//
// Trade-off: users created/deleted/password-changed outside AuthService (e.g.
// kubectl) can remain invisible or stale for up to this TTL. SaveUser/UpdateUser
// invalidate the cache immediately.
const userListCacheTTL = 5 * time.Second

// usersListCache is process-local. Like the auth throttle it assumes a single
// replica (or accepts per-replica staleness up to the TTL).
var usersListCache = newUserListCache(userListCacheTTL)

type userListCache struct {
	mu       sync.RWMutex
	users    []User
	counts   DefinitionCount
	loadedAt time.Time
	ttl      time.Duration
	now      func() time.Time
}

func newUserListCache(ttl time.Duration) *userListCache {
	return &userListCache{
		ttl: ttl,
		now: time.Now,
	}
}

// findUser looks up username in the list cache.
// cacheHit means the list cache is still valid. When cacheHit is true and found
// is false, the username was absent from the last LIST and must not trigger
// another LIST (unknown-username sprays).
func (c *userListCache) findUser(username string) (user User, found, conflict, cacheHit bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.loadedAt.IsZero() || c.now().Sub(c.loadedAt) > c.ttl {
		return User{}, false, false, false
	}

	if count := c.counts[username]; count > 1 {
		return User{}, false, true, true
	}

	for _, candidate := range c.users {
		if candidate.Username == username {
			return candidate, true, false, true
		}
	}

	return User{}, false, false, true
}

func (c *userListCache) setUsers(users []User, counts DefinitionCount) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.users = users
	c.counts = counts
	c.loadedAt = c.now()
}

func (c *userListCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadedAt = time.Time{}
	c.users = nil
	c.counts = nil
}

// InvalidateUsersCache clears the cached user list (for tests).
func InvalidateUsersCache() {
	usersListCache.invalidate()
}

// SetUsersListCacheClock replaces the cache clock (for tests). Pass nil to restore time.Now.
func SetUsersListCacheClock(now func() time.Time) {
	usersListCache.mu.Lock()
	defer usersListCache.mu.Unlock()
	if now == nil {
		usersListCache.now = time.Now
		return
	}
	usersListCache.now = now
}
