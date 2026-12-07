package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"fleet/internal/auth"
	"fleet/internal/store"
)

func TestSessionAndIngressSPA(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	rawAdm, prefAdm, hashAdm, err := auth.GenerateKey(auth.ScopeAdmin)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	if err := st.CreateAPIKey(&store.APIKey{
		Name:    "adm",
		Prefix:  prefAdm,
		KeyHash: hashAdm,
		Scope:   auth.ScopeAdmin,
	}); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	srv := &Server{
		Store:     st,
		Auth:      &auth.Middleware{Store: st},
		DataDir:   t.TempDir(),
		PublicURL: "http://homeassistant.local:8080",
		HAAddon:   true,
		WebFS: fstest.MapFS{
			"index.html": {Data: []byte("<!doctype html><html><head><title>Fleet</title></head><body></body></html>")},
		},
	}
	router := srv.Router()

	// 1. Unauthenticated /api/v1/session
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var sess map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	if sess["authenticated"] != false || sess["via"] != "none" || sess["ha_addon"] != true {
		t.Fatalf("unexpected unauthenticated session payload: %v", sess)
	}

	// 2. Bearer token /api/v1/session
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
	req.Header.Set("Authorization", "Bearer "+rawAdm)
	router.ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatalf("decode token session: %v", err)
	}
	if sess["authenticated"] != true || sess["via"] != "token" || sess["scope"] != auth.ScopeAdmin {
		t.Fatalf("unexpected token session payload: %v", sess)
	}

	// 3. Ingress middleware /api/v1/session
	ingressRouter := auth.IngressMiddleware("172.30.32.2")(router)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
	req.RemoteAddr = "172.30.32.2:41234"
	ingressRouter.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on ingress session, got %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatalf("decode ingress session: %v", err)
	}
	if sess["authenticated"] != true || sess["via"] != "ingress" || sess["ha_addon"] != true {
		t.Fatalf("unexpected ingress session payload: %v", sess)
	}

	// 4. SPA injects fleet-base meta tag when X-Ingress-Path is present
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "172.30.32.2:41234"
	req.Header.Set("X-Ingress-Path", "/api/hassio_ingress/abc123")
	ingressRouter.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on SPA, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<meta name="fleet-base" content="/api/hassio_ingress/abc123/" />`) {
		t.Fatalf("expected injected fleet-base meta tag, got: %s", body)
	}
}
