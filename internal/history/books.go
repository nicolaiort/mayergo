package history

import (
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"mayergo/internal/syncer"
)

// Only infer a unit from an explicit label and a matching metadata number.
var label = regexp.MustCompile(`(?i)^(chapter|ch|kapitel|volume|vol|band)\.?\s*#?([0-9]+)(?:$|\s*[:–—]\s*.+)$`)

func inferUnit(b syncer.Book) string {
	match := label.FindStringSubmatch(strings.TrimSpace(b.Title))
	if match == nil {
		return ""
	}
	n, err := strconv.ParseUint(b.Number, 10, 31)
	if err != nil || n == 0 {
		return ""
	}
	titleN, err := strconv.ParseUint(match[2], 10, 31)
	if err != nil || titleN != n {
		return ""
	}
	switch strings.ToLower(match[1]) {
	case "volume", "vol", "band":
		return "volume"
	default:
		return "chapter"
	}
}

// Classify keeps manual assignments only while the book metadata is unchanged.
func (s *Store) Classify(series syncer.SeriesInfo, books []syncer.Book) error {
	if series.Unit == "auto" {
		for i := range books {
			books[i].Unit = inferUnit(books[i])
		}
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`SELECT book,title,number,unit FROM mixed_books WHERE source=?`, series.Komga)
	if err != nil {
		return err
	}
	previous, err := readBooks(rows)
	if err != nil {
		return err
	}
	byID := map[string]syncer.Book{}
	for _, b := range previous {
		byID[b.ID] = b
	}
	if _, err = tx.Exec(`DELETE FROM mixed_books WHERE source=?`, series.Komga); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO mixed_books(source,book,title,number,unit) VALUES(?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for i := range books {
		b := &books[i]
		if b.ID == "" {
			return errors.New("missing Komga book ID")
		}
		b.Unit = inferUnit(*b)
		if old, ok := byID[b.ID]; ok && old.Number == b.Number && old.Title == b.Title && old.Unit != "" {
			b.Unit = old.Unit
		}
		if _, err = stmt.Exec(series.Komga, b.ID, b.Title, b.Number, b.Unit); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Books(source string) ([]syncer.Book, error) {
	rows, err := s.db.Query(`SELECT book,title,number,unit FROM mixed_books WHERE source=? ORDER BY unit!='',CAST(number AS INTEGER),title`, source)
	if err != nil {
		return nil, err
	}
	return readBooks(rows)
}

func readBooks(rows *sql.Rows) ([]syncer.Book, error) {
	defer func() { _ = rows.Close() }()
	var books []syncer.Book
	for rows.Next() {
		var b syncer.Book
		if err := rows.Scan(&b.ID, &b.Title, &b.Number, &b.Unit); err != nil {
			return nil, err
		}
		books = append(books, b)
	}
	return books, rows.Err()
}

func (s *Store) SetBooks(source string, target int, units map[string]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`UPDATE series SET revision=revision+1 WHERE source=? AND target=? AND unit='mixed'`, source, target)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("series changed")
	}
	for id, unit := range units {
		if unit != "" && unit != "chapter" && unit != "volume" && unit != "off" {
			return errors.New("unknown book unit")
		}
		res, err = tx.Exec(`UPDATE mixed_books SET unit=? WHERE source=? AND book=?`, unit, source, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("book changed")
		}
	}
	return tx.Commit()
}
