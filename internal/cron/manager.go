package cron

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const managedCronFile = "/etc/cron.d/vxpanel-managed"

type Job struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Schedule   string `json:"schedule"`
	Command    string `json:"command"`
	RunAs      string `json:"run_as"`
	Enabled    bool   `json:"enabled"`
	LastRunAt  string `json:"last_run_at"`
	LastStatus string `json:"last_status"`
	LastOutput string `json:"last_output"`
	CreatedAt  string `json:"created_at"`
}

type Manager struct {
	DB *sql.DB
}

func NewManager(db *sql.DB) *Manager {
	return &Manager{DB: db}
}

func validateSchedule(expr string) error {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return fmt.Errorf("cron schedule must have exactly 5 fields (e.g. '0 2 * * *')")
	}
	return nil
}

func (m *Manager) List() ([]Job, error) {
	rows, err := m.DB.Query(`SELECT id, name, schedule, command, run_as, enabled, last_run_at, last_status, last_output, created_at FROM cron_jobs ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.Name, &j.Schedule, &j.Command, &j.RunAs, &j.Enabled, &j.LastRunAt, &j.LastStatus, &j.LastOutput, &j.CreatedAt); err == nil {
			jobs = append(jobs, j)
		}
	}
	return jobs, nil
}

var validCronUserRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

func validateCronFields(name, schedule, command, runAs string) error {
	if strings.ContainsAny(name+schedule+command+runAs, "\r\n\x00") {
		return fmt.Errorf("cron fields must not contain newlines or control characters")
	}
	if strings.ContainsAny(name, "<>\"'") {
		return fmt.Errorf("cron job name must not contain <, >, or quotes")
	}
	if !validCronUserRe.MatchString(runAs) {
		return fmt.Errorf("invalid run_as username: %s", runAs)
	}
	return validateSchedule(schedule)
}

func (m *Manager) Create(name, schedule, command, runAs string) (Job, error) {
	name = strings.TrimSpace(name)
	schedule = strings.TrimSpace(schedule)
	command = strings.TrimSpace(command)
	runAs = strings.TrimSpace(runAs)
	if runAs == "" {
		runAs = "root"
	}
	if name == "" || command == "" {
		return Job{}, fmt.Errorf("name and command are required")
	}
	if err := validateCronFields(name, schedule, command, runAs); err != nil {
		return Job{}, err
	}
	res, err := m.DB.Exec(
		`INSERT INTO cron_jobs (name, schedule, command, run_as, enabled) VALUES (?, ?, ?, ?, 1)`,
		name, schedule, command, runAs,
	)
	if err != nil {
		return Job{}, err
	}
	id, _ := res.LastInsertId()
	_ = m.SyncCronFile()
	return Job{ID: int(id), Name: name, Schedule: schedule, Command: command, RunAs: runAs, Enabled: true}, nil
}

func (m *Manager) Update(id int, name, schedule, command, runAs string, enabled bool) error {
	name = strings.TrimSpace(name)
	schedule = strings.TrimSpace(schedule)
	command = strings.TrimSpace(command)
	runAs = strings.TrimSpace(runAs)
	if runAs == "" {
		runAs = "root"
	}
	if name == "" || command == "" {
		return fmt.Errorf("name and command are required")
	}
	if err := validateCronFields(name, schedule, command, runAs); err != nil {
		return err
	}
	_, err := m.DB.Exec(
		`UPDATE cron_jobs SET name = ?, schedule = ?, command = ?, run_as = ?, enabled = ? WHERE id = ?`,
		name, schedule, command, runAs, enabled, id,
	)
	if err != nil {
		return err
	}
	return m.SyncCronFile()
}

func (m *Manager) Delete(id int) error {
	if _, err := m.DB.Exec(`DELETE FROM cron_jobs WHERE id = ?`, id); err != nil {
		return err
	}
	return m.SyncCronFile()
}

func (m *Manager) RunNow(id int) (string, error) {
	var command, runAs string
	if err := m.DB.QueryRow(`SELECT command, COALESCE(NULLIF(run_as, ''), 'root') FROM cron_jobs WHERE id = ?`, id).Scan(&command, &runAs); err != nil {
		return "", fmt.Errorf("cron job not found")
	}
	if !validCronUserRe.MatchString(runAs) {
		return "", fmt.Errorf("invalid run_as user %q", runAs)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var cmd *exec.Cmd
	if runAs != "root" {
		if ruPath, err := exec.LookPath("runuser"); err == nil {
			cmd = exec.CommandContext(ctx, ruPath, "-u", runAs, "--", "/bin/bash", "-c", command)
		} else {
			cmd = exec.CommandContext(ctx, "su", "-s", "/bin/bash", runAs, "-c", command)
		}
	} else {
		cmd = exec.CommandContext(ctx, "/bin/bash", "-c", command)
	}
	out, err := cmd.CombinedOutput()
	now := time.Now().UTC().Format(time.RFC3339)
	status := "success"
	if err != nil {
		status = "failed"
	}
	outStr := strings.TrimSpace(string(out))
	if len(outStr) > 4000 {
		outStr = outStr[:4000] + "\n... (truncated)"
	}
	_, _ = m.DB.Exec(`UPDATE cron_jobs SET last_run_at = ?, last_status = ?, last_output = ? WHERE id = ?`, now, status, outStr, id)
	if err != nil {
		return outStr, fmt.Errorf("%w: %s", err, outStr)
	}
	return outStr, nil
}

func (m *Manager) SyncCronFile() error {
	jobs, err := m.List()
	if err != nil {
		return err
	}
	var buf strings.Builder
	buf.WriteString("# Managed by VidexPulse Control Panel — Do not edit manually\n")
	buf.WriteString("SHELL=/bin/bash\n")
	buf.WriteString("PATH=/usr/local/sbin:/usr/local/bin:/sbin:/bin:/usr/sbin:/usr/bin\n\n")
	for _, j := range jobs {
		if !j.Enabled {
			continue
		}
		if strings.ContainsAny(j.Name+j.Schedule+j.RunAs+j.Command, "\r\n\x00") || !validCronUserRe.MatchString(j.RunAs) {
			continue
		}
		buf.WriteString(fmt.Sprintf("# %s (id=%d)\n", j.Name, j.ID))
		buf.WriteString(fmt.Sprintf("%s %s %s\n", j.Schedule, j.RunAs, j.Command))
	}
	return os.WriteFile(managedCronFile, []byte(buf.String()), 0600)
}
