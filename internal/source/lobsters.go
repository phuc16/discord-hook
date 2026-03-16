package source

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/phucth/discord-hook/internal/httpclient"
	"github.com/phucth/discord-hook/internal/model"
)

type Lobsters struct {
	client *httpclient.Client
	url    string
	limit  int
}

func NewLobsters(client *httpclient.Client, url string, limit int) *Lobsters {
	if url == "" {
		url = "https://lobste.rs/newest.json"
	}
	if limit == 0 {
		limit = 30
	}
	return &Lobsters{client: client, url: url, limit: limit}
}

func (l *Lobsters) Name() string { return "lobsters" }

type lobstersItem struct {
	ShortID     string   `json:"short_id"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Score       int      `json:"score"`
	CommentURL  string   `json:"comments_url"`
	Submitter   string   `json:"submitter_user"`
	Tags        []string `json:"tags"`
	Description string   `json:"description"`
	CreatedAt   string   `json:"created_at"`
}

func (l *Lobsters) Fetch(ctx context.Context) ([]model.Article, error) {
	data, err := l.client.Get(l.url)
	if err != nil {
		return nil, err
	}

	var items []lobstersItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("parse lobsters json: %w", err)
	}

	limit := l.limit
	if limit > len(items) {
		limit = len(items)
	}

	var articles []model.Article
	for _, item := range items[:limit] {
		url := item.URL
		if url == "" {
			url = item.CommentURL
		}

		var publishedAt time.Time
		if t, err := time.Parse(time.RFC3339, item.CreatedAt); err == nil {
			publishedAt = t
		}

		var tags []string
		for _, t := range item.Tags {
			tags = append(tags, strings.ToLower(t))
		}

		articles = append(articles, model.Article{
			ID:          fmt.Sprintf("lobsters:%s", item.ShortID),
			Source:      model.SourceLobsters,
			Title:       item.Title,
			URL:         url,
			Description: truncate(stripHTMLBasic(item.Description), 300),
			Score:       item.Score,
			Author:      item.Submitter,
			Tags:        tags,
			FetchedAt:   time.Now(),
			PublishedAt: publishedAt,
		})
	}
	return articles, nil
}

func stripHTMLBasic(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
