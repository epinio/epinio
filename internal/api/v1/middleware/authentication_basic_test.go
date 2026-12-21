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

package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/epinio/epinio/internal/api/v1/middleware"
	"github.com/epinio/epinio/internal/auth"
	"github.com/epinio/epinio/internal/cli/server/requestctx"
	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type fakeUserFinder struct {
	user  auth.User
	err   error
	calls int
}

func (f *fakeUserFinder) GetUserByUsername(ctx context.Context, username string) (auth.User, error) {
	f.calls++
	if f.err != nil {
		return auth.User{}, f.err
	}
	return f.user, nil
}

func newBasicAuthContext(username, password string) *gin.Context {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.SetBasicAuth(username, password)
	req = req.WithContext(requestctx.WithID(req.Context(), "test"))
	ctx.Request = req
	return ctx
}

var _ = Describe("basicAuthentication", func() {
	var (
		failures *auth.AuthThrottle
		sleeps   []time.Duration
		compares int
		finder   *fakeUserFinder
	)

	BeforeEach(func() {
		failures = auth.NewAuthThrottle(3, 50*time.Millisecond, 200*time.Millisecond)
		sleeps = nil
		failures.SetSleep(func(d time.Duration) { sleeps = append(sleeps, d) })

		compares = 0
		middleware.SetComparePasswordForTest(func(hashedPassword, password []byte) error {
			compares++
			if string(password) == "good" {
				return nil
			}
			return errors.New("mismatch")
		})
		DeferCleanup(func() {
			middleware.SetComparePasswordForTest(nil)
		})

		finder = &fakeUserFinder{
			user: auth.User{
				Username: "alice",
				Password: "hash",
				Roles:    auth.Roles{{ID: "user"}},
			},
		}
	})

	It("applies backoff before comparing the password for a throttled user", func() {
		for i := 0; i < 4; i++ {
			failures.Failure("alice")
		}
		Expect(failures.IsThrottled("alice")).To(BeTrue())

		order := []string{}
		failures.SetSleep(func(d time.Duration) {
			order = append(order, "sleep")
			sleeps = append(sleeps, d)
		})
		middleware.SetComparePasswordForTest(func(hashedPassword, password []byte) error {
			order = append(order, "compare")
			compares++
			return errors.New("mismatch")
		})

		user, apiErr := middleware.BasicAuthenticationForTest(newBasicAuthContext("alice", "bad"), finder, failures)
		Expect(apiErr).ToNot(BeNil())
		Expect(apiErr.FirstStatus()).To(Equal(http.StatusUnauthorized))
		Expect(user).To(Equal(auth.User{}))
		Expect(order).To(Equal([]string{"sleep", "compare"}))
		Expect(sleeps[0]).To(Equal(50 * time.Millisecond))
	})

	It("still accepts a correct password after the pre-check delay", func() {
		for i := 0; i < 4; i++ {
			failures.Failure("alice")
		}

		user, apiErr := middleware.BasicAuthenticationForTest(newBasicAuthContext("alice", "good"), finder, failures)
		Expect(apiErr).To(BeNil())
		Expect(user.Username).To(Equal("alice"))
		Expect(sleeps).To(HaveLen(1))
		Expect(failures.Failures("alice")).To(Equal(0))
	})

	Context("when every backoff slot is busy", func() {
		var (
			release chan struct{}
			blocked chan struct{}
		)

		// Hold the only backoff slot with a sleep that blocks until release.
		BeforeEach(func() {
			failures.SetBackoffSlotCapacity(1)
			for i := 0; i < 4; i++ {
				failures.Failure("alice")
			}

			started := make(chan struct{})
			release = make(chan struct{})
			failures.SetSleep(func(time.Duration) {
				close(started)
				<-release
			})

			blocked = make(chan struct{})
			go func() {
				defer close(blocked)
				_ = failures.ApplyBackoff("alice")
			}()
			Eventually(started).Should(BeClosed())

			DeferCleanup(func() {
				close(release)
				Eventually(blocked).Should(BeClosed())
			})
		})

		It("accepts a correct password without the delay", func() {
			beforeCompares := compares
			user, apiErr := middleware.BasicAuthenticationForTest(
				newBasicAuthContext("alice", "good"),
				finder,
				failures,
			)
			Expect(apiErr).To(BeNil())
			Expect(user.Username).To(Equal("alice"))
			Expect(compares).To(Equal(beforeCompares + 1))
			Expect(failures.Failures("alice")).To(Equal(0))
		})

		It("still rejects a wrong password and counts the failure", func() {
			beforeCompares := compares
			user, apiErr := middleware.BasicAuthenticationForTest(
				newBasicAuthContext("alice", "bad"),
				finder,
				failures,
			)
			Expect(apiErr).ToNot(BeNil())
			Expect(apiErr.FirstStatus()).To(Equal(http.StatusUnauthorized))
			Expect(user).To(Equal(auth.User{}))
			Expect(compares).To(Equal(beforeCompares + 1))
			Expect(failures.Failures("alice")).To(Equal(5))
		})
	})

	It("returns 401 for infra lookup failures without feeding the throttle", func() {
		finder.err = errors.New("kube unavailable")

		user, apiErr := middleware.BasicAuthenticationForTest(newBasicAuthContext("alice", "good"), finder, failures)
		Expect(apiErr).ToNot(BeNil())
		Expect(apiErr.FirstStatus()).To(Equal(http.StatusUnauthorized))
		Expect(apiErr.Errors()[0].Title).To(Equal("wrong user or password"))
		Expect(user).To(Equal(auth.User{}))
		Expect(failures.Failures("alice")).To(Equal(0))
		Expect(compares).To(Equal(0))
	})

	It("measures a baseline failure then asserts a throttled failure takes longer", func() {
		failures = auth.NewAuthThrottle(3, 40*time.Millisecond, 40*time.Millisecond)

		baselineStart := time.Now()
		_, apiErr := middleware.BasicAuthenticationForTest(newBasicAuthContext("alice", "bad"), finder, failures)
		Expect(apiErr).ToNot(BeNil())
		baseline := time.Since(baselineStart)

		for i := 0; i < 4; i++ {
			failures.Failure("alice")
		}

		throttledStart := time.Now()
		_, apiErr = middleware.BasicAuthenticationForTest(newBasicAuthContext("alice", "bad"), finder, failures)
		Expect(apiErr).ToNot(BeNil())
		throttled := time.Since(throttledStart)

		Expect(throttled).To(BeNumerically(">", baseline))
		Expect(throttled).To(BeNumerically(">=", 40*time.Millisecond))
	})
})
