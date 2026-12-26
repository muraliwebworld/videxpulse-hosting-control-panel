package ai

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/muraliwebworld/vxpanel-web-panel/internal/osdriver"
)

// --- JSON-RPC 2.0 & MCP Schema Types ---

type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"` // string or int; nil for notifications
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type JSONRPCResponse struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      any           `json:"id,omitempty"`
	Result  any           `json:"result,omitempty"`
	Error   *JSONRPCError `json:"error,omitempty"`
}

type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type MCPTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type CallToolParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type ToolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type CallToolResult struct {
	ResultType string        `json:"resultType"`
	Content    []ToolContent `json:"content"`
	IsError    bool          `json:"isError,omitempty"`
}

// --- VXPanel MCP Server Implementation ---

type MCPServer struct {
	OSDriver        osdriver.OSDriver
	AllowedServices map[string]bool
}

func NewMCPServer(driver osdriver.OSDriver) *MCPServer {
	return &MCPServer{
		OSDriver: driver,
		AllowedServices: map[string]bool{
			"caddy":    true,
			"nginx":    true,
			"docker":   true,
			"crowdsec": true,
			"vxpanel":  true,
			"mysql":    true,
			"mariadb":  true,
			"redis":    true,
		},
	}
}

func (m *MCPServer) ListTools() []MCPTool {
	return []MCPTool{
		{
			Name:        "get_system_metrics",
			Title:       "Get Server Health & Resource Metrics",
			Description: "Returns current OS info, CPU architecture, memory usage, disk utilization, and core service states.",
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
			},
		},
		{
			Name:        "tail_service_logs",
			Title:       "Tail Service or Reverse Proxy Logs",
			Description: "Reads the last N lines of logs for an approved service with automatic secret redaction.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"service": map[string]any{
						"type":        "string",
						"description": "Service name: caddy, nginx, docker, crowdsec, vxpanel, mysql, mariadb, redis",
						"enum":        []string{"caddy", "nginx", "docker", "crowdsec", "vxpanel", "mysql", "mariadb", "redis"},
					},
					"lines": map[string]any{
						"type":        "integer",
						"description": "Number of recent log lines (10-200)",
						"default":     50,
					},
				},
				"required": []string{"service"},
			},
		},
		{
			Name:        "list_docker_containers",
			Title:       "List Running & Stopped Docker Containers",
			Description: "Lists all Docker containers on the host including status, image, and exposed ports.",
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
			},
		},
		{
			Name:        "validate_proxy_config",
			Title:       "Validate Reverse Proxy Configuration",
			Description: "Runs dry-run syntax validation on Nginx ('nginx -t') or checks Caddy Admin API health.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"engine": map[string]any{
						"type": "string",
						"enum": []string{"caddy", "nginx"},
					},
				},
				"required": []string{"engine"},
			},
		},
		{
			Name:        "block_malicious_ip",
			Title:       "Block IP Address at Host Firewall / CrowdSec",
			Description: "Bans a suspicious public IPv4/IPv6 address for 24h using CrowdSec or host firewall. Requires explicit confirmed=true.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"ip": map[string]any{
						"type":        "string",
						"description": "Valid public IPv4 or IPv6 address",
					},
					"reason": map[string]any{
						"type":        "string",
						"description": "Short audit reason for the ban",
					},
					"confirmed": map[string]any{
						"type":        "boolean",
						"description": "Must be true only after human operator confirmation",
					},
				},
				"required": []string{"ip", "reason", "confirmed"},
			},
		},
	}
}

// HandleRPC processes a single JSON-RPC 2.0 MCP request.
func (m *MCPServer) HandleRPC(req JSONRPCRequest) *JSONRPCResponse {
	// Notifications have no ID and expect no JSON-RPC response body
	if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}

	switch req.Method {
	case "initialize", "server/discover":
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2026-07-28",
				"capabilities": map[string]any{
					"tools": map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    "vxpanel-mcp",
					"version": "0.1.0",
				},
			},
		}

	case "tools/list":
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"resultType": "complete",
				"ttlMs":      30000,
				"cacheScope": "private",
				"tools":      m.ListTools(),
			},
		}

	case "tools/call":
		var params CallToolParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &JSONRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &JSONRPCError{Code: -32602, Message: "Invalid tool call params"},
			}
		}
		res := m.executeTool(params.Name, params.Arguments)
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		}

	default:
		return &JSONRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &JSONRPCError{Code: -32601, Message: fmt.Sprintf("Method not found: %s", req.Method)},
		}
	}
}

