package monitor

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/muraliwebworld/vxpanel-web-panel/internal/events"
)

type ResourceSnapshot struct {
	MemTotalMB      int64   `json:"mem_total_mb"`
	MemUsedMB       int64   `json:"mem_used_mb"`
	MemUsedPercent  float64 `json:"mem_used_percent"`
	DiskTotalGB     float64 `json:"disk_total_gb"`
	DiskFreeGB      float64 `json:"disk_free_gb"`
	DiskUsedPercent float64 `json:"disk_used_percent"`
	LoadAvg1m       string  `json:"load_avg_1m"`
	CPUCores        int     `json:"cpu_cores"`
	Uptime          string  `json:"uptime"`
}

type Watcher struct {
	EventBus      *events.Bus
	MemThreshold  float64
	DiskThreshold float64
}

func NewWatcher(bus *events.Bus) *Watcher {
	return &Watcher{
		EventBus:      bus,
		MemThreshold:  90.0,
		DiskThreshold: 88.0,
	}
}

// Start polls host memory and disk utilization every 60 seconds and emits threshold alerts.
func (w *Watcher) Start(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			snap := SampleHost()
			if snap.MemUsedPercent >= w.MemThreshold {
				w.EventBus.Publish(events.Event{
					Type:     "server.ram.high",
					Severity: events.SeverityWarning,
					Source:   "host-monitor",
					Data:     map[string]any{"mem_used_percent": snap.MemUsedPercent},
				})
			}
			if snap.DiskUsedPercent >= w.DiskThreshold {
				w.EventBus.Publish(events.Event{
					Type:     "server.disk.high",
					Severity: events.SeverityCritical,
					Source:   "host-monitor",
					Data:     map[string]any{"disk_used_percent": snap.DiskUsedPercent},
				})
			}
		}
	}
}

// SampleHost collects memory, root disk, uptime, CPU cores, and 1-minute load average.
func SampleHost() ResourceSnapshot {
	var snap ResourceSnapshot
	snap.MemTotalMB, snap.MemUsedMB, snap.MemUsedPercent = readMemStats()
	snap.DiskTotalGB, snap.DiskFreeGB, snap.DiskUsedPercent = readDiskStats("/")
	snap.LoadAvg1m = readLoadAvg()
	snap.CPUCores = runtime.NumCPU()
	snap.Uptime = readUptime()
	return snap
}

func readMemStats() (int64, int64, float64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	defer f.Close()

	var totalKB, availKB float64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "MemTotal:") {
			totalKB = parseKB(line)
		} else if strings.HasPrefix(line, "MemAvailable:") {
			availKB = parseKB(line)
		}
	}
	if totalKB <= 0 {
		return 0, 0, 0
	}
	usedKB := totalKB - availKB
	pct := float64(int((usedKB/totalKB)*1000)) / 10.0
	return int64(totalKB / 1024), int64(usedKB / 1024), pct
}

func parseKB(line string) float64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[1], 64)
	return v
}

func readDiskStats(path string) (float64, float64, float64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil || stat.Blocks == 0 {
		return 0, 0, 0
	}
	bsize := float64(stat.Bsize)
	totalBytes := float64(stat.Blocks) * bsize
	freeBytes := float64(stat.Bavail) * bsize
	usedBytes := float64(stat.Blocks-stat.Bfree) * bsize

	gb := 1024.0 * 1024.0 * 1024.0
	totalGB := float64(int((totalBytes/gb)*10)) / 10.0
	freeGB := float64(int((freeBytes/gb)*10)) / 10.0
	pct := float64(int((usedBytes/totalBytes)*1000)) / 10.0
	return totalGB, freeGB, pct
}

func readLoadAvg() string {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return "0.00"
	}
	fields := strings.Fields(string(raw))
	if len(fields) > 0 {
		return fields[0]
	}
	return "0.00"
}

func readUptime() string {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return "unknown"
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return "unknown"
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return "unknown"
	}
	d := time.Duration(secs) * time.Second
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	return fmt.Sprintf("%dh %dm", hours, mins)
}
