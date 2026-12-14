package syncer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"mayergo/internal/api"
	"mayergo/internal/config"
)

type Source interface {
	MangaID(context.Context, string) (int, error)
	Books(context.Context, string) ([]Book, error)
}
type Target interface {
	Verify(context.Context, int) error
	Media(context.Context, int) (Media, error)
	Save(context.Context, int, *Entry, Decision) error
}
type Runner struct {
	Source Source
	Target Target
	Config config.Config
	Apply  bool
}

func (r Runner) Run(ctx context.Context) error {
	var checked, changed, skipped, failed, proposed int
	defer func() {
		slog.Info("run summary", "apply", r.Apply, "checked", checked, "changed", changed, "proposed", proposed, "skipped", skipped, "failed", failed)
	}()
	if err := r.Target.Verify(ctx, r.Config.User); err != nil {
		return err
	}
	// Resolve all links first so neither side of a duplicate can write.
	ids := make(map[string]int)
	counts := make(map[int]int)
	for _, s := range r.Config.Series {
		id, err := r.Source.MangaID(ctx, s.Komga)
		if err != nil {
			checked++
			failed++
			slog.Error("mapping failed", "komga_id", s.Komga, "error", err)
			if errors.Is(err, api.Unauthorized) || ctx.Err() != nil {
				return err
			}
			continue
		}
		ids[s.Komga] = id
		counts[id]++
	}
	for _, s := range r.Config.Series {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		id, ok := ids[s.Komga]
		if !ok {
			continue
		}
		checked++
		log := slog.With("komga_id", s.Komga, "anilist_id", id, "unit", s.Unit, "apply", r.Apply)
		if counts[id] > 1 || s.ExpectedID != nil && *s.ExpectedID != id {
			failed++
			log.Error("duplicate or unexpected AniList ID")
			continue
		}
		d, err := r.series(ctx, s, id)
		if err != nil {
			failed++
			log.Error("series failed", "error", err)
			if errors.Is(err, api.Unauthorized) || ctx.Err() != nil {
				return err
			}
			continue
		}
		log.Info(d.Action, "field", d.Field, "old", d.Old, "new", d.New, "reason", d.Reason)
		switch {
		case d.Action == "skip":
			skipped++
		case r.Apply:
			changed++
		default:
			proposed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d series failed", failed)
	}
	return nil
}

func (r Runner) series(ctx context.Context, s config.Series, id int) (Decision, error) {
	books, err := r.Source.Books(ctx, s.Komga)
	if err != nil {
		return Decision{}, err
	}
	for attempt := 0; ; attempt++ {
		m, err := r.Target.Media(ctx, id)
		if err != nil {
			return Decision{}, err
		}
		d := Decide(books, m, s.Unit, r.Config.Create)
		if !r.Apply || d.Action == "skip" {
			return d, nil
		}
		// Recompute against fresh data immediately before writing.
		if attempt == 1 {
			return d, r.Target.Save(ctx, id, m.Entry, d)
		}
	}
}
