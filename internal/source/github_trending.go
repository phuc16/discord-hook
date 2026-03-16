package source

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/phucth/discord-hook/internal/httpclient"
	"github.com/phucth/discord-hook/internal/model"
	"golang.org/x/net/html"
)

type GitHubTrending struct {
	client    *httpclient.Client
	languages []string
	since     string
}

func NewGitHubTrending(client *httpclient.Client, languages []string, since string) *GitHubTrending {
	if since == "" {
		since = "daily"
	}
	if len(languages) == 0 {
		languages = []string{""}
	}
	return &GitHubTrending{client: client, languages: languages, since: since}
}

func (g *GitHubTrending) Name() string { return "github_trending" }

func (g *GitHubTrending) Fetch(ctx context.Context) ([]model.Article, error) {
	seen := make(map[string]struct{})
	var all []model.Article

	for _, lang := range g.languages {
		repos, err := g.fetchLang(lang)
		if err != nil {
			slog.Warn("failed to fetch github trending", "lang", lang, "err", err)
			continue
		}
		for _, r := range repos {
			if _, ok := seen[r.ID]; ok {
				continue
			}
			seen[r.ID] = struct{}{}
			all = append(all, r)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return all, nil
}

type trendingRepo struct {
	Name  string
	Desc  string
	Lang  string
	Stars string
}

func (g *GitHubTrending) fetchLang(lang string) ([]model.Article, error) {
	url := "https://github.com/trending"
	if lang != "" {
		url += "/" + lang
	}
	url += "?since=" + g.since

	data, err := g.client.Get(url)
	if err != nil {
		return nil, err
	}

	repos := parseTrendingHTML(string(data))
	var articles []model.Article
	for _, r := range repos {
		repoURL := "https://github.com/" + r.Name
		title := r.Name
		if r.Lang != "" {
			title += " [" + r.Lang + "]"
		}
		if r.Stars != "" {
			title += " " + r.Stars
		}

		articles = append(articles, model.Article{
			ID:          fmt.Sprintf("gh:%s", r.Name),
			Source:      model.SourceGitHubTrending,
			Title:       title,
			URL:         repoURL,
			Description: r.Desc,
			Tags:        []string{"github", strings.ToLower(r.Lang)},
			FetchedAt:   time.Now(),
		})
	}
	return articles, nil
}

// parseTrendingHTML extracts repos from GitHub trending page HTML.
func parseTrendingHTML(htmlContent string) []trendingRepo {
	doc, err := html.Parse(strings.NewReader(htmlContent))
	if err != nil {
		return nil
	}

	var repos []trendingRepo
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "article" && hasClass(n, "Box-row") {
			repo := extractRepo(n)
			if repo.Name != "" {
				repos = append(repos, repo)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return repos
}

func extractRepo(article *html.Node) trendingRepo {
	var repo trendingRepo
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			// Repo name is in h2 > a
			if n.Data == "h2" {
				if a := findChild(n, "a"); a != nil {
					href := getAttr(a, "href")
					repo.Name = strings.TrimPrefix(strings.TrimSpace(href), "/")
				}
			}
			// Description is in a <p> tag
			if n.Data == "p" && hasClass(n, "col-9") {
				repo.Desc = strings.TrimSpace(textContent(n))
			}
			// Language
			if n.Data == "span" && hasAttr(n, "itemprop", "programmingLanguage") {
				repo.Lang = strings.TrimSpace(textContent(n))
			}
			// Stars today
			if n.Data == "span" && hasClass(n, "d-inline-block") && hasClass(n, "float-sm-right") {
				repo.Stars = strings.TrimSpace(textContent(n))
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(article)
	return repo
}

func findChild(n *html.Node, tag string) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == tag {
			return c
		}
		if found := findChild(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func textContent(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		sb.WriteString(textContent(c))
	}
	return sb.String()
}

func hasClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == class {
					return true
				}
			}
		}
	}
	return false
}

func hasAttr(n *html.Node, key, val string) bool {
	for _, a := range n.Attr {
		if a.Key == key && a.Val == val {
			return true
		}
	}
	return false
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
