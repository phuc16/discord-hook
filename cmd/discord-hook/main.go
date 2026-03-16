package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/phucth/discord-hook/internal/config"
	"github.com/phucth/discord-hook/internal/discord"
	"github.com/phucth/discord-hook/internal/filter"
	"github.com/phucth/discord-hook/internal/httpclient"
	"github.com/phucth/discord-hook/internal/model"
	"github.com/phucth/discord-hook/internal/pipeline"
	"github.com/phucth/discord-hook/internal/scorer"
	"github.com/phucth/discord-hook/internal/source"
	"github.com/phucth/discord-hook/internal/store"
	"github.com/robfig/cron/v3"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	runOnce := flag.String("run", "", "run once: 'fetch', 'morning', 'evening'")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	setupLogger(cfg.Log)

	// Ensure data directory exists
	if err := os.MkdirAll(filepath.Dir(cfg.Storage.Path), 0o755); err != nil {
		slog.Error("failed to create data dir", "err", err)
		os.Exit(1)
	}

	// Init store
	st, err := store.New(cfg.Storage.Path)
	if err != nil {
		slog.Error("failed to init store", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// Init components
	httpClient := httpclient.New(15 * time.Second)
	sources := buildSources(cfg, httpClient)
	kf := filter.NewKeywordFilter(cfg.Filter.IncludeKeywords, cfg.Filter.ExcludeKeywords, cfg.Filter.MinSourceScore)
	sc := scorer.New(cfg.Anthropic.APIKey, cfg.Anthropic.Model, cfg.Anthropic.BatchSize)
	dc := discord.NewClient(cfg.Discord.Username, cfg.Discord.AvatarURL)
	p := pipeline.New(sources, st, kf, sc, dc, cfg.Discord.Webhooks, cfg.Digest.MaxArticles)

	ctx := context.Background()

	// Run-once mode
	if *runOnce != "" {
		if err := runCommand(ctx, p, *runOnce); err != nil {
			slog.Error("run failed", "command", *runOnce, "err", err)
			os.Exit(1)
		}
		return
	}

	// Cron mode
	loc, err := time.LoadLocation(cfg.Schedule.Timezone)
	if err != nil {
		slog.Error("invalid timezone", "tz", cfg.Schedule.Timezone, "err", err)
		os.Exit(1)
	}

	c := cron.New(cron.WithLocation(loc))

	// Fetch every 2 hours
	if _, err := c.AddFunc("0 */2 * * *", func() {
		slog.Info("cron: starting fetch")
		if err := p.Fetch(context.Background()); err != nil {
			slog.Error("cron: fetch failed", "err", err)
		}
	}); err != nil {
		slog.Error("add fetch cron", "err", err)
		os.Exit(1)
	}

	// Morning digest
	if _, err := c.AddFunc(cfg.Schedule.Morning, func() {
		slog.Info("cron: morning digest")
		if err := p.Fetch(context.Background()); err != nil {
			slog.Error("cron: pre-digest fetch failed", "err", err)
		}
		if err := p.Digest(context.Background(), model.DigestMorning); err != nil {
			slog.Error("cron: morning digest failed", "err", err)
		}
	}); err != nil {
		slog.Error("add morning cron", "err", err)
		os.Exit(1)
	}

	// Evening pulse
	if _, err := c.AddFunc(cfg.Schedule.Evening, func() {
		slog.Info("cron: evening pulse")
		if err := p.Fetch(context.Background()); err != nil {
			slog.Error("cron: pre-digest fetch failed", "err", err)
		}
		if err := p.Digest(context.Background(), model.DigestEvening); err != nil {
			slog.Error("cron: evening digest failed", "err", err)
		}
	}); err != nil {
		slog.Error("add evening cron", "err", err)
		os.Exit(1)
	}

	// Daily cleanup
	if _, err := c.AddFunc("0 3 * * *", func() {
		slog.Info("cron: cleanup")
		retention := time.Duration(cfg.Storage.RetentionDays) * 24 * time.Hour
		if err := st.Cleanup(context.Background(), retention); err != nil {
			slog.Error("cron: cleanup failed", "err", err)
		}
	}); err != nil {
		slog.Error("add cleanup cron", "err", err)
		os.Exit(1)
	}

	c.Start()
	slog.Info("discord-hook started",
		"sources", len(sources),
		"timezone", cfg.Schedule.Timezone,
		"morning", cfg.Schedule.Morning,
		"evening", cfg.Schedule.Evening,
	)

	// Wait for signal
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	slog.Info("shutting down...")
	ctx2 := c.Stop()
	<-ctx2.Done()
	slog.Info("shutdown complete")
}

func runCommand(ctx context.Context, p *pipeline.Pipeline, cmd string) error {
	switch cmd {
	case "fetch":
		return p.Fetch(ctx)
	case "morning":
		if err := p.Fetch(ctx); err != nil {
			slog.Warn("pre-digest fetch failed", "err", err)
		}
		return p.Digest(ctx, model.DigestMorning)
	case "evening":
		if err := p.Fetch(ctx); err != nil {
			slog.Warn("pre-digest fetch failed", "err", err)
		}
		return p.Digest(ctx, model.DigestEvening)
	default:
		return fmt.Errorf("unknown command: %s (use: fetch, morning, evening)", cmd)
	}
}

func buildSources(cfg *config.Config, httpClient *httpclient.Client) []source.Source {
	var sources []source.Source

	if cfg.Sources.HackerNews.Enabled {
		sources = append(sources, source.NewHackerNews(
			httpClient,
			cfg.Sources.HackerNews.Endpoints,
			cfg.Sources.HackerNews.TopN,
		))
	}

	if cfg.Sources.Reddit.Enabled {
		sources = append(sources, source.NewReddit(
			cfg.Sources.Reddit.Subreddits,
			cfg.Sources.Reddit.Sort,
			cfg.Sources.Reddit.Limit,
			cfg.Sources.Reddit.ClientID,
			cfg.Sources.Reddit.ClientSecret,
		))
	}

	if cfg.Sources.RSS.Enabled {
		var feeds []source.RSSFeed
		for _, f := range cfg.Sources.RSS.Feeds {
			feeds = append(feeds, source.RSSFeed{Name: f.Name, URL: f.URL})
		}
		sources = append(sources, source.NewRSS(feeds))
	}

	if cfg.Sources.GitHubTrending.Enabled {
		sources = append(sources, source.NewGitHubTrending(
			httpClient,
			cfg.Sources.GitHubTrending.Languages,
			cfg.Sources.GitHubTrending.Since,
		))
	}

	if cfg.Sources.Lobsters.Enabled {
		sources = append(sources, source.NewLobsters(
			httpClient,
			cfg.Sources.Lobsters.URL,
			cfg.Sources.Lobsters.Limit,
		))
	}

	return sources
}

func setupLogger(cfg config.LogConfig) {
	var level slog.Level
	switch cfg.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: level}
	if cfg.Format == "text" {
		handler = slog.NewTextHandler(os.Stderr, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stderr, opts)
	}
	slog.SetDefault(slog.New(handler))
}
