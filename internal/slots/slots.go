package slots

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/speler29/clippy/internal/storage"
)

var (
	ErrNotFound     = errors.New("slots: not found")
	ErrLimitReached = errors.New("slots: max slots reached")
	ErrExpired      = errors.New("slots: expired")
)

// Type of slot content.
type Type string

const (
	TypeText   Type = "text"
	TypeHidden Type = "hidden"
	TypeFile   Type = "file"
)

// Slot is a stored clipboard/file entry (server-side ciphertext only).
type Slot struct {
	ID                string
	Number            int64
	Type              Type
	Payload           []byte // encrypted text payload (nil for files)
	ObjectPath        string // relative object name for files
	EncryptedExcerpt  []byte
	EncryptedFilename []byte
	CiphertextSize    int64
	CiphertextSHA256  []byte
	CreatedAt         time.Time
	ExpiresAt         *time.Time
	CreatorDeviceID   string
	EnvelopeVersion   int
}

// CreateTextInput for text/hidden slots.
type CreateTextInput struct {
	Type             Type
	Payload          []byte
	EncryptedExcerpt []byte
	CiphertextSHA256 []byte
	CreatorDeviceID  string
	EnvelopeVersion  int
	RetentionDays    int
}

// CreateFileInput for file slots.
type CreateFileInput struct {
	EncryptedFilename []byte
	EncryptedExcerpt  []byte // usually empty or encrypted meta
	ObjectRelPath     string
	CiphertextSize    int64
	CiphertextSHA256  []byte
	CreatorDeviceID   string
	EnvelopeVersion   int
	RetentionDays     int
}

// Service manages slot CRUD with monotonic numbering.
type Service struct {
	Store *storage.Store
	mu    sync.Mutex // app-level lock for backup consistency
}

func NewService(store *storage.Store) *Service {
	return &Service{Store: store}
}

// Lock acquires the application lock (for backups).
func (s *Service) Lock() { s.mu.Lock() }

// Unlock releases the application lock.
func (s *Service) Unlock() { s.mu.Unlock() }

