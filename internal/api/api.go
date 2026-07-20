package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/speler29/clippy/internal/auth"
	"github.com/speler29/clippy/internal/config"
	"github.com/speler29/clippy/internal/slots"
)

// Server wires HTTP handlers.
type Server struct {
	Cfg   config.ServerConfig
	Auth  *auth.Manager
	Slots *slots.Service
	Log   *slog.Logger
	ready bool
	mu    sync.RWMutex
	limit *rateLimiter
}

func New(cfg config.ServerConfig, am *auth.Manager, ss *slots.Service, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{
		Cfg:   cfg,
		Auth:  am,
		Slots: ss,
		Log:   log,
		ready: true,
		limit: newRateLimiter(cfg.RateLimitPerMinute),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("POST /api/v1/slots/text", s.auth(s.handleCreateText))
	mux.HandleFunc("POST /api/v1/slots/file", s.auth(s.handleCreateFile))
	mux.HandleFunc("GET /api/v1/slots", s.auth(s.handleList))
	// Manual dispatch avoids ServeMux wildcard conflicts between
	// /slots/recent/{position} and /slots/{slot}/content.
	mux.HandleFunc("/api/v1/slots/", s.auth(s.dispatchSlotPath))
	return s.middleware(mux)
}

func (s *Server) dispatchSlotPath(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/slots/")
	path = strings.Trim(path, "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}

	switch r.Method {
	case http.MethodGet:
		if parts[0] == "recent" {
			if len(parts) != 2 {
				writeErr(w, http.StatusBadRequest, "invalid recent path")
				return
			}
			r.SetPathValue("position", parts[1])
			s.handleRecent(w, r)
			return
		}
		if len(parts) == 1 {
			r.SetPathValue("slot", parts[0])
			s.handleGet(w, r)
			return
		}
		if len(parts) == 2 && parts[1] == "content" {
			r.SetPathValue("slot", parts[0])
			s.handleContent(w, r)
			return
		}
		writeErr(w, http.StatusNotFound, "not found")
	case http.MethodDelete:
		if len(parts) != 1 {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		r.SetPathValue("slot", parts[0])
		s.handleDelete(w, r)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := r.Header.Get("X-Request-ID")
		if reqID == "" {
			reqID = newRequestID()
		}
		w.Header().Set("X-Request-ID", reqID)
		ctx := context.WithValue(r.Context(), ctxKeyReqID{}, reqID)
		r = r.WithContext(ctx)

		ip := clientIP(r)
		if !s.limit.allow(ip) {
			writeErr(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}

		ww := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(ww, r)
		s.Log.Info("request",
			"id", reqID,
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.code,
			"dur_ms", time.Since(start).Milliseconds(),
			"ip", ip,
		)
	})
}

type ctxKeyReqID struct{}
type ctxKeyDevice struct{}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			writeErr(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		dev, err := s.Auth.Authenticate(r.Context(), token)
		if errors.Is(err, auth.ErrRevokedToken) {
			writeErr(w, http.StatusUnauthorized, "token revoked")
			return
		}
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "invalid token")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKeyDevice{}, dev)
		next(w, r.WithContext(ctx))
	}
}

func deviceFrom(ctx context.Context) *auth.Device {
	d, _ := ctx.Value(ctxKeyDevice{}).(*auth.Device)
	return d
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	ok := s.ready
	s.mu.RUnlock()
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "not ready")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ready"}`))
}

type textCreateReq struct {
	Type            string `json:"type"`
	PayloadB64      string `json:"payload"` // base64 of ciphertext
	ExcerptB64      string `json:"excerpt,omitempty"`
	SHA256Hex       string `json:"ciphertext_sha256"`
	EnvelopeVersion int    `json:"envelope_version"`
}

