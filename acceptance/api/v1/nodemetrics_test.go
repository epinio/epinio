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

	v1 "github.com/epinio/epinio/internal/api/v1"
	"github.com/epinio/epinio/pkg/api/core/v1/models"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Node metrics endpoint", LMisc, func() {
	endpoint := func() string {
		return fmt.Sprintf("%s%s/metrics/nodes", serverURL, v1.Root)
	}

	It("rejects unauthenticated requests", func() {
		request, err := http.NewRequest(http.MethodGet, endpoint(), nil)
		Expect(err).ToNot(HaveOccurred())

		response, err := env.Client().Do(request)
		Expect(err).ToNot(HaveOccurred())
		defer response.Body.Close()

		Expect(response.StatusCode).To(Equal(http.StatusUnauthorized))
	})

	It("rejects a regular user", func() {
		user, password := env.CreateEpinioUser("user", nil)
		defer env.DeleteEpinioUser(user)

		request, err := http.NewRequest(http.MethodGet, endpoint(), nil)
		Expect(err).ToNot(HaveOccurred())
		request.SetBasicAuth(user, password)

		response, err := env.Client().Do(request)
		Expect(err).ToNot(HaveOccurred())
		defer response.Body.Close()

		Expect(response.StatusCode).To(Equal(http.StatusForbidden))
	})

	It("returns node usage or a clear unavailable payload", func() {
		response, err := env.Curl("GET", endpoint(), strings.NewReader(""))
		Expect(err).ToNot(HaveOccurred())
		Expect(response).ToNot(BeNil())
		defer response.Body.Close()

		bodyBytes, err := io.ReadAll(response.Body)
		Expect(err).ToNot(HaveOccurred())
		Expect(response.StatusCode).To(Equal(http.StatusOK), string(bodyBytes))
		Expect(string(bodyBytes)).To(ContainSubstring(`"available"`))
		Expect(string(bodyBytes)).To(ContainSubstring(`"items"`))

		var metrics models.NodeMetricsResponse
		err = json.Unmarshal(bodyBytes, &metrics)
		Expect(err).ToNot(HaveOccurred())
		Expect(metrics.Items).ToNot(BeNil())

		if !metrics.Available {
			Expect(metrics.Items).To(BeEmpty())
			return
		}

		for _, item := range metrics.Items {
			Expect(item.Name).ToNot(BeEmpty())
			Expect(item.Usage.CPU).ToNot(BeEmpty())
			Expect(item.Usage.Memory).ToNot(BeEmpty())
		}
	})
})
