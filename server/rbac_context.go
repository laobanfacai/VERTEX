package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"wsartex/db"
)

type rbacClaims struct {
	Username string `json:"usr"`
	Version  int    `json:"ver"`
	jwt.RegisteredClaims
}
type accessKey struct{}

func CurrentAccess(r *http.Request) *db.RBACAccess {
	a, _ := r.Context().Value(accessKey{}).(*db.RBACAccess)
	return a
}

func signRBACJWT(key []byte, u *db.RBACUser) (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, rbacClaims{Username: u.Username, Version: u.TokenVersion, RegisteredClaims: jwt.RegisteredClaims{
		Subject: u.ID, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(jwtTTL)),
	}}).SignedString(key)
}

func parseRBACJWT(token string, key []byte) (*rbacClaims, bool) {
	var c rbacClaims
	t, err := jwt.ParseWithClaims(token, &c, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return key, nil
	})
	return &c, err == nil && t.Valid && c.Subject != ""
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func auditActor(r *http.Request) string {
	if a := CurrentAccess(r); a != nil {
		return a.User.Username
	}
	return ""
}

func (s *Server) resolveRBACRequest(r *http.Request) (*db.RBACAccess, bool) {
	if s.m == nil || s.m.pg == nil {
		return nil, false
	}
	token := extractToken(r)
	if claims, ok := parseRBACJWT(token, s.jwtKey); ok {
		a, err := s.m.pg.ResolveRBACAccess(claims.Subject)
		if err == nil && a != nil && a.User.Enabled && a.User.TokenVersion == claims.Version {
			return a, true
		}
		// The token parsed as RBAC but does not resolve to a usable user — it may
		// still be a pre-RBAC session (subject "WSARTEX"). Fall through to the
		// legacy check instead of rejecting outright.
	}
	// Gracefully accept existing sessions issued before the RBAC migration.
	if verifyJWT(token, s.jwtKey) && !s.m.pg.GetBool("auth.legacy_tokens_invalidated", false) {
		if a, err := s.m.pg.ResolveRBACAccess("admin"); err == nil && a != nil && a.User.Enabled {
			return a, true
		}
	}
	return nil, false
}

func (s *Server) enforcePermission(r *http.Request, access *db.RBACAccess) bool {
	if access == nil {
		return false
	}
	if access.Permissions["*"] {
		return true
	}
	for _, role := range access.Roles {
		if role.ID == db.RBACRoleAdmin {
			return true
		}
	}
	if s.m != nil && s.m.pg != nil && !s.m.pg.GetBool("rbac.enforce", true) {
		return true
	}
	perm := permissionForRequest(r.Method, r.URL.Path)
	if perm == "" {
		return true
	}
	return access.Permissions[perm]
}

func withAccess(r *http.Request, a *db.RBACAccess) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), accessKey{}, a))
}

func normalizeLoginName(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "wsartex" {
		return "admin"
	}
	return v
}
