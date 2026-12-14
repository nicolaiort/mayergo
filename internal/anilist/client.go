package anilist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"mayergo/internal/api"
	"mayergo/internal/syncer"
)

type Client struct {
	endpoint string
	http     api.Client
}

func New(token string) *Client {
	return &Client{"https://graphql.anilist.co", api.Client{Header: "Authorization", Value: "Bearer " + token, Spacing: 3 * time.Second}}
}

func (c *Client) request(ctx context.Context, query string, vars map[string]int, write bool, out any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	var res struct {
		Data   json.RawMessage
		Errors []struct {
			Status     int
			Extensions struct{ Code string }
		}
	}
	if err = c.http.Do(ctx, c.endpoint, body, write, &res); err != nil {
		return fmt.Errorf("AniList: %w", err)
	}
	for _, e := range res.Errors {
		if e.Status == 401 || e.Status == 403 || e.Extensions.Code == "UNAUTHENTICATED" || e.Extensions.Code == "FORBIDDEN" {
			return api.ErrUnauthorized
		}
	}
	if len(res.Errors) > 0 || json.Unmarshal(res.Data, out) != nil {
		return errors.New("AniList GraphQL error")
	}
	return nil
}

func (c *Client) Viewer(ctx context.Context) (int, error) {
	var data struct{ Viewer struct{ ID int } }
	if err := c.request(ctx, `query { Viewer { id } }`, nil, false, &data); err != nil {
		return 0, err
	}
	if data.Viewer.ID <= 0 {
		return 0, errors.New("invalid AniList account")
	}
	return data.Viewer.ID, nil
}

const mediaQuery = `query ($id: Int!) {
 Media(id: $id, type: MANGA) {
 id format chapters volumes mediaListEntry { id status progress progressVolumes }
 }
}`

func (c *Client) Media(ctx context.Context, id int) (syncer.Media, error) {
	var data struct {
		Media struct {
			ID                                int
			Format                            string
			Chapters, Volumes, MediaListEntry json.RawMessage
		}
	}
	var m syncer.Media
	if err := c.request(ctx, mediaQuery, map[string]int{"id": id}, false, &data); err != nil {
		return m, err
	}
	raw := data.Media
	if raw.ID != id || raw.Format != "MANGA" && raw.Format != "ONE_SHOT" || json.Unmarshal(raw.Chapters, &m.Chapters) != nil || json.Unmarshal(raw.Volumes, &m.Volumes) != nil {
		return m, errors.New("invalid or unsupported AniList medium")
	}
	if string(raw.MediaListEntry) == "null" {
		return m, nil
	}
	var e struct {
		ID                        int
		Status                    string
		Progress, ProgressVolumes *int
	}
	if json.Unmarshal(raw.MediaListEntry, &e) != nil || e.ID <= 0 || e.Status == "" || e.Progress == nil || e.ProgressVolumes == nil || *e.Progress < 0 || *e.ProgressVolumes < 0 {
		return m, errors.New("incomplete AniList entry")
	}
	m.Entry = &syncer.Entry{ID: e.ID, Status: e.Status, Progress: *e.Progress, ProgressVolumes: *e.ProgressVolumes}
	return m, nil
}

// Save sends one mutation only. A lost response is reconciled by reading back.
func (c *Client) Save(ctx context.Context, id int, e *syncer.Entry, d syncer.Decision) error {
	key, target := "mediaId: $id, status: CURRENT", id
	if e != nil {
		key, target = "id: $id", e.ID
	}
	query := fmt.Sprintf(`mutation ($id: Int!, $value: Int!) {
 SaveMediaListEntry(%s, %s: $value) { id mediaId status value: %s }
 }`, key, d.Field, d.Field)
	var data struct {
		SaveMediaListEntry struct {
			ID, MediaID, Value int
			Status             string
		}
	}
	err := c.request(ctx, query, map[string]int{"id": target, "value": d.New}, true, &data)
	if err == nil {
		saved := data.SaveMediaListEntry
		if saved.ID <= 0 || saved.MediaID != id || e != nil && saved.ID != e.ID || saved.Value != d.New || saved.Status != "CURRENT" {
			return errors.New("unexpected mutation result")
		}
		return nil
	}
	if errors.Is(err, api.ErrUnauthorized) || ctx.Err() != nil {
		return err
	}
	check, readErr := c.Media(ctx, id)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if check.Entry != nil && check.Entry.Status == "CURRENT" && (e == nil || e.ID == check.Entry.ID) {
		value := check.Entry.Progress
		if d.Field == "progressVolumes" {
			value = check.Entry.ProgressVolumes
		}
		if value == d.New {
			return nil
		}
	}
	return err
}
