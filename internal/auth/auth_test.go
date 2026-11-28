package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"fleet/internal/store"
)

func TestAuthMiddlewareAndOrigin(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	admRaw, admPref, admHash, err := GenerateKey(ScopeAdmin)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	if err := s.CreateAPIKey(&store.APIKey{Name: "adm", Prefix: admPref, KeyHash: admHash, Scope: ScopeAdmin}); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	devRaw, devPref, devHash, err := GenerateKey(ScopeDevice)
	if err != nil {
		t.Fatalf("GenerateKey device: %v", err)
	}
	if err := s.CreateAPIKey(&store.APIKey{Name: "dev", Prefix: devPref, KeyHash: devHash, Scope: ScopeDevice, NodeID: "mcu-1"}); err != nil {
		t.Fatalf("CreateAPIKey device: %v", err)
	}

	mw := &Middleware{Store: s, AllowedOrigins: []string{"https://fleet.local"}}
	handler := mw.ValidateOrigin(mw.Authenticate(ScopeAdmin, ScopeOperator)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := KeyFromContext(r.Context())
		if k == nil || k.Scope != ScopeAdmin {
			t.Fatalf("expected admin key in context")
		}
		w.WriteHeader(http.StatusOK)
	})))

	// Unauthenticated
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Wrong scope (device token on admin/operator route)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+devRaw)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// Valid Bearer + localhost Origin
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+admRaw)
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Evil Origin rejected (DNS rebinding protection)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+admRaw)
	req.Header.Set("Origin", "https://evil.example.com")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for evil origin, got %d", rec.Code)
	}
}
