package monitor

import (
	"bufio"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type LoginVisitor struct {
	Username  string `json:"username"`
	IP        string `json:"ip"`
	UserAgent string `json:"user_agent"`
	Success   bool   `json:"success"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"created_at"`
}

type PageViewStat struct {
	IP       string `json:"ip"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Status   string `json:"status"`
	Hits     int    `json:"hits"`
	LastSeen string `json:"last_seen"`
}

type VisitorReport struct {
	Days         int            `json:"days"`
	Logins       []LoginVisitor `json:"logins"`
	PageViews    []PageViewStat `json:"page_views"`
	UniqueIPs    int            `json:"unique_ips"`
	TotalViews   int            `json:"total_views"`
	FailedLogins int            `json:"failed_logins"`
}

// Combined log format: 1.2.3.4 - - [08/Dec/2026:10:00:00 +0000] "GET /path HTTP/1.1" 200 ...
var nginxAccessRe = regexp.MustCompile(`^(\S+)\s+\S+\s+\S+\s+\[([^\]]+)\]\s+"[A-Z]+\s+(\S+)[^"]*"\s+(\d{3})`)

// GetVisitorReport collects panel login IPs and Nginx website page views for the last N days.
func GetVisitorReport(db *sql.DB, days int) VisitorReport {
	if days <= 0 || days > 90 {
		days = 10
	}

	report := VisitorReport{Days: days}
	uniqueIPMap := make(map[string]bool)

	// 1. Panel login IPs from SQLite
	if db != nil {
		rows, err := db.Query(
			`SELECT username, ip, user_agent, success, reason, created_at FROM login_logs WHERE created_at >= datetime('now', ?) ORDER BY id DESC LIMIT 200`,
			"-"+string(rune('0'+days/10))+string(rune('0'+days%10))+" days",
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var lv LoginVisitor
				if err := rows.Scan(&lv.Username, &lv.IP, &lv.UserAgent, &lv.Success, &lv.Reason, &lv.CreatedAt); err == nil {
					report.Logins = append(report.Logins, lv)
					uniqueIPMap[lv.IP] = true
					if !lv.Success {
						report.FailedLogins++
					}
				}
			}
		}
	}

	// 2. Website page views from /var/log/nginx/*.access.log
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	type aggKey struct {
		ip, domain, path, status string
	}
	agg := make(map[aggKey]*PageViewStat)

	files, _ := filepath.Glob("/var/log/nginx/*.access.log")
	for _, fpath := range files {
		domain := strings.TrimSuffix(filepath.Base(fpath), ".access.log")
		f, err := os.Open(fpath)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			m := nginxAccessRe.FindStringSubmatch(scanner.Text())
			if len(m) < 5 {
				continue
			}
			ip, tsStr, reqPath, status := m[1], m[2], m[3], m[4]
			ts, err := time.Parse("02/Jan/2006:15:04:05 -0700", tsStr)
			if err == nil && ts.Before(cutoff) {
				continue
			}
			uniqueIPMap[ip] = true
			report.TotalViews++
			k := aggKey{ip: ip, domain: domain, path: reqPath, status: status}
			if existing, ok := agg[k]; ok {
				existing.Hits++
				existing.LastSeen = tsStr
			} else {
				agg[k] = &PageViewStat{
					IP:       ip,
					Domain:   domain,
					Path:     reqPath,
					Status:   status,
					Hits:     1,
					LastSeen: tsStr,
				}
			}
		}
		_ = f.Close()
	}

	for _, v := range agg {
		report.PageViews = append(report.PageViews, *v)
	}
	sort.Slice(report.PageViews, func(i, j int) bool {
		return report.PageViews[i].Hits > report.PageViews[j].Hits
	})
	if len(report.PageViews) > 200 {
		report.PageViews = report.PageViews[:200]
	}
	report.UniqueIPs = len(uniqueIPMap)
	return report
}
