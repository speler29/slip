package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/speler29/slip/internal/client"
	"github.com/speler29/slip/internal/clipboard"
	"github.com/speler29/slip/internal/config"
	"github.com/speler29/slip/internal/crypto"
	"golang.org/x/term"
)

var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	opt, err := parseArgs(args)
	if err != nil {
		return err
	}
	ctx := context.Background()

	switch opt.Op {
	case OpHelp:
		fmt.Fprint(os.Stdout, usage())
		return nil
	case OpVersion:
		fmt.Printf("slip %s (commit %s, built %s)\n", version, commit, buildDate)
		return nil
	case OpConfigure:
		return cmdConfigure()
	case OpDoctor:
		return cmdDoctor()
	case OpKeyGenerate:
		return cmdKeyGenerate()
	case OpKeyExport:
		return cmdKeyExport()
	case OpKeyImport:
		return cmdKeyImport(opt.KeyFile)
	}

	cfg, err := config.LoadClient()
	if err != nil {
		return err
	}
	key, err := crypto.DecodeKey(cfg.EncryptionKey)
	if err != nil {
		return fmt.Errorf("invalid encryption key in config")
	}
	cli := client.New(cfg.Server, cfg.DeviceToken)

	switch opt.Op {
	case OpCopy:
		return cmdCopy(ctx, cli, key, opt)
	case OpUpload:
		return cmdUpload(ctx, cli, key, opt)
	case OpPaste:
		return cmdPaste(ctx, cli, key, opt.Slot, opt)
	case OpRecent:
		meta, err := cli.Recent(ctx, opt.RecentN)
		if err != nil {
			return err
		}
		return cmdPaste(ctx, cli, key, meta.Slot, opt)
	case OpList:
		return cmdList(ctx, cli, key, opt)
	case OpShow:
		return cmdShow(ctx, cli, key, opt)
	case OpDelete:
		return cmdDelete(ctx, cli, opt)
	default:
		return fmt.Errorf("unhandled operation")
	}
}

func cmdCopy(ctx context.Context, cli *client.Client, key crypto.Key, opt *Options) error {
	var plaintext []byte
	var err error
	typ := crypto.TypeText
	if opt.Hidden {
		typ = crypto.TypeHidden
		plaintext, err = readHidden(opt)
	} else if opt.HasText {
		plaintext = []byte(opt.TextArg)
	} else {
		plaintext, err = readStdinOrInteractive()
	}
	if err != nil {
		return err
	}
	if len(plaintext) == 0 {
		return fmt.Errorf("empty content")
	}

	payload, err := crypto.EncryptText(key, typ, plaintext)
	if err != nil {
		return err
	}
	var excerpt []byte
	if typ == crypto.TypeText {
		ex := truncateRunes(string(plaintext), 80)
		excerpt, err = crypto.EncryptMeta(key, typ, []byte(ex))
		if err != nil {
			return err
		}
	}
	sum := sha256.Sum256(payload)
	meta, err := cli.CreateText(ctx, string(typ), payload, excerpt, sum[:], int(crypto.EnvelopeV1))
	if err != nil {
		return err
	}
	if typ == crypto.TypeHidden {
		fmt.Fprintf(os.Stderr, "Created hidden slip %d\n", meta.Slot)
	} else {
		fmt.Fprintf(os.Stderr, "Created slip %d\n", meta.Slot)
	}
	return nil
}

func readHidden(opt *Options) ([]byte, error) {
	stat, _ := os.Stdin.Stat()
	if (stat.Mode() & os.ModeCharDevice) == 0 {
		data, err := io.ReadAll(os.Stdin)
		return data, err
	}
	fmt.Fprint(os.Stderr, "Hidden value: ")
	pw, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Fprintln(os.Stderr)
	return pw, err
}

func readStdinOrInteractive() ([]byte, error) {
	stat, _ := os.Stdin.Stat()
	if (stat.Mode() & os.ModeCharDevice) == 0 {
		return io.ReadAll(os.Stdin)
	}
	fmt.Fprint(os.Stderr, "Enter text (end with Ctrl-D):\n")
	return io.ReadAll(os.Stdin)
}

