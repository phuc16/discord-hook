package pipeline

import (
	"context"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/phucth/discord-hook/internal/digest"
	"github.com/phucth/discord-hook/internal/discord"
	"github.com/phucth/discord-hook/internal/filter"
	"github.com/phucth/discord-hook/internal/model"
	"github.com/phucth/discord-hook/internal/scorer"
	"github.com/phucth/discord-hook/internal/source"
	"github.com/phucth/discord-hook/internal/store"
)

type Pipeline struct {
	sources     []source.Source
	store       *store.Store
	filter      *filter.KeywordFilter
	scorer      *scorer.Scorer
	discord     *discord.Client
	webhooks    map[string]string // category -> webhook URL
	maxArticles int
}

func New(
	sources []source.Source,
	st *store.Store,
	f *filter.KeywordFilter,
	sc *scorer.Scorer,
	dc *discord.Client,
	webhooks map[string]string,
	maxArticles int,
) *Pipeline {
	return &Pipeline{
		sources:     sources,
		store:       st,
		filter:      f,
		scorer:      sc,
		discord:     dc,
		maxArticles: maxArticles,
		webhooks: webhooks,
	}
}

// Fetch fetches from all sources, deduplicates, filters, and scores.
// Call this periodically (e.g., every 2-4 hours) to accumulate scored articles.
func (p *Pipeline) Fetch(ctx context.Context) error {
	start := time.Now()

	// 1. Fetch from all sources concurrently
	var (
		mu          sync.Mutex
		allArticles []model.Article
		wg          sync.WaitGroup
	)

	for _, src := range p.sources {
		wg.Add(1)
		go func(s source.Source) {
			defer wg.Done()
			articles, err := s.Fetch(ctx)
			if err != nil {
				slog.Error("fetch failed", "source", s.Name(), "err", err)
				return
			}
			slog.Info("fetched articles", "source", s.Name(), "count", len(articles))
			mu.Lock()
			allArticles = append(allArticles, articles...)
			mu.Unlock()
		}(src)
	}
	wg.Wait()

	if len(allArticles) == 0 {
		slog.Info("no articles fetched")
		return nil
	}

	// 2. Dedup
	newArticles, err := p.store.FilterNew(ctx, allArticles)
	if err != nil {
		return err
	}
	slog.Info("after dedup", "new", len(newArticles), "total_fetched", len(allArticles))

	if len(newArticles) == 0 {
		return nil
	}

	// 3. Keyword filter
	filtered := p.filter.Filter(newArticles)
	slog.Info("after keyword filter", "passed", len(filtered), "total_new", len(newArticles))

	if len(filtered) == 0 {
		return nil
	}

	// 4. LLM score
	scored, err := p.scorer.ScoreBatch(ctx, filtered)
	if err != nil {
		return err
	}

	// 5. Save scored articles
	if err := p.store.SaveScored(ctx, scored); err != nil {
		return err
	}

	slog.Info("pipeline fetch complete",
		"duration", time.Since(start),
		"fetched", len(allArticles),
		"new", len(newArticles),
		"filtered", len(filtered),
		"scored", len(scored),
	)
	return nil
}

// Digest builds and sends a digest of the given type.
func (p *Pipeline) Digest(ctx context.Context, dt model.DigestType) error {
	articles, err := p.store.UnsentByDigestType(ctx, dt)
	if err != nil {
		return err
	}

	// Sort by LLM score desc, then source score desc
	sort.Slice(articles, func(i, j int) bool {
		if articles[i].LLMScore != articles[j].LLMScore {
			return articles[i].LLMScore > articles[j].LLMScore
		}
		return articles[i].Score > articles[j].Score
	})

	// Limit per category (max 2 per category) to ensure diversity
	maxPerCategory := 2
	catCount := make(map[model.Category]int)
	var diverse []model.ScoredArticle
	for _, a := range articles {
		if catCount[a.Category] < maxPerCategory {
			diverse = append(diverse, a)
			catCount[a.Category]++
		}
	}
	articles = diverse

	if p.maxArticles > 0 && len(articles) > p.maxArticles {
		articles = articles[:p.maxArticles]
	}

	if len(articles) == 0 {
		slog.Info("no articles for digest", "type", dt)
		return nil
	}

	slog.Info("building digest", "type", dt, "articles", len(articles))

	channelDigests := digest.Build(dt, articles)

	var sentIDs []string
	for _, cd := range channelDigests {
		webhookURL, ok := p.webhooks[string(cd.Category)]
		if !ok {
			// Fall back to a "default" webhook if no category-specific one
			webhookURL = p.webhooks["default"]
		}
		if webhookURL == "" {
			slog.Warn("no webhook for category", "category", cd.Category)
			continue
		}

		if err := p.discord.SendEmbeds(webhookURL, cd.Embeds); err != nil {
			slog.Error("send digest failed", "category", cd.Category, "err", err)
			continue
		}

		// Collect sent IDs for this category
		for _, a := range articles {
			if a.Category == cd.Category {
				sentIDs = append(sentIDs, a.ID)
			}
		}
	}

	if len(sentIDs) > 0 {
		if err := p.store.MarkSent(ctx, sentIDs); err != nil {
			return err
		}
	}

	slog.Info("digest sent", "type", dt, "channels", len(channelDigests), "articles_sent", len(sentIDs))
	return nil
}
