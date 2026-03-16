package source

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/phucth/discord-hook/internal/model"
)

type Reddit struct {
	subreddits []string
	sort       string
	limit      int
	clientID   string
	clientSec  string

	mu    sync.Mutex
	token string
	expAt time.Time
}

func NewReddit(subreddits []string, sort string, limit int, clientID, clientSecret string) *Reddit {
	if sort == "" {
		sort = "hot"
	}
	if limit == 0 {
		limit = 25
	}
	return &Reddit{
		subreddits: subreddits,
		sort:       sort,
		limit:      limit,
		clientID:   clientID,
		clientSec:  clientSecret,
	}
}

func (r *Reddit) Name() string { return "reddit" }

type redditListing struct {
	Data struct {
		Children []struct {
			Data redditPost `json:"data"`
		} `json:"children"`
	} `json:"data"`
}

type redditPost struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	URL       string  `json:"url"`
	Permalink string  `json:"permalink"`
	Selftext  string  `json:"selftext"`
	Score     int     `json:"score"`
	Author    string  `json:"author"`
	Subreddit string  `json:"subreddit"`
	Created   float64 `json:"created_utc"`
	IsSelf    bool    `json:"is_self"`
	Stickied  bool    `json:"stickied"`
}

func (r *Reddit) Fetch(ctx context.Context) ([]model.Article, error) {
	if r.clientID == "" {
		return r.fetchPublic(ctx)
	}
	return r.fetchOAuth(ctx)
}

// fetchOAuth uses Reddit app-only OAuth (client_credentials) for reliable access.
func (r *Reddit) fetchOAuth(ctx context.Context) ([]model.Article, error) {
	if err := r.ensureToken(); err != nil {
		slog.Warn("reddit OAuth failed, falling back to public", "err", err)
		return r.fetchPublic(ctx)
	}

	var all []model.Article
	for _, sub := range r.subreddits {
		articles, err := r.fetchSubOAuth(sub)
		if err != nil {
			slog.Warn("failed to fetch subreddit via OAuth", "sub", sub, "err", err)
			continue
		}
		all = append(all, articles...)
		time.Sleep(200 * time.Millisecond) // respect rate limits
	}
	return all, nil
}

func (r *Reddit) ensureToken() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.token != "" && time.Now().Before(r.expAt) {
		return nil
	}

	data := url.Values{"grant_type": {"client_credentials"}}
	req, err := http.NewRequest(http.MethodPost, "https://www.reddit.com/api/v1/access_token",
		bytes.NewBufferString(data.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(r.clientID, r.clientSec)
	req.Header.Set("User-Agent", "discord-hook/1.0")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return fmt.Errorf("oauth token: status %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return err
	}

	r.token = tokenResp.AccessToken
	r.expAt = time.Now().Add(time.Duration(tokenResp.ExpiresIn-60) * time.Second)
	return nil
}

func (r *Reddit) fetchSubOAuth(sub string) ([]model.Article, error) {
	apiURL := fmt.Sprintf("https://oauth.reddit.com/r/%s/%s?limit=%d&raw_json=1", sub, r.sort, r.limit)

	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	req.Header.Set("Authorization", "Bearer "+r.token)
	r.mu.Unlock()
	req.Header.Set("User-Agent", "discord-hook/1.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	return r.parseListing(body, sub)
}

// fetchPublic tries the old .json endpoint (works from some regions).
func (r *Reddit) fetchPublic(ctx context.Context) ([]model.Article, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	var all []model.Article

	for _, sub := range r.subreddits {
		apiURL := fmt.Sprintf("https://www.reddit.com/r/%s/%s.json?limit=%d&raw_json=1", sub, r.sort, r.limit)
		req, _ := http.NewRequest(http.MethodGet, apiURL, nil)
		req.Header.Set("User-Agent", "discord-hook/1.0")

		resp, err := client.Do(req)
		if err != nil {
			slog.Warn("failed to fetch subreddit", "sub", sub, "err", err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != 200 {
			slog.Warn("failed to fetch subreddit", "sub", sub, "status", resp.StatusCode)
			continue
		}

		articles, err := r.parseListing(body, sub)
		if err != nil {
			slog.Warn("failed to parse subreddit", "sub", sub, "err", err)
			continue
		}
		all = append(all, articles...)
		time.Sleep(500 * time.Millisecond)
	}
	return all, nil
}

func (r *Reddit) parseListing(data []byte, sub string) ([]model.Article, error) {
	var listing redditListing
	if err := json.Unmarshal(data, &listing); err != nil {
		return nil, fmt.Errorf("parse reddit json: %w", err)
	}

	var articles []model.Article
	for _, child := range listing.Data.Children {
		post := child.Data
		if post.Stickied {
			continue
		}

		linkURL := post.URL
		if post.IsSelf {
			linkURL = "https://www.reddit.com" + post.Permalink
		}

		articles = append(articles, model.Article{
			ID:          fmt.Sprintf("reddit:%s:%s", post.Subreddit, post.ID),
			Source:      model.SourceReddit,
			Title:       post.Title,
			URL:         linkURL,
			Description: truncate(post.Selftext, 300),
			Score:       post.Score,
			Author:      post.Author,
			Tags:        []string{post.Subreddit},
			FetchedAt:   time.Now(),
			PublishedAt: time.Unix(int64(post.Created), 0),
		})
	}
	return articles, nil
}
