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

package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	v1 "github.com/epinio/epinio/internal/api/v1"
	"github.com/epinio/epinio/internal/api/v1/response"
	"github.com/epinio/epinio/internal/cli/server/requestctx"
	"github.com/gin-gonic/gin"

	apierrors "github.com/epinio/epinio/pkg/api/core/v1/errors"
)

// RoleAuthorization middleware is used to check if the user is allowed for the incoming request
// checking the verb, path and eventually the params of it.
func RoleAuthorization(c *gin.Context) {
	user := requestctx.User(c.Request.Context())

	params := map[string]string{}
	for _, p := range c.Params {
		params[p.Key] = p.Value
	}

	allowed := user.IsAllowed(c.Request.Method, c.FullPath(), params)

	if !allowed {
		err := apierrors.NewAPIError("user unauthorized", http.StatusForbidden)
		response.Error(c, err)
		c.Abort()
		return
	}
}

// NamespaceAuthorization ensures the user is allowed to access the requested namespace.
// Only admins may access any namespace; all other users are restricted to namespaces
// listed in their Secret's "namespaces" field.
func NamespaceAuthorization(c *gin.Context) {
	ctx := c.Request.Context()
	logger := requestctx.Logger(ctx).With("component", "AuthorizationMiddleware")
	user := requestctx.User(ctx)

	method := c.Request.Method
	path := c.Request.URL.Path

	roleIDs := strings.Join(user.Roles.IDs(), ",")
	logger.Infow("authorization request",
		"user", user.Username,
		"roles", roleIDs,
		"method", method,
		"path", path,
	)

	if user.IsAdmin() {
		logger.Debugw("user [admin] is authorized", "component", "authorizeAdmin")
		return
	}

	if restrictedPath(ctx, path) {
		err := apierrors.NewAPIError("user unauthorized, path restricted", http.StatusForbidden)
		response.Error(c, err)
		c.Abort()
		return
	}

	// Path-param handlers act on :namespace — always authorize it when present.
	// Never let namespaces[] replace that check.
	if pathNS := c.Param("namespace"); pathNS != "" {
		if !authorizeNamespace(c, pathNS) {
			return
		}
	}

	query, queryFound := c.GetQueryArray("namespaces[]")
	if queryFound {
		for _, ns := range query {
			if ns == "" {
				response.Error(c, apierrors.NewBadRequestError("namespace name may not be empty"))
				c.Abort()
				return
			}
			if !authorizeNamespace(c, ns) {
				return
			}
		}
	}

	// DELETE /namespaces with no target list must not fall through as "empty OK".
	if !queryFound && c.Param("namespace") == "" &&
		method == http.MethodDelete && isNamespacesCollectionRequest(c) {
		response.Error(c, apierrors.NewBadRequestError("namespace name required"))
		c.Abort()
		return
	}
}

func authorizeNamespace(c *gin.Context, name string) bool {
	ctx := c.Request.Context()
	user := requestctx.User(ctx)
	authorized := authorizeUser(ctx, "namespace", name, user.Namespaces)

	roleIDs := strings.Join(user.Roles.IDs(), ",")
	requestctx.Logger(ctx).With("component", "AuthorizationMiddleware").Infow("authorization result",
		"user", user.Username,
		"roles", roleIDs,
		"authorized", authorized,
		"resource_type", "namespace",
		"resource", name,
	)

	if !authorized {
		err := apierrors.NewAPIError(fmt.Sprintf("user unauthorized for namespace %s", name), http.StatusForbidden)
		response.Error(c, err)
		c.Abort()
		return false
	}
	return true
}

func authorizeUser(ctx context.Context, label, resource string, allowed []string) bool {
	logger := requestctx.Logger(ctx).With("component", "authorizeUser")

	if resource == "" {
		return false
	}

	for _, ns := range allowed {
		if resource == ns {
			return true
		}
	}

	logger.Infow("resource not in allowed list",
		"resource_type", label,
		"resource", resource,
		"allowed", strings.Join(allowed, ", "))
	return false
}

func isNamespacesCollectionRequest(c *gin.Context) bool {
	path := strings.TrimSuffix(c.Request.URL.Path, "/")
	return strings.HasSuffix(path, "/namespaces")
}

func restrictedPath(ctx context.Context, path string) bool {
	logger := requestctx.Logger(ctx).With("component", "unrestrictedPath")

	if _, found := v1.AdminRoutes[path]; found {
		logger.Infow("path is an admin route, user unauthorized", "path", path)
		return true
	}

	return false
}
