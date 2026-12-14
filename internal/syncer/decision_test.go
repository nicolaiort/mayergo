package syncer

import "testing"

func TestDecide(t *testing.T) {
	current := func(n int) *Entry { return &Entry{ID: 1, Status: "CURRENT", Progress: n} }
	zero := 0
	for _, c := range []struct {
		name, numbers, unit string
		entry               *Entry
		create              bool
		total               *int
		action, field       string
		old, next           int
	}{
		{"unfinished", "124", "chapter", current(0), false, nil, "update", "progress", 0, 2},
		{"missing history", "67", "chapter", current(5), false, nil, "update", "progress", 5, 7},
		{"ahead", "123", "chapter", current(5), false, nil, "skip", "progress", 5, 5},
		{"volumes", "12", "volume", &Entry{1, "CURRENT", 9, 1}, false, nil, "update", "progressVolumes", 1, 2},
		{"decimal", "1d", "chapter", current(0), false, nil, "skip", "progress", 0, 0},
		{"missing", "1", "chapter", nil, false, nil, "skip", "progress", 0, 0},
		{"paused", "12345678", "chapter", &Entry{1, "PAUSED", 4, 0}, true, nil, "skip", "progress", 4, 4},
		{"duplicate", "11", "chapter", current(0), false, nil, "skip", "progress", 0, 0},
		{"limit", "1", "chapter", current(0), false, &zero, "skip", "progress", 0, 1},
		{"create", "13", "chapter", nil, true, nil, "create", "progress", 0, 1},
		{"gap", "2", "chapter", nil, true, nil, "skip", "progress", 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var books []Book
			for _, n := range c.numbers {
				s := string(n)
				if s == "d" {
					s = "1.5"
				}
				books = append(books, Book{Number: s, Completed: true})
			}
			if c.name == "unfinished" {
				books = append(books, Book{Number: "3"})
			}
			d := Decide(books, Media{Entry: c.entry, Chapters: c.total}, c.unit, c.create)
			if d.Action != c.action || d.Field != c.field || d.Old != c.old || d.New != c.next || d.Reason == "" {
				t.Errorf("unexpected %+v", d)
			}
		})
	}
}