func cmdUpload(ctx context.Context, cli *client.Client, key crypto.Key, opt *Options) error {
	info, err := os.Stat(opt.FilePath)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("path is a directory")
	}
	plainHash, err := hashFile(opt.FilePath)
	if err != nil {
		return err
	}
	tmpEnc, encSize, err := crypto.EncryptFileToTemp(key, opt.FilePath)
	if err != nil {
		return err
	}
	defer os.Remove(tmpEnc)

	encName, err := crypto.EncryptMeta(key, crypto.TypeFile, []byte(filepath.Base(opt.FilePath)))
	if err != nil {
		return err
	}
	// store plaintext sha as encrypted meta in excerpt field
	metaPayload := []byte(hex.EncodeToString(plainHash) + "|" + formatSize(info.Size()))
	excerpt, err := crypto.EncryptMeta(key, crypto.TypeFile, metaPayload)
	if err != nil {
		return err
	}
	f, err := os.Open(tmpEnc)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		f.Close()
		return err
	}
	f.Close()
	ctHash := h.Sum(nil)

	meta, err := cli.CreateFile(ctx, tmpEnc, encName, excerpt, ctHash, encSize, int(crypto.FileFormatV1))
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Uploaded %s as slip %d\n\n", filepath.Base(opt.FilePath), meta.Slot)
	fmt.Fprintf(os.Stderr, "Filename: %s\n", filepath.Base(opt.FilePath))
	fmt.Fprintf(os.Stderr, "Size:     %s\n", formatSize(info.Size()))
	fmt.Fprintf(os.Stderr, "SHA256:   %s\n", hex.EncodeToString(plainHash))
	return nil
}

func cmdPaste(ctx context.Context, cli *client.Client, key crypto.Key, slotNum int64, opt *Options) error {
	body, meta, err := cli.Content(ctx, slotNum)
	if err != nil {
		return err
	}
	defer body.Close()

	switch meta.Type {
	case "text":
		ct, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		pt, err := crypto.DecryptText(key, crypto.TypeText, ct)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(pt) // no extra newline
		return err

	case "hidden":
		ct, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		pt, err := crypto.DecryptText(key, crypto.TypeHidden, ct)
		if err != nil {
			return err
		}
		if opt.Stdout {
			_, err = os.Stdout.Write(pt)
			return err
		}
		be := clipboard.Detect()
		if be == nil {
			return fmt.Errorf("no safe clipboard backend available; use --stdout to print explicitly")
		}
		if err := be.Copy(string(pt)); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Hidden slip %d copied to clipboard.\nNothing was printed.\n", slotNum)
		return nil

	case "file":
		return downloadFile(ctx, key, body, meta, opt)

	default:
		return fmt.Errorf("unknown slip type: %s", meta.Type)
	}
}

