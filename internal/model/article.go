package model

import "time"

type SourceType string

const (
	SourceHackerNews     SourceType = "hackernews"
	SourceGitHubTrending SourceType = "github_trending"
	SourceReddit         SourceType = "reddit"
	SourceRSS            SourceType = "rss"
	SourceLobsters       SourceType = "lobsters"
)

type Category string

const (
	CategoryCoreTech       Category = "core-tech"
	CategoryAITools        Category = "ai-tools"
	CategoryResearch       Category = "research"
	CategorySystemDesign   Category = "system-design"
	CategoryGitHubTrending Category = "github-trending"
	CategoryGadgets        Category = "gadgets"
)

var AllCategories = []Category{
	CategoryCoreTech,
	CategoryAITools,
	CategoryResearch,
	CategorySystemDesign,
	CategoryGitHubTrending,
	CategoryGadgets,
}

// Article is the canonical representation of a fetched item before scoring.
type Article struct {
	ID          string
	Source      SourceType
	Title       string
	URL         string
	Description string
	Score       int // source-native score (upvotes, stars)
	Author      string
	Tags        []string
	FetchedAt   time.Time
	PublishedAt time.Time
}

// ScoredArticle extends Article with LLM scoring results.
type ScoredArticle struct {
	Article
	LLMScore int
	Category Category
	Reason   string
	ScoredAt time.Time
}

type DigestType string

const (
	DigestMorning DigestType = "morning" // score >= 7
	DigestEvening DigestType = "evening" // score 9-10 only
)

// ScoreThreshold returns the minimum LLM score for inclusion in a digest.
func (d DigestType) ScoreThreshold() int {
	switch d {
	case DigestEvening:
		return 9
	default:
		return 7
	}
}
