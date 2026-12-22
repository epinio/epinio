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

package builderimage

import (
	"net/http"

	"github.com/epinio/epinio/internal/cli/server/requestctx"
	apierror "github.com/epinio/epinio/pkg/api/core/v1/errors"
	"github.com/gin-gonic/gin"
)

// requireAdmin rejects builder image writes from every user except a global
// admin. A custom role may still list builderimage_write, but that action
// cannot create, update, or delete the shared builder images. Namespace-scoped
// admin is not enough: BuilderImages are cluster-scoped.
func requireAdmin(c *gin.Context) apierror.APIErrors {
	user := requestctx.User(c.Request.Context())
	if user.IsAdmin() {
		return nil
	}

	return apierror.NewAPIError(
		"only admins may create, update, or delete builder images",
		http.StatusForbidden,
	)
}
