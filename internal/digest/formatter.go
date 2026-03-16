package digest

import (
	"fmt"
	"time"

	"github.com/phucth/discord-hook/internal/discord"
	"github.com/phucth/discord-hook/internal/model"
)

// CategoryColor maps categories to Discord embed colors.
var CategoryColor = map[model.Category]int{
	model.CategoryCoreTech:       0x3498db, // blue
	model.CategoryAITools:        0x9b59b6, // purple
	model.CategoryResearch:       0x2ecc71, // green
	model.CategorySystemDesign:   0xe67e22, // orange
	model.CategoryGitHubTrending: 0x1abc9c, // teal
	model.CategoryGadgets:        0xe74c3c, // red
}

func FormatHeader(dt model.DigestType, count int) discord.Embed {
	now := time.Now()
	var title, desc string
	var color int

	switch dt {
	case model.DigestMorning:
		title = fmt.Sprintf("Morning Tech Digest — %s", now.Format("Mon, 02 Jan"))
		desc = fmt.Sprintf("%d articles scored 7+ across all sources", count)
		color = 0xf39c12 // gold
	case model.DigestEvening:
		title = fmt.Sprintf("Evening Pulse — %s", now.Format("Mon, 02 Jan"))
		desc = fmt.Sprintf("Top %d must-read articles (score 9-10)", count)
		color = 0xe74c3c // red
	}

	return discord.Embed{
		Title:       title,
		Description: desc,
		Color:       color,
		Timestamp:   now.Format(time.RFC3339),
	}
}

func FormatArticle(a model.ScoredArticle) discord.Embed {
	color := CategoryColor[a.Category]
	if color == 0 {
		color = 0x95a5a6 // gray fallback
	}

	desc := a.Reason
	if a.Score > 0 {
		desc = fmt.Sprintf("%s | %s %d pts", a.Reason, sourceEmoji(a.Source), a.Score)
	}
	desc = fmt.Sprintf("**%d/10** — %s", a.LLMScore, desc)

	footer := string(a.Source)
	if !a.PublishedAt.IsZero() {
		footer += " • " + a.PublishedAt.Format("02 Jan 15:04")
	}

	return discord.Embed{
		Title:       a.Title,
		URL:         a.URL,
		Description: desc,
		Color:       color,
		Footer:      &discord.EmbedFooter{Text: footer},
	}
}

func sourceEmoji(s model.SourceType) string {
	switch s {
	case model.SourceHackerNews:
		return "HN"
	case model.SourceGitHubTrending:
		return "GH"
	case model.SourceReddit:
		return "Reddit"
	case model.SourceRSS:
		return "RSS"
	case model.SourceLobsters:
		return "Lobsters"
	default:
		return string(s)
	}
}