func downloadFile(_ context.Context, key crypto.Key, body io.Reader, meta *client.SlotMeta, opt *Options) error {
	nameEnc, err := meta.FilenameBytes()
	if err != nil {
		return err
	}
	nameBytes, err := crypto.DecryptMeta(key, crypto.TypeFile, nameEnc)
	if err != nil {
		return err
	}
	filename := string(nameBytes)

	var plainSize string
	var plainSHA string
	if ex, err := meta.ExcerptBytes(); err == nil && len(ex) > 0 {
		if pt, err := crypto.DecryptMeta(key, crypto.TypeFile, ex); err == nil {
			parts := strings.SplitN(string(pt), "|", 2)
			if len(parts) == 2 {
				plainSHA = parts[0]
				plainSize = parts[1]
			}
		}
	}

	created := meta.CreatedAt
	if t, err := time.Parse(time.RFC3339, meta.CreatedAt); err == nil {
		created = t.Local().Format("2006-01-02 15:04")
	}

	fmt.Fprintf(os.Stderr, "Slip %d contains a file:\n\n", meta.Slot)
	fmt.Fprintf(os.Stderr, "Filename: %s\n", filename)
	if plainSize != "" {
		fmt.Fprintf(os.Stderr, "Size:     %s\n", plainSize)
	}
	if plainSHA != "" {
		fmt.Fprintf(os.Stderr, "SHA256:   %s\n", plainSHA)
	}
	fmt.Fprintf(os.Stderr, "Created:  %s\n\n", created)

	destDir := "."
	if opt.Output != "" {
		destDir = opt.Output
	}
	// if output is an existing dir, use it; if it has a trailing name use as file
	var destPath string
	if fi, err := os.Stat(destDir); err == nil && fi.IsDir() {
		destPath = filepath.Join(destDir, filename)
	} else if strings.HasSuffix(opt.Output, string(os.PathSeparator)) || opt.Output == "" {
		destPath = filepath.Join(destDir, filename)
	} else if opt.Output != "" && !strings.Contains(filepath.Base(opt.Output), ".") && opt.Output != "." {
		// treat as directory path even if missing
		if err := os.MkdirAll(opt.Output, 0o755); err == nil {
			destPath = filepath.Join(opt.Output, filename)
		} else {
			destPath = opt.Output
		}
	} else if opt.Output != "" {
		destPath = opt.Output
	} else {
		destPath = filepath.Join(".", filename)
	}

	if !opt.Yes {
		fmt.Fprintf(os.Stderr, "Download to %s? [y/N] ", destPath)
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		if strings.ToLower(strings.TrimSpace(line)) != "y" {
			return fmt.Errorf("aborted")
		}
	}

	if _, err := os.Stat(destPath); err == nil {
		return fmt.Errorf("refusing to overwrite existing file: %s", destPath)
	}

	tmpEnc, err := os.CreateTemp("", "slip-dl-*.enc")
	if err != nil {
		return err
	}
	tmpEncName := tmpEnc.Name()
	defer os.Remove(tmpEncName)
	if _, err := io.Copy(tmpEnc, body); err != nil {
		tmpEnc.Close()
		return err
	}
	tmpEnc.Close()

	ef, err := os.Open(tmpEncName)
	if err != nil {
		return err
	}
	defer ef.Close()

	tmpOut := destPath + ".slip-tmp"
	defer os.Remove(tmpOut)
	if _, err := crypto.DecryptFileStream(key, ef, tmpOut); err != nil {
		return err
	}
	if err := os.Rename(tmpOut, destPath); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Saved to %s\n", destPath)
	return nil
}

func cmdList(ctx context.Context, cli *client.Client, key crypto.Key, opt *Options) error {
	list, err := cli.List(ctx, 100, 0)
	if err != nil {
		return err
	}
	fmt.Printf("%-6s%-11s%-10s%-21s%s\n", "SLIP", "TYPE", "SIZE", "CREATED", "CONTENT")
	for _, m := range list {
		created := m.CreatedAt
		if t, err := time.Parse(time.RFC3339, m.CreatedAt); err == nil {
			created = t.Local().Format("2006-01-02 15:04")
		}
		size := formatSize(m.CiphertextSize)
		content := ""
		switch m.Type {
		case "hidden":
			size = "hidden"
			content = "[hidden]"
		case "file":
			if fb, err := m.FilenameBytes(); err == nil && len(fb) > 0 {
				if name, err := crypto.DecryptMeta(key, crypto.TypeFile, fb); err == nil {
					content = string(name)
				} else {
					content = "[encrypted]"
				}
			}
			if ex, err := m.ExcerptBytes(); err == nil && len(ex) > 0 {
				if pt, err := crypto.DecryptMeta(key, crypto.TypeFile, ex); err == nil {
					parts := strings.SplitN(string(pt), "|", 2)
					if len(parts) == 2 {
						size = parts[1]
					}
				}
			}
		case "text":
			if ex, err := m.ExcerptBytes(); err == nil && len(ex) > 0 {
				if pt, err := crypto.DecryptMeta(key, crypto.TypeText, ex); err == nil {
					content = truncateRunes(string(pt), opt.ListLen)
				} else {
					content = "[encrypted]"
				}
			}
		}
		fmt.Printf("%-6d%-11s%-10s%-21s%s\n", m.Slot, m.Type, size, created, content)
	}
	return nil
}

