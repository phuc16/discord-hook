package source

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"
	"github.com/phucth/discord-hook/internal/model"
)

type RSSFeed struct {
	Name string
	URL  string
}

type RSS struct {
	feeds  []RSSFeed
	parser *gofeed.Parser
}

func NewRSS(feeds []RSSFeed) *RSS {
	p := gofeed.NewParser()
	p.UserAgent = "discord-hook/1.0 (tech-digest-bot)"
	return &RSS{feeds: feeds, parser: p}
}

func (r *RSS) Name() string { return "rss" }

func (r *RSS) Fetch(ctx context.Context) ([]model.Article, error) {
	var all []model.Article

	for _, f := range r.feeds {
		articles, err := r.fetchFeed(ctx, f)
		if err != nil {
			slog.Warn("failed to fetch RSS feed", "name", f.Name, "url", f.URL, "err", err)
			continue
		}
		all = append(all, articles...)
	}

	return all, nil
}

func (r *RSS) fetchFeed(ctx context.Context, f RSSFeed) ([]model.Article, error) {
	feed, err := r.parser.ParseURLWithContext(f.URL, ctx)
	if err != nil {
		return nil, err
	}

	var articles []model.Article
	// Only take the latest 20 items per feed to avoid flooding
	limit := 20
	if len(feed.Items) < limit {
		limit = len(feed.Items)
	}

	for _, item := range feed.Items[:limit] {
		url := item.Link
		if url == "" {
			continue
		}

		id := item.GUID
		if id == "" {
			id = hashURL(url)
		}

		desc := item.Description
		if desc == "" && item.Content != "" {
			desc = item.Content
		}
		// Strip HTML tags roughly
		desc = stripHTML(desc)
		desc = truncate(desc, 300)

		var publishedAt time.Time
		if item.PublishedParsed != nil {
			publishedAt = *item.PublishedParsed
		} else if item.UpdatedParsed != nil {
			publishedAt = *item.UpdatedParsed
		}

		var author string
		if item.Author != nil {
			author = item.Author.Name
		}

		var tags []string
		for _, cat := range item.Categories {
			tags = append(tags, strings.ToLower(cat))
		}
		tags = append(tags, f.Name) // add feed name as a tag

		articles = append(articles, model.Article{
			ID:          fmt.Sprintf("rss:%s:%s", slugify(f.Name), id),
			Source:      model.SourceRSS,
			Title:       item.Title,
			URL:         url,
			Description: desc,
			Author:      author,
			Tags:        tags,
			FetchedAt:   time.Now(),
			PublishedAt: publishedAt,
		})
	}
	return articles, nil
}

func hashURL(url string) string {
	h := sha256.Sum256([]byte(url))
	return fmt.Sprintf("%x", h[:8])
}

func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")
	return s
}

// stripHTML removes HTML tags very roughly. Good enough for descriptions.
func stripHTML(s string) string {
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
	// Collapse whitespace
	result := b.String()
	result = strings.Join(strings.Fields(result), " ")
	return result
}
