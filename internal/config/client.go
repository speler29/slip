package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadClient reads config.toml from the default or CLIPPY_CONFIG_DIR path.
func LoadClient() (*ClientConfig, error) {
	path, err := resolveConfigPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config not found at %s (run: clippy configure): %w", path, err)
	}
	return parseTOML(string(data)), nil
}

// SaveClient writes config with mode 0600.
func SaveClient(c *ClientConfig) error {
	dir, err := resolveConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "config.toml")
	body := fmt.Sprintf("server = %q\ndevice_token = %q\nencryption_key = %q\n",
		c.Server, c.DeviceToken, c.EncryptionKey)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func resolveConfigDir() (string, error) {
	if d := os.Getenv("CLIPPY_CONFIG_DIR"); d != "" {
		return d, nil
	}
	return ConfigDir()
}

func resolveConfigPath() (string, error) {
	dir, err := resolveConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// ResolveConfigPath is exported for doctor/configure.
func ResolveConfigPath() (string, error) {
	return resolveConfigPath()
}

// ResolveConfigDir is exported for tests.
func ResolveConfigDir() (string, error) {
	return resolveConfigDir()
}

// Minimal TOML parser for our three keys (avoid heavy deps).
func parseTOML(s string) *ClientConfig {
	c := &ClientConfig{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		val = strings.Trim(val, `"'`)
		switch key {
		case "server":
			c.Server = val
		case "device_token":
			c.DeviceToken = val
		case "encryption_key":
			c.EncryptionKey = val
		}
	}
	return c
}
