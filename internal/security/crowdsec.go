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

type crowdSecAlert struct {
	ID        int64              `json:"id"`
	Scenario  string             `json:"scenario"`
	Source    struct {
		IP    string `json:"ip"`
		Scope string `json:"scope"`
		Value string `json:"value"`
	} `json:"source"`
	Decisions []CrowdSecDecision `json:"decisions"`
}

// ListDecisions queries CrowdSec's local LAPI for active bans/decisions.
// CrowdSec `cscli decisions list -o json` returns an array of Alert objects with a nested
// `decisions` slice; flatten them so IP address, origin, type, and duration are always populated.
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

	var alerts []crowdSecAlert
	if err := json.Unmarshal([]byte(trimmed), &alerts); err != nil {
		return nil, fmt.Errorf("parse crowdsec decisions: %w", err)
	}
	result := make([]CrowdSecDecision, 0)
	for _, al := range alerts {
		if len(al.Decisions) > 0 {
			for _, d := range al.Decisions {
				if d.Scenario == "" {
					d.Scenario = al.Scenario
				}
				if d.Value == "" {
					d.Value = al.Source.Value
					if d.Value == "" {
						d.Value = al.Source.IP
					}
				}
				if d.Scope == "" {
					d.Scope = al.Source.Scope
				}
				result = append(result, d)
			}
		} else {
			// Fallback for flat decision JSON format (older CrowdSec versions)
			var flat CrowdSecDecision
			raw, _ := json.Marshal(al)
			if json.Unmarshal(raw, &flat) == nil && (flat.Value != "" || flat.Scenario != "") {
				result = append(result, flat)
			}
		}
	}
	return result, nil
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