func (s *Service) nextSlotNumber(ctx context.Context, tx *sql.Tx) (int64, error) {
	var next int64
	err := tx.QueryRowContext(ctx, `SELECT CAST(value AS INTEGER) FROM meta WHERE key = 'next_slot'`).Scan(&next)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'next_slot'`, fmt.Sprintf("%d", next+1))
	return next, err
}

func expiry(retentionDays int) *time.Time {
	if retentionDays <= 0 {
		return nil
	}
	t := time.Now().UTC().Add(time.Duration(retentionDays) * 24 * time.Hour)
	return &t
}

// CreateText inserts a text or hidden slot.
func (s *Service) CreateText(ctx context.Context, maxSlots int, in CreateTextInput) (*Slot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkLimit(ctx, maxSlots); err != nil {
		return nil, err
	}

	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	num, err := s.nextSlotNumber(ctx, tx)
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	exp := expiry(in.RetentionDays)
	var expStr sql.NullString
	if exp != nil {
		expStr = sql.NullString{String: exp.Format(time.RFC3339), Valid: true}
	}
	h := sha256.Sum256(in.Payload)
	hash := h[:]
	if len(in.CiphertextSHA256) > 0 && hex.EncodeToString(in.CiphertextSHA256) != hex.EncodeToString(hash) {
		return nil, fmt.Errorf("slots: sha256 mismatch")
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO slots(id, slot_number, type, payload, encrypted_excerpt, ciphertext_size, ciphertext_sha256,
  created_at, expires_at, creator_device_id, envelope_version)
VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		id, num, string(in.Type), in.Payload, in.EncryptedExcerpt, int64(len(in.Payload)), hash,
		now.Format(time.RFC3339), expStr, nullStr(in.CreatorDeviceID), in.EnvelopeVersion)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	slot := &Slot{
		ID: id, Number: num, Type: in.Type, Payload: in.Payload,
		EncryptedExcerpt: in.EncryptedExcerpt, CiphertextSize: int64(len(in.Payload)),
		CiphertextSHA256: hash, CreatedAt: now, ExpiresAt: exp,
		CreatorDeviceID: in.CreatorDeviceID, EnvelopeVersion: in.EnvelopeVersion,
	}
	return slot, nil
}

// CreateFileFromReader streams ciphertext into objects/ then inserts DB row.
func (s *Service) CreateFileFromReader(ctx context.Context, maxSlots int, in CreateFileInput, r io.Reader) (*Slot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkLimit(ctx, maxSlots); err != nil {
		return nil, err
	}

	objName := uuid.NewString() + ".bin"
	abs, err := s.Store.ObjectAbsPath(objName)
	if err != nil {
		return nil, err
	}
	tmpPath := filepath.Join(s.Store.TmpDir, objName+".tmp")
	tf, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tf, h), r)
	closeErr := tf.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(tmpPath)
		if copyErr != nil {
			return nil, copyErr
		}
		return nil, closeErr
	}
	sum := h.Sum(nil)
	if in.CiphertextSize > 0 && n != in.CiphertextSize {
		os.Remove(tmpPath)
		return nil, fmt.Errorf("slots: size mismatch")
	}
	if len(in.CiphertextSHA256) > 0 && hex.EncodeToString(in.CiphertextSHA256) != hex.EncodeToString(sum) {
		os.Remove(tmpPath)
		return nil, fmt.Errorf("slots: sha256 mismatch")
	}
	if err := os.Rename(tmpPath, abs); err != nil {
		os.Remove(tmpPath)
		return nil, err
	}

	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		os.Remove(abs)
		return nil, err
	}
	defer tx.Rollback()

	num, err := s.nextSlotNumber(ctx, tx)
	if err != nil {
		os.Remove(abs)
		return nil, err
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	exp := expiry(in.RetentionDays)
	var expStr sql.NullString
	if exp != nil {
		expStr = sql.NullString{String: exp.Format(time.RFC3339), Valid: true}
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO slots(id, slot_number, type, object_path, encrypted_excerpt, encrypted_filename,
  ciphertext_size, ciphertext_sha256, created_at, expires_at, creator_device_id, envelope_version)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, num, string(TypeFile), objName, in.EncryptedExcerpt, in.EncryptedFilename,
		n, sum, now.Format(time.RFC3339), expStr, nullStr(in.CreatorDeviceID), in.EnvelopeVersion)
	if err != nil {
		os.Remove(abs)
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		os.Remove(abs)
		return nil, err
	}
	return &Slot{
		ID: id, Number: num, Type: TypeFile, ObjectPath: objName,
		EncryptedExcerpt: in.EncryptedExcerpt, EncryptedFilename: in.EncryptedFilename,
		CiphertextSize: n, CiphertextSHA256: sum, CreatedAt: now, ExpiresAt: exp,
		CreatorDeviceID: in.CreatorDeviceID, EnvelopeVersion: in.EnvelopeVersion,
	}, nil
}

func (s *Service) checkLimit(ctx context.Context, maxSlots int) error {
	if maxSlots <= 0 {
		return nil
	}
	var count int
	err := s.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM slots`).Scan(&count)
	if err != nil {
		return err
	}
	if count >= maxSlots {
		return ErrLimitReached
	}
	return nil
}

func nullStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// GetByNumber returns a slot by number.
func (s *Service) GetByNumber(ctx context.Context, num int64) (*Slot, error) {
	return s.scanOne(ctx, `SELECT id, slot_number, type, payload, object_path, encrypted_excerpt, encrypted_filename,
 ciphertext_size, ciphertext_sha256, created_at, expires_at, creator_device_id, envelope_version
 FROM slots WHERE slot_number = ?`, num)
}

// GetRecent returns the Nth most recent slot (1 = newest).
func (s *Service) GetRecent(ctx context.Context, position int) (*Slot, error) {
	if position < 1 {
		return nil, fmt.Errorf("slots: position must be >= 1")
	}
	return s.scanOne(ctx, `SELECT id, slot_number, type, payload, object_path, encrypted_excerpt, encrypted_filename,
 ciphertext_size, ciphertext_sha256, created_at, expires_at, creator_device_id, envelope_version
 FROM slots ORDER BY slot_number DESC LIMIT 1 OFFSET ?`, position-1)
}

