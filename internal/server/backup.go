package server

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/speler29/clippy/internal/slots"
	"github.com/speler29/clippy/internal/storage"
)

// Backup creates a consistent tar archive of DB snapshot + referenced objects.
func Backup(ctx context.Context, store *storage.Store, svc *slots.Service, outputPath string) error {
	svc.Lock()
	defer svc.Unlock()

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return err
	}

	// Consistent SQLite snapshot via VACUUM INTO or backup API
	snapPath := filepath.Join(store.TmpDir, fmt.Sprintf("snap-%d.sqlite", time.Now().UnixNano()))
	defer os.Remove(snapPath)
	if _, err := store.DB.ExecContext(ctx, `VACUUM INTO ?`, snapPath); err != nil {
		return fmt.Errorf("sqlite snapshot: %w", err)
	}

	schemaVer, err := store.SchemaVersion(ctx)
	if err != nil {
		return err
	}

	type fileEntry struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	}
	manifest := struct {
		Version   int         `json:"version"`
		Schema    int         `json:"schema_version"`
		CreatedAt string      `json:"created_at"`
		Files     []fileEntry `json:"files"`
	}{
		Version:   1,
		Schema:    schemaVer,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	tmpOut := outputPath + ".tmp"
	f, err := os.OpenFile(tmpOut, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(f)

	addFile := func(name, src string) error {
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		sum, size, err := hashFile(src)
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = name
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		sf, err := os.Open(src)
		if err != nil {
			return err
		}
		defer sf.Close()
		if _, err := io.Copy(tw, sf); err != nil {
			return err
		}
		manifest.Files = append(manifest.Files, fileEntry{Path: name, SHA256: sum, Size: size})
		return nil
	}

	if err := addFile("db/clippy.sqlite", snapPath); err != nil {
		tw.Close()
		f.Close()
		os.Remove(tmpOut)
		return err
	}

	rows, err := store.DB.QueryContext(ctx, `SELECT object_path FROM slots WHERE object_path IS NOT NULL AND object_path != ''`)
	if err != nil {
		tw.Close()
		f.Close()
		os.Remove(tmpOut)
		return err
	}
	var objs []string
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			objs = append(objs, p)
		}
	}
	rows.Close()

	for _, obj := range objs {
		abs, err := store.ObjectAbsPath(obj)
		if err != nil {
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			continue
		}
		if err := addFile("objects/"+obj, abs); err != nil {
			tw.Close()
			f.Close()
			os.Remove(tmpOut)
			return err
		}
	}

	manBytes, _ := json.MarshalIndent(manifest, "", "  ")
	manPath := filepath.Join(store.TmpDir, "manifest.json")
	if err := os.WriteFile(manPath, manBytes, 0o600); err != nil {
		tw.Close()
		f.Close()
		os.Remove(tmpOut)
		return err
	}
	defer os.Remove(manPath)
	if err := addFile("manifest.json", manPath); err != nil {
		tw.Close()
		f.Close()
		os.Remove(tmpOut)
		return err
	}

	// checksums file
	var sums string
	for _, fe := range manifest.Files {
		if fe.Path == "manifest.json" {
			continue
		}
		sums += fe.SHA256 + "  " + fe.Path + "\n"
	}
	sumsPath := filepath.Join(store.TmpDir, "SHA256SUMS")
	_ = os.WriteFile(sumsPath, []byte(sums), 0o600)
	defer os.Remove(sumsPath)
	_ = addFile("SHA256SUMS", sumsPath)

	if err := tw.Close(); err != nil {
		f.Close()
		os.Remove(tmpOut)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpOut)
		return err
	}
	return os.Rename(tmpOut, outputPath)
}

// VerifyBackup checks tar integrity and checksums.
func VerifyBackup(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	files := map[string][]byte{}
	var sums map[string]string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		files[hdr.Name] = data
		if hdr.Name == "SHA256SUMS" {
			sums = parseSums(string(data))
		}
	}
	if _, ok := files["manifest.json"]; !ok {
		return fmt.Errorf("missing manifest.json")
	}
	if _, ok := files["db/clippy.sqlite"]; !ok {
		return fmt.Errorf("missing db snapshot")
	}
	if sums != nil {
		for name, want := range sums {
			data, ok := files[name]
			if !ok {
				return fmt.Errorf("missing file %s", name)
			}
			h := sha256.Sum256(data)
			got := hex.EncodeToString(h[:])
			if got != want {
				return fmt.Errorf("checksum mismatch for %s", name)
			}
		}
	}
	return nil
}

// RestoreToEmpty restores a backup into an empty data directory.
func RestoreToEmpty(backupPath, dataDir string) error {
	if entries, err := os.ReadDir(dataDir); err == nil && len(entries) > 0 {
		// allow empty subdirs we create
		nonEmpty := false
		for _, e := range entries {
			if e.Name() == "db" || e.Name() == "objects" || e.Name() == "tmp" || e.Name() == "backups" {
				sub := filepath.Join(dataDir, e.Name())
				subs, _ := os.ReadDir(sub)
				if len(subs) > 0 {
					nonEmpty = true
				}
				continue
			}
			nonEmpty = true
		}
		if nonEmpty {
			return fmt.Errorf("restore refused: data directory is not empty")
		}
	}
	for _, d := range []string{"db", "objects", "tmp", "backups"} {
		if err := os.MkdirAll(filepath.Join(dataDir, d), 0o700); err != nil {
			return err
		}
	}
	if err := VerifyBackup(backupPath); err != nil {
		return fmt.Errorf("verify failed: %w", err)
	}
	f, err := os.Open(backupPath)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if hdr.Name == "manifest.json" || hdr.Name == "SHA256SUMS" {
			continue
		}
		dest := filepath.Join(dataDir, hdr.Name)
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return err
		}
		out.Close()
	}
	return nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func parseSums(s string) map[string]string {
	out := map[string]string{}
	for _, line := range splitLines(s) {
		if len(line) < 66 {
			continue
		}
		sum := line[:64]
		name := trimSpace(line[64:])
		if len(name) > 0 && name[0] == ' ' {
			name = trimSpace(name)
		}
		out[name] = sum
	}
	return out
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}
