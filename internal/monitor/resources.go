package monitor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type ContainerMem struct {
	Name    string `json:"name"`
	Usage   string `json:"usage"`
	Percent string `json:"percent"`
	CPU     string `json:"cpu"`
}

type ProcessMem struct {
	PID     int     `json:"pid"`
	Command string  `json:"command"`
	Percent float64 `json:"percent"`
	RSSMB   float64 `json:"rss_mb"`
}

type MemoryReport struct {
	TotalMB    float64        `json:"total_mb"`
	UsedMB     float64        `json:"used_mb"`
	SwapTotal  float64        `json:"swap_total_mb"`
	SwapUsed   float64        `json:"swap_used_mb"`
	Containers []ContainerMem `json:"containers"`
	Processes  []ProcessMem   `json:"processes"`
}

type StackStorage struct {
	Name   string  `json:"name"`
	Path   string  `json:"path"`
	SizeMB float64 `json:"size_mb"`
}

type StorageReport struct {
	DiskTotalGB float64        `json:"disk_total_gb"`
	DiskUsedGB  float64        `json:"disk_used_gb"`
	DiskFreeGB  float64        `json:"disk_free_gb"`
	DiskPercent string         `json:"disk_percent"`
	Stacks      []StackStorage `json:"stacks"`
	DockerDF    string         `json:"docker_df"`
}

func GetMemoryBreakdown() MemoryReport {
	rep := MemoryReport{}

	// Host RAM & Swap via free -m
	if out, err := exec.Command("free", "-m").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 && strings.HasPrefix(fields[0], "Mem:") {
				rep.TotalMB, _ = strconv.ParseFloat(fields[1], 64)
				rep.UsedMB, _ = strconv.ParseFloat(fields[2], 64)
			} else if len(fields) >= 3 && strings.HasPrefix(fields[0], "Swap:") {
				rep.SwapTotal, _ = strconv.ParseFloat(fields[1], 64)
				rep.SwapUsed, _ = strconv.ParseFloat(fields[2], 64)
			}
		}
	}

	// Docker container memory usage
	if out, err := exec.Command("docker", "stats", "--no-stream", "--format", "{{.Name}}|{{.MemUsage}}|{{.MemPerc}}|{{.CPUPerc}}").Output(); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			parts := strings.Split(line, "|")
			if len(parts) == 4 {
				rep.Containers = append(rep.Containers, ContainerMem{
					Name:    parts[0],
					Usage:   parts[1],
					Percent: parts[2],
					CPU:     parts[3],
				})
			}
		}
	}

	// Top 15 host processes by RSS memory
	if out, err := exec.Command("ps", "-eo", "pid,comm,%mem,rss", "--sort=-rss").Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for i, line := range lines {
			if i == 0 {
				continue // skip header
			}
			if len(rep.Processes) >= 15 {
				break
			}
			fields := strings.Fields(line)
			if len(fields) >= 4 {
				pid, _ := strconv.Atoi(fields[0])
				pct, _ := strconv.ParseFloat(fields[2], 64)
				rssKB, _ := strconv.ParseFloat(fields[3], 64)
				rep.Processes = append(rep.Processes, ProcessMem{
					PID:     pid,
					Command: fields[1],
					Percent: pct,
					RSSMB:   rssKB / 1024.0,
				})
			}
		}
	}
	return rep
}

func dirSizeMB(path string) float64 {
	out, err := exec.Command("du", "-sb", path).Output()
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0
	}
	bytesVal, _ := strconv.ParseFloat(fields[0], 64)
	return bytesVal / (1024.0 * 1024.0)
}

func GetStorageStats(stacksBaseDir string) StorageReport {
	rep := StorageReport{}

	// Root filesystem usage
	if out, err := exec.Command("df", "-B1", "/").Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) >= 2 {
			fields := strings.Fields(lines[1])
			if len(fields) >= 5 {
				tot, _ := strconv.ParseFloat(fields[1], 64)
				used, _ := strconv.ParseFloat(fields[2], 64)
				avail, _ := strconv.ParseFloat(fields[3], 64)
				rep.DiskTotalGB = tot / (1024 * 1024 * 1024)
				rep.DiskUsedGB = used / (1024 * 1024 * 1024)
				rep.DiskFreeGB = avail / (1024 * 1024 * 1024)
				rep.DiskPercent = fields[4]
			}
		}
	}

	// Per-stack storage under /var/lib/vxpanel/stacks
	if entries, err := os.ReadDir(stacksBaseDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				p := filepath.Join(stacksBaseDir, e.Name())
				rep.Stacks = append(rep.Stacks, StackStorage{
					Name:   e.Name(),
					Path:   p,
					SizeMB: dirSizeMB(p),
				})
			}
		}
	}

	// Also include /var/www and /var/log summary entries
	for _, sysDir := range []struct {
		label string
		path  string
	}{
		{"Website Roots (/var/www)", "/var/www"},
		{"System & Proxy Logs (/var/log)", "/var/log"},
	} {
		if _, err := os.Stat(sysDir.path); err == nil {
			rep.Stacks = append(rep.Stacks, StackStorage{
				Name:   sysDir.label,
				Path:   sysDir.path,
				SizeMB: dirSizeMB(sysDir.path),
			})
		}
	}

	if out, err := exec.Command("docker", "system", "df").CombinedOutput(); err == nil {
		rep.DockerDF = strings.TrimSpace(string(out))
	}

	return rep
}

func OptimizeDisk(clearLogs, dockerPrune, pkgClean bool) (string, error) {
	var summary []string

	if clearLogs {
		truncated := 0
		for _, root := range []string{"/var/log/nginx", "/var/log/caddy", "/var/log/vxpanel"} {
			_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() && strings.HasSuffix(info.Name(), ".log") {
					if os.Truncate(p, 0) == nil {
						truncated++
					}
				}
				return nil
			})
		}
		if matches, err := filepath.Glob("/var/lib/docker/containers/*/*-json.log"); err == nil {
			for _, m := range matches {
				if os.Truncate(m, 0) == nil {
					truncated++
				}
			}
		}
		_ = exec.Command("journalctl", "--vacuum-time=1d").Run()
		summary = append(summary, fmt.Sprintf("Cleared %d log files + vacuumed systemd journal", truncated))
	}

	if dockerPrune {
		out1, _ := exec.Command("docker", "image", "prune", "-f").CombinedOutput()
		out2, _ := exec.Command("docker", "builder", "prune", "-f").CombinedOutput()
		summary = append(summary, fmt.Sprintf("Docker prune completed (%s; %s)", strings.TrimSpace(string(out1)), strings.TrimSpace(string(out2))))
	}

	if pkgClean {
		if _, err := exec.LookPath("apt-get"); err == nil {
			_ = exec.Command("apt-get", "clean").Run()
			summary = append(summary, "Cleaned apt package cache")
		} else if _, err := exec.LookPath("dnf"); err == nil {
			_ = exec.Command("dnf", "clean", "all").Run()
			summary = append(summary, "Cleaned dnf package cache")
		}
	}

	if len(summary) == 0 {
		return "No cleanup options selected.", nil
	}
	return strings.Join(summary, " • "), nil
}
