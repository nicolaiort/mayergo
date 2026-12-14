package syncer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"mayergo/internal/api"
	"mayergo/internal/config"
)

type SeriesInfo struct {
	ID             int
	Title, Version string
}
type Source interface {
	Series(context.Context, string) (SeriesInfo, error)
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
	Full   bool
	Store  History
}

type History interface {
	Fresh(string, string) (bool, error)
	Record(Report) error
}
type Report struct {
	Started                                             time.Time
	Duration                                            time.Duration
	Apply                                               bool
	Checked, Changed, Skipped, Failed, Proposed, Cached int
	Error                                               string
	Items                                               []Item
}
type Item struct {
	Source, Title string
	ID            int
	Decision
	Version string `json:"-"`
}

func (r Runner) Run(ctx context.Context) (err error) {
	report := Report{Started: time.Now().UTC(), Apply: r.Apply}
	defer func() {
		report.Duration = time.Since(report.Started).Round(time.Millisecond)
		if err != nil {
			report.Error = err.Error()
		}
		if r.Store != nil {
			err = errors.Join(err, r.Store.Record(report))
		}
		slog.Info("run summary", "apply", r.Apply, "checked", report.Checked, "changed", report.Changed, "proposed", report.Proposed, "skipped", report.Skipped, "cached", report.Cached, "failed", report.Failed)
	}()
	if err := r.Target.Verify(ctx, r.Config.User); err != nil {
		return err
	}
	// Resolve all links first so neither side of a duplicate can write.
	infos := make(map[string]SeriesInfo)
	counts := make(map[int]int)
	for _, s := range r.Config.Series {
		info, err := r.Source.Series(ctx, s.Komga)
		if err != nil {
			report.Checked++
			report.Failed++
			report.Items = append(report.Items, Item{Source: s.Komga, Decision: Decision{Action: "error", Reason: err.Error()}})
			slog.Error("mapping failed", "komga_id", s.Komga, "error", err)
			if errors.Is(err, api.Unauthorized) || ctx.Err() != nil {
				return err
			}
			continue
		}
		infos[s.Komga] = info
		counts[info.ID]++
	}
	for _, s := range r.Config.Series {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		info, ok := infos[s.Komga]
		if !ok {
			continue
		}
		report.Checked++
		id := info.ID
		item := Item{Source: s.Komga, ID: id, Title: info.Title}
		log := slog.With("komga_id", s.Komga, "anilist_id", id, "unit", s.Unit, "apply", r.Apply)
		if counts[id] > 1 || s.ExpectedID != nil && *s.ExpectedID != id {
			report.Failed++
			item.Decision = Decision{Action: "error", Reason: "duplicate or unexpected AniList ID"}
			report.Items = append(report.Items, item)
			log.Error("duplicate or unexpected AniList ID")
			continue
		}
		if r.Store != nil && info.Version != "" {
			fingerprint := fmt.Sprintf("%q:%d:%d:%s:%t:%t:%s", r.Config.URL, r.Config.User, id, s.Unit, r.Config.Create, r.Apply, info.Version)
			item.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(fingerprint)))
			if !r.Full {
				fresh, err := r.Store.Fresh(s.Komga, item.Version)
				if err != nil {
					return err
				}
				if fresh {
					report.Cached++
					continue
				}
			}
		}
		d, err := r.series(ctx, s, id)
		if err != nil {
			report.Failed++
			item.Decision = Decision{Action: "error", Reason: err.Error()}
			report.Items = append(report.Items, item)
			log.Error("series failed", "error", err)
			if errors.Is(err, api.Unauthorized) || ctx.Err() != nil {
				return err
			}
			continue
		}
		item.Decision = d
		report.Items = append(report.Items, item)
		log.Info(d.Action, "field", d.Field, "old", d.Old, "new", d.New, "reason", d.Reason)
		switch {
		case d.Action == "skip":
			report.Skipped++
		case r.Apply:
			report.Changed++
		default:
			report.Proposed++
		}
	}
	if report.Failed > 0 {
		return fmt.Errorf("%d series failed", report.Failed)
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
