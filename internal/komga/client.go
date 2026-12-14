package komga

import (
	"context"
	"errors"
	"fmt"
	"net/url"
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