func (s *Server) handleCreateText(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.Cfg.MaxTextBytes+65536)
	var req textCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	typ := slots.Type(req.Type)
	if typ != slots.TypeText && typ != slots.TypeHidden {
		writeErr(w, http.StatusBadRequest, "type must be text or hidden")
		return
	}
	payload, err := decodeB64(req.PayloadB64)
	if err != nil || len(payload) == 0 {
		writeErr(w, http.StatusBadRequest, "invalid payload")
		return
	}
	if int64(len(payload)) > s.Cfg.MaxTextBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "text too large")
		return
	}
	excerpt, _ := decodeB64(req.ExcerptB64)
	hash, err := decodeHex(req.SHA256Hex)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid sha256")
		return
	}
	envVer := req.EnvelopeVersion
	if envVer == 0 {
		envVer = 1
	}
	dev := deviceFrom(r.Context())
	slot, err := s.Slots.CreateText(r.Context(), s.Cfg.MaxSlots, slots.CreateTextInput{
		Type: typ, Payload: payload, EncryptedExcerpt: excerpt,
		CiphertextSHA256: hash, CreatorDeviceID: dev.ID,
		EnvelopeVersion: envVer, RetentionDays: s.Cfg.DefaultRetentionDays,
	})
	if errors.Is(err, slots.ErrLimitReached) {
		writeErr(w, http.StatusInsufficientStorage, "max slots reached")
		return
	}
	if err != nil {
		s.Log.Error("create text", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, slotMetaJSON(slot))
}

