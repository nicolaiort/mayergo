package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	URL      string
	Interval time.Duration
	Create   bool
	Apply    bool
}

func Load() (Config, error) {
	c := Config{URL: strings.TrimRight(os.Getenv("KOMGA_URL"), "/"), Interval: 30 * time.Minute}
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(c.URL, "?#") || (u.Scheme != "https" && u.Scheme != "http") {
		return Config{}, errors.New("invalid KOMGA_URL")
	}
	if v := os.Getenv("SYNC_INTERVAL"); v != "" {
		c.Interval, err = time.ParseDuration(v)
		if err != nil || c.Interval <= 0 {
			return Config{}, errors.New("invalid SYNC_INTERVAL")
		}
	}
	if v := os.Getenv("SYNC_CREATE_MISSING"); v != "" {
		c.Create, err = strconv.ParseBool(v)
		if err != nil {
			return Config{}, errors.New("invalid SYNC_CREATE_MISSING")
		}
	}
	if v := os.Getenv("SYNC_APPLY"); v != "" {
		c.Apply, err = strconv.ParseBool(v)
		if err != nil {
			return Config{}, errors.New("invalid SYNC_APPLY")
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
