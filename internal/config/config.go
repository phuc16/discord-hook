package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Discord   DiscordConfig   `yaml:"discord"`
	Anthropic AnthropicConfig `yaml:"anthropic"`
	Digest    DigestConfig    `yaml:"digest"`
	Sources   SourcesConfig   `yaml:"sources"`
	Filter    FilterConfig    `yaml:"filter"`
	Schedule  ScheduleConfig  `yaml:"schedule"`
	Storage   StorageConfig   `yaml:"storage"`
	Log       LogConfig       `yaml:"log"`
}

type DigestConfig struct {
	MaxArticles int `yaml:"max_articles"`
}

type DiscordConfig struct {
	Webhooks  map[string]string `yaml:"webhooks"`
	Username  string            `yaml:"username"`
	AvatarURL string            `yaml:"avatar_url"`
}

type AnthropicConfig struct {
	APIKey          string `yaml:"api_key"`
	Model           string `yaml:"model"`
	MaxTokensPerDay int    `yaml:"max_tokens_per_day"`
	BatchSize       int    `yaml:"batch_size"`
}

type SourcesConfig struct {
	HackerNews     HackerNewsConfig     `yaml:"hackernews"`
	GitHubTrending GitHubTrendingConfig `yaml:"github_trending"`
	Reddit         RedditConfig         `yaml:"reddit"`
	RSS            RSSConfig            `yaml:"rss"`
	Lobsters       LobstersConfig       `yaml:"lobsters"`
}

type HackerNewsConfig struct {
	Enabled   bool     `yaml:"enabled"`
	TopN      int      `yaml:"top_n"`
	Endpoints []string `yaml:"endpoints"`
}

type GitHubTrendingConfig struct {
	Enabled   bool     `yaml:"enabled"`
	Languages []string `yaml:"languages"`
	Since     string   `yaml:"since"`
}

type RedditConfig struct {
	Enabled      bool     `yaml:"enabled"`
	Subreddits   []string `yaml:"subreddits"`
	Sort         string   `yaml:"sort"`
	Limit        int      `yaml:"limit"`
	ClientID     string   `yaml:"client_id"`
	ClientSecret string   `yaml:"client_secret"`
}

type RSSConfig struct {
	Enabled bool      `yaml:"enabled"`
	Feeds   []RSSFeed `yaml:"feeds"`
}

type RSSFeed struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

type LobstersConfig struct {
	Enabled bool   `yaml:"enabled"`
	URL     string `yaml:"url"`
	Limit   int    `yaml:"limit"`
}

type FilterConfig struct {
	IncludeKeywords []string `yaml:"include_keywords"`
	ExcludeKeywords []string `yaml:"exclude_keywords"`
	MinSourceScore  int      `yaml:"min_source_score"`
}

type ScheduleConfig struct {
	Morning  string `yaml:"morning"`
	Evening  string `yaml:"evening"`
	Timezone string `yaml:"timezone"`
}

type StorageConfig struct {
	Path          string `yaml:"path"`
	RetentionDays int    `yaml:"retention_days"`
}

type LogConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	// Expand environment variables
	expanded := os.ExpandEnv(string(data))

	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	cfg.setDefaults()
	return &cfg, nil
}

func (c *Config) setDefaults() {
	if c.Anthropic.Model == "" {
		c.Anthropic.Model = "claude-haiku-4-5-20241022"
	}
	if c.Anthropic.MaxTokensPerDay == 0 {
		c.Anthropic.MaxTokensPerDay = 10000
	}
	if c.Anthropic.BatchSize == 0 {
		c.Anthropic.BatchSize = 10
	}
	if c.Schedule.Morning == "" {
		c.Schedule.Morning = "0 7 * * *"
	}
	if c.Schedule.Evening == "" {
		c.Schedule.Evening = "0 18 * * *"
	}
	if c.Schedule.Timezone == "" {
		c.Schedule.Timezone = "Asia/Ho_Chi_Minh"
	}
	if c.Storage.Path == "" {
		c.Storage.Path = "./data/discord-hook.db"
	}
	if c.Storage.RetentionDays == 0 {
		c.Storage.RetentionDays = 30
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	if c.Log.Format == "" {
		c.Log.Format = "json"
	}
	if c.Digest.MaxArticles == 0 {
		c.Digest.MaxArticles = 15
	}
	if c.Discord.Username == "" {
		c.Discord.Username = "TechDigest"
	}

	// Normalize keywords to lowercase
	for i, kw := range c.Filter.IncludeKeywords {
		c.Filter.IncludeKeywords[i] = strings.ToLower(kw)
	}
	for i, kw := range c.Filter.ExcludeKeywords {
		c.Filter.ExcludeKeywords[i] = strings.ToLower(kw)
	}
}
