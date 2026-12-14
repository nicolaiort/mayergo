package komga

import (
	"context"
	"crypto/sha256"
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

type book struct {
	ID           string
	Metadata     struct{ Number, Title string }
	ReadProgress struct{ Completed bool }
}

func pages[T any](ctx context.Context, c *Client, path string, body []byte) ([]T, error) {
	var all []T
	total := 1
	for i := 0; i < total; i++ {
		var p struct {
			Number, TotalPages *int
			Content            []T
		}
		endpoint := fmt.Sprintf("%s/api/v1/series%s?page=%d&size=100", c.base, path, i)
		if err := c.http.Do(ctx, endpoint, body, false, &p); err != nil {
			return nil, fmt.Errorf("komga page %d: %w", i, err)
		}
		if p.Number == nil || *p.Number != i || p.TotalPages == nil || *p.TotalPages < 0 || p.Content == nil || i > 0 && total != *p.TotalPages || (*p.TotalPages == 0) != (len(p.Content) == 0) {
			return nil, errors.New("inconsistent Komga pagination")
		}
		total = *p.TotalPages
		all = append(all, p.Content...)
	}
	return all, nil
}
func (c *Client) Books(ctx context.Context, id string) ([]syncer.Book, error) {
	rows, err := pages[book](ctx, c, "/"+url.PathEscape(id)+"/books", nil)
	if err != nil {
		return nil, err
	}
	books := make([]syncer.Book, 0, len(rows))
	for _, b := range rows {
		books = append(books, syncer.Book{ID: b.ID, Title: b.Metadata.Title, Number: b.Metadata.Number, Completed: b.ReadProgress.Completed})
	}
	return books, nil
}

type seriesRow struct {
	ID, Name                                         string
	Deleted                                          bool
	LastModified                                     string
	BooksCount, BooksReadCount, BooksInProgressCount *int
	BooksMetadata                                    struct{ LastModified string }
	Metadata                                         struct {
		Title, LastModified string
		Links               []struct{ Label, URL string }
	}
}

func (c *Client) Discover(ctx context.Context) ([]syncer.SeriesInfo, error) {
	rows, err := pages[seriesRow](ctx, c, "/list", []byte(`{}`))
	if err != nil {
		return nil, err
	}
	result := make([]syncer.SeriesInfo, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		if row.Deleted {
			continue
		}
		if row.ID == "" || row.ID == "." || row.ID == ".." || seen[row.ID] {
			return nil, errors.New("invalid or duplicate Komga series ID")
		}
		seen[row.ID] = true
		info, err := c.mapping(row)
		info.Komga = row.ID
		info.Title = row.Metadata.Title
		if info.Title == "" {
			info.Title = row.Name
		}
		if err != nil {
			info.Problem = err.Error()
		}
		result = append(result, info)
	}
	return result, nil
}
func (c *Client) mapping(series seriesRow) (syncer.SeriesInfo, error) {
	var info syncer.SeriesInfo
	var result int
	for _, link := range series.Metadata.Links {
		if !strings.EqualFold(strings.TrimSpace(link.Label), "anilist") {
			continue
		}
		u, err := url.Parse(link.URL)
		if err != nil || u.User != nil || !strings.EqualFold(u.Host, "anilist.co") || (u.Scheme != "https" && u.Scheme != "http") || !strings.HasPrefix(u.Path, "/manga/") {
			return info, errors.New("invalid AniList manga link")
		}
		number, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/manga/"), "/")
		n, err := strconv.ParseUint(number, 10, 31)
		if err != nil || n == 0 || result != 0 && result != int(n) {
			return info, errors.New("invalid or conflicting AniList manga IDs")
		}
		result = int(n)
	}
	if result == 0 {
		return info, errors.New("missing anilist link")
	}
	info.ID, info.Title = result, series.Metadata.Title
	if series.BooksCount != nil && series.BooksReadCount != nil && series.BooksInProgressCount != nil && series.LastModified != "" {
		info.Version = fmt.Sprintf("%d:%d:%d:%s:%s:%s:%x", *series.BooksCount, *series.BooksReadCount, *series.BooksInProgressCount, series.LastModified, series.Metadata.LastModified, series.BooksMetadata.LastModified, sha256.Sum256([]byte(c.http.Value)))
	}
	return info, nil
}
