package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	vxcrypto "github.com/muraliwebworld/vxpanel-web-panel/internal/crypto"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/events"
	"golang.org/x/crypto/bcrypt"
)

type contextKey string

const UserContextKey contextKey = "vxpanel_user"

const (
	MaxFailedAttempts = 5
	LockoutDuration   = 15 * time.Minute
)

type Claims struct {
	UserID       int    `json:"uid"`
	Username     string `json:"sub"`
	Role         string `json:"role"`
	TokenType    string `json:"typ,omitempty"` // "access", "2fa-setup", "2fa-verify"
	TokenVersion int    `json:"tv,omitempty"`
	jwt.RegisteredClaims
}

type lockoutState struct {
	failures    int
	lockedUntil time.Time
}

type Manager struct {
	DB        *sql.DB
	JWTSecret []byte
	APIToken  string
	EventBus  *events.Bus

	rateMu   sync.Mutex
	attempts map[string]*lockoutState
}

func NewManager(db *sql.DB, jwtSecret, apiToken string, bus *events.Bus) *Manager {
	return &Manager{
		DB:        db,
		JWTSecret: []byte(jwtSecret),
		APIToken:  strings.TrimSpace(apiToken),
		EventBus:  bus,
		attempts:  make(map[string]*lockoutState),
	}
}

func (m *Manager) isLocked(ip string) (bool, time.Duration) {
	m.rateMu.Lock()
	defer m.rateMu.Unlock()

	st, ok := m.attempts[ip]
	if !ok {
		return false, 0
	}
	if !st.lockedUntil.IsZero() {
		if time.Now().Before(st.lockedUntil) {
			return true, time.Until(st.lockedUntil)
		}
		delete(m.attempts, ip)
	}
	return false, 0
}

func (m *Manager) recordFailure(ip, username string) bool {
	m.rateMu.Lock()
	defer m.rateMu.Unlock()

	// Evict expired entries if the map grows large to prevent unbounded memory growth
	if len(m.attempts) > 1000 {
		now := time.Now()
		for k, v := range m.attempts {
			if !v.lockedUntil.IsZero() && now.After(v.lockedUntil) {
				delete(m.attempts, k)
			}
		}
		if len(m.attempts) >= 10000 {
			for k := range m.attempts {
				delete(m.attempts, k)
				if len(m.attempts) < 8000 {
					break
				}
			}
		}
	}

	st, ok := m.attempts[ip]
	if !ok {
		st = &lockoutState{}
		m.attempts[ip] = st
	}
	st.failures++
	if st.failures >= MaxFailedAttempts {
		st.lockedUntil = time.Now().Add(LockoutDuration)
		if m.EventBus != nil {
			m.EventBus.Publish(events.Event{
				Type:     "auth.login.locked",
				Severity: events.SeverityCritical,
				Source:   "auth",
				Data: map[string]any{
					"ip":       ip,
					"username": username,
					"attempts": st.failures,
				},
			})
		}
		return true
	}
	return false
}

func (m *Manager) clearFailures(ip string) {
	m.rateMu.Lock()
	defer m.rateMu.Unlock()
	delete(m.attempts, ip)
}

func (m *Manager) logLogin(username, ip, ua string, success bool, reason string) {
	if m.DB == nil {
		return
	}
	_, _ = m.DB.Exec(
		`INSERT INTO login_logs (username, ip, user_agent, success, reason) VALUES (?, ?, ?, ?, ?)`,
		username, ip, ua, success, reason,
	)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	// Only trust forwarding headers when the direct peer is a local reverse proxy (Caddy/Nginx)
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if len(parts) > 0 {
				if first := strings.TrimSpace(parts[0]); net.ParseIP(first) != nil {
					return first
				}
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" && net.ParseIP(xri) != nil {
			return xri
		}
	}
	return host
}

func (m *Manager) signToken(userID int, username, role, tokenType string, tokenVersion int, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	claims := Claims{
		UserID:       userID,
		Username:     username,
		Role:         role,
		TokenType:    tokenType,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "vxpanel",
			Subject:   username,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.JWTSecret)
}

func (m *Manager) parseToken(raw string) (*Claims, error) {
	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return m.JWTSecret, nil
	})
	if err != nil || !parsed.Valid {
		return nil, errors.New("invalid or expired token")
	}
	return claims, nil
}

