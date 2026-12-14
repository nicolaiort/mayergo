package komga

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"mayergo/internal/api"
	"mayergo/internal/syncer"
)

type Client struct {
	base string
	http api.Client
}

func New(base, key string) *Client {
	return &Client{strings.TrimRight(base, "/"), api.Client{Header: "X-API-Key", Value: key}}
}

type page struct {
	Number, TotalPages *int
	Content            []struct {
		Metadata     struct{ Number string }
		ReadProgress struct{ Completed bool }
	}
}

func (c *Client) Books(ctx context.Context, id string) ([]syncer.Book, error) {
	var books []syncer.Book
	pages := 1
	for i := 0; i < pages; i++ {
		var p page
		endpoint := fmt.Sprintf("%s/api/v1/series/%s/books?page=%d&size=100", c.base, url.PathEscape(id), i)
		if err := c.http.Do(ctx, endpoint, nil, false, &p); err != nil {
			return nil, fmt.Errorf("Komga page %d: %w", i, err)
		}
		if p.Number == nil || *p.Number != i || p.TotalPages == nil || *p.TotalPages < 0 || p.Content == nil || i > 0 && pages != *p.TotalPages || (*p.TotalPages == 0) != (len(p.Content) == 0) {
			return nil, errors.New("inconsistent Komga pagination")
		}
		pages = *p.TotalPages
		for _, b := range p.Content {
			books = append(books, syncer.Book{Number: b.Metadata.Number, Completed: b.ReadProgress.Completed})
		}
	}
	return books, nil
}
func (c *Client) MangaID(ctx context.Context, id string) (int, error) {
	var series struct {
		Metadata struct{ Links []struct{ Label, URL string } }
	}
	if err := c.http.Do(ctx, c.base+"/api/v1/series/"+url.PathEscape(id), nil, false, &series); err != nil {
		return 0, err
	}
	var result int
	for _, link := range series.Metadata.Links {
		if !strings.EqualFold(strings.TrimSpace(link.Label), "anilist") {
			continue
		}
		u, err := url.Parse(link.URL)
		if err != nil || u.User != nil || !strings.EqualFold(u.Host, "anilist.co") || (u.Scheme != "https" && u.Scheme != "http") || !strings.HasPrefix(u.Path, "/manga/") {
			return 0, errors.New("invalid AniList manga link")
		}
		number, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/manga/"), "/")
		n, err := strconv.ParseUint(number, 10, 31)
		if err != nil || n == 0 || result != 0 && result != int(n) {
			return 0, errors.New("invalid or conflicting AniList manga IDs")
		}
		result = int(n)
	}
	if result == 0 {
		return 0, errors.New("missing anilist link")
	}
	return result, nil
}
