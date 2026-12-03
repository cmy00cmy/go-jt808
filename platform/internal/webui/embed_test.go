package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRegisterSPA_Assets404AndCacheHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterSPA(r)

	// 1. Missing hashed asset must return 404, never index.html.
	wAsset := httptest.NewRecorder()
	reqAsset := httptest.NewRequest(http.MethodGet, "/assets/nonexistent-oldhash.js", nil)
	r.ServeHTTP(wAsset, reqAsset)
	if wAsset.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing hashed asset, got %d", wAsset.Code)
	}

	// 2. Missing API path must return 404 JSON.
	wAPI := httptest.NewRecorder()
	reqAPI := httptest.NewRequest(http.MethodGet, "/api/v1/nonexistent", nil)
	r.ServeHTTP(wAPI, reqAPI)
	if wAPI.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing /api path, got %d", wAPI.Code)
	}

	// 3. When dist/index.html is present, "/" must carry no-cache headers.
	if _, err := fs.Stat(distFS, "dist/index.html"); err == nil {
		wRoot := httptest.NewRecorder()
		reqRoot := httptest.NewRequest(http.MethodGet, "/", nil)
		r.ServeHTTP(wRoot, reqRoot)
		if wRoot.Code != http.StatusOK {
			t.Fatalf("expected 200 for /, got %d", wRoot.Code)
		}
		if cc := wRoot.Header().Get("Cache-Control"); cc != "no-cache, no-store, must-revalidate" {
			t.Fatalf("expected no-cache Cache-Control for /, got %q", cc)
		}
	}
}
