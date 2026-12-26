package main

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
		created_at TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, err
	}
	return &AuditStore{db: db}, nil
}

func (s *AuditStore) Log(actor, action, target string, status int, errMsg string) {
	if s == nil {
		return
	}
	_, _ = s.db.Exec(
		`INSERT INTO audit_logs (actor, action, target, status, error, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		actor, action, target, status, errMsg, time.Now().UTC().Format(time.RFC3339),
	)
}

func (s *AuditStore) Close() error {
	if s == nil {
		return nil
	}
	return s.db.Close()
}
