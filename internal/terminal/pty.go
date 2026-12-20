package terminal

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/auth"
)

type Handler struct {
	JWTSecret     []byte
	ValidateToken func(string) (*auth.Claims, error)
	Upgrader      websocket.Upgrader
}

func NewHandler(jwtSecret string, validateFn ...func(string) (*auth.Claims, error)) *Handler {
	var fn func(string) (*auth.Claims, error)
	if len(validateFn) > 0 {
		fn = validateFn[0]
	}
	return &Handler{
		JWTSecret:     []byte(jwtSecret),
		ValidateToken: fn,
		Upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				origin := strings.TrimSpace(r.Header.Get("Origin"))
				if origin == "" {
					return true
				}
				u, err := url.Parse(origin)
				if err != nil {
					log.Printf("[Terminal] CheckOrigin parse error: origin=%q err=%v", origin, err)
					return false
				}
				originHost := u.Hostname()
				stripPort := func(h string) string {
					h = strings.TrimSpace(h)
					if host, _, err := net.SplitHostPort(h); err == nil {
						return host
					}
					return h
				}
				if strings.EqualFold(originHost, stripPort(r.Host)) {
					return true
				}
				// Only trust forwarded host headers when the connection comes from a local reverse proxy
				if remoteHost, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
					if ip := net.ParseIP(remoteHost); ip != nil && ip.IsLoopback() {
						for _, hdr := range []string{"X-Forwarded-Host", "X-Original-Host"} {
							if xfh := strings.TrimSpace(r.Header.Get(hdr)); xfh != "" {
								first := strings.TrimSpace(strings.Split(xfh, ",")[0])
								if strings.EqualFold(originHost, stripPort(first)) {
									return true
								}
							}
						}
					}
				}
				log.Printf("[Terminal] CheckOrigin rejected: origin=%q originHost=%q host=%q remote=%q xfh=%q", origin, originHost, r.Host, r.RemoteAddr, r.Header.Get("X-Forwarded-Host"))
				return false
			},
		},
	}
}

type controlMessage struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// ServeWS authenticates the session cookie (or Bearer token), spawns a login shell inside a Linux PTY,
// and bridges bidirectional I/O over WebSocket.
func (h *Handler) ServeWS(w http.ResponseWriter, r *http.Request) {
	var rawToken string
	if c, err := r.Cookie("vxpanel_session"); err == nil && strings.TrimSpace(c.Value) != "" {
		rawToken = strings.TrimSpace(c.Value)
	} else if authHdr := r.Header.Get("Authorization"); strings.HasPrefix(authHdr, "Bearer ") {
		rawToken = strings.TrimSpace(strings.TrimPrefix(authHdr, "Bearer "))
	} else {
		rawToken = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if rawToken == "" {
		http.Error(w, "missing authentication token", http.StatusUnauthorized)
		return
	}

	var claims *auth.Claims
	if h.ValidateToken != nil {
		var err error
		claims, err = h.ValidateToken(rawToken)
		if err != nil || claims.Role != "admin" || claims.TokenType != "access" {
			http.Error(w, "unauthorized terminal session", http.StatusUnauthorized)
			return
		}
	} else {
		claims = &auth.Claims{}
		parsed, err := jwt.ParseWithClaims(rawToken, claims, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, errors.New("unexpected signing method")
			}
			return h.JWTSecret, nil
		})
		if err != nil || !parsed.Valid || claims.Role != "admin" || claims.TokenType != "access" {
			http.Error(w, "unauthorized terminal session", http.StatusUnauthorized)
			return
		}
	}

	conn, err := h.Upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[Terminal] WebSocket upgrade failed: %v", err)
		return
	}
	defer conn.Close()

	shell := "/bin/bash"
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}

	cmd := exec.Command(shell, "-l")
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"LANG=C.UTF-8",
	)

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\nFailed to allocate PTY: "+err.Error()+"\r\n"))
		return
	}

	var closeOnce sync.Once
	cleanup := func() {
		closeOnce.Do(func() {
			_ = ptmx.Close()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
				_, _ = cmd.Process.Wait()
			}
		})
	}
	defer cleanup()

	var writeMu sync.Mutex
	safeWrite := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(msgType, data)
	}

	// 1. PTY stdout/stderr -> WebSocket Binary Frame
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := safeWrite(websocket.PingMessage, nil); err != nil {
					cleanup()
					return
				}
			}
		}
	}()
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, readErr := ptmx.Read(buf)
			if n > 0 {
				if err := safeWrite(websocket.BinaryMessage, buf[:n]); err != nil {
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	// 2. WebSocket -> PTY stdin or Resize Control Frame
	go func() {
		defer cleanup()
		for {
			msgType, payload, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}

			// Text frames carry JSON control messages (e.g. terminal resize)
			if msgType == websocket.TextMessage {
				var ctrl controlMessage
				if err := json.Unmarshal(payload, &ctrl); err == nil && ctrl.Type == "resize" {
					if ctrl.Cols > 0 && ctrl.Rows > 0 {
						_ = pty.Setsize(ptmx, &pty.Winsize{
							Rows: ctrl.Rows,
							Cols: ctrl.Cols,
						})
					}
					continue
				}
			}

			// Binary (or raw keystroke) frames write directly to PTY stdin
			if _, writeErr := ptmx.Write(payload); writeErr != nil {
				return
			}
		}
	}()

	<-done
	cleanup()
}
