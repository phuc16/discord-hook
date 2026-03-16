package digest

import (
	"github.com/phucth/discord-hook/internal/discord"
	"github.com/phucth/discord-hook/internal/model"
)

// ChannelDigest holds the embeds to send to a specific Discord channel.
type ChannelDigest struct {
	Category model.Category
	Embeds   []discord.Embed
}

// Build groups scored articles by category and creates formatted embeds.
// Returns a map of category -> embeds ready to send.
func Build(dt model.DigestType, articles []model.ScoredArticle) []ChannelDigest {
	// Group by category
	grouped := make(map[model.Category][]model.ScoredArticle)
	for _, a := range articles {
		grouped[a.Category] = append(grouped[a.Category], a)
	}

	var digests []ChannelDigest
	for _, cat := range model.AllCategories {
		items, ok := grouped[cat]
		if !ok || len(items) == 0 {
			continue
		}

		var embeds []discord.Embed
		embeds = append(embeds, FormatHeader(dt, len(items)))

		for _, a := range items {
			embeds = append(embeds, FormatArticle(a))
		}

		digests = append(digests, ChannelDigest{
			Category: cat,
			Embeds:   embeds,
		})
	}
	return digests
}
