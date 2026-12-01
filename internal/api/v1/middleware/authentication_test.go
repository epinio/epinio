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
	"encoding/base64"
	"net/http"
	"net/http/httptest"

	"github.com/epinio/epinio/helpers"
	"github.com/epinio/epinio/helpers/kubernetes"
	"github.com/epinio/epinio/internal/api/v1/middleware"
	"github.com/epinio/epinio/internal/auth/session"
	"github.com/epinio/epinio/internal/cli/server/requestctx"
	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

var _ = Describe("Authentication Middleware", func() {
	const ns = "epinio-auth-test"
	const password = "s3cret"

	var fakeClient *fake.Clientset
	var w *httptest.ResponseRecorder
	var c *gin.Context

	seedUser := func() {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		Expect(err).ToNot(HaveOccurred())

		_, err = fakeClient.CoreV1().Secrets(ns).Create(context.Background(), &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "ruser-admin",
				Namespace: ns,
				Labels: map[string]string{
					kubernetes.EpinioAPISecretLabelKey: kubernetes.EpinioAPISecretLabelValue,
				},
				Annotations: map[string]string{
					kubernetes.EpinioAPISecretRolesAnnotationKey: "admin",
				},
			},
			Data: map[string][]byte{
				"username": []byte("admin"),
				"password": hash,
			},
		}, metav1.CreateOptions{})
		Expect(err).ToNot(HaveOccurred())
	}

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		helpers.Logger = zap.NewNop().Sugar()
		viper.Set("namespace", ns)

		fakeClient = fake.NewSimpleClientset()
		kubernetes.SetClusterMemo(&kubernetes.Cluster{Kubectl: fakeClient})
		DeferCleanup(func() { kubernetes.SetClusterMemo(nil) })

		seedUser()

		w = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(w)
	})

	It("authenticates via EPINIO_SESSION cookie when Authorization is absent", func() {
		setupW := httptest.NewRecorder()
		setup, _ := gin.CreateTestContext(setupW)
		setup.Request = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		Expect(session.SetSessionCookies(setup, "admin")).To(Succeed())

		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		for _, cookie := range setupW.Result().Cookies() {
			req.AddCookie(cookie)
		}
		c.Request = req

		middleware.Authentication(c)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(c.IsAborted()).To(BeFalse())

		user := requestctx.User(c.Request.Context())
		Expect(user.Username).To(Equal("admin"))
	})

	It("rejects mutating requests with session cookie but without CSRF header", func() {
		setupW := httptest.NewRecorder()
		setup, _ := gin.CreateTestContext(setupW)
		setup.Request = httptest.NewRequest(http.MethodPost, "/api/v1/namespaces", nil)
		Expect(session.SetSessionCookies(setup, "admin")).To(Succeed())

		req := httptest.NewRequest(http.MethodPost, "/api/v1/namespaces", nil)
		for _, cookie := range setupW.Result().Cookies() {
			req.AddCookie(cookie)
		}
		c.Request = req

		middleware.Authentication(c)
		Expect(c.IsAborted()).To(BeTrue())
		Expect(w.Code).To(Equal(http.StatusUnauthorized))
	})

	It("accepts mutating requests with session cookie and matching CSRF header", func() {
		setupW := httptest.NewRecorder()
		setup, _ := gin.CreateTestContext(setupW)
		setup.Request = httptest.NewRequest(http.MethodPost, "/api/v1/namespaces", nil)
		Expect(session.SetSessionCookies(setup, "admin")).To(Succeed())

		req := httptest.NewRequest(http.MethodPost, "/api/v1/namespaces", nil)
		var csrf string
		for _, cookie := range setupW.Result().Cookies() {
			req.AddCookie(cookie)
			if cookie.Name == session.CSRFCookie {
				csrf = cookie.Value
			}
		}
		req.Header.Set(session.CSRFHeader, csrf)
		c.Request = req

		middleware.Authentication(c)
		Expect(c.IsAborted()).To(BeFalse())
		Expect(w.Code).To(Equal(http.StatusOK))
	})

	It("prefers Authorization Basic over a valid session cookie", func() {
		setupW := httptest.NewRecorder()
		setup, _ := gin.CreateTestContext(setupW)
		setup.Request = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		Expect(session.SetSessionCookies(setup, "admin")).To(Succeed())

		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		for _, cookie := range setupW.Result().Cookies() {
			req.AddCookie(cookie)
		}
		// Invalid Basic credentials — must not fall back to the valid cookie.
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:wrong")))
		c.Request = req

		middleware.Authentication(c)
		Expect(c.IsAborted()).To(BeTrue())
		Expect(w.Code).To(Equal(http.StatusUnauthorized))
	})

	It("authenticates via Basic Authorization when no cookie is present", func() {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("admin:"+password)))
		c.Request = req

		middleware.Authentication(c)
		Expect(c.IsAborted()).To(BeFalse())
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(requestctx.User(c.Request.Context()).Username).To(Equal("admin"))
	})
})
