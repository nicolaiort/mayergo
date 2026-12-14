package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mayergo/internal/anilist"
	"mayergo/internal/config"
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
	usage := errors.New("usage: mayergo sync|serve [--config config.json] [--apply]")
	if len(args) == 0 || args[0] != "sync" && args[0] != "serve" {
		return usage
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	apply := flags.Bool("apply", false, "write progress to AniList")
	path := flags.String("config", "config.json", "configuration file")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil || flags.NArg() != 0 {
		return usage
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	key, err := config.Secret("KOMGA_API_KEY_FILE")
	if err != nil {
		return err
	}
	token, err := config.Secret("ANILIST_TOKEN_FILE")
	if err != nil {
		return err
	}
	runner := syncer.Runner{Config: cfg, Apply: *apply, Source: komga.New(cfg.URL, key), Target: anilist.New(token)}
	for ctx.Err() == nil {
		err = runner.Run(ctx)
		if args[0] == "sync" {
			return err
		}
		if err != nil && ctx.Err() == nil {
			slog.Error("run failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(cfg.Interval):
		}
	}
	return nil
}
