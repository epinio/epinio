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

package v1_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	api "github.com/epinio/epinio/internal/api/v1"
	"github.com/epinio/epinio/internal/auth"
	apierrors "github.com/epinio/epinio/pkg/api/core/v1/errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Basic Auth Hardening", LMisc, func() {
	meURL := func() string {
		return fmt.Sprintf("%s%s/me", serverURL, api.Root)
	}

	doBasicAuth := func(user, password string) (int, string, time.Duration) {
		request, err := http.NewRequest(http.MethodGet, meURL(), nil)
		Expect(err).ToNot(HaveOccurred())
		request.SetBasicAuth(user, password)

		start := time.Now()
		response, err := env.Client().Do(request)
		Expect(err).ToNot(HaveOccurred())
		defer response.Body.Close()

		body, err := io.ReadAll(response.Body)
		Expect(err).ToNot(HaveOccurred())
		return response.StatusCode, string(body), time.Since(start)
	}

	errorTitle := func(body string) string {
		var payload apierrors.ErrorResponse
		Expect(json.Unmarshal([]byte(body), &payload)).To(Succeed())
		Expect(payload.Errors).ToNot(BeEmpty())
		return payload.Errors[0].Title
	}

	Describe("uniform failure responses", func() {
		var user, password string

		BeforeEach(func() {
			user, password = env.CreateEpinioUser("user", nil)
			_ = password
		})

		AfterEach(func() {
			env.DeleteEpinioUser(user)
		})

		It("returns the same error title for unknown user and bad password", func() {
			unknownStatus, unknownBody, _ := doBasicAuth("missing-"+user, "anything")
			Expect(unknownStatus).To(Equal(http.StatusUnauthorized))
			unknownTitle := errorTitle(unknownBody)

			badStatus, badBody, _ := doBasicAuth(user, "wrong-password")
			Expect(badStatus).To(Equal(http.StatusUnauthorized))
			badTitle := errorTitle(badBody)

			Expect(unknownTitle).To(Equal(badTitle))
			Expect(badTitle).To(Equal("wrong user or password"))
		})
	})

	Describe("failure throttle", func() {
		var user, password string

		BeforeEach(func() {
			user, password = env.CreateEpinioUser("user", nil)
		})

		AfterEach(func() {
			// Clear throttle with a successful login when possible.
			_, _, _ = doBasicAuth(user, password)
			env.DeleteEpinioUser(user)
		})

		It("slows repeated failures and still honors correct credentials", func() {
			for i := 0; i < auth.AuthFailThreshold; i++ {
				status, body, _ := doBasicAuth(user, "wrong-password")
				Expect(status).To(Equal(http.StatusUnauthorized))
				Expect(errorTitle(body)).To(Equal("wrong user or password"))
			}

			status, body, elapsed := doBasicAuth(user, "wrong-password")
			Expect(status).To(Equal(http.StatusUnauthorized))
			Expect(errorTitle(body)).To(Equal("wrong user or password"))
			Expect(elapsed).To(BeNumerically(">=", auth.AuthBackoffBase))

			status, body, _ = doBasicAuth(user, password)
			Expect(status).To(Equal(http.StatusOK))
			Expect(strings.Contains(body, user)).To(BeTrue())
		})
	})
})
