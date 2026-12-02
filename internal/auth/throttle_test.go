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

package auth_test

import (
	"fmt"
	"time"

	"github.com/epinio/epinio/internal/auth"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("AuthThrottle", func() {
	var throttle *auth.AuthThrottle

	BeforeEach(func() {
		throttle = auth.NewAuthThrottle(3, 10*time.Millisecond, 80*time.Millisecond)
	})

	It("does not back off before the threshold", func() {
		start := time.Now()
		for i := 0; i < 3; i++ {
			throttle.Failure("alice")
			throttle.ApplyBackoff("alice")
		}
		Expect(time.Since(start)).To(BeNumerically("<", 30*time.Millisecond))
		Expect(throttle.Failures("alice")).To(Equal(3))
	})

	It("backs off after the threshold", func() {
		for i := 0; i < 3; i++ {
			throttle.Failure("bob")
		}

		start := time.Now()
		throttle.Failure("bob")
		throttle.ApplyBackoff("bob")
		Expect(time.Since(start)).To(BeNumerically(">=", 10*time.Millisecond))
	})

	It("clears state on success so correct credentials are not blocked", func() {
		for i := 0; i < 5; i++ {
			throttle.Failure("carol")
		}
		Expect(throttle.Failures("carol")).To(Equal(5))

		throttle.Success("carol")
		Expect(throttle.Failures("carol")).To(Equal(0))

		start := time.Now()
		throttle.Failure("carol")
		throttle.ApplyBackoff("carol")
		Expect(time.Since(start)).To(BeNumerically("<", 30*time.Millisecond))
	})

	It("tracks usernames independently", func() {
		for i := 0; i < 4; i++ {
			throttle.Failure("dave")
		}
		throttle.Failure("erin")

		Expect(throttle.Failures("dave")).To(Equal(4))
		Expect(throttle.Failures("erin")).To(Equal(1))
	})

	It("bounds tracked usernames to maxEntries", func() {
		limited := auth.NewAuthThrottle(3, time.Millisecond, time.Millisecond)
		for i := 0; i < 5000; i++ {
			limited.Failure(fmt.Sprintf("user-%d", i))
		}
		Expect(limited.Size()).To(BeNumerically("<=", 4096))
	})

	It("does not evict an actively throttled username when the map is full", func() {
		limited := auth.NewAuthThrottle(3, time.Millisecond, time.Millisecond)

		for i := 0; i < 5; i++ {
			limited.Failure("admin")
		}
		Expect(limited.Failures("admin")).To(Equal(5))

		for i := 0; i < 5000; i++ {
			limited.Failure(fmt.Sprintf("spray-%d", i))
		}

		Expect(limited.Failures("admin")).To(Equal(5))
		Expect(limited.Size()).To(BeNumerically("<=", 4096))
	})
})
