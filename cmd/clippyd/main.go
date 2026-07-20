package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/speler29/clippy/internal/api"
	"github.com/speler29/clippy/internal/auth"
	"github.com/speler29/clippy/internal/config"
	"github.com/speler29/clippy/internal/server"
	"github.com/speler29/clippy/internal/slots"
	"github.com/speler29/clippy/internal/storage"
)

var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "--version":
			fmt.Printf("clippyd %s (commit %s, built %s)\n", version, commit, buildDate)
			return
		case "token":
			if err := cmdToken(os.Args[2:]); err != nil {
				fatal(err)
			}
			return
		case "prune":
			if err := cmdPrune(); err != nil {
				fatal(err)
			}
			return
		case "backup":
			if err := cmdBackup(os.Args[2:]); err != nil {
				fatal(err)
			}
			return
		case "serve", "run":
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		}
	}
	if err := cmdServe(); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}

func openStore() (*storage.Store, config.ServerConfig, error) {
	cfg := config.LoadServer()
	store, err := storage.Open(cfg.DataDir)
	return store, cfg, err
}

func cmdServe() error {
	cfg := config.LoadServer()
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)}))

	store, err := storage.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()

	am := auth.NewManager(store.DB)
	ss := slots.NewService(store)
	apiSrv := api.New(cfg, am, ss, log)

	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.RequestTimeout,
		WriteTimeout:      cfg.RequestTimeout,
		IdleTimeout:       60 * time.Second,
	}

	// periodic prune
	if cfg.PruneInterval > 0 {
		go func() {
			t := time.NewTicker(cfg.PruneInterval)
			defer t.Stop()
			for range t.C {
				n, err := ss.PruneExpired(context.Background())
				if err != nil {
					log.Error("prune", "err", err)
				} else if n > 0 {
					log.Info("pruned expired slots", "count", n)
				}
			}
		}()
	}

	go func() {
		log.Info("clippyd listening", "addr", cfg.ListenAddr, "version", version)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpSrv.Shutdown(ctx)
}

func cmdToken(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: clippyd token create|list|revoke")
	}
	store, _, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	am := auth.NewManager(store.DB)
	ctx := context.Background()

	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("token create", flag.ContinueOnError)
		name := fs.String("name", "device", "device name")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		dev, tok, err := am.Create(ctx, *name)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Created device %s (%s)\n", dev.Name, dev.ID)
		fmt.Fprintf(os.Stderr, "Token (shown once):\n")
		fmt.Println(tok)
		return nil
	case "list":
		devs, err := am.List(ctx)
		if err != nil {
			return err
		}
		for _, d := range devs {
			fmt.Println(auth.FormatDevice(d))
		}
		return nil
	case "revoke":
		if len(args) < 2 {
			return fmt.Errorf("usage: clippyd token revoke <device-id>")
		}
		if err := am.Revoke(ctx, args[1]); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Revoked %s\n", args[1])
		return nil
	default:
		return fmt.Errorf("unknown token command: %s", args[0])
	}
}

func cmdPrune() error {
	store, _, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	ss := slots.NewService(store)
	n, err := ss.PruneExpired(context.Background())
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Pruned %d expired slots\n", n)
	return nil
}

func cmdBackup(args []string) error {
	if len(args) > 0 && args[0] == "verify" {
		if len(args) < 2 {
			return fmt.Errorf("usage: clippyd backup verify <file>")
		}
		return server.VerifyBackup(args[1])
	}

	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	out := fs.String("output", "", "output tar path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store, cfg, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	ss := slots.NewService(store)

	path := *out
	if path == "" {
		path = filepath.Join(cfg.DataDir, "backups",
			fmt.Sprintf("clippy-%s.tar", time.Now().UTC().Format("20060102-150405")))
	}
	if err := server.Backup(context.Background(), store, ss, path); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Backup written to %s\n", path)
	if err := server.VerifyBackup(path); err != nil {
		return fmt.Errorf("verify after backup failed: %w", err)
	}
	fmt.Fprintln(os.Stderr, "Backup verified OK")
	return nil
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
