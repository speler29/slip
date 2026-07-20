package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/speler29/clippy/internal/api"
	"github.com/speler29/clippy/internal/auth"
	"github.com/speler29/clippy/internal/config"
	"github.com/speler29/clippy/internal/slots"
	"github.com/speler29/clippy/internal/storage"
)

func setupAPI(t *testing.T) (http.Handler, string) {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	am := auth.NewManager(store.DB)
	_, tok, err := am.Create(context.Background(), "t")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.ServerConfig{
		MaxTextBytes: 1024, MaxFileBytes: 10240, MaxSlots: 100,
		DefaultRetentionDays: 30, RateLimitPerMinute: 1000,
	}
	srv := api.New(cfg, am, slots.NewService(store), slog.Default())
	return srv.Handler(), tok
}

func TestHealthNoAuth(t *testing.T) {
	h, _ := setupAPI(t)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rr.Code != 200 {
		t.Fatal(rr.Code)
	}
}

func TestReadyz(t *testing.T) {
	h, _ := setupAPI(t)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rr.Code != 200 {
		t.Fatal(rr.Code)
	}
}

func TestAuthRequired(t *testing.T) {
	h, _ := setupAPI(t)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/slots", nil))
	if rr.Code != 401 {
		t.Fatal(rr.Code)
	}
}

func TestCreateAndGet(t *testing.T) {
	h, tok := setupAPI(t)
	payload := []byte{1, 2, 3}
	sum := sha256.Sum256(payload)
	body := map[string]any{
		"type":              "text",
		"payload":           "AQID",
		"ciphertext_sha256": hex.EncodeToString(sum[:]),
		"envelope_version":  1,
	}
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/slots/text", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 201 {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	var meta map[string]any
	json.Unmarshal(rr.Body.Bytes(), &meta)
	slot := int64(meta["slot"].(float64))

	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/slots/99999", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != 404 {
		t.Fatal(rr2.Code)
	}

	req3 := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/slots/%d/content", slot), nil)
	req3.Header.Set("Authorization", "Bearer "+tok)
	rr3 := httptest.NewRecorder()
	h.ServeHTTP(rr3, req3)
	if rr3.Code != 200 {
		t.Fatal(rr3.Code)
	}
	data, _ := io.ReadAll(rr3.Body)
	if len(data) == 0 {
		t.Fatal("empty content")
	}
}

func TestJSONError(t *testing.T) {
	h, tok := setupAPI(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/slots/text", bytes.NewReader([]byte("{")))
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 400 {
		t.Fatal(rr.Code)
	}
	var e map[string]any
	json.Unmarshal(rr.Body.Bytes(), &e)
	if e["error"] == nil {
		t.Fatal("expected error field")
	}
}

func TestPathTraversalSlot(t *testing.T) {
	h, tok := setupAPI(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/slots/../etc/passwd", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code == 200 {
		t.Fatal("should not succeed")
	}
}

func TestFileStreaming(t *testing.T) {
	h, tok := setupAPI(t)
	payload := bytes.Repeat([]byte("Z"), 200)
	sum := sha256.Sum256(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/slots/file", bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Clippy-Encrypted-Filename", "Zm9v")
	req.Header.Set("X-Clippy-Ciphertext-SHA256", hex.EncodeToString(sum[:]))
	req.ContentLength = int64(len(payload))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 201 {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
	var meta map[string]any
	json.Unmarshal(rr.Body.Bytes(), &meta)
	slot := int64(meta["slot"].(float64))
	req2 := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/slots/%d/content", slot), nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != 200 {
		t.Fatal(rr2.Code)
	}
	got, _ := io.ReadAll(rr2.Body)
	if !bytes.Equal(got, payload) {
		t.Fatal("stream mismatch")
	}
}