func (m *MCPServer) executeTool(name string, args map[string]any) CallToolResult {
	switch name {
	case "get_system_metrics":
		caddySt, _ := m.OSDriver.ServiceStatus("caddy")
		nginxSt, _ := m.OSDriver.ServiceStatus("nginx")
		dockerSt, _ := m.OSDriver.ServiceStatus("docker")
		crowdsecSt, _ := m.OSDriver.ServiceStatus("crowdsec")

		memOut, _ := exec.Command("free", "-h").CombinedOutput()
		diskOut, _ := exec.Command("df", "-h", "/").CombinedOutput()

		summary := fmt.Sprintf(
			"OS: %s (%s)\nServices -> caddy:%s | nginx:%s | docker:%s | crowdsec:%s\n\nMemory:\n%s\n\nDisk (/):\n%s",
			m.OSDriver.Info().PrettyName, runtime.GOARCH,
			caddySt, nginxSt, dockerSt, crowdsecSt,
			strings.TrimSpace(string(memOut)),
			strings.TrimSpace(string(diskOut)),
		)
		return okResult(summary)

	case "tail_service_logs":
		svc, _ := args["service"].(string)
		if !m.AllowedServices[svc] {
			return errResult("Access denied: service not in diagnostic allowlist")
		}
		lines := 50
		if v, ok := args["lines"].(float64); ok && v >= 10 && v <= 200 {
			lines = int(v)
		}

		out, err := exec.Command("journalctl", "-u", svc, "-n", fmt.Sprintf("%d", lines), "--no-pager").CombinedOutput()
		if err != nil {
			return errResult(fmt.Sprintf("Failed to read logs for %s: %v", svc, err))
		}
		return okResult(sanitizeSecrets(string(out)))

	case "list_docker_containers":
		out, err := exec.Command("docker", "ps", "-a", "--format", "table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}").CombinedOutput()
		if err != nil {
			return errResult(fmt.Sprintf("Docker query failed: %v", err))
		}
		return okResult(string(out))

	case "validate_proxy_config":
		engine, _ := args["engine"].(string)
		if engine == "nginx" {
			out, err := exec.Command("nginx", "-t").CombinedOutput()
			if err != nil {
				return errResult("Nginx validation failed:\n" + string(out))
			}
			return okResult("Nginx configuration valid:\n" + string(out))
		}
		resp, err := http.Get("http://127.0.0.1:2019/config/")
		if err != nil {
			return errResult("Caddy Admin API unreachable: " + err.Error())
		}
		defer resp.Body.Close()
		return okResult(fmt.Sprintf("Caddy Admin API healthy (HTTP %d)", resp.StatusCode))

	case "block_malicious_ip":
		ipStr, _ := args["ip"].(string)
		reason, _ := args["reason"].(string)
		confirmed, _ := args["confirmed"].(bool)

		parsedIP := net.ParseIP(strings.TrimSpace(ipStr))
		if parsedIP == nil || parsedIP.IsLoopback() || parsedIP.IsPrivate() {
			return errResult("Refused: invalid, loopback, or private RFC1918 IP address")
		}
		if !confirmed {
			return okResult(fmt.Sprintf("CONFIRMATION REQUIRED: Ask the user to confirm blocking IP %s (reason: %s) before re-invoking with confirmed=true.", parsedIP.String(), reason))
		}
		if err := m.OSDriver.BlockIP(parsedIP.String(), reason); err != nil {
			return errResult("Firewall block failed: " + err.Error())
		}
		return okResult(fmt.Sprintf("Successfully blocked IP %s via host firewall / CrowdSec.", parsedIP.String()))

	default:
		return errResult("Unknown tool: " + name)
	}
}

// --- HTTP Streamable Transport Handler (POST /api/v1/mcp) ---

func (m *MCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	var req JSONRPCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(JSONRPCResponse{
			JSONRPC: "2.0",
			Error:   &JSONRPCError{Code: -32700, Message: "Parse error"},
		})
		return
	}

	resp := m.HandleRPC(req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// --- Stdio Transport Runner (`vxpanel mcp`) ---

func (m *MCPServer) ServeStdio(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req JSONRPCRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if resp := m.HandleRPC(req); resp != nil {
			_ = enc.Encode(resp)
		}
	}
	return scanner.Err()
}

// --- Security Helpers ---

var (
	authHeaderPattern = regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?(?:bearer|basic)\s+)[^\s"',;]+`)
	secretKVPattern   = regexp.MustCompile(`(?i)(["']?(?:password|passwd|secret|token|api_key|apikey|cookie|vxpanel_session|access_key|private_key)["']?\s*[:=]\s*["']?)[^\s"',;]+`)
	jwtPattern        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	urlCredsPattern   = regexp.MustCompile(`(://[^:\s/@]+:)[^@\s/]+(@)`)
)

// sanitizeSecrets redacts accidental credential leaks in logs before sending to an LLM.
func sanitizeSecrets(raw string) string {
	s := authHeaderPattern.ReplaceAllString(raw, "${1}[REDACTED]")
	s = secretKVPattern.ReplaceAllString(s, "${1}[REDACTED]")
	s = jwtPattern.ReplaceAllString(s, "[REDACTED_JWT]")
	s = urlCredsPattern.ReplaceAllString(s, "${1}[REDACTED]${2}")
	return s
}

func okResult(text string) CallToolResult {
	return CallToolResult{
		ResultType: "complete",
		Content:    []ToolContent{{Type: "text", Text: text}},
	}
}

func errResult(msg string) CallToolResult {
	return CallToolResult{
		ResultType: "complete",
		Content:    []ToolContent{{Type: "text", Text: msg}},
		IsError:    true,
	}
}

var _ = os.Stdout
