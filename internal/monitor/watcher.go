package monitor

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/muraliwebworld/vxpanel-web-panel/internal/events"
)

type ResourceSnapshot struct {
	MemUsedPercent  float64 `json:"mem_used_percent"`
	DiskUsedPercent float64 `json:"disk_used_percent"`
	LoadAvg1m       string  `json:"load_avg_1m"`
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

// SampleHost collects memory, root disk, and 1-minute load average on Linux/Unix hosts.
func SampleHost() ResourceSnapshot {
	var snap ResourceSnapshot
	snap.MemUsedPercent = readMemUsedPercent()
	snap.DiskUsedPercent = readDiskUsedPercent("/")
	snap.LoadAvg1m = readLoadAvg()
	return snap
}

func readMemUsedPercent() float64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()

	var total, avail float64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "MemTotal:") {
			total = parseKB(line)
		} else if strings.HasPrefix(line, "MemAvailable:") {
			avail = parseKB(line)
		}
	}
	if total <= 0 {
		return 0
	}
	return float64(int(((total-avail)/total)*1000)) / 10.0
}

func parseKB(line string) float64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[1], 64)
	return v
}

func readDiskUsedPercent(path string) float64 {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil || stat.Blocks == 0 {
		return 0
	}
	used := float64(stat.Blocks - stat.Bfree)
	total := float64(stat.Blocks)
	return float64(int((used/total)*1000)) / 10.0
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
