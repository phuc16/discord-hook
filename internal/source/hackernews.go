package source

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/phucth/discord-hook/internal/httpclient"
	"github.com/phucth/discord-hook/internal/model"
)

type HackerNews struct {
	client    *httpclient.Client
	endpoints []string
	topN      int
}

type hnItem struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Score       int    `json:"score"`
	By          string `json:"by"`
	Time        int64  `json:"time"`
	Descendants int    `json:"descendants"`
	Text        string `json:"text"`
	Type        string `json:"type"`
}

func NewHackerNews(client *httpclient.Client, endpoints []string, topN int) *HackerNews {
	if topN == 0 {
		topN = 30
	}
	if len(endpoints) == 0 {
		endpoints = []string{
			"https://hacker-news.firebaseio.com/v0/topstories.json",
		}
	}
	return &HackerNews{client: client, endpoints: endpoints, topN: topN}
}

func (h *HackerNews) Name() string { return "hackernews" }

func (h *HackerNews) Fetch(ctx context.Context) ([]model.Article, error) {
	// Collect unique IDs from all endpoints
	idSet := make(map[int]struct{})
	for _, endpoint := range h.endpoints {
		data, err := h.client.Get(endpoint)
		if err != nil {
			slog.Warn("failed to fetch HN endpoint", "endpoint", endpoint, "err", err)
			continue
		}
		var ids []int
		if err := json.Unmarshal(data, &ids); err != nil {
			slog.Warn("failed to parse HN ids", "endpoint", endpoint, "err", err)
			continue
		}
		limit := h.topN
		if limit > len(ids) {
			limit = len(ids)
		}
		for _, id := range ids[:limit] {
			idSet[id] = struct{}{}
		}
	}

	// Fetch items concurrently
	var (
		mu       sync.Mutex
		articles []model.Article
		wg       sync.WaitGroup
		sem      = make(chan struct{}, 10) // max 10 concurrent fetches
	)

	for id := range idSet {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			item, err := h.fetchItem(id)
			if err != nil {
				slog.Debug("failed to fetch HN item", "id", id, "err", err)
				return
			}
			if item.Type != "story" || item.Title == "" {
				return
			}

			url := item.URL
			if url == "" {
				url = fmt.Sprintf("https://news.ycombinator.com/item?id=%d", item.ID)
			}

			a := model.Article{
				ID:          fmt.Sprintf("hn:%d", item.ID),
				Source:      model.SourceHackerNews,
				Title:       item.Title,
				URL:         url,
				Description: truncate(item.Text, 300),
				Score:       item.Score,
				Author:      item.By,
				FetchedAt:   time.Now(),
				PublishedAt: time.Unix(item.Time, 0),
			}

			mu.Lock()
			articles = append(articles, a)
			mu.Unlock()
		}(id)
	}

	wg.Wait()
	return articles, nil
}

func (h *HackerNews) fetchItem(id int) (*hnItem, error) {
	url := fmt.Sprintf("https://hacker-news.firebaseio.com/v0/item/%d.json", id)
	data, err := h.client.Get(url)
	if err != nil {
		return nil, err
	}
	var item hnItem
	if err := json.Unmarshal(data, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
