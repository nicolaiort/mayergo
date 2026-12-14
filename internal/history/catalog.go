package history

import (
	"errors"
	"mayergo/internal/syncer"
)

var ErrAccountMismatch = errors.New("AniList account mismatch")

// Bind claims an empty installation once, even with concurrent callbacks.
func (s *Store) Bind(id int) error {
	if _, err := s.db.Exec(`INSERT INTO owner VALUES(1,?) ON CONFLICT(singleton) DO NOTHING`, id); err != nil {
		return err
	}
	var owner int
	if err := s.db.QueryRow(`SELECT viewer FROM owner`).Scan(&owner); err != nil {
		return err
	}
	if id != owner {
		return ErrAccountMismatch
	}
	return nil
}

// Reconcile publishes only complete scans. Settings belong to a specific
// Komga instance, series and AniList target, never to the title alone.
func (s *Store) Reconcile(instance string, series []syncer.SeriesInfo) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(`UPDATE series SET present=0`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO series(source,instance,target,title,problem,present,unit) VALUES(?,?,?,?,?,1,?)
 ON CONFLICT(source) DO UPDATE SET
 unit=CASE WHEN instance=excluded.instance AND target=excluded.target AND excluded.problem='' THEN unit ELSE 'off' END,
 instance=excluded.instance,target=excluded.target,title=excluded.title,problem=excluded.problem,present=1
 RETURNING unit,revision`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for i := range series {
		row := &series[i]
		initial := "auto"
		if row.ID <= 0 || row.Problem != "" {
			initial = "off"
		}
		if err = stmt.QueryRow(row.Komga, instance, row.ID, row.Title, row.Problem, initial).Scan(&row.Unit, &row.Revision); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`DELETE FROM series WHERE present=0 AND unit!='off';
 DELETE FROM mixed_books WHERE source NOT IN (SELECT source FROM series WHERE unit='mixed');
 DELETE FROM cache WHERE source NOT IN (SELECT source FROM series WHERE unit!='off')`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Catalog() ([]syncer.SeriesInfo, error) {
	rows, err := s.db.Query(`SELECT source,target,title,unit,problem FROM series WHERE present=1 ORDER BY title COLLATE NOCASE,source`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var series []syncer.SeriesInfo
	for rows.Next() {
		var item syncer.SeriesInfo
		if err := rows.Scan(&item.Komga, &item.ID, &item.Title, &item.Unit, &item.Problem); err != nil {
			return nil, err
		}
		series = append(series, item)
	}
	return series, rows.Err()
}

func (s *Store) SetUnit(source string, target int, unit string) error {
	if target <= 0 || unit != "auto" && unit != "off" && unit != "chapter" && unit != "volume" && unit != "mixed" {
		return errors.New("invalid series setting")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`UPDATE series SET unit=?,revision=revision+1 WHERE source=? AND target=? AND problem='' AND present=1`, unit, source, target)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("unknown or changed series")
	}
	if _, err = tx.Exec(`DELETE FROM cache WHERE source=?`, source); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Enabled(item syncer.SeriesInfo) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM series WHERE source=? AND target=? AND unit=? AND unit!='off' AND problem='' AND revision=?)`, item.Komga, item.ID, item.Unit, item.Revision).Scan(&ok)
	return ok, err
}
