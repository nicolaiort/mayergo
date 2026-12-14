package history

import (
	"database/sql"
	"encoding/json"
	"time"

	"mayergo/internal/syncer"
	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS runs(id INTEGER PRIMARY KEY, report BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS owner(singleton INTEGER PRIMARY KEY CHECK(singleton=1), viewer INTEGER NOT NULL CHECK(viewer>0));
 CREATE TABLE IF NOT EXISTS mixed_books(
   source TEXT NOT NULL, book TEXT NOT NULL, title TEXT NOT NULL, number TEXT NOT NULL,
   unit TEXT NOT NULL DEFAULT '', PRIMARY KEY(source,book));
 CREATE TABLE IF NOT EXISTS cache(source TEXT PRIMARY KEY, version TEXT NOT NULL, checked INTEGER NOT NULL);`)
	if err == nil {
		err = migrateSeries(db)
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

// SQLite requires a table rebuild to extend the unit CHECK constraint.
func migrateSeries(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version >= 1 {
		return nil
	}
	var legacy bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='series')`).Scan(&legacy); err != nil {
		return err
	}
	if legacy {
		if _, err := tx.Exec(`ALTER TABLE series RENAME TO series_legacy`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`CREATE TABLE series(
   source TEXT PRIMARY KEY, instance TEXT NOT NULL, target INTEGER NOT NULL,
   title TEXT NOT NULL, problem TEXT NOT NULL, present INTEGER NOT NULL,
   revision INTEGER NOT NULL DEFAULT 0,
   unit TEXT NOT NULL DEFAULT 'auto' CHECK(unit IN ('auto','off','chapter','volume','mixed')))`); err != nil {
		return err
	}
	if legacy {
		if _, err := tx.Exec(`INSERT INTO series SELECT source,instance,target,title,problem,present,revision,unit FROM series_legacy;
 DROP TABLE series_legacy`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`PRAGMA user_version=1`); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Fresh(source, version string) (bool, error) {
	var hit bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM cache WHERE source=? AND version=? AND checked>?)`, source, version, time.Now().Add(-24*time.Hour).Unix()).Scan(&hit)
	return hit, err
}

func (s *Store) Record(r syncer.Report) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(`INSERT INTO runs(report) VALUES (?)`, data); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM runs WHERE id <= (SELECT max(id)-100 FROM runs)`); err != nil {
		return err
	}
	for _, item := range r.Items {
		if item.Action == "error" || item.Version == "" {
			_, err = tx.Exec(`DELETE FROM cache WHERE source=?`, item.Source)
		} else {
			_, err = tx.Exec(`INSERT OR REPLACE INTO cache VALUES(?,?,?)`, item.Source, item.Version, r.Started.Unix())
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Recent() ([]syncer.Report, error) {
	rows, err := s.db.Query(`SELECT report FROM runs ORDER BY id DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var reports []syncer.Report
	for rows.Next() {
		var data []byte
		var report syncer.Report
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &report); err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, rows.Err()
}