// List returns slots newest-first with pagination.
func (s *Service) List(ctx context.Context, limit, offset int) ([]Slot, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT id, slot_number, type, payload, object_path, encrypted_excerpt, encrypted_filename,
 ciphertext_size, ciphertext_sha256, created_at, expires_at, creator_device_id, envelope_version
 FROM slots ORDER BY slot_number DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Slot
	for rows.Next() {
		slot, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *slot)
	}
	return out, rows.Err()
}

// Delete removes a slot and its object file.
func (s *Service) Delete(ctx context.Context, num int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	slot, err := s.GetByNumber(ctx, num)
	if err != nil {
		return err
	}
	_, err = s.Store.DB.ExecContext(ctx, `DELETE FROM slots WHERE slot_number = ?`, num)
	if err != nil {
		return err
	}
	if slot.ObjectPath != "" {
		if abs, err := s.Store.ObjectAbsPath(slot.ObjectPath); err == nil {
			os.Remove(abs)
		}
	}
	return nil
}

// OpenObject opens the ciphertext object for streaming.
func (s *Service) OpenObject(slot *Slot) (*os.File, error) {
	if slot.ObjectPath == "" {
		return nil, fmt.Errorf("slots: no object")
	}
	abs, err := s.Store.ObjectAbsPath(slot.ObjectPath)
	if err != nil {
		return nil, err
	}
	return os.Open(abs)
}

// PruneExpired deletes expired slots and orphans.
func (s *Service) PruneExpired(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339)
	rows, err := s.Store.DB.QueryContext(ctx,
		`SELECT slot_number, object_path FROM slots WHERE expires_at IS NOT NULL AND expires_at < ?`, now)
	if err != nil {
		return 0, err
	}
	type item struct {
		num int64
		obj string
	}
	var items []item
	for rows.Next() {
		var it item
		var obj sql.NullString
		if err := rows.Scan(&it.num, &obj); err != nil {
			rows.Close()
			return 0, err
		}
		if obj.Valid {
			it.obj = obj.String
		}
		items = append(items, it)
	}
	rows.Close()

	for _, it := range items {
		_, _ = s.Store.DB.ExecContext(ctx, `DELETE FROM slots WHERE slot_number = ?`, it.num)
		if it.obj != "" {
			if abs, err := s.Store.ObjectAbsPath(it.obj); err == nil {
				os.Remove(abs)
			}
		}
	}

	// orphan cleanup: files in objects/ not referenced
	refs := map[string]struct{}{}
	r2, err := s.Store.DB.QueryContext(ctx, `SELECT object_path FROM slots WHERE object_path IS NOT NULL`)
	if err == nil {
		for r2.Next() {
			var p string
			if r2.Scan(&p) == nil {
				refs[p] = struct{}{}
			}
		}
		r2.Close()
	}
	entries, _ := os.ReadDir(s.Store.ObjDir)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if _, ok := refs[name]; !ok {
			if abs, err := s.Store.ObjectAbsPath(name); err == nil {
				os.Remove(abs)
			}
		}
	}
	return len(items), nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Service) scanOne(ctx context.Context, query string, args ...any) (*Slot, error) {
	row := s.Store.DB.QueryRowContext(ctx, query, args...)
	slot, err := scanRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return slot, err
}

func scanRow(row rowScanner) (*Slot, error) {
	var (
		slot                             Slot
		typ, created                     string
		payload, excerpt, filename, hash []byte
		objPath, expires, creator        sql.NullString
		size                             int64
		envVer                           int
		num                              int64
		id                               string
	)
	err := row.Scan(&id, &num, &typ, &payload, &objPath, &excerpt, &filename,
		&size, &hash, &created, &expires, &creator, &envVer)
	if err != nil {
		return nil, err
	}
	slot.ID = id
	slot.Number = num
	slot.Type = Type(typ)
	slot.Payload = payload
	if objPath.Valid {
		slot.ObjectPath = objPath.String
	}
	slot.EncryptedExcerpt = excerpt
	slot.EncryptedFilename = filename
	slot.CiphertextSize = size
	slot.CiphertextSHA256 = hash
	slot.CreatedAt, _ = time.Parse(time.RFC3339, created)
	if expires.Valid && expires.String != "" {
		t, _ := time.Parse(time.RFC3339, expires.String)
		slot.ExpiresAt = &t
	}
	if creator.Valid {
		slot.CreatorDeviceID = creator.String
	}
	slot.EnvelopeVersion = envVer
	return &slot, nil
}
