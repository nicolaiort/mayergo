package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mayergo/internal/history"
	"mayergo/internal/syncer"
)

func TestLogin(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"access_token":%q}`, r.FormValue("code"))
	}))
	defer provider.Close()
	cfg, err := OAuthConfig("https://example.org", "1", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Endpoint.TokenURL = provider.URL
	s := Server{OAuth: cfg, Running: func() bool { return false }, Connect: func(ctx context.Context, v string) error {
		if v != "owner" {
			return errors.New("wrong account")
		}
		return nil
	}, Recent: func() ([]syncer.Report, error) {
		return []syncer.Report{{Items: []syncer.Item{{Title: "Secret <title>"}}}}, nil
	}}
	h := s.Handler()
	started := 0
	s.SyncNow = func() { started++ }
	request := func(method, path string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if request("POST", "/sync", nil).Code != 401 || started != 0 {
		t.Fatal("anonymous sync")
	}
	if strings.Contains(request("GET", "/", nil).Body.String(), "Secret") {
		t.Fatal("anonymous access")
	}
	login := request("GET", "/login", nil).Result()
	state := login.Cookies()[0]
	redirect, _ := login.Location()
	if redirect.Query().Get("state") != state.Value || !state.Secure || !state.HttpOnly {
		t.Fatal("invalid state")
	}
	cb := "/oauth/callback?state=" + state.Value + "&code="
	if request("GET", cb+"owner", nil).Code != 400 || request("GET", cb+"other", state).Code != 403 {
		t.Fatal("unexpected login")
	}
	result := request("GET", cb+"owner", state).Result()
	if result.StatusCode != 303 {
		t.Fatal(result.StatusCode)
	}
	session := result.Cookies()[1]
	if request("POST", "/sync", session).Code != 303 || started != 1 {
		t.Fatal("manual sync failed")
	}
	s.Running = func() bool { return true }
	request("POST", "/sync", session)
	if started != 1 {
		t.Fatal("overlapping sync")
	}
	if body := request("GET", "/", session).Body.String(); !strings.Contains(body, "Secret &lt;title&gt;") {
		t.Fatal(body)
	}
	request("POST", "/logout", session)
	if strings.Contains(request("GET", "/", session).Body.String(), "Secret") {
		t.Fatal("session still valid")
	}
}

func TestHistoryTimeZone(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = old })
	s := Server{session: "test", expires: time.Now().Add(time.Hour), Running: func() bool { return false }, Recent: func() ([]syncer.Report, error) {
		return []syncer.Report{
			{Started: time.Date(2026, 7, 1, 23, 0, 0, 0, time.UTC)},
			{Started: time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)},
		}, nil
	}}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "mg_session", Value: "test"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	for _, want := range []string{"History · Europe/Berlin", "2026-07-02 · 01:00:00 CEST", "2026-01-02 · 00:00:00 CET"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestSeriesSettings(t *testing.T) {
	db, err := history.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows := []syncer.SeriesInfo{{Komga: "s", ID: 42, Title: "Example"}}
	if err := db.Reconcile("host", rows); err != nil {
		t.Fatal(err)
	}
	notifications := 0
	s := Server{Library: db, session: "test", expires: time.Now().Add(time.Hour), Notify: func() { notifications++ }}
	h := s.Handler()
	request := func(method, path, body string, logged bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if logged {
			r.AddCookie(&http.Cookie{Name: "mg_session", Value: "test"})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const form = "source=s&target=42&unit=mixed"
	if request("POST", "/series", form, false).Code != 401 {
		t.Fatal("anonymous settings change")
	}
	if request("POST", "/series", form, true).Code != 303 {
		t.Fatal("save failed")
	}
	if body := request("GET", "/series", "", true).Body.String(); !strings.Contains(body, "Manage books") {
		t.Fatal(body)
	}
	if err := db.Reconcile("host", rows); err != nil {
		t.Fatal(err)
	}
	if err := db.Classify(rows[0], []syncer.Book{{ID: "a", Title: "Ambiguous", Number: "1"}}); err != nil {
		t.Fatal(err)
	}
	if body := request("GET", "/series?source=s", "", true).Body.String(); !strings.Contains(body, "Ambiguous") {
		t.Fatal(body)
	}
	if request("POST", "/series", "source=s&target=42&mode=books&book:a=volume", true).Code != 303 {
		t.Fatal("book save failed")
	}
	books, err := db.Books("s")
	if err != nil || len(books) != 1 || books[0].Unit != "volume" || notifications != 2 {
		t.Fatal(books, err)
	}
}
