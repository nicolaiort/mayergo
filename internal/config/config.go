package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
)

type Series struct {
	Komga      string `json:"komga_id"`
	ExpectedID *int   `json:"anilist_id"`
	Unit       string `json:"unit"`
}
type Config struct {
	URL      string        `json:"komga_url"`
	User     int           `json:"anilist_user_id"`
	Interval time.Duration `json:"-"`
	Create   bool          `json:"create_missing"`
	Series   []Series      `json:"series"`
}

func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	return parse(f)
}

func parse(r io.Reader) (Config, error) {
	var raw struct {
		Config
		Duration string `json:"interval"`
	}
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if dec.Decode(&raw) != nil || dec.Decode(new(any)) != io.EOF {
		return Config{}, errors.New("invalid config JSON or unknown field")
	}
	c := raw.Config
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(c.URL, "?#") || (u.Scheme != "https" && u.Scheme != "http") {
		return Config{}, errors.New("invalid komga_url")
	}
	c.Interval, err = time.ParseDuration(raw.Duration)
	if err != nil || c.Interval <= 0 || c.User <= 0 || len(c.Series) == 0 {
		return Config{}, errors.New("positive interval, user ID and series required")
	}
	sources, targets := map[string]bool{}, map[int]bool{}
	for i, s := range c.Series {
		if s.Komga == "" || strings.TrimSpace(s.Komga) != s.Komga || s.Komga == "." || s.Komga == ".." || sources[s.Komga] || (s.Unit != "chapter" && s.Unit != "volume") {
			return Config{}, fmt.Errorf("invalid or duplicate mapping at series[%d]", i)
		}
		sources[s.Komga] = true
		if id := s.ExpectedID; id != nil {
			if *id <= 0 || *id > 2147483647 || targets[*id] {
				return Config{}, fmt.Errorf("invalid or duplicate anilist_id at series[%d]", i)
			}
			targets[*id] = true
		}
	}
	return c, nil
}

func Secret(env string) (string, error) {
	s := os.Getenv(env)
	if s == "" {
		b, err := os.ReadFile(os.Getenv(env + "_FILE"))
		if err != nil {
			return "", fmt.Errorf("set %s or check %s_FILE", env, env)
		}
		s = string(b)
	}
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return "", fmt.Errorf("invalid secret for %s", env)
	}
	return s, nil
}
