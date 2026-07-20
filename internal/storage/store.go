package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store manages SQLite DB and object filesystem under dataDir.
type Store struct {
	DB      *sql.DB
	DataDir string
	ObjDir  string
	TmpDir  string
	BakDir  string
}

// Open initializes directories, opens SQLite in WAL mode, and runs migrations.
func Open(dataDir string) (*Store, error) {
	dirs := []string{
		filepath.Join(dataDir, "db"),
		filepath.Join(dataDir, "objects"),
		filepath.Join(dataDir, "tmp"),
		filepath.Join(dataDir, "backups"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}

	dbPath := filepath.Join(dataDir, "db", "clippy.sqlite")
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: serialize writes safely
	db.SetConnMaxLifetime(0)

	s := &Store{
		DB:      db,
		DataDir: dataDir,
		ObjDir:  filepath.Join(dataDir, "objects"),
		TmpDir:  filepath.Join(dataDir, "tmp"),
		BakDir:  filepath.Join(dataDir, "backups"),
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) migrate() error {
	ctx := context.Background()
	_, err := s.DB.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  applied_at TEXT NOT NULL
);`)
	if err != nil {
		return err
	}

	var ver int
	err = s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&ver)
	if err != nil {
		return err
	}

	migrations := []struct {
		version int
		sql     string
	}{
		{1, `
CREATE TABLE devices (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash BLOB NOT NULL UNIQUE,
  created_at TEXT NOT NULL,
  last_used_at TEXT,
  revoked_at TEXT
);
CREATE TABLE slots (
  id TEXT PRIMARY KEY,
  slot_number INTEGER NOT NULL UNIQUE,
  type TEXT NOT NULL CHECK(type IN ('text','hidden','file')),
  payload BLOB,
  object_path TEXT,
  encrypted_excerpt BLOB,
  encrypted_filename BLOB,
  ciphertext_size INTEGER NOT NULL DEFAULT 0,
  ciphertext_sha256 BLOB NOT NULL,
  created_at TEXT NOT NULL,
  expires_at TEXT,
  creator_device_id TEXT,
  envelope_version INTEGER NOT NULL DEFAULT 1,
  FOREIGN KEY (creator_device_id) REFERENCES devices(id)
);
CREATE INDEX idx_slots_number ON slots(slot_number DESC);
CREATE INDEX idx_slots_expires ON slots(expires_at);
CREATE TABLE meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
INSERT INTO meta(key, value) VALUES('next_slot', '1');
`},
	}

	for _, m := range migrations {
		if m.version <= ver {
			continue
		}
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`,
			m.version, time.Now().UTC().Format(time.RFC3339)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion returns the current migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var ver int
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&ver)
	return ver, err
}

// ObjectAbsPath returns absolute path for an object relative name, validating containment.
func (s *Store) ObjectAbsPath(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || rel != filepath.Base(rel) {
		return "", fmt.Errorf("invalid object path")
	}
	abs := filepath.Join(s.ObjDir, rel)
	clean := filepath.Clean(abs)
	if clean != abs || len(clean) < len(s.ObjDir) {
		return "", fmt.Errorf("path traversal rejected")
	}
	return clean, nil
}
