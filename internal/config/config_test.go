package config

import (
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	const valid = `{"komga_url":"https://host/path","interval":"30m","anilist_user_id":5,"series":[{"komga_id":"a","anilist_id":1,"unit":"chapter"},{"komga_id":"b","anilist_id":2,"unit":"volume"}]}`
	if _, err := parse(strings.NewReader(valid)); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"https", "ftp"}, {"30m", "0s"}, {"5", "0"}, {`"a"`, `"b"`}, {`"a"`, `" "`}, {":1", ":2"}, {":1", ":0"}, {"chapter", "book"}, {"unit", "extra"}, {"}]}", "}]}{}"}} {
		if _, err := parse(strings.NewReader(strings.Replace(valid, pair[0], pair[1], 1))); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
}
