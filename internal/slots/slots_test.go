package slots_test

import (
	"bytes"
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/speler29/clippy/internal/slots"
	"github.com/speler29/clippy/internal/storage"
)

func setup(t *testing.T) (*slots.Service, context.Context) {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return slots.NewService(store), context.Background()
}

func TestMonotonicAndConcurrent(t *testing.T) {
	svc, ctx := setup(t)
	var wg sync.WaitGroup
	nums := make(chan int64, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := svc.CreateText(ctx, 1000, slots.CreateTextInput{
				Type: slots.TypeText, Payload: []byte("x"), EnvelopeVersion: 1,
			})
			if err != nil {
				t.Error(err)
				return
			}
			nums <- s.Number
		}()
	}
	wg.Wait()
	close(nums)
	seen := map[int64]bool{}
	for n := range nums {
		if seen[n] {
			t.Fatalf("duplicate slot %d", n)
		}
		seen[n] = true
	}
	if len(seen) != 20 {
		t.Fatalf("got %d unique", len(seen))
	}
}

func TestRecentDeleteList(t *testing.T) {
	svc, ctx := setup(t)
	for i := 0; i < 3; i++ {
		_, err := svc.CreateText(ctx, 1000, slots.CreateTextInput{
			Type: slots.TypeText, Payload: []byte("p"), EnvelopeVersion: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	r1, err := svc.GetRecent(ctx, 1)
	if err != nil || r1.Number != 3 {
		t.Fatalf("recent1: %+v %v", r1, err)
	}
	r2, err := svc.GetRecent(ctx, 2)
	if err != nil || r2.Number != 2 {
		t.Fatalf("recent2: %+v %v", r2, err)
	}
	list, err := svc.List(ctx, 2, 0)
	if err != nil || len(list) != 2 || list[0].Number != 3 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := svc.Delete(ctx, 2); err != nil {
		t.Fatal(err)
	}
	_, err = svc.GetByNumber(ctx, 2)
	if err != slots.ErrNotFound {
		t.Fatalf("want not found got %v", err)
	}
}

func TestHiddenExcerptEmpty(t *testing.T) {
	svc, ctx := setup(t)
	s, err := svc.CreateText(ctx, 1000, slots.CreateTextInput{
		Type: slots.TypeHidden, Payload: []byte("secret"), EnvelopeVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.EncryptedExcerpt) != 0 {
		t.Fatal("hidden should have empty excerpt")
	}
}

func TestFileAndCleanup(t *testing.T) {
	svc, ctx := setup(t)
	payload := bytes.Repeat([]byte("abc"), 100)
	s, err := svc.CreateFileFromReader(ctx, 1000, slots.CreateFileInput{
		EncryptedFilename: []byte("encname"),
		EnvelopeVersion:   1,
	}, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	f, err := svc.OpenObject(s)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := svc.Delete(ctx, s.Number); err != nil {
		t.Fatal(err)
	}
	_, err = svc.OpenObject(s)
	if err == nil {
		// object path still on struct but file gone
		f2, err2 := svc.OpenObject(s)
		if err2 == nil {
			f2.Close()
			t.Fatal("object should be gone")
		}
	}
}

func TestExpiryPrune(t *testing.T) {
	svc, ctx := setup(t)
	s, err := svc.CreateText(ctx, 1000, slots.CreateTextInput{
		Type: slots.TypeText, Payload: []byte("old"), EnvelopeVersion: 1, RetentionDays: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	// manually set expires_at in past
	_, err = svc.Store.DB.Exec(`UPDATE slots SET expires_at = ? WHERE slot_number = ?`,
		time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), s.Number)
	if err != nil {
		t.Fatal(err)
	}
	n, err := svc.PruneExpired(ctx)
	if err != nil || n != 1 {
		t.Fatalf("prune %d %v", n, err)
	}
}
