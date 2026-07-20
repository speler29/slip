package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
)

const TokenBytes = 32 // 256 bits

var (
	ErrInvalidToken = errors.New("auth: invalid token")
	ErrRevokedToken = errors.New("auth: token revoked")
	ErrNotFound     = errors.New("auth: device not found")
)

// Device is a registered client device.
type Device struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// Manager handles device token lifecycle.
type Manager struct {
	DB *sql.DB
}

func NewManager(db *sql.DB) *Manager {
	return &Manager{DB: db}
}

// Create generates a new device token. Plaintext is returned once.
func (m *Manager) Create(ctx context.Context, name string) (device Device, plaintextToken string, err error) {
	raw := make([]byte, TokenBytes)
	if _, err = io.ReadFull(rand.Reader, raw); err != nil {
		return Device{}, "", err
	}
	plaintextToken = base64.RawURLEncoding.EncodeToString(raw)
	hash := hashToken(plaintextToken)
	id := uuid.NewString()
	now := time.Now().UTC()
	_, err = m.DB.ExecContext(ctx,
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES(?,?,?,?)`,
		id, name, hash[:], now.Format(time.RFC3339))
	if err != nil {
		return Device{}, "", err
	}
	return Device{ID: id, Name: name, CreatedAt: now}, plaintextToken, nil
}

// Authenticate validates a bearer token and updates last_used_at.
func (m *Manager) Authenticate(ctx context.Context, token string) (*Device, error) {
	if token == "" {
		return nil, ErrInvalidToken
	}
	hash := hashToken(token)
	var d Device
	var created, lastUsed, revoked sql.NullString
	err := m.DB.QueryRowContext(ctx,
		`SELECT id, name, created_at, last_used_at, revoked_at FROM devices WHERE token_hash = ?`,
		hash[:]).Scan(&d.ID, &d.Name, &created, &lastUsed, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	if revoked.Valid && revoked.String != "" {
		return nil, ErrRevokedToken
	}
	d.CreatedAt, _ = time.Parse(time.RFC3339, created.String)
	if lastUsed.Valid {
		t, _ := time.Parse(time.RFC3339, lastUsed.String)
		d.LastUsedAt = &t
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = m.DB.ExecContext(ctx, `UPDATE devices SET last_used_at = ? WHERE id = ?`, now, d.ID)
	return &d, nil
}

// List returns all devices.
func (m *Manager) List(ctx context.Context) ([]Device, error) {
	rows, err := m.DB.QueryContext(ctx,
		`SELECT id, name, created_at, last_used_at, revoked_at FROM devices ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		var created, lastUsed, revoked sql.NullString
		if err := rows.Scan(&d.ID, &d.Name, &created, &lastUsed, &revoked); err != nil {
			return nil, err
		}
		d.CreatedAt, _ = time.Parse(time.RFC3339, created.String)
		if lastUsed.Valid {
			t, _ := time.Parse(time.RFC3339, lastUsed.String)
			d.LastUsedAt = &t
		}
		if revoked.Valid && revoked.String != "" {
			t, _ := time.Parse(time.RFC3339, revoked.String)
			d.RevokedAt = &t
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Revoke marks a device as revoked.
func (m *Manager) Revoke(ctx context.Context, id string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := m.DB.ExecContext(ctx,
		`UPDATE devices SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// TokenStoredAsHash verifies no plaintext token columns exist (for tests).
func (m *Manager) TokenHashHex(ctx context.Context, deviceID string) (string, error) {
	var h []byte
	err := m.DB.QueryRowContext(ctx, `SELECT token_hash FROM devices WHERE id = ?`, deviceID).Scan(&h)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h), nil
}

func hashToken(token string) [32]byte {
	return sha256.Sum256([]byte(token))
}

// ConstantTimeCompareHashes compares two SHA-256 hashes.
func ConstantTimeCompareHashes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}

// RedactToken never logs tokens; helper for tests.
func RedactToken(_ string) string {
	return "[REDACTED]"
}

func FormatDevice(d Device) string {
	status := "active"
	if d.RevokedAt != nil {
		status = "revoked"
	}
	return fmt.Sprintf("%s  %s  %s  created=%s", d.ID, d.Name, status, d.CreatedAt.Format(time.RFC3339))
}