// HandleLogin validates credentials, enforces 5-attempt lockout, and initiates mandatory TOTP 2FA.
func (m *Manager) HandleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	ua := r.UserAgent()

	if locked, rem := m.isLocked(ip); locked {
		m.logLogin("unknown", ip, ua, false, "ip_locked")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":               "too many failed login attempts; IP locked for 15 minutes",
			"retry_after_seconds": int(rem.Seconds()),
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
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
	var passwordHash, role, totpSecret string
	var totpEnabled bool
	err := m.DB.QueryRow(
		`SELECT id, password_hash, role, totp_secret, totp_enabled FROM users WHERE username = ?`,
		req.Username,
	).Scan(&userID, &passwordHash, &role, &totpSecret, &totpEnabled)

	if err != nil {
		_ = bcrypt.CompareHashAndPassword([]byte("$2a$10$dummyhashfortimingdefense0000000000000000000000000000"), []byte(req.Password))
		locked := m.recordFailure(ip, req.Username)
		m.logLogin(req.Username, ip, ua, false, "invalid_user")
		msg := "invalid credentials"
		if locked {
			msg = "5 failed attempts reached; IP locked for 15 minutes"
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)); err != nil {
		locked := m.recordFailure(ip, req.Username)
		m.logLogin(req.Username, ip, ua, false, "invalid_password")
		msg := "invalid credentials"
		if locked {
			msg = "5 failed attempts reached; IP locked for 15 minutes"
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg})
		return
	}

	// Mandatory 2FA enrollment if not yet enabled
	if !totpEnabled {
		if totpSecret == "" {
			secret, err := GenerateTOTPSecret()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate 2FA secret"})
				return
			}
			totpSecret = secret
			sealedSecret := totpSecret
			if s, sErr := vxcrypto.Seal(vxcrypto.DeriveKey(string(m.JWTSecret)), totpSecret); sErr == nil {
				sealedSecret = s
			}
			_, _ = m.DB.Exec(`UPDATE users SET totp_secret = ? WHERE id = ?`, sealedSecret, userID)
		} else if plain, oErr := vxcrypto.Open(vxcrypto.DeriveKey(string(m.JWTSecret)), totpSecret); oErr == nil {
			// Decrypt stored sealed secret on re-enrollment retry so QR/secret is valid base32, not enc:v1:...
			totpSecret = plain
		}
		tempToken, err := m.signToken(userID, req.Username, "pending", "2fa-setup", 0, 10*time.Minute)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to sign setup token"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"requires_2fa_setup": true,
			"temp_token":         tempToken,
			"secret":             totpSecret,
			"otpauth_url":        BuildOTPAuthURI("VXPanel", req.Username, totpSecret),
		})
		return
	}

	// Require 2FA code verification
	tempToken, err := m.signToken(userID, req.Username, "pending", "2fa-verify", 0, 5*time.Minute)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to sign 2FA token"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"requires_2fa": true,
		"temp_token":   tempToken,
	})
}

// Handle2FAVerify completes login or initial 2FA enrollment by verifying a 6-digit TOTP code.
func (m *Manager) Handle2FAVerify(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	ua := r.UserAgent()

	if locked, _ := m.isLocked(ip); locked {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "IP locked for 15 minutes due to failed attempts"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		TempToken string `json:"temp_token"`
		Code      string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}

	claims, err := m.parseToken(req.TempToken)
	if err != nil || (claims.TokenType != "2fa-setup" && claims.TokenType != "2fa-verify") {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired 2FA session"})
		return
	}

	var totpSecret, userRole string
	var totpEnabled bool
	var tokenVersion int
	err = m.DB.QueryRow(`SELECT totp_secret, totp_enabled, role, COALESCE(token_version, 1) FROM users WHERE id = ?`, claims.UserID).Scan(&totpSecret, &totpEnabled, &userRole, &tokenVersion)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "user not found"})
		return
	}
	if dec, dErr := vxcrypto.Open(vxcrypto.DeriveKey(string(m.JWTSecret)), totpSecret); dErr == nil {
		totpSecret = dec
	}

	if !VerifyTOTP(totpSecret, req.Code) {
		m.recordFailure(ip, claims.Username)
		m.logLogin(claims.Username, ip, ua, false, "invalid_totp")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid 2FA code"})
		return
	}

	if !totpEnabled {
		_, _ = m.DB.Exec(`UPDATE users SET totp_enabled = 1 WHERE id = ?`, claims.UserID)
	}
	cleanupInitialCredentialFiles()

	m.clearFailures(ip)
	m.logLogin(claims.Username, ip, ua, true, "login_2fa_ok")

	accessToken, err := m.signToken(claims.UserID, claims.Username, userRole, "access", tokenVersion, 24*time.Hour)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to sign access token"})
		return
	}

	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "vxpanel_session",
		Value:    accessToken,
		Path:     "/",
		MaxAge:   86400,
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteStrictMode,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"expires_in": 86400,
		"user": map[string]any{
			"id":           claims.UserID,
			"username":     claims.Username,
			"role":         userRole,
			"totp_enabled": true,
		},
	})
}

