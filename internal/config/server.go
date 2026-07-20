package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// ServerConfig holds clippyd runtime settings from environment.
type ServerConfig struct {
	ListenAddr           string
	DataDir              string
	MaxTextBytes         int64
	MaxFileBytes         int64
	MaxSlots             int
	DefaultRetentionDays int
	LogLevel             string
	PublicURL            string
	RequestTimeout       time.Duration
	RateLimitPerMinute   int
	PruneInterval        time.Duration
}

// LoadServer loads server config from environment with defaults.
func LoadServer() ServerConfig {
	return ServerConfig{
		ListenAddr:           env("CLIPPY_LISTEN_ADDR", ":8080"),
		DataDir:              env("CLIPPY_DATA_DIR", "./data"),
		MaxTextBytes:         envInt64("CLIPPY_MAX_TEXT_BYTES", 1048576),
		MaxFileBytes:         envInt64("CLIPPY_MAX_FILE_BYTES", 104857600),
		MaxSlots:             int(envInt64("CLIPPY_MAX_SLOTS", 1000)),
		DefaultRetentionDays: int(envInt64("CLIPPY_DEFAULT_RETENTION_DAYS", 30)),
		LogLevel:             env("CLIPPY_LOG_LEVEL", "info"),
		PublicURL:            env("CLIPPY_PUBLIC_URL", ""),
		RequestTimeout:       time.Duration(envInt64("CLIPPY_REQUEST_TIMEOUT_SEC", 120)) * time.Second,
		RateLimitPerMinute:   int(envInt64("CLIPPY_RATE_LIMIT_PER_MIN", 120)),
		PruneInterval:        time.Duration(envInt64("CLIPPY_PRUNE_INTERVAL_MIN", 60)) * time.Minute,
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt64(k string, def int64) int64 {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

// ClientConfig is the local CLI configuration.
type ClientConfig struct {
	Server        string `toml:"server"`
	DeviceToken   string `toml:"device_token"`
	EncryptionKey string `toml:"encryption_key"`
}

// ConfigPath returns the path to config.toml under UserConfigDir.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/clippy/config.toml", dir), nil
}

// ConfigDir returns the clippy config directory.
func ConfigDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/clippy", dir), nil
}
