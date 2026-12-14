package history_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"mayergo/internal/history"
	"mayergo/internal/syncer"
)

type service struct {
	books         []syncer.Book
	fields        []string
	calls, writes int
	version       string
	fail          bool
}

func (s *service) Discover(context.Context) ([]syncer.SeriesInfo, error) {
	return []syncer.SeriesInfo{{Komga: "s", ID: 1, Version: s.version}}, nil
}
func (s *service) Books(context.Context, string) ([]syncer.Book, error) {
	s.calls++
	if s.fail {
		return nil, errors.New("offline")
	}
	if s.books != nil {
		return append([]syncer.Book(nil), s.books...), nil
	}
	return []syncer.Book{{Number: "1", Completed: true}}, nil
}
func (s *service) Viewer(context.Context) (int, error) { return 7, nil }
func (s *service) Media(context.Context, int) (syncer.Media, error) {
	return syncer.Media{Entry: &syncer.Entry{Status: "CURRENT"}}, nil
}
func (s *service) Save(_ context.Context, _ int, _ *syncer.Entry, d syncer.Decision) error {
	s.writes++
	s.fields = append(s.fields, d.Field)
	return nil
}

func TestAutoMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE series(source TEXT PRIMARY KEY,instance TEXT,target INTEGER,title TEXT,problem TEXT,present INTEGER,revision INTEGER,unit TEXT CHECK(unit IN ('off','chapter','volume','mixed')));
	INSERT INTO series VALUES('existing','',2,'Example','',1,3,'off')`)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	store, err := history.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	rows := []syncer.SeriesInfo{{Komga: "existing", ID: 2}, {Komga: "new", ID: 1}}
	if err := store.Reconcile("", rows); err != nil {
		t.Fatal(err)
	}
	if rows[0].Unit != "off" || rows[0].Revision != 3 || rows[1].Unit != "auto" {
		t.Fatal(rows)
	}
	if err := store.SetUnit("existing", 2, "auto"); err != nil {
		t.Fatal(err)
	}
}

func TestAuto(t *testing.T) {
	store, err := history.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	api := &service{books: []syncer.Book{{Title: "Chapter 1", Number: "1", Completed: true}, {Title: "Band 2", Number: "1", Completed: true}}}
	runner := syncer.Runner{Source: api, Target: api, Store: store, Apply: true}
	if err := runner.Run(t.Context()); err != nil || api.writes != 0 {
		t.Fatal(err, api.fields)
	}
	api.books[1].Title = "Band 1"
	if err := runner.Run(t.Context()); err != nil || api.writes != 2 || api.fields[0] != "progress" || api.fields[1] != "progressVolumes" {
		t.Fatal(err, api.fields)
	}
}

func TestMixed(t *testing.T) {
	store, err := history.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	api := &service{version: "a", books: []syncer.Book{
		{ID: "c", Title: "Chapter 1", Number: "1", Completed: true},
		{ID: "v", Title: "Vol. 1", Number: "1", Completed: true},
		{ID: "x", Title: "Extra", Number: "1", Completed: true},
	}}
	runner := syncer.Runner{Source: api, Target: api, Store: store, Apply: true}
	run := func() {
		t.Helper()
		if err := runner.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if err := store.SetUnit("s", 1, "mixed"); err != nil {
		t.Fatal(err)
	}
	run()
	if api.writes != 0 {
		t.Fatal("ambiguous book allowed a write")
	}
	if err := store.SetBooks("s", 1, map[string]string{"x": "off"}); err != nil {
		t.Fatal(err)
	}
	run()
	run()
	if api.writes != 2 || api.fields[0] != "progress" || api.fields[1] != "progressVolumes" {
		t.Fatal(api.fields)
	}
	if err := store.Reconcile("", []syncer.SeriesInfo{{Komga: "s", ID: 2}}); err != nil {
		t.Fatal(err)
	}
	catalog, err := store.Catalog()
	if err != nil || len(catalog) != 1 || catalog[0].Unit != "off" {
		t.Fatal(catalog, err)
	}
	if store.SetUnit("s", 1, "mixed") == nil {
		t.Fatal("accepted stale mapping")
	}
}

func TestIncremental(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.db")
	api := &service{version: "a"}
	runner := syncer.Runner{Source: api, Target: api}
	run := func(calls int) {
		t.Helper()
		store, err := history.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = store.Close() }()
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
	api.calls = 0
	store, err := history.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetUnit("s", 1, "chapter"); err != nil {
		t.Fatal(err)
	}
	if err := store.Bind(8); err == nil {
		t.Fatal("owner changed after restart")
	}
	_ = store.Close()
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
