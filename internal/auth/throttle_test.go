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
		var sleeps []time.Duration
		throttle.SetSleep(func(d time.Duration) { sleeps = append(sleeps, d) })

		for i := 0; i < 3; i++ {
			throttle.Failure("alice")
			Expect(throttle.ApplyBackoff("alice")).To(BeTrue())
		}
		Expect(sleeps).To(BeEmpty())
		Expect(throttle.Failures("alice")).To(Equal(3))
	})

	It("backs off after the threshold", func() {
		var sleeps []time.Duration
		throttle.SetSleep(func(d time.Duration) { sleeps = append(sleeps, d) })

		for i := 0; i < 3; i++ {
			throttle.Failure("bob")
		}

		throttle.Failure("bob")
		Expect(throttle.ApplyBackoff("bob")).To(BeTrue())
		Expect(sleeps).To(Equal([]time.Duration{10 * time.Millisecond}))
	})

	It("clears state on success so correct credentials are not blocked", func() {
		var sleeps []time.Duration
		throttle.SetSleep(func(d time.Duration) { sleeps = append(sleeps, d) })

		for i := 0; i < 5; i++ {
			throttle.Failure("carol")
		}
		Expect(throttle.Failures("carol")).To(Equal(5))

		throttle.Success("carol")
		Expect(throttle.Failures("carol")).To(Equal(0))

		throttle.Failure("carol")
		Expect(throttle.ApplyBackoff("carol")).To(BeTrue())
		Expect(sleeps).To(BeEmpty())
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

	It("drops the oldest entry when the map is full so new usernames stay throttled", func() {
		limited := auth.NewAuthThrottle(3, time.Millisecond, time.Millisecond)
		limited.SetMaxEntries(3)

		now := time.Unix(0, 0)
		limited.SetNow(func() time.Time { return now })

		limited.Failure("oldest")
		now = now.Add(time.Second)
		limited.Failure("middle")
		now = now.Add(time.Second)
		limited.Failure("newest")
		Expect(limited.Size()).To(Equal(3))

		now = now.Add(time.Second)
		limited.Failure("incoming")

		Expect(limited.Failures("oldest")).To(Equal(0))
		Expect(limited.Failures("middle")).To(Equal(1))
		Expect(limited.Failures("newest")).To(Equal(1))
		Expect(limited.Failures("incoming")).To(Equal(1))
		Expect(limited.Size()).To(Equal(3))
	})

	DescribeTable("records requested sleep durations through the injected sleep field",
		func(failures int, want []time.Duration) {
			t := auth.NewAuthThrottle(3, 500*time.Millisecond, 8*time.Second)
			var sleeps []time.Duration
			t.SetSleep(func(d time.Duration) { sleeps = append(sleeps, d) })

			for i := 0; i < failures; i++ {
				t.Failure("table-user")
				Expect(t.ApplyBackoff("table-user")).To(BeTrue())
			}
			Expect(sleeps).To(Equal(want))
		},
		Entry("at threshold", 3, nil),
		Entry("one over threshold", 4, []time.Duration{500 * time.Millisecond}),
		Entry("two over threshold", 5, []time.Duration{500 * time.Millisecond, 1 * time.Second}),
		Entry("three over threshold", 6, []time.Duration{500 * time.Millisecond, 1 * time.Second, 2 * time.Second}),
		Entry("caps at max", 8, []time.Duration{
			500 * time.Millisecond,
			1 * time.Second,
			2 * time.Second,
			4 * time.Second,
			8 * time.Second,
		}),
	)

	It("expires entries with an injected clock", func() {
		t := auth.NewAuthThrottle(3, time.Millisecond, time.Millisecond)
		t.SetStateTTL(time.Minute)

		now := time.Unix(100, 0)
		t.SetNow(func() time.Time { return now })

		t.Failure("stale")
		Expect(t.Failures("stale")).To(Equal(1))

		now = now.Add(2 * time.Minute)
		t.Failure("fresh")
		Expect(t.Failures("stale")).To(Equal(0))
		Expect(t.Failures("fresh")).To(Equal(1))
	})

	It("returns false from ApplyBackoff when all backoff slots are busy", func() {
		t := auth.NewAuthThrottle(1, time.Hour, time.Hour)
		t.SetBackoffSlotCapacity(1)

		started := make(chan struct{})
		release := make(chan struct{})
		t.SetSleep(func(time.Duration) {
			close(started)
			<-release
		})

		t.Failure("flood")
		t.Failure("flood") // past threshold 1

		done := make(chan bool, 1)
		go func() {
			done <- t.ApplyBackoff("flood")
		}()

		Eventually(started).Should(BeClosed())
		Expect(t.ApplyBackoff("flood")).To(BeFalse())
		close(release)
		Expect(<-done).To(BeTrue())
	})
})
