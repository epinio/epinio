package builderimage

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/epinio/epinio/internal/auth"
	"github.com/epinio/epinio/internal/cli/server/requestctx"
	"github.com/gin-gonic/gin"
)

func builderImageWriteContext(user auth.User, method, path, body string) *gin.Context {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(requestctx.WithUser(req.Context(), user))
	c.Request = req
	return c
}

func TestBuilderImageWritesRequireAdmin(t *testing.T) {
	customWriter := auth.User{
		Username: "builder-writer",
		Roles: auth.Roles{{
			ID: "custom-builder-writer",
			Actions: []auth.Action{{
				ID: "builderimage_write",
			}},
		}},
	}
	namespaceAdmin := auth.User{
		Username: "epinio",
		Roles: auth.Roles{
			{ID: "user"},
			{ID: "admin", Namespace: "workspace"},
		},
	}
	globalAdmin := auth.User{
		Username: "admin",
		Roles:    auth.Roles{{ID: "admin"}},
	}

	t.Run("custom role with builderimage_write cannot write", func(t *testing.T) {
		c := builderImageWriteContext(customWriter, http.MethodPost, "/api/v1/builderimages", `{}`)
		err := requireAdmin(c)
		if err == nil || err.FirstStatus() != http.StatusForbidden {
			t.Fatalf("expected 403 for custom builderimage_write role, got %v", err)
		}
	})

	t.Run("namespace admin cannot write", func(t *testing.T) {
		c := builderImageWriteContext(namespaceAdmin, http.MethodPost, "/api/v1/builderimages", `{}`)
		err := requireAdmin(c)
		if err == nil || err.FirstStatus() != http.StatusForbidden {
			t.Fatalf("expected 403 for namespaced admin, got %v", err)
		}
	})

	t.Run("global admin can write", func(t *testing.T) {
		c := builderImageWriteContext(globalAdmin, http.MethodPost, "/api/v1/builderimages", `{}`)
		if err := requireAdmin(c); err != nil {
			t.Fatalf("expected global admin to pass, got %v", err)
		}
	})

	t.Run("create update and delete reject a non-admin before cluster access", func(t *testing.T) {
		createCtx := builderImageWriteContext(customWriter, http.MethodPost, "/api/v1/builderimages", `{}`)
		if err := Create(createCtx); err == nil || err.FirstStatus() != http.StatusForbidden {
			t.Fatalf("expected create 403, got %v", err)
		}

		updateCtx := builderImageWriteContext(customWriter, http.MethodPatch, "/api/v1/builderimages/standard", `{}`)
		updateCtx.Params = gin.Params{{Key: "name", Value: "standard"}}
		if err := Update(updateCtx); err == nil || err.FirstStatus() != http.StatusForbidden {
			t.Fatalf("expected update 403, got %v", err)
		}

		deleteCtx := builderImageWriteContext(customWriter, http.MethodDelete, "/api/v1/builderimages/standard", "")
		deleteCtx.Params = gin.Params{{Key: "name", Value: "standard"}}
		if err := Delete(deleteCtx); err == nil || err.FirstStatus() != http.StatusForbidden {
			t.Fatalf("expected delete 403, got %v", err)
		}
	})
}
