package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type CoPilotConfig struct {
	ProviderURL string // "http://127.0.0.1:11434/v1" (Ollama) or "https://openrouter.ai/api/v1"
	APIKey      string // "ollama" for local, or OpenRouter/OpenAI key
	Model       string // e.g., "qwen2.5:7b" or "google/gemini-2.5-flash"
}

type ChatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type CoPilot struct {
	MCP    *MCPServer
	Client *http.Client
}

func NewCoPilot(mcp *MCPServer) *CoPilot {
	return &CoPilot{
		MCP: mcp,
		Client: &http.Client{
			Timeout: 60 * time.Second,
			// Disable HTTP redirects so an LLM endpoint cannot redirect Authorization headers to internal hosts.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Ask runs an agentic tool-use loop (up to 4 tool steps) against Ollama or a cloud provider.
func (c *CoPilot) Ask(cfg CoPilotConfig, userPrompt string) (string, error) {
	messages := []ChatMessage{
		{
			Role:    "system",
			Content: "You are VXPanel AI Ops Co-Pilot. Diagnose server, proxy, Docker, and security issues concisely using the available MCP diagnostic tools. Never fabricate tool output.",
		},
		{Role: "user", Content: userPrompt},
	}

	// Convert MCP tool schemas into OpenAI-compatible function definitions
	var openAITools []map[string]any
	for _, t := range c.MCP.ListTools() {
		openAITools = append(openAITools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.InputSchema,
			},
		})
	}

	endpoint := strings.TrimSuffix(cfg.ProviderURL, "/") + "/chat/completions"

	for step := 0; step < 4; step++ {
		payload := map[string]any{
			"model":    cfg.Model,
			"messages": messages,
			"tools":    openAITools,
		}
		body, _ := json.Marshal(payload)

		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		if cfg.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		}
		if strings.Contains(endpoint, "openrouter.ai") {
			req.Header.Set("HTTP-Referer", "https://github.com/muraliwebworld/videxpulse-hosting-control-panel")
			req.Header.Set("X-Title", "VXPanel AI Ops Co-Pilot")
		}

		resp, err := c.Client.Do(req)
		if err != nil {
			return "", fmt.Errorf("LLM request failed: %w", err)
		}

		if resp.StatusCode >= 300 {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return "", fmt.Errorf("LLM provider returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
		}

		var completion struct {
			Choices []struct {
				Message ChatMessage `json:"message"`
			} `json:"choices"`
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&completion)
		_ = resp.Body.Close()

		if decodeErr != nil {
			return "", fmt.Errorf("decode LLM response: %w", decodeErr)
		}
		if len(completion.Choices) == 0 {
			return "", fmt.Errorf("empty response from LLM")
		}

		assistantMsg := completion.Choices[0].Message
		messages = append(messages, assistantMsg)

		// If no tool calls requested, return final answer
		if len(assistantMsg.ToolCalls) == 0 {
			return assistantMsg.Content, nil
		}

		// Execute requested MCP tools and feed results back to the model
		for _, tc := range assistantMsg.ToolCalls {
			var args map[string]any
			_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
			toolRes := c.MCP.executeTool(tc.Function.Name, args)

			outputText := ""
			if len(toolRes.Content) > 0 {
				outputText = toolRes.Content[0].Text
			}
			messages = append(messages, ChatMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    outputText,
			})
		}
	}

	return "Diagnostic tool loop reached maximum steps.", nil
}
