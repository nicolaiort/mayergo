package syncer

import "strconv"

type Book struct {
	ID, Title, Unit string
	Number          string
	Completed       bool
}
type Entry struct {
	ID                        int
	Status                    string
	Progress, ProgressVolumes int
}
type Media struct {
	Chapters, Volumes *int
	Entry             *Entry
}
type Decision struct {
	Action, Field string
	Old, New      int
	Reason        string
}

func Decide(books []Book, m Media, unit string, create bool) Decision {
	var e Entry
	if m.Entry != nil {
		e = *m.Entry
	}
	field, old, total := "progress", e.Progress, m.Chapters
	if unit == "volume" {
		field, old, total = "progressVolumes", e.ProgressVolumes, m.Volumes
	}
	d := Decision{"skip", field, old, old, "no consecutive progress"}
	if m.Entry != nil && e.Status != "CURRENT" {
		d.Reason = "not CURRENT"
		return d
	}
	if m.Entry == nil && !create {
		d.Reason = "creation disabled"
		return d
	}
	done := make(map[int]bool, len(books))
	for _, b := range books {
		n, err := strconv.ParseUint(b.Number, 10, 31)
		_, duplicate := done[int(n)]
		if err != nil || n == 0 || duplicate {
			d.Reason = "invalid or duplicate numbering"
			return d
		}
		done[int(n)] = b.Completed
	}
	for done[d.New+1] {
		d.New++
	}
	if d.New == old {
		return d
	}
	if total != nil && d.New > *total {
		d.Reason = "exceeds total; check mapping"
		return d
	}
	d.Action = "update"
	if m.Entry == nil {
		d.Action = "create"
	}
	d.Reason = "consecutive completed books"
	return d
}
