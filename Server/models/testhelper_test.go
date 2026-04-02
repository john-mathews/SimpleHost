package models

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory db: %v", err)
	}

	// Create users table (same as main.go)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY,
		username TEXT UNIQUE NOT NULL,
		email TEXT UNIQUE NOT NULL,
		password TEXT NOT NULL,
		is_admin BOOLEAN DEFAULT FALSE
	);`)
	if err != nil {
		t.Fatalf("failed to create users table: %v", err)
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS pending_invitations (
		id TEXT PRIMARY KEY,
		email TEXT NOT NULL,
		token TEXT UNIQUE NOT NULL,
		expires_at DATETIME NOT NULL,
		invited_by TEXT NOT NULL,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (invited_by) REFERENCES users(id)
	);`)
	if err != nil {
		t.Fatalf("failed to create pending_invitations table: %v", err)
	}

	SetDB(db)

	if err := InitVirtualFileSystemTables(); err != nil {
		t.Fatalf("failed to init filesystem tables: %v", err)
	}
	if err := EnsureRootFolder(); err != nil {
		t.Fatalf("failed to ensure root folder: %v", err)
	}

	t.Cleanup(func() { db.Close() })
	return db
}
