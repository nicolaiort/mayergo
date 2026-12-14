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
			return api.Unauthorized
		}
	}
	if len(res.Errors) > 0 || json.Unmarshal(res.Data, out) != nil {
		return errors.New("AniList GraphQL error")
	}
	return nil
}

func (c *Client) Verify(ctx context.Context, user int) error {
	var data struct{ Viewer struct{ ID int } }
	if err := c.request(ctx, `query { Viewer { id } }`, nil, false, &data); err != nil {
		return err
	}
	if data.Viewer.ID != user {
		return errors.New("AniList account mismatch")
	}
	return nil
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
