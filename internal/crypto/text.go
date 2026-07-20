package crypto

import (
	"fmt"

	"golang.org/x/crypto/chacha20poly1305"
)

// EncryptText encrypts plaintext with XChaCha20-Poly1305.
// Output: version(1) || nonce(24) || ciphertext+tag
func EncryptText(key Key, slotType SlotType, plaintext []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key[:])
	if err != nil {
		return nil, fmt.Errorf("aead: %w", err)
	}
	nonce, err := randomNonce()
	if err != nil {
		return nil, err
	}
	ad := associatedData(EnvelopeV1, slotType)
	ct := aead.Seal(nil, nonce[:], plaintext, ad)
	out := make([]byte, 1+NonceSize+len(ct))
	out[0] = EnvelopeV1
	copy(out[1:1+NonceSize], nonce[:])
	copy(out[1+NonceSize:], ct)
	return out, nil
}

// DecryptText decrypts an EncryptText envelope.
func DecryptText(key Key, slotType SlotType, envelope []byte) ([]byte, error) {
	if len(envelope) < 1+NonceSize+chacha20poly1305.Overhead {
		return nil, ErrCorruptData
	}
	version := envelope[0]
	if version != EnvelopeV1 {
		return nil, ErrUnsupportedVer
	}
	aead, err := chacha20poly1305.NewX(key[:])
	if err != nil {
		return nil, fmt.Errorf("aead: %w", err)
	}
	nonce := envelope[1 : 1+NonceSize]
	ct := envelope[1+NonceSize:]
	ad := associatedData(version, slotType)
	pt, err := aead.Open(nil, nonce, ct, ad)
	if err != nil {
		return nil, ErrWrongKey
	}
	return pt, nil
}

// EncryptMeta encrypts short metadata (filename, excerpt, plaintext hash).
func EncryptMeta(key Key, slotType SlotType, plaintext []byte) ([]byte, error) {
	return EncryptText(key, slotType, plaintext)
}

// DecryptMeta decrypts metadata encrypted with EncryptMeta.
func DecryptMeta(key Key, slotType SlotType, envelope []byte) ([]byte, error) {
	return DecryptText(key, slotType, envelope)
}
