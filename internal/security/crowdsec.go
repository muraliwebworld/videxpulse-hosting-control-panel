package security

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

type CrowdSecDecision struct {
	ID       int64  `json:"id"`
	Origin   string `json:"origin"`
	Type     string `json:"type"`
	Scope    string `json:"scope"`
	Value    string `json:"value"`
	Duration string `json:"duration"`
	Scenario string `json:"scenario"`
}

// ListDecisions queries CrowdSec's local LAPI for active bans/decisions.
func ListDecisions() ([]CrowdSecDecision, error) {
	if _, err := exec.LookPath("cscli"); err != nil {
		return []CrowdSecDecision{}, nil
	}
	out, err := exec.Command("cscli", "decisions", "list", "-o", "json").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("cscli decisions list failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" || trimmed == "null" {
		return []CrowdSecDecision{}, nil
	}
	var decisions []CrowdSecDecision
	if err := json.Unmarshal([]byte(trimmed), &decisions); err != nil {
		return nil, fmt.Errorf("parse crowdsec decisions: %w", err)
	}
	return decisions, nil
}

// UnbanIP removes an active CrowdSec decision for the given IP.
func UnbanIP(ip string) error {
	if _, err := exec.LookPath("cscli"); err != nil {
		return fmt.Errorf("cscli not installed")
	}
	out, err := exec.Command("cscli", "decisions", "delete", "--ip", ip).CombinedOutput()
	if err != nil {
		return fmt.Errorf("cscli unban failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