func cmdShow(ctx context.Context, cli *client.Client, key crypto.Key, opt *Options) error {
	meta, err := cli.Get(ctx, opt.Slot)
	if err != nil {
		return err
	}
	created := meta.CreatedAt
	if t, err := time.Parse(time.RFC3339, meta.CreatedAt); err == nil {
		created = t.Local().Format("2006-01-02 15:04")
	}

	if meta.Type == "hidden" {
		fmt.Printf("Slip:     %d\n", meta.Slot)
		fmt.Printf("Type:     hidden\n")
		fmt.Printf("Content:  [hidden]\n")
		fmt.Printf("Created:  %s\n", created)
		if opt.Reveal {
			fmt.Fprint(os.Stderr, "Reveal hidden content to terminal? [y/N] ")
			reader := bufio.NewReader(os.Stdin)
			line, _ := reader.ReadString('\n')
			if strings.ToLower(strings.TrimSpace(line)) != "y" {
				return fmt.Errorf("aborted")
			}
			body, _, err := cli.Content(ctx, opt.Slot)
			if err != nil {
				return err
			}
			defer body.Close()
			ct, _ := io.ReadAll(body)
			pt, err := crypto.DecryptText(key, crypto.TypeHidden, ct)
			if err != nil {
				return err
			}
			fmt.Printf("\n%s\n", string(pt))
		}
		return nil
	}

	fmt.Printf("Slip:     %d\n", meta.Slot)
	fmt.Printf("Type:     %s\n", meta.Type)
	fmt.Printf("Created:  %s\n", created)
	fmt.Printf("Size:     %s\n", formatSize(meta.CiphertextSize))

	if meta.Type == "text" {
		body, _, err := cli.Content(ctx, opt.Slot)
		if err != nil {
			return err
		}
		defer body.Close()
		ct, _ := io.ReadAll(body)
		pt, err := crypto.DecryptText(key, crypto.TypeText, ct)
		if err != nil {
			return err
		}
		fmt.Printf("Content:\n%s\n", string(pt))
	}
	if meta.Type == "file" {
		if fb, err := meta.FilenameBytes(); err == nil {
			if name, err := crypto.DecryptMeta(key, crypto.TypeFile, fb); err == nil {
				fmt.Printf("Filename: %s\n", string(name))
			}
		}
	}
	return nil
}

func cmdDelete(ctx context.Context, cli *client.Client, opt *Options) error {
	if !opt.Yes {
		fmt.Fprintf(os.Stderr, "Delete slip %d? [y/N] ", opt.Slot)
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		if strings.ToLower(strings.TrimSpace(line)) != "y" {
			return fmt.Errorf("aborted")
		}
	}
	if err := cli.Delete(ctx, opt.Slot); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Deleted slip %d\n", opt.Slot)
	return nil
}

func cmdConfigure() error {
	reader := bufio.NewReader(os.Stdin)
	fmt.Fprint(os.Stderr, "Server URL [https://slip.io.speler29.nl]: ")
	server, _ := reader.ReadString('\n')
	server = strings.TrimSpace(server)
	if server == "" {
		server = "https://slip.io.speler29.nl"
	}

	fmt.Fprint(os.Stderr, "Device token: ")
	tokBytes, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(string(tokBytes))
	if token == "" {
		return fmt.Errorf("token required")
	}

	fmt.Fprint(os.Stderr, "Encryption key (leave empty to generate new): ")
	keyBytes, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	var keyStr string
	if strings.TrimSpace(string(keyBytes)) == "" {
		k, err := crypto.GenerateKey()
		if err != nil {
			return err
		}
		keyStr = crypto.EncodeKey(k)
		fmt.Fprintln(os.Stderr, "Generated new encryption key.")
		fmt.Fprintln(os.Stderr, "WARNING: Lost encryption key = stored content is unrecoverable.")
		fmt.Fprintln(os.Stderr, "Export and store this key safely: slip key export")
	} else {
		keyStr = strings.TrimSpace(string(keyBytes))
		if _, err := crypto.DecodeKey(keyStr); err != nil {
			return fmt.Errorf("invalid encryption key")
		}
	}

	cli := client.New(server, token)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := cli.Health(ctx); err != nil {
		return fmt.Errorf("server unreachable: %w", err)
	}
	if err := cli.PingAuth(ctx); err != nil {
		return fmt.Errorf("authentication failed: %w", err)
	}

	cfg := &config.ClientConfig{Server: server, DeviceToken: token, EncryptionKey: keyStr}
	if err := config.SaveClient(cfg); err != nil {
		return err
	}
	path, _ := config.ResolveConfigPath()
	fmt.Fprintf(os.Stderr, "Configuration saved to %s\n", path)
	return nil
}

