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
	"net/http"
	"net/http/httptest"

	v1 "github.com/epinio/epinio/internal/api/v1"
	"github.com/epinio/epinio/internal/api/v1/middleware"
	"github.com/epinio/epinio/internal/auth"
	"github.com/epinio/epinio/internal/cli/server/requestctx"
	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Node metrics authorization", func() {
	var (
		c              *gin.Context
		w              *httptest.ResponseRecorder
		originalRoutes map[string]struct{}
	)

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		w = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(w)

		originalRoutes = v1.AdminRoutes
		copied := map[string]struct{}{}
		for path := range originalRoutes {
			copied[path] = struct{}{}
		}
		copied["/api/v1/metrics/nodes"] = struct{}{}
		v1.AdminRoutes = copied
	})

	AfterEach(func() {
		v1.AdminRoutes = originalRoutes
	})

	authorize := func(user auth.User) {
		ctx := requestctx.WithUser(context.Background(), user)
		req, err := http.NewRequest(http.MethodGet, "http://url.com/api/v1/metrics/nodes", nil)
		Expect(err).ToNot(HaveOccurred())
		c.Request = req.WithContext(ctx)
		middleware.NamespaceAuthorization(c)
	}

	It("allows a global admin", func() {
		authorize(auth.User{Roles: auth.Roles{{ID: "admin"}}})
		Expect(w.Code).To(Equal(http.StatusOK))
	})

	It("rejects a regular user", func() {
		authorize(auth.User{
			Roles:      auth.Roles{{ID: "user"}},
			Namespaces: []string{"workspace"},
		})
		Expect(w.Code).To(Equal(http.StatusForbidden))
	})

	It("rejects a namespaced admin", func() {
		authorize(auth.User{
			Roles:      auth.Roles{{ID: "admin", Namespace: "workspace"}},
			Namespaces: []string{"workspace"},
		})
		Expect(w.Code).To(Equal(http.StatusForbidden))
	})
})
