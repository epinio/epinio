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

var _ = Describe("Authorization Middleware", func() {
	var c *gin.Context
	var ctx context.Context
	var w *httptest.ResponseRecorder
	var method string
	var url string

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		w = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(w)
		ctx = context.Background()
		method = http.MethodGet
		url = "http://url.com/endpoint"

		err := v1.InitAuth()
		Expect(err).ToNot(HaveOccurred())
	})

	JustBeforeEach(func() {
		req, err := http.NewRequest(method, url, nil)
		Expect(err).ToNot(HaveOccurred())
		c.Request = req.Clone(ctx)
	})

	Context("user has Role 'user'", func() {

		BeforeEach(func() {
			userRole := auth.Role{
				ID: "user",
				// Namespace-scoped role to validate namespace restrictions.
				Namespace: "workspace",
				Actions: []auth.Action{
					auth.ActionsMap["namespace"],
				},
			}

			ctx = requestctx.WithUser(ctx, auth.User{
				Roles:      []auth.Role{userRole},
				Namespaces: []string{"workspace"},
			})
		})

		When("url is not restricted", func() {
			It("returns status code 200", func() {
				middleware.NamespaceAuthorization(c)
				Expect(w.Code).To(Equal(http.StatusOK))
			})
		})

		When("url is restricted", func() {
			BeforeEach(func() {
				v1.AdminRoutes = map[string]struct{}{
					"/restricted": {},
				}
				url = "http://url.com/restricted"
			})

			It("returns status code 403", func() {
				middleware.NamespaceAuthorization(c)
				Expect(w.Code).To(Equal(http.StatusForbidden))
			})
		})

		When("url is namespaced", func() {
			It("returns status code 403 for another namespace", func() {
				c.Params = []gin.Param{{Key: "namespace", Value: "another-workspace"}}

				middleware.NamespaceAuthorization(c)
				Expect(w.Code).To(Equal(http.StatusForbidden))
			})

			It("returns status code 200 for its namespace", func() {
				c.Params = []gin.Param{{Key: "namespace", Value: "workspace"}}

				middleware.NamespaceAuthorization(c)
				Expect(w.Code).To(Equal(http.StatusOK))
			})
		})

		// namespaces[] must not replace :namespace authorization.
		When("path and namespaces[] query disagree", func() {
			BeforeEach(func() {
				url = "http://url.com/namespaces/another-workspace/applications?namespaces[]=workspace"
			})

			It("denies when path namespace is unauthorized even if query is allowed", func() {
				c.Params = []gin.Param{{Key: "namespace", Value: "another-workspace"}}

				middleware.NamespaceAuthorization(c)
				Expect(w.Code).To(Equal(http.StatusForbidden))
			})
		})

		When("path is allowed but namespaces[] includes an unauthorized namespace", func() {
			BeforeEach(func() {
				url = "http://url.com/namespaces/workspace/applications?namespaces[]=another-workspace"
			})

			It("denies access", func() {
				c.Params = []gin.Param{{Key: "namespace", Value: "workspace"}}

				middleware.NamespaceAuthorization(c)
				Expect(w.Code).To(Equal(http.StatusForbidden))
			})
		})

		When("path and namespaces[] both name an allowed namespace", func() {
			BeforeEach(func() {
				url = "http://url.com/namespaces/workspace/applications?namespaces[]=workspace"
			})

			It("allows access", func() {
				c.Params = []gin.Param{{Key: "namespace", Value: "workspace"}}

				middleware.NamespaceAuthorization(c)
				Expect(w.Code).To(Equal(http.StatusOK))
			})
		})

		When("only namespaces[] is present like NamespaceBatchDelete", func() {
			BeforeEach(func() {
				method = http.MethodDelete
			})

			When("query has an authorized namespace", func() {
				BeforeEach(func() {
					url = "http://url.com/api/v1/namespaces?namespaces[]=workspace"
				})

				It("allows access", func() {
					middleware.NamespaceAuthorization(c)
					Expect(w.Code).To(Equal(http.StatusOK))
				})
			})

			When("query has an unauthorized namespace", func() {
				BeforeEach(func() {
					url = "http://url.com/api/v1/namespaces?namespaces[]=another-workspace"
				})

				It("denies access", func() {
					middleware.NamespaceAuthorization(c)
					Expect(w.Code).To(Equal(http.StatusForbidden))
				})
			})

			When("query mixes authorized and unauthorized namespaces", func() {
				BeforeEach(func() {
					url = "http://url.com/api/v1/namespaces?namespaces[]=workspace&namespaces[]=another-workspace"
				})

				It("denies access", func() {
					middleware.NamespaceAuthorization(c)
					Expect(w.Code).To(Equal(http.StatusForbidden))
				})
			})

			When("query has an empty namespaces[] value", func() {
				BeforeEach(func() {
					url = "http://url.com/api/v1/namespaces?namespaces[]="
				})

				It("rejects the request", func() {
					middleware.NamespaceAuthorization(c)
					Expect(w.Code).To(Equal(http.StatusBadRequest))
				})
			})

			When("DELETE /namespaces has no target list", func() {
				BeforeEach(func() {
					url = "http://url.com/api/v1/namespaces"
				})

				It("rejects the request", func() {
					middleware.NamespaceAuthorization(c)
					Expect(w.Code).To(Equal(http.StatusBadRequest))
				})
			})
		})
	})
})
