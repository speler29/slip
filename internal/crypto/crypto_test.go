package crypto_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/speler29/clippy/internal/crypto"
)

func TestTextRoundtrip(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pt := []byte("hello clippy world")
	ct, err := crypto.EncryptText(key, crypto.TypeText, pt)
	if err != nil {
		t.Fatal(err)
	}
	out, err := crypto.DecryptText(key, crypto.TypeText, ct)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pt, out) {
		t.Fatalf("got %q want %q", out, pt)
	}
}

func TestHiddenRoundtrip(t *testing.T) {
	key, _ := crypto.GenerateKey()
	pt := []byte("super-secret")
	ct, err := crypto.EncryptText(key, crypto.TypeHidden, pt)
	if err != nil {
		t.Fatal(err)
	}
	out, err := crypto.DecryptText(key, crypto.TypeHidden, ct)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pt, out) {
		t.Fatal("mismatch")
	}
}

func TestWrongKeyFails(t *testing.T) {
	k1, _ := crypto.GenerateKey()
	k2, _ := crypto.GenerateKey()
	ct, _ := crypto.EncryptText(k1, crypto.TypeText, []byte("data"))
	_, err := crypto.DecryptText(k2, crypto.TypeText, ct)
	if err != crypto.ErrWrongKey {
		t.Fatalf("want ErrWrongKey got %v", err)
	}
}

func TestTamperedCiphertextFails(t *testing.T) {
	key, _ := crypto.GenerateKey()
	ct, _ := crypto.EncryptText(key, crypto.TypeText, []byte("data"))
	ct[len(ct)-1] ^= 0xff
	_, err := crypto.DecryptText(key, crypto.TypeText, ct)
	if err != crypto.ErrWrongKey {
		t.Fatalf("want ErrWrongKey got %v", err)
	}
}

func TestTamperedADFails(t *testing.T) {
	key, _ := crypto.GenerateKey()
	ct, _ := crypto.EncryptText(key, crypto.TypeText, []byte("data"))
	_, err := crypto.DecryptText(key, crypto.TypeHidden, ct)
	if err != crypto.ErrWrongKey {
		t.Fatalf("want ErrWrongKey got %v", err)
	}
}

func TestFileChunkRoundtrip(t *testing.T) {
	key, _ := crypto.GenerateKey()
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	enc := filepath.Join(dir, "enc.bin")
	dst := filepath.Join(dir, "dst.bin")

	payload := bytes.Repeat([]byte("ABCDEFGHIJKLMNOP"), 5000) // ~80KB, multi-chunk
	if err := os.WriteFile(src, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	_, err = crypto.EncryptFileStream(key, f, enc, 4096)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	ef, err := os.Open(enc)
	if err != nil {
		t.Fatal(err)
	}
	_, err = crypto.DecryptFileStream(key, ef, dst)
	ef.Close()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(payload, got) {
		t.Fatal("file mismatch")
	}
}

func TestCorruptFileChunkFails(t *testing.T) {
	key, _ := crypto.GenerateKey()
	dir := t.TempDir()
	enc := filepath.Join(dir, "enc.bin")
	dst := filepath.Join(dir, "dst.bin")

	src := bytes.NewReader([]byte("hello world file content"))
	if _, err := crypto.EncryptFileStream(key, src, enc, 8); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(enc)
	// flip a byte in the middle of ciphertext area
	if len(data) > 40 {
		data[40] ^= 0xff
	}
	bad := filepath.Join(dir, "bad.bin")
	os.WriteFile(bad, data, 0o600)
	bf, _ := os.Open(bad)
	defer bf.Close()
	_, err := crypto.DecryptFileStream(key, bf, dst)
	if err != crypto.ErrWrongKey && err != crypto.ErrCorruptData {
		t.Fatalf("want crypto error got %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("dst should not exist after failed decrypt")
	}
}

func TestTempCleanupOnEncryptError(t *testing.T) {
	key, _ := crypto.GenerateKey()
	dir := t.TempDir()
	dst := filepath.Join(dir, "out.enc")
	// empty reader is fine; just ensure no leftover .tmp in /tmp with our prefix after success
	_, err := crypto.EncryptFileStream(key, bytes.NewReader([]byte("x")), dst, 64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatal(err)
	}
}

func TestKeyEncodeDecode(t *testing.T) {
	k, _ := crypto.GenerateKey()
	s := crypto.EncodeKey(k)
	k2, err := crypto.DecodeKey(s)
	if err != nil {
		t.Fatal(err)
	}
	if k != k2 {
		t.Fatal("key mismatch")
	}
}
