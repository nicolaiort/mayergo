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
	Revision                             int
	ID                                   int
	Komga, Title, Version, Unit, Problem string
}
type Source interface {
	Discover(context.Context) ([]SeriesInfo, error)
	Books(context.Context, string) ([]Book, error)
}
type Target interface {
	Viewer(context.Context) (int, error)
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
	Bind(int) error
	Reconcile(string, []SeriesInfo) error
	Enabled(SeriesInfo) (bool, error)
	Classify(SeriesInfo, []Book) error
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
		err = errors.Join(err, r.Store.Record(report))
		slog.Info("run summary", "apply", r.Apply, "checked", report.Checked, "changed", report.Changed, "proposed", report.Proposed, "skipped", report.Skipped, "cached", report.Cached, "failed", report.Failed)
	}()
	user, err := r.Target.Viewer(ctx)
	if err != nil {
		return err
	}
	if err := r.Store.Bind(user); err != nil {
		return err
	}
	series, err := r.Source.Discover(ctx)
	if err != nil {
		return err
	}
	if err := r.Store.Reconcile(r.Config.URL, series); err != nil {
		return err
	}
	counts := map[int]int{}
	for _, s := range series {
		if s.Unit != "off" {
			counts[s.ID]++
		}
	}
	for _, s := range series {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if s.Unit == "off" {
			continue
		}
		report.Checked++
		id := s.ID
		item := Item{Source: s.Komga, ID: id, Title: s.Title}
		log := slog.With("komga_id", s.Komga, "anilist_id", id, "unit", s.Unit, "apply", r.Apply)
		if counts[id] > 1 {
			report.Failed++
			item.Decision = Decision{Action: "error", Reason: "duplicate AniList ID"}
			report.Items = append(report.Items, item)
			log.Error("duplicate AniList ID")
			continue
		}
		if s.Version != "" {
			fingerprint := fmt.Sprintf("%q:%d:%d:%s:%t:%t:%s:%d", r.Config.URL, user, id, s.Unit, r.Config.Create, r.Apply, s.Version, s.Revision)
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
		decisions, err := r.series(ctx, s)
		changed := false
		for _, d := range decisions {
			item.Decision = d
			report.Items = append(report.Items, item)
			log.Info(d.Action, "field", d.Field, "old", d.Old, "new", d.New, "reason", d.Reason)
			changed = changed || d.Action != "skip"
		}
		if err != nil {
			report.Failed++
			item.Decision = Decision{Action: "error", Reason: err.Error()}
			report.Items = append(report.Items, item)
			log.Error("series failed", "error", err)
			if errors.Is(err, api.ErrUnauthorized) || ctx.Err() != nil {
				return err
			}
			continue
		}
		switch {
		case !changed:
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

func (r Runner) series(ctx context.Context, s SeriesInfo) ([]Decision, error) {
	books, err := r.Source.Books(ctx, s.Komga)
	if err != nil {
		return nil, err
	}
	if s.Unit != "mixed" && s.Unit != "auto" {
		d, err := r.syncUnit(ctx, s, s.Unit, books)
		if err != nil {
			return nil, err
		}
		return []Decision{d}, nil
	}
	if err := r.Store.Classify(s, books); err != nil {
		return nil, err
	}
	groups := map[string][]Book{}
	for _, book := range books {
		switch book.Unit {
		case "chapter", "volume":
			groups[book.Unit] = append(groups[book.Unit], book)
		case "off":
			continue
		default:
			if s.Unit == "auto" {
				return []Decision{{Action: "skip", Reason: "Auto could not identify every book. Choose Chapters, Volumes or Mixed in Series."}}, nil
			}
			return []Decision{{Action: "skip", Reason: "assign unclassified books in Series"}}, nil
		}
	}
	var decisions []Decision
	for _, unit := range []string{"chapter", "volume"} {
		if len(groups[unit]) == 0 {
			continue
		}
		d, err := r.syncUnit(ctx, s, unit, groups[unit])
		if err != nil {
			return decisions, err
		}
		decisions = append(decisions, d)
	}
	if len(decisions) == 0 {
		return []Decision{{Action: "skip", Reason: "no selected books"}}, nil
	}
	return decisions, nil
}

func (r Runner) syncUnit(ctx context.Context, s SeriesInfo, unit string, books []Book) (Decision, error) {
	id := s.ID
	for attempt := 0; ; attempt++ {
		m, err := r.Target.Media(ctx, id)
		if err != nil {
			return Decision{}, err
		}
		d := Decide(books, m, unit, r.Config.Create)
		if !r.Apply || d.Action == "skip" {
			return d, nil
		}
		// Recompute against fresh data immediately before writing.
		if attempt == 1 {
			ok, err := r.Store.Enabled(s)
			if err != nil {
				return Decision{}, err
			}
			if !ok {
				return Decision{Action: "skip", Reason: "settings changed"}, nil
			}
			return d, r.Target.Save(ctx, id, m.Entry, d)
		}
	}
}
