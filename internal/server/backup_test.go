package server_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/speler29/clippy/internal/server"
	"github.com/speler29/clippy/internal/slots"
	"github.com/speler29/clippy/internal/storage"
)

func TestBackupVerifyRestore(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store, err := storage.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc := slots.NewService(store)
	ctx := context.Background()
	_, err = svc.CreateText(ctx, 100, slots.CreateTextInput{
		Type: slots.TypeText, Payload: []byte("cipher"), EnvelopeVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	bak := filepath.Join(t.TempDir(), "backup.tar")
	if err := server.Backup(ctx, store, svc, bak); err != nil {
		t.Fatal(err)
	}
	store.Close()

	if err := server.VerifyBackup(bak); err != nil {
		t.Fatal(err)
	}

	restoreDir := filepath.Join(t.TempDir(), "restore")
	if err := os.MkdirAll(restoreDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := server.RestoreToEmpty(bak, restoreDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(restoreDir, "db", "clippy.sqlite")); err != nil {
		t.Fatal(err)
	}

	// refuse non-empty
	if err := server.RestoreToEmpty(bak, restoreDir); err == nil {
		t.Fatal("should refuse non-empty")
	}
}