// HandleChangePassword lets an authenticated user change their own password.
func (m *Manager) HandleChangePassword(w http.ResponseWriter, r *http.Request) {
	claims, ok := r.Context().Value(UserContextKey).(*Claims)
	if !ok || claims.UserID == 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.NewPassword) < 8 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "new_password must be at least 8 characters"})
		return
	}
	for i := 0; i < len(req.NewPassword); i++ {
		b := req.NewPassword[i]
		if b < 0x20 || b == 0x7f || b == '<' || b == '>' {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "new_password must not contain <, >, or control characters"})
			return
		}
	}

	var existingHash string
	if err := m.DB.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, claims.UserID).Scan(&existingHash); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "user not found"})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(existingHash), []byte(req.CurrentPassword)); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "current password is incorrect"})
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "hash failed"})
		return
	}
	if _, err := m.DB.Exec(`UPDATE users SET password_hash = ?, token_version = COALESCE(token_version, 1) + 1 WHERE id = ?`, string(newHash), claims.UserID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cleanupInitialCredentialFiles()

	writeJSON(w, http.StatusOK, map[string]string{"status": "password updated"})
}

// HandleMe verifies the active session and returns current user info.
func (m *Manager) HandleMe(w http.ResponseWriter, r *http.Request) {
	claims, ok := r.Context().Value(UserContextKey).(*Claims)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var totpEnabled bool
	_ = m.DB.QueryRow(`SELECT totp_enabled FROM users WHERE id = ?`, claims.UserID).Scan(&totpEnabled)
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           claims.UserID,
		"username":     claims.Username,
		"role":         claims.Role,
		"totp_enabled": totpEnabled,
	})
}

// HandleLogout revokes the current user's active JWTs and clears the HttpOnly session cookie.
func (m *Manager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if rawToken := extractBearerOrCookie(r); rawToken != "" {
		if claims, err := m.parseToken(rawToken); err == nil && claims.UserID > 0 {
			_, _ = m.DB.Exec(`UPDATE users SET token_version = COALESCE(token_version, 1) + 1 WHERE id = ?`, claims.UserID)
		}
	}
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "vxpanel_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged out"})
}

func extractBearerOrCookie(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	if c, err := r.Cookie("vxpanel_session"); err == nil {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

// ValidateAccessToken validates a raw JWT string as a non-revoked access token.
func (m *Manager) ValidateAccessToken(rawToken string) (*Claims, error) {
	claims, err := m.parseToken(rawToken)
	if err != nil || claims.TokenType != "access" {
		return nil, errors.New("invalid or expired token")
	}
	if claims.UserID > 0 && m.DB != nil {
		var dbVersion int
		if err := m.DB.QueryRow(`SELECT COALESCE(token_version, 1) FROM users WHERE id = ?`, claims.UserID).Scan(&dbVersion); err != nil || claims.TokenVersion != dbVersion {
			return nil, errors.New("session revoked")
		}
	}
	return claims, nil
}

// RequireRole restricts a route group to users with one of the specified roles.
func (m *Manager) RequireRole(roles ...string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(roles))
	for _, role := range roles {
		allowed[role] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := r.Context().Value(UserContextKey).(*Claims)
			if !ok || !allowed[claims.Role] {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "insufficient privileges"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAuth protects all administrative, proxy, Docker, firewall, and MCP routes.
func (m *Manager) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawToken := extractBearerOrCookie(r)
		if rawToken == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing authentication token"})
			return
		}

		// 1. Check static n8n / MCP automation API token (constant-time comparison)
		if m.APIToken != "" && subtle.ConstantTimeCompare([]byte(rawToken), []byte(m.APIToken)) == 1 {
			sysClaims := &Claims{
				UserID:    0,
				Username:  "automation-service",
				Role:      "admin",
				TokenType: "access",
			}
			ctx := context.WithValue(r.Context(), UserContextKey, sysClaims)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// 2. Validate signed user access JWT (reject 2fa-setup / 2fa-verify temp tokens and revoked sessions)
		claims, err := m.ValidateAccessToken(rawToken)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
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

func cleanupInitialCredentialFiles() {
	dataDir := strings.TrimSpace(os.Getenv("VXPANEL_DATA_DIR"))
	if dataDir == "" {
		dataDir = "/var/lib/vxpanel"
	}
	_ = os.Remove(filepath.Join(dataDir, ".initial_admin_password"))
	_ = os.Remove("/etc/vxpanel/initial-credentials.txt")
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
