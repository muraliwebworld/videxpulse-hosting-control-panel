package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type contextKey string

const UserContextKey contextKey = "vxpanel_user"

type Claims struct {
	UserID   int    `json:"uid"`
	Username string `json:"sub"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

type loginAttempt struct {
	count       int
	windowStart time.Time
}

type Manager struct {
	DB        *sql.DB
	JWTSecret []byte
	APIToken  string // Optional long-lived token for n8n / MCP automation

	rateMu   sync.Mutex
	attempts map[string]*loginAttempt
}

func NewManager(db *sql.DB, jwtSecret, apiToken string) *Manager {
	return &Manager{
		DB:        db,
		JWTSecret: []byte(jwtSecret),
		APIToken:  strings.TrimSpace(apiToken),
		attempts:  make(map[string]*loginAttempt),
	}
}

func (m *Manager) checkRateLimit(ip string) bool {
	m.rateMu.Lock()
	defer m.rateMu.Unlock()

	now := time.Now()
	att, ok := m.attempts[ip]
	if !ok || now.Sub(att.windowStart) > time.Minute {
		m.attempts[ip] = &loginAttempt{count: 1, windowStart: now}
		return true
	}
	if att.count >= 10 {
		return false
	}
	att.count++
	return true
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// HandleLogin validates username/password against SQLite and returns a signed HS256 JWT.
func (m *Manager) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if !m.checkRateLimit(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many login attempts, try again in 1 minute"})
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "username and password are required"})
		return
	}

	var userID int
	var passwordHash, role string
	err := m.DB.QueryRow(
		`SELECT id, password_hash, role FROM users WHERE username = ?`,
		req.Username,
	).Scan(&userID, &passwordHash, &role)

	if err != nil {
		// Constant-time dummy comparison to prevent username enumeration timing attacks
		_ = bcrypt.CompareHashAndPassword([]byte("$2a$10$dummyhashfortimingdefense0000000000000000000000000000"), []byte(req.Password))
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	now := time.Now().UTC()
	claims := Claims{
		UserID:   userID,
		Username: req.Username,
		Role:     role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "vxpanel",
			Subject:   req.Username,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(24 * time.Hour)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.JWTSecret)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to sign token"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":      signed,
		"expires_in": 86400,
		"user": map[string]any{
			"id":       userID,
			"username": req.Username,
			"role":     role,
		},
	})
}

// HandleMe verifies the active session and returns current user info.
func (m *Manager) HandleMe(w http.ResponseWriter, r *http.Request) {
	claims, ok := r.Context().Value(UserContextKey).(*Claims)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"username": claims.Username,
		"role":     claims.Role,
	})
}

// RequireAuth protects all administrative, proxy, Docker, firewall, and MCP routes.
func (m *Manager) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing bearer token"})
			return
		}

		rawToken := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		if rawToken == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "empty bearer token"})
			return
		}

		// 1. Check static n8n / MCP automation API token (constant-time comparison)
		if m.APIToken != "" && subtle.ConstantTimeCompare([]byte(rawToken), []byte(m.APIToken)) == 1 {
			sysClaims := &Claims{
				UserID:   0,
				Username: "automation-service",
				Role:     "admin",
			}
			ctx := context.WithValue(r.Context(), UserContextKey, sysClaims)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// 2. Validate signed user JWT
		claims := &Claims{}
		parsed, err := jwt.ParseWithClaims(rawToken, claims, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, errors.New("unexpected signing method")
			}
			return m.JWTSecret, nil
		})
		if err != nil || !parsed.Valid {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired token"})
			return
		}

		ctx := context.WithValue(r.Context(), UserContextKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ActorFromContext extracts the authenticated username for audit logging.
func ActorFromContext(r *http.Request) string {
	if claims, ok := r.Context().Value(UserContextKey).(*Claims); ok && claims.Username != "" {
		return claims.Username
	}
	return "unknown"
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
