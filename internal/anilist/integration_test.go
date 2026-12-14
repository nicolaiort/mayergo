package anilist

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"mayergo/internal/config"
	"mayergo/internal/history"
	"mayergo/internal/komga"
	"mayergo/internal/syncer"
)

func TestSync(t *testing.T) {
	for _, scenario := range []string{"update", "create", "disconnect", "changed", "rate", "page", "account", "graphql", "omitted", "novel", "duplicate", "badlink", "forbidden"} {
		t.Run(scenario, func(t *testing.T) {
			var writes, reads, viewers atomic.Int32
			create := scenario == "create"
			unit := "chapter"
			if create {
				unit = "volume"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/prefix/") {
					if r.Header.Get("X-API-Key") == "" || !strings.HasPrefix(r.URL.Path, "/prefix/api/v1/series") {
						t.Error("invalid Komga request")
					}
					if !strings.HasSuffix(r.URL.Path, "/books") {
						if r.Method != "POST" || r.URL.Path != "/prefix/api/v1/series/list" {
							t.Error("invalid discovery request")
						}
						link := "https://anilist.co/manga/42/Title/"
						if scenario == "badlink" {
							link = "https://anilist.co/anime/42"
						}
						id, page, total := "s", 0, 1
						if scenario == "duplicate" {
							total = 2
							if r.URL.Query().Get("page") == "1" {
								id, page = "b", 1
							}
						}
						_, _ = fmt.Fprintf(w, `{"number":%d,"totalPages":%d,"content":[{"id":%q,"metadata":{"links":[{"label":"other","url":"x"},{"label":"anilist","url":%q}]}}]}`, page, total, id, link)
						return
					}
					if r.URL.Query().Get("page") == "0" {
						_, _ = fmt.Fprint(w, `{"number":0,"totalPages":2,"content":[{"metadata":{"number":"1"},"readProgress":{"completed":true}}]}`)
						return
					}
					if scenario == "page" {
						w.WriteHeader(400)
						return
					}
					_, _ = fmt.Fprint(w, `{"number":1,"totalPages":2,"content":[{"metadata":{"number":"2"}}]}`)
					return
				}
				var req struct {
					Query     string
					Variables map[string]int
				}
				if r.Method != "POST" || r.Header.Get("Authorization") == "" || json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("invalid GraphQL request")
					return
				}
				switch {
				case strings.Contains(req.Query, "Viewer"):
					if viewers.Add(1) == 1 && scenario == "rate" {
						w.Header().Set("Retry-After", "0")
						w.WriteHeader(429)
						return
					}
					_, _ = fmt.Fprint(w, `{"data":{"Viewer":{"id":7}}}`)
				case strings.Contains(req.Query, "mutation"):
					writes.Add(1)
					args := req.Query
					if create {
						if req.Variables["id"] != 42 || !strings.Contains(args, "mediaId: $id, status: CURRENT, progressVolumes: $value") || strings.Contains(args, "progress:") {
							t.Error(req.Query)
						}
					} else if req.Variables["id"] != 8 || !strings.Contains(args, "(id: $id, progress: $value)") || strings.Contains(args, "progressVolumes") {
						t.Error(req.Query)
					}
					if req.Variables["value"] != 1 {
						t.Error(req.Variables)
					}
					if scenario == "disconnect" {
						panic(http.ErrAbortHandler)
					}
					_, _ = fmt.Fprint(w, `{"data":{"SaveMediaListEntry":{"id":8,"mediaId":42,"status":"CURRENT","value":1}}}`)
				default:
					if req.Variables["id"] != 42 {
						t.Error(req.Variables)
					}
					n := reads.Add(1)
					switch scenario {
					case "graphql":
						_, _ = fmt.Fprint(w, `{"errors":[{"message":"failure"}]}`)
						return
					case "forbidden":
						w.WriteHeader(403)
						return
					case "omitted":
						_, _ = fmt.Fprint(w, `{"data":{"Media":{"id":42,"format":"MANGA","chapters":null,"volumes":null}}}`)
						return
					case "novel":
						_, _ = fmt.Fprint(w, `{"data":{"Media":{"id":42,"format":"NOVEL","chapters":null,"volumes":null,"mediaListEntry":null}}}`)
						return
					}
					progress := writes.Load()
					if scenario == "changed" && n >= 2 {
						progress = 3
					}
					entry := fmt.Sprintf(`{"id":8,"status":"CURRENT","progress":%d,"progressVolumes":%d}`, progress, progress)
					if create && progress == 0 {
						entry = "null"
					}
					_, _ = fmt.Fprintf(w, `{"data":{"Media":{"id":42,"format":"MANGA","chapters":null,"volumes":1,"mediaListEntry":%s}}}`, entry)
				}
			}))
			defer server.Close()
			target := New(t.Name())
			target.endpoint = server.URL
			target.http.Spacing = 0
			cfg := config.Config{URL: server.URL + "/prefix", Create: true}
			store, err := history.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = store.Close() }()
			catalog := []syncer.SeriesInfo{{Komga: "s", ID: 42}, {Komga: "b", ID: 42}}
			if err := store.Reconcile(cfg.URL, catalog); err != nil {
				t.Fatal(err)
			}
			for _, s := range catalog {
				if err := store.SetUnit(s.Komga, 42, unit); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "account" {
				if err := store.Bind(5); err != nil {
					t.Fatal(err)
				}
			}
			runner := syncer.Runner{Source: komga.New(cfg.URL, t.Name()), Target: target, Config: cfg, Apply: true, Store: store}
			switch scenario {
			case "badlink":
				if err := runner.Run(t.Context()); err != nil || writes.Load() != 0 || reads.Load() != 0 {
					t.Fatal(err)
				}
				items, err := store.Catalog()
				if err != nil || len(items) != 1 || items[0].Unit != "off" || items[0].Problem == "" {
					t.Fatal(items, err)
				}
			case "update", "create", "disconnect", "rate":
				for i, apply := range []bool{false, true, true} {
					runner.Apply = apply
					if err := runner.Run(t.Context()); err != nil {
						t.Fatal(err)
					}
					if writes.Load() != int32(min(i, 1)) {
						t.Fatal("wrong mutation count", writes.Load())
					}
				}
				if scenario == "disconnect" && reads.Load() != 5 {
					t.Fatal("missing reconciliation")
				}
			case "changed":
				if err := runner.Run(t.Context()); err != nil || writes.Load() != 0 {
					t.Fatal("external change overwritten", err)
				}
			default:
				if err := runner.Run(t.Context()); err == nil || writes.Load() != 0 {
					t.Fatal("expected failure without mutation")
				}
			}
		})
	}
}
