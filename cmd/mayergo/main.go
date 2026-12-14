package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"mayergo/internal/anilist"
	"mayergo/internal/config"
	"mayergo/internal/dashboard"
	"mayergo/internal/history"
	"mayergo/internal/komga"
	"mayergo/internal/syncer"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && ctx.Err() == nil {
		slog.Error("mayergo", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	usage := errors.New("usage: mayergo sync|serve [--full]")
	if len(args) == 0 || args[0] != "sync" && args[0] != "serve" {
		return usage
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	full := flags.Bool("full", false, "ignore cached series")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil || flags.NArg() != 0 {
		return usage
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	time.Local = cfg.Location
	key, err := config.Secret("KOMGA_API_KEY")
	if err != nil {
		return err
	}
	dir, legacyID, err := dataDirectory("data")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	store, err := history.Open(filepath.Join(dir, "history.db"))
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	if legacyID > 0 {
		if err := store.Bind(legacyID); err != nil {
			return err
		}
	}
	runner := syncer.Runner{Config: cfg, Apply: cfg.Apply, Full: *full, Store: store, Source: komga.New(cfg.URL, key)}
	var running, manual atomic.Bool
	wake := make(chan struct{}, 1)
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	pathToken := filepath.Join(dir, "anilist.token")
	var token string
	var stopped = make(chan error, 1)
	if os.Getenv("ANILIST_TOKEN") != "" || os.Getenv("ANILIST_TOKEN_FILE") != "" {
		token, err = config.Secret("ANILIST_TOKEN")
		if err != nil {
			return err
		}
	} else {
		data, err := os.ReadFile(pathToken)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		token = string(data)
		if args[0] == "serve" {
			secret, err := config.Secret("ANILIST_CLIENT_SECRET")
			if err != nil {
				return err
			}
			addr, publicURL, err := dashboardAddress()
			if err != nil {
				return err
			}
			oauth, err := dashboard.OAuthConfig(publicURL, os.Getenv("ANILIST_CLIENT_ID"), secret)
			if err != nil {
				return err
			}
			web := dashboard.Server{OAuth: oauth, Recent: store.Recent, Library: store, Notify: notify, Apply: cfg.Apply, Interval: cfg.Interval}
			web.Running = func() bool { return running.Load() || manual.Load() }
			web.SyncNow = func() {
				if manual.CompareAndSwap(false, true) {
					notify()
				}
			}
			web.Connect = func(ctx context.Context, value string) error {
				id, err := anilist.New(value).Viewer(ctx)
				if err != nil {
					return err
				}
				if err := store.Bind(id); err != nil {
					if errors.Is(err, history.ErrAccountMismatch) {
						return dashboard.ErrWrongOwner
					}
					slog.Warn("AniList owner binding failed", "reason", "database", "error", err)
					return dashboard.ErrOwnerStorage
				}
				if err := saveToken(pathToken, value); err != nil {
					return dashboard.ErrTokenStorage
				}
				notify()
				return nil
			}
			listener, err := net.Listen("tcp", addr)
			if err != nil {
				return err
			}
			server := http.Server{Handler: web.Handler(), ReadTimeout: 10 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second}
			defer func() { _ = server.Close() }()
			slog.Info("dashboard ready", "address", addr)
			go func() { stopped <- server.Serve(listener) }()
		} else if token == "" {
			return errors.New("sign in via serve first or configure ANILIST_TOKEN or ANILIST_TOKEN_FILE")
		}
	}
	if token != "" {
		runner.Target = anilist.New(token)
	}
	for ctx.Err() == nil {
		if runner.Target != nil {
			running.Store(true)
			runner.Full = manual.Swap(false) || *full
			err = runner.Run(ctx)
			running.Store(false)
			if args[0] == "sync" {
				return err
			}
			if err != nil && ctx.Err() == nil {
				slog.Error("run failed", "error", err)
			}
		}
		select {
		case err := <-stopped:
			return err
		case <-wake:
			data, err := os.ReadFile(pathToken)
			if err != nil {
				return err
			}
			runner.Target = anilist.New(string(data))
		case <-ctx.Done():
			return nil
		case <-time.After(cfg.Interval):
		}
	}
	return nil
}

// Reuse a single existing account's history, token and owner on upgrade.
func dataDirectory(root string) (string, int, error) {
	paths, err := filepath.Glob(filepath.Join(root, "*", "history.db"))
	if err != nil {
		return "", 0, err
	}
	dir := root
	var owner int
	for _, path := range paths {
		id, err := strconv.Atoi(filepath.Base(filepath.Dir(path)))
		if err != nil || id <= 0 {
			continue
		}
		if owner != 0 {
			return "", 0, errors.New("multiple legacy accounts: use one data volume per account")
		}
		dir, owner = filepath.Dir(path), id
	}
	return dir, owner, nil
}

func saveToken(path, value string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".token-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.WriteString(value)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func dashboardAddress() (string, string, error) {
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", "", err
	}
	if override := os.Getenv("PORT"); override != "" {
		port = override
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", "", errors.New("dashboard port must be between 1 and 65535")
	}
	base := os.Getenv("PUBLIC_URL")
	if base == "" {
		base = "http://localhost:" + port
	}
	return net.JoinHostPort(host, port), base, nil
}
