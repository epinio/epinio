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
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/epinio/epinio/internal/auth"
	"github.com/epinio/epinio/internal/auth/authfakes"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
)

var _ = Describe("GetUserByUsername cache", func() {
	var authService *auth.AuthService
	var fakeSecret *authfakes.FakeSecretInterface
	var fakeConfigMap *authfakes.FakeConfigMapInterface

	BeforeEach(func() {
		auth.InvalidateUsersCache()
		fakeSecret = &authfakes.FakeSecretInterface{}
		fakeConfigMap = &authfakes.FakeConfigMapInterface{}
		authService = &auth.AuthService{
			SecretInterface:    fakeSecret,
			ConfigMapInterface: fakeConfigMap,
		}
	})

	AfterEach(func() {
		auth.InvalidateUsersCache()
	})

	It("lists secrets once across repeated lookups for a known user", func() {
		fakeSecret.ListReturns(&corev1.SecretList{
			Items: []corev1.Secret{
				newUserSecret("admin", "password", "admin", ""),
			},
		}, nil)

		user, err := authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).ToNot(HaveOccurred())
		Expect(user.Username).To(Equal("admin"))

		user, err = authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).ToNot(HaveOccurred())
		Expect(user.Username).To(Equal("admin"))

		Expect(fakeSecret.ListCallCount()).To(Equal(1))
	})

	It("does not list again for different unknown usernames while the list cache is warm", func() {
		fakeSecret.ListReturns(&corev1.SecretList{
			Items: []corev1.Secret{
				newUserSecret("admin", "password", "admin", ""),
			},
		}, nil)

		_, err := authService.GetUserByUsername(context.Background(), "missing-a")
		Expect(err).To(MatchError(auth.ErrUserNotFound))

		for i := 0; i < 5; i++ {
			_, err = authService.GetUserByUsername(context.Background(), fmt.Sprintf("missing-%d", i))
			Expect(err).To(MatchError(auth.ErrUserNotFound))
		}

		Expect(fakeSecret.ListCallCount()).To(Equal(1))
	})

	It("surfaces list errors", func() {
		fakeSecret.ListReturns(nil, errors.New("list failed"))

		_, err := authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("list failed"))
	})

	It("expires the warm list with an injected clock", func() {
		fakeSecret.ListReturns(&corev1.SecretList{
			Items: []corev1.Secret{
				newUserSecret("admin", "password", "admin", ""),
			},
		}, nil)

		now := time.Unix(1_000, 0)
		auth.SetUsersListCacheClock(func() time.Time { return now })
		DeferCleanup(func() { auth.SetUsersListCacheClock(nil) })

		_, err := authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).ToNot(HaveOccurred())
		Expect(fakeSecret.ListCallCount()).To(Equal(1))

		_, err = authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).ToNot(HaveOccurred())
		Expect(fakeSecret.ListCallCount()).To(Equal(1))

		now = now.Add(6 * time.Second)
		_, err = authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).ToNot(HaveOccurred())
		Expect(fakeSecret.ListCallCount()).To(Equal(2))
	})

	It("invalidates the cache so the next lookup lists again", func() {
		fakeSecret.ListReturns(&corev1.SecretList{
			Items: []corev1.Secret{
				newUserSecret("admin", "password", "admin", ""),
			},
		}, nil)

		_, err := authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).ToNot(HaveOccurred())
		Expect(fakeSecret.ListCallCount()).To(Equal(1))

		auth.InvalidateUsersCache()

		_, err = authService.GetUserByUsername(context.Background(), "admin")
		Expect(err).ToNot(HaveOccurred())
		Expect(fakeSecret.ListCallCount()).To(Equal(2))
	})
})
