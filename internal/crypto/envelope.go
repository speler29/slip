// Package crypto implements client-side AEAD encryption for Clippy slots.
// The server never sees plaintext content or the encryption key.
package crypto

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

const (
	// EnvelopeV1 is the current text/metadata envelope version.
	EnvelopeV1 uint8 = 1
	// FileFormatV1 is the current chunked file format version.
	FileFormatV1 uint8 = 1

	KeySize   = 32
	NonceSize = 24 // XChaCha20-Poly1305

	FileMagic = "CLIPFILE"

	// DefaultChunkSize for streaming file encryption.
	DefaultChunkSize = 64 * 1024
)

var (
	ErrWrongKey       = errors.New("crypto: decryption failed (wrong key or corrupt data)")
	ErrCorruptData    = errors.New("crypto: corrupt or truncated ciphertext")
	ErrUnsupportedVer = errors.New("crypto: unsupported envelope version")
	ErrInvalidKey     = errors.New("crypto: invalid key")
)

// SlotType identifies content type for associated data binding.
type SlotType string

const (
	TypeText   SlotType = "text"
	TypeHidden SlotType = "hidden"
	TypeFile   SlotType = "file"
)

// Key is a 32-byte encryption key.
type Key [KeySize]byte

// GenerateKey creates a new random 256-bit key.
func GenerateKey() (Key, error) {
	var k Key
	if _, err := io.ReadFull(rand.Reader, k[:]); err != nil {
		return Key{}, fmt.Errorf("generate key: %w", err)
	}
	return k, nil
}

// EncodeKey returns a URL-safe base64 encoding of the key.
func EncodeKey(k Key) string {
	return base64.RawURLEncoding.EncodeToString(k[:])
}

// DecodeKey parses a URL-safe base64 key string.
func DecodeKey(s string) (Key, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		// try standard base64 as fallback
		b, err = base64.StdEncoding.DecodeString(s)
		if err != nil {
			return Key{}, ErrInvalidKey
		}
	}
	if len(b) != KeySize {
		return Key{}, ErrInvalidKey
	}
	var k Key
	copy(k[:], b)
	return k, nil
}

func associatedData(version uint8, slotType SlotType) []byte {
	return []byte{version, slotType[0]}
}

func randomNonce() ([NonceSize]byte, error) {
	var n [NonceSize]byte
	if _, err := io.ReadFull(rand.Reader, n[:]); err != nil {
		return n, err
	}
	return n, nil
}
