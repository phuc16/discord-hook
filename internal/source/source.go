package source

import (
	"context"

	"github.com/phucth/discord-hook/internal/model"
)

// Source fetches articles from a single external source.
type Source interface {
	Name() string
	Fetch(ctx context.Context) ([]model.Article, error)
}
