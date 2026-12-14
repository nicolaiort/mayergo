package history_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"mayergo/internal/config"
	"mayergo/internal/history"
	"mayergo/internal/syncer"
)

type service struct {
	calls, writes int
	version       string
	fail          bool
}

func (s *service) Series(context.Context, string) (syncer.SeriesInfo, error) {
	return syncer.SeriesInfo{ID: 1, Version: s.version}, nil
}
func (s *service) Books(context.Context, string) ([]syncer.Book, error) {
	s.calls++
	if s.fail {
		return nil, errors.New("offline")
	}
	return []syncer.Book{{Number: "1", Completed: true}}, nil
}
func (s *service) Verify(context.Context, int) error { return nil }
func (s *service) Media(context.Context, int) (syncer.Media, error) {
	return syncer.Media{Entry: &syncer.Entry{Status: "CURRENT"}}, nil
}
func (s *service) Save(context.Context, int, *syncer.Entry, syncer.Decision) error {
	s.writes++
	return nil
}

func TestIncremental(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.db")
	api := &service{version: "a"}
	runner := syncer.Runner{Source: api, Target: api, Config: config.Config{Series: []config.Series{{Komga: "s", Unit: "chapter"}}}}
	run := func(calls int) {
		t.Helper()
		store, err := history.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		runner.Store = store
		if err := runner.Run(t.Context()); (err != nil) != api.fail || api.calls != calls {
			t.Fatalf("calls=%d err=%v", api.calls, err)
		}
		reports, err := store.Recent()
		if err != nil || len(reports) == 0 || reports[0].Failed > 0 != api.fail {
			t.Fatal(reports, err)
		}
	}
	run(1)
	run(1)
	runner.Apply = true
	run(2)
	run(2)
	if api.writes != 1 {
		t.Fatal(api.writes)
	}
	api.version = "b"
	api.fail = true
	run(3)
	api.fail = false
	run(4)
	runner.Full = true
	run(5)
}
