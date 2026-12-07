package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"fleet/internal/store"
)

const (
	ScopeAdmin    = "admin"
	ScopeOperator = "operator"
	ScopeDevice   = "device"
)

type ctxKey struct{}
type ingressCtxKey struct{}

// KeyFromContext retrieves the authenticated APIKey from context.
func KeyFromContext(ctx context.Context) *store.APIKey {
	k, _ := ctx.Value(ctxKey{}).(*store.APIKey)
	return k
}

// IsIngress reports whether the request arrived via trusted Home Assistant Ingress.
func IsIngress(ctx context.Context) bool {
	v, _ := ctx.Value(ingressCtxKey{}).(bool)
	return v
}

// IngressMiddleware trusts requests from the Home Assistant Supervisor Ingress proxy
// (or loopback) and injects a synthetic admin session context.
func IngressMiddleware(trustedIP string) func(http.Handler) http.Handler {
	trustedIP = strings.TrimSpace(trustedIP)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := r.RemoteAddr
			if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
				ip = host
			}
			parsed := net.ParseIP(ip)
			isLoopback := parsed != nil && parsed.IsLoopback()
			if !isLoopback && (trustedIP == "" || ip != trustedIP) {
				writeJSONError(w, http.StatusForbidden, "ingress proxy ip not trusted")
				return
			}
			ctx := context.WithValue(r.Context(), ctxKey{}, &store.APIKey{
				ID:     "ha-ingress",
				Name:   "Home Assistant Ingress",
				Prefix: "ha_ingress",
				Scope:  ScopeAdmin,
			})
			ctx = context.WithValue(ctx, ingressCtxKey{}, true)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// HashToken returns the SHA-256 hex digest of a raw token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// GenerateKey creates a new API key with format flt_<scopePrefix>_<32hex>.
func GenerateKey(scope string) (raw, prefix, hash string, err error) {
	short := "op"
	switch scope {
	case ScopeAdmin:
		short = "adm"
	case ScopeDevice:
		short = "dev"
	case ScopeOperator:
		short = "op"
	default:
		return "", "", "", fmt.Errorf("invalid scope %q", scope)
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", err
	}
	raw = fmt.Sprintf("flt_%s_%s", short, hex.EncodeToString(buf))
	prefix = raw[:14]
	hash = HashToken(raw)
	return raw, prefix, hash, nil
}

// ExtractToken reads Bearer token from Authorization header or ?token= query param.
func ExtractToken(r *http.Request) string {
	if authz := r.Header.Get("Authorization"); authz != "" {
		if strings.HasPrefix(authz, "Bearer ") {
			return strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
		}
		if strings.HasPrefix(authz, "bearer ") {
			return strings.TrimSpace(strings.TrimPrefix(authz, "bearer "))
		}
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

// Middleware provides HTTP authentication and Origin verification.
type Middleware struct {
	Store          *store.Store
	AllowedOrigins []string
}

// Authenticate verifies Bearer/query token and checks required scopes.
func (m *Middleware) Authenticate(scopes ...string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(scopes))
	for _, s := range scopes {
		allowed[s] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if k := KeyFromContext(r.Context()); k != nil {
				if len(allowed) > 0 && !allowed[k.Scope] {
					writeJSONError(w, http.StatusForbidden, "insufficient token scope")
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			token := ExtractToken(r)
			if token == "" {
				writeJSONError(w, http.StatusUnauthorized, "missing bearer token")
				return
			}
			k, err := m.Store.LookupAPIKeyByHash(HashToken(token))
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					writeJSONError(w, http.StatusUnauthorized, "invalid api token")
					return
				}
				writeJSONError(w, http.StatusInternalServerError, "auth lookup failed")
				return
			}
			if len(allowed) > 0 && !allowed[k.Scope] {
				writeJSONError(w, http.StatusForbidden, "insufficient token scope")
				return
			}
			ctx := context.WithValue(r.Context(), ctxKey{}, k)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ValidateOrigin blocks cross-origin DNS rebinding requests on /mcp.
func (m *Middleware) ValidateOrigin(next http.Handler) http.Handler {
	allowMap := make(map[string]bool, len(m.AllowedOrigins))
	for _, o := range m.AllowedOrigins {
		allowMap[strings.TrimRight(o, "/")] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		norm := strings.TrimRight(origin, "/")
		if allowMap[norm] {
			next.ServeHTTP(w, r)
			return
		}
		u, err := url.Parse(origin)
		if err == nil {
			host := u.Hostname()
			if host == "localhost" || host == "127.0.0.1" || host == "::1" {
				next.ServeHTTP(w, r)
				return
			}
		}
		writeJSONError(w, http.StatusForbidden, "origin not allowed")
	})
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