func cmdDoctor() error {
	fmt.Printf("CLI version:  %s\n", version)
	fmt.Printf("OS:           %s\n", detectOS())
	be := clipboard.Detect()
	if be != nil {
		fmt.Printf("Clipboard:    %s\n", be.Name())
	} else {
		fmt.Printf("Clipboard:    (none detected)\n")
	}

	path, err := config.ResolveConfigPath()
	if err != nil {
		fmt.Printf("Config:       error: %v\n", err)
		return nil
	}
	fmt.Printf("Config path:  %s\n", path)

	cfg, err := config.LoadClient()
	if err != nil {
		fmt.Printf("Config:       missing (run slip configure)\n")
		return nil
	}
	fmt.Printf("Server:       %s\n", cfg.Server)
	fmt.Printf("Token:        %s\n", maskSecret(cfg.DeviceToken))
	if cfg.EncryptionKey != "" {
		fmt.Printf("Encrypt key:  present\n")
	} else {
		fmt.Printf("Encrypt key:  MISSING\n")
	}

	cli := client.New(cfg.Server, cfg.DeviceToken)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := cli.Health(ctx); err != nil {
		fmt.Printf("Reachable:    NO (%v)\n", err)
	} else {
		fmt.Printf("Reachable:    yes\n")
	}
	if err := cli.PingAuth(ctx); err != nil {
		fmt.Printf("Auth:         FAIL\n")
	} else {
		fmt.Printf("Auth:         ok\n")
	}
	return nil
}

func cmdKeyGenerate() error {
	k, err := crypto.GenerateKey()
	if err != nil {
		return err
	}
	fmt.Println(crypto.EncodeKey(k))
	fmt.Fprintln(os.Stderr, "WARNING: Lost encryption key = stored content is unrecoverable.")
	return nil
}

func cmdKeyExport() error {
	cfg, err := config.LoadClient()
	if err != nil {
		return err
	}
	fmt.Println(cfg.EncryptionKey)
	return nil
}

func cmdKeyImport(file string) error {
	var keyStr string
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		keyStr = strings.TrimSpace(string(b))
	} else {
		fmt.Fprint(os.Stderr, "Encryption key: ")
		b, err := term.ReadPassword(int(syscall.Stdin))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		keyStr = strings.TrimSpace(string(b))
	}
	if _, err := crypto.DecodeKey(keyStr); err != nil {
		return fmt.Errorf("invalid key")
	}
	cfg, err := config.LoadClient()
	if err != nil {
		cfg = &config.ClientConfig{Server: "https://slip.io.speler29.nl"}
	}
	cfg.EncryptionKey = keyStr
	return config.SaveClient(cfg)
}

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

func formatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func hashFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

func maskSecret(s string) string {
	if len(s) < 8 {
		return "[set]"
	}
	return s[:4] + "…" + s[len(s)-2:]
}

func detectOS() string {
	return fmt.Sprintf("%s/%s", getenvDefault("GOOS_OVERRIDE", runtimeGOOS()), runtimeGOARCH())
}

func getenvDefault(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
