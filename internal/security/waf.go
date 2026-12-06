package security

import (
	"database/sql"
	"fmt"
)

// SetSiteWAF enables or disables WAF protection for a specific site in SQLite.
func SetSiteWAF(db *sql.DB, domain string, enabled bool) error {
	res, err := db.Exec(`UPDATE sites SET waf_enabled = ? WHERE domain = ?`, enabled, domain)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("site not found: %s", domain)
	}
	return nil
}
