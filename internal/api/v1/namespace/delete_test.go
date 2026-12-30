package namespace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func newDeleteContext(rawURL string, params gin.Params) *gin.Context {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodDelete, rawURL, nil)
	c.Params = params
	return c
}

func TestDeleteRejectsMissingNamespaceList(t *testing.T) {
	gin.SetMode(gin.TestMode)

	err := Delete(newDeleteContext("/api/v1/namespaces", nil))
	if err == nil {
		t.Fatal("expected error")
	}
	if err.FirstStatus() != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", err.FirstStatus(), http.StatusBadRequest)
	}
	if got := err.Errors()[0].Title; got != "namespace name required" {
		t.Fatalf("title = %q, want %q", got, "namespace name required")
	}
}

func TestDeleteRejectsEmptyQueryNamespace(t *testing.T) {
	gin.SetMode(gin.TestMode)

	err := Delete(newDeleteContext("/api/v1/namespaces?namespaces[]=", nil))
	if err == nil {
		t.Fatal("expected error")
	}
	if err.FirstStatus() != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", err.FirstStatus(), http.StatusBadRequest)
	}
	if got := err.Errors()[0].Title; got != "namespace name may not be empty" {
		t.Fatalf("title = %q, want %q", got, "namespace name may not be empty")
	}
}

func TestDeleteRejectsMixedEmptyQueryNamespace(t *testing.T) {
	gin.SetMode(gin.TestMode)

	err := Delete(newDeleteContext("/api/v1/namespaces?namespaces[]=workspace&namespaces[]=", nil))
	if err == nil {
		t.Fatal("expected error")
	}
	if err.FirstStatus() != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", err.FirstStatus(), http.StatusBadRequest)
	}
	if got := err.Errors()[0].Title; got != "namespace name may not be empty" {
		t.Fatalf("title = %q, want %q", got, "namespace name may not be empty")
	}
}

func TestDeleteAppsRejectsEmptyNamespace(t *testing.T) {
	err := deleteApps(context.Background(), nil, "")
	if err == nil || err.Error() != "namespace name may not be empty" {
		t.Fatalf("err = %v, want %q", err, "namespace name may not be empty")
	}
}

func TestDeleteServicesRejectsEmptyNamespace(t *testing.T) {
	err := deleteServices(context.Background(), nil, "")
	if err == nil || err.Error() != "namespace name may not be empty" {
		t.Fatalf("err = %v, want %q", err, "namespace name may not be empty")
	}
}
