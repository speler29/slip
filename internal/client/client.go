package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Client talks to the Clippy API.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func New(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: 5 * time.Minute},
	}
}

// SlotMeta is the encrypted metadata returned by the API.
type SlotMeta struct {
	Slot              int64  `json:"slot"`
	Type              string `json:"type"`
	CiphertextSize    int64  `json:"ciphertext_size"`
	CiphertextSHA256  string `json:"ciphertext_sha256"`
	CreatedAt         string `json:"created_at"`
	ExpiresAt         string `json:"expires_at,omitempty"`
	EnvelopeVersion   int    `json:"envelope_version"`
	ExcerptB64        string `json:"excerpt,omitempty"`
	EncryptedFilename string `json:"encrypted_filename,omitempty"`
}

type apiErr struct {
	Error string `json:"error"`
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return c.HTTP.Do(req)
}

func readErr(resp *http.Response) error {
	defer resp.Body.Close()
	var e apiErr
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if e.Error != "" {
		return fmt.Errorf("api %d: %s", resp.StatusCode, e.Error)
	}
	return fmt.Errorf("api %d", resp.StatusCode)
}

// Health checks /healthz without auth.
func (c *Client) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("health status %d", resp.StatusCode)
	}
	return nil
}

// PingAuth calls list with limit 1 to validate auth.
func (c *Client) PingAuth(ctx context.Context) error {
	_, err := c.List(ctx, 1, 0)
	return err
}

// CreateText uploads an encrypted text/hidden payload.
func (c *Client) CreateText(ctx context.Context, typ string, payload, excerpt []byte, sha256sum []byte, envVer int) (*SlotMeta, error) {
	body := map[string]any{
		"type":              typ,
		"payload":           base64.StdEncoding.EncodeToString(payload),
		"ciphertext_sha256": hex.EncodeToString(sha256sum),
		"envelope_version":  envVer,
	}
	if len(excerpt) > 0 {
		body["excerpt"] = base64.StdEncoding.EncodeToString(excerpt)
	}
	b, _ := json.Marshal(body)
	resp, err := c.do(ctx, http.MethodPost, "/api/v1/slots/text", bytes.NewReader(b), "application/json")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusCreated {
		return nil, readErr(resp)
	}
	defer resp.Body.Close()
	var meta SlotMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// CreateFile uploads an encrypted file via multipart.
func (c *Client) CreateFile(ctx context.Context, encPath string, encFilename, excerpt []byte, sha256sum []byte, size int64, envVer int) (*SlotMeta, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("encrypted_filename", base64.StdEncoding.EncodeToString(encFilename))
	if len(excerpt) > 0 {
		_ = w.WriteField("excerpt", base64.StdEncoding.EncodeToString(excerpt))
	}
	_ = w.WriteField("ciphertext_sha256", hex.EncodeToString(sha256sum))
	_ = w.WriteField("ciphertext_size", strconv.FormatInt(size, 10))
	_ = w.WriteField("envelope_version", strconv.Itoa(envVer))
	part, err := w.CreateFormFile("file", "object.bin")
	if err != nil {
		return nil, err
	}
	f, err := os.Open(encPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := io.Copy(part, f); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, http.MethodPost, "/api/v1/slots/file", &buf, w.FormDataContentType())
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusCreated {
		return nil, readErr(resp)
	}
	defer resp.Body.Close()
	var meta SlotMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *Client) List(ctx context.Context, limit, offset int) ([]SlotMeta, error) {
	path := fmt.Sprintf("/api/v1/slots?limit=%d&offset=%d", limit, offset)
	resp, err := c.do(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, readErr(resp)
	}
	defer resp.Body.Close()
	var out struct {
		Slots []SlotMeta `json:"slots"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Slots, nil
}

func (c *Client) Get(ctx context.Context, num int64) (*SlotMeta, error) {
	resp, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/slots/%d", num), nil, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, readErr(resp)
	}
	defer resp.Body.Close()
	var meta SlotMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *Client) Recent(ctx context.Context, position int) (*SlotMeta, error) {
	resp, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/slots/recent/%d", position), nil, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, readErr(resp)
	}
	defer resp.Body.Close()
	var meta SlotMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *Client) Content(ctx context.Context, num int64) (io.ReadCloser, *SlotMeta, error) {
	meta, err := c.Get(ctx, num)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/slots/%d/content", num), nil, "")
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != 200 {
		return nil, nil, readErr(resp)
	}
	return resp.Body, meta, nil
}

func (c *Client) Delete(ctx context.Context, num int64) error {
	resp, err := c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/slots/%d", num), nil, "")
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusNoContent {
		return readErr(resp)
	}
	resp.Body.Close()
	return nil
}

// ExcerptBytes returns decoded encrypted excerpt.
func (m *SlotMeta) ExcerptBytes() ([]byte, error) {
	if m.ExcerptB64 == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(m.ExcerptB64)
}

func (m *SlotMeta) FilenameBytes() ([]byte, error) {
	if m.EncryptedFilename == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(m.EncryptedFilename)
}