func (s *Server) handleCreateFile(w http.ResponseWriter, r *http.Request) {
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "multipart/form-data") {
		// raw body streaming with headers
		s.handleCreateFileRaw(w, r)
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid multipart")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing file")
		return
	}
	defer file.Close()
	filenameEnc, _ := decodeB64(r.FormValue("encrypted_filename"))
	excerpt, _ := decodeB64(r.FormValue("excerpt"))
	hash, err := decodeHex(r.FormValue("ciphertext_sha256"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid sha256")
		return
	}
	envVer, _ := strconv.Atoi(r.FormValue("envelope_version"))
	if envVer == 0 {
		envVer = 1
	}
	sizeHint, _ := strconv.ParseInt(r.FormValue("ciphertext_size"), 10, 64)
	if sizeHint > s.Cfg.MaxFileBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	dev := deviceFrom(r.Context())
	limited := io.LimitReader(file, s.Cfg.MaxFileBytes+1)
	slot, err := s.Slots.CreateFileFromReader(r.Context(), s.Cfg.MaxSlots, slots.CreateFileInput{
		EncryptedFilename: filenameEnc, EncryptedExcerpt: excerpt,
		CiphertextSize: sizeHint, CiphertextSHA256: hash,
		CreatorDeviceID: dev.ID, EnvelopeVersion: envVer,
		RetentionDays: s.Cfg.DefaultRetentionDays,
	}, limited)
	if errors.Is(err, slots.ErrLimitReached) {
		writeErr(w, http.StatusInsufficientStorage, "max slots reached")
		return
	}
	if err != nil {
		if strings.Contains(err.Error(), "sha256") || strings.Contains(err.Error(), "size") {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.Log.Error("create file", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if slot.CiphertextSize > s.Cfg.MaxFileBytes {
		_ = s.Slots.Delete(r.Context(), slot.Number)
		writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	writeJSON(w, http.StatusCreated, slotMetaJSON(slot))
}

func (s *Server) handleCreateFileRaw(w http.ResponseWriter, r *http.Request) {
	filenameEnc, _ := decodeB64(r.Header.Get("X-Clippy-Encrypted-Filename"))
	excerpt, _ := decodeB64(r.Header.Get("X-Clippy-Excerpt"))
	hash, err := decodeHex(r.Header.Get("X-Clippy-Ciphertext-SHA256"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid sha256")
		return
	}
	envVer, _ := strconv.Atoi(r.Header.Get("X-Clippy-Envelope-Version"))
	if envVer == 0 {
		envVer = 1
	}
	sizeHint, _ := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64)
	if sizeHint > s.Cfg.MaxFileBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	dev := deviceFrom(r.Context())
	limited := io.LimitReader(r.Body, s.Cfg.MaxFileBytes+1)
	slot, err := s.Slots.CreateFileFromReader(r.Context(), s.Cfg.MaxSlots, slots.CreateFileInput{
		EncryptedFilename: filenameEnc, EncryptedExcerpt: excerpt,
		CiphertextSize: sizeHint, CiphertextSHA256: hash,
		CreatorDeviceID: dev.ID, EnvelopeVersion: envVer,
		RetentionDays: s.Cfg.DefaultRetentionDays,
	}, limited)
	if errors.Is(err, slots.ErrLimitReached) {
		writeErr(w, http.StatusInsufficientStorage, "max slots reached")
		return
	}
	if err != nil {
		s.Log.Error("create file raw", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, slotMetaJSON(slot))
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	list, err := s.Slots.List(r.Context(), limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	items := make([]map[string]any, 0, len(list))
	for i := range list {
		items = append(items, slotMetaJSON(&list[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"slots": items, "limit": limit, "offset": offset})
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	num, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid slot")
		return
	}
	slot, err := s.Slots.GetByNumber(r.Context(), num)
	if errors.Is(err, slots.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "slot not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, slotMetaJSON(slot))
}

func (s *Server) handleRecent(w http.ResponseWriter, r *http.Request) {
	pos, err := strconv.Atoi(r.PathValue("position"))
	if err != nil || pos < 1 {
		writeErr(w, http.StatusBadRequest, "invalid position")
		return
	}
	slot, err := s.Slots.GetRecent(r.Context(), pos)
	if errors.Is(err, slots.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "slot not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, slotMetaJSON(slot))
}

func (s *Server) handleContent(w http.ResponseWriter, r *http.Request) {
	num, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid slot")
		return
	}
	slot, err := s.Slots.GetByNumber(r.Context(), num)
	if errors.Is(err, slots.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "slot not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	if slot.Type == slots.TypeFile {
		f, err := s.Slots.OpenObject(slot)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "object missing")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Clippy-Slot", strconv.FormatInt(slot.Number, 10))
		w.Header().Set("X-Clippy-Type", string(slot.Type))
		http.ServeContent(w, r, "object.bin", slot.CreatedAt, f)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Clippy-Slot", strconv.FormatInt(slot.Number, 10))
	w.Header().Set("X-Clippy-Type", string(slot.Type))
	_, _ = w.Write(slot.Payload)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	num, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid slot")
		return
	}
	err = s.Slots.Delete(r.Context(), num)
	if errors.Is(err, slots.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "slot not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func slotMetaJSON(slot *slots.Slot) map[string]any {
	m := map[string]any{
		"slot":              slot.Number,
		"type":              string(slot.Type),
		"ciphertext_size":   slot.CiphertextSize,
		"ciphertext_sha256": hex.EncodeToString(slot.CiphertextSHA256),
		"created_at":        slot.CreatedAt.UTC().Format(time.RFC3339),
		"envelope_version":  slot.EnvelopeVersion,
	}
	if len(slot.EncryptedExcerpt) > 0 {
		m["excerpt"] = encodeB64(slot.EncryptedExcerpt)
	}
	if len(slot.EncryptedFilename) > 0 {
		m["encrypted_filename"] = encodeB64(slot.EncryptedFilename)
	}
	if slot.ExpiresAt != nil {
		m["expires_at"] = slot.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return m
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// --- rate limiter ---

type rateLimiter struct {
	mu     sync.Mutex
	limit  int
	window map[string]*rlBucket
}

type rlBucket struct {
	count int
	reset time.Time
}

func newRateLimiter(perMin int) *rateLimiter {
	if perMin <= 0 {
		perMin = 120
	}
	return &rateLimiter{limit: perMin, window: map[string]*rlBucket{}}
}

func (r *rateLimiter) allow(ip string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	b, ok := r.window[ip]
	if !ok || now.After(b.reset) {
		r.window[ip] = &rlBucket{count: 1, reset: now.Add(time.Minute)}
		return true
	}
	if b.count >= r.limit {
		return false
	}
	b.count++
	return true
}
