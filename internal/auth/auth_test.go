package auth_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speler29/clippy/internal/auth"
	"github.com/speler29/clippy/internal/storage"
)

func TestTokenLifecycle(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.Open(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	am := auth.NewManager(store.DB)
	ctx := context.Background()

	dev, tok, err := am.Create(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) < 40 {
		t.Fatalf("token too short")
	}

	// not stored plaintext
	hash, err := am.TokenHashHex(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(hash, tok) || strings.Contains(strings.ToLower(hash), strings.ToLower(tok[:8])) {
		t.Fatal("token appears stored as plaintext-ish")
	}

	d, err := am.Authenticate(ctx, tok)
	if err != nil || d.ID != dev.ID {
		t.Fatalf("auth failed: %v", err)
	}

	_, err = am.Authenticate(ctx, "invalid-token-value-here-xxxxx")
	if err != auth.ErrInvalidToken {
		t.Fatalf("want invalid got %v", err)
	}

	if err := am.Revoke(ctx, dev.ID); err != nil {
		t.Fatal(err)
	}
	_, err = am.Authenticate(ctx, tok)
	if err != auth.ErrRevokedToken {
		t.Fatalf("want revoked got %v", err)
	}

	if auth.RedactToken(tok) != "[REDACTED]" {
		t.Fatal("redact failed")
	}
}
