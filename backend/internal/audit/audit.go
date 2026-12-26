package audit

import (
	"database/sql"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type AuditStore struct {
	db *sql.DB
}

func OpenAudit(dbPath string) (*AuditStore, error) {
	if dbPath == "" {
		dbPath = filepath.Join("data", "audit.db")
	}
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		actor TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		status INTEGER NOT NULL,
		error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		ip TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		db.Close()
		return nil, err
	}
	var hasIP int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('audit_logs') WHERE name = 'ip'`).Scan(&hasIP); err == nil && hasIP == 0 {
		_, _ = db.Exec(`ALTER TABLE audit_logs ADD COLUMN ip TEXT NOT NULL DEFAULT ''`)
	}
	return &AuditStore{db: db}, nil
}

func (s *AuditStore) Log(actor, action, target string, status int, errMsg, ip string) {
	if s == nil {
		return
	}
	_, _ = s.db.Exec(
		`INSERT INTO audit_logs (actor, action, target, status, error, created_at, ip) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		actor, action, target, status, errMsg, time.Now().UTC().Format(time.RFC3339), ip,
	)
}

func (s *AuditStore) Close() error {
	if s == nil {
		return nil
	}
	return s.db.Close()
}
