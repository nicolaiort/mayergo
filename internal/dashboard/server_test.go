package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mayergo/internal/syncer"
)

func TestLogin(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":%q}`, r.FormValue("code"))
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
	request := func(method, path string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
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
	if body := request("GET", "/", session).Body.String(); !strings.Contains(body, "Secret &lt;title&gt;") {
		t.Fatal(body)
	}
	request("POST", "/logout", session)
	if strings.Contains(request("GET", "/", session).Body.String(), "Secret") {
		t.Fatal("session still valid")
	}
}
