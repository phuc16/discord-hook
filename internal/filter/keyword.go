package filter

import (
	"strings"

	"github.com/phucth/discord-hook/internal/model"
)

type KeywordFilter struct {
	include        []string
	exclude        []string
	minSourceScore int
}

func NewKeywordFilter(include, exclude []string, minSourceScore int) *KeywordFilter {
	return &KeywordFilter{
		include:        include,
		exclude:        exclude,
		minSourceScore: minSourceScore,
	}
}

// Filter returns articles that match include keywords and don't match exclude keywords.
// If no include keywords are configured, all articles pass (only exclude is applied).
func (f *KeywordFilter) Filter(articles []model.Article) []model.Article {
	var result []model.Article
	for _, a := range articles {
		if f.minSourceScore > 0 && a.Score > 0 && a.Score < f.minSourceScore {
			continue
		}
		text := strings.ToLower(a.Title + " " + a.Description + " " + strings.Join(a.Tags, " "))

		if f.matchesAny(text, f.exclude) {
			continue
		}
		if len(f.include) > 0 && !f.matchesAny(text, f.include) {
			continue
		}

		result = append(result, a)
	}
	return result
}

func (f *KeywordFilter) matchesAny(text string, keywords []string) bool {
	for _, kw := range keywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}
