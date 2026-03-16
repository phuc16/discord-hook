package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/phucth/discord-hook/internal/model"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func New(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(wal)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS seen_articles (
			id         TEXT PRIMARY KEY,
			source     TEXT NOT NULL,
			first_seen DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS scored_articles (
			id           TEXT PRIMARY KEY,
			source       TEXT NOT NULL,
			title        TEXT NOT NULL,
			url          TEXT NOT NULL,
			description  TEXT,
			source_score INTEGER,
			llm_score    INTEGER NOT NULL,
			category     TEXT NOT NULL,
			reason       TEXT,
			published_at DATETIME,
			scored_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
			sent         INTEGER DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_scored_unsent ON scored_articles(sent, llm_score)`,
		`CREATE INDEX IF NOT EXISTS idx_seen_first_seen ON seen_articles(first_seen)`,
	}

	for _, q := range queries {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("exec %q: %w", q[:40], err)
		}
	}
	return nil
}

// FilterNew returns only articles that haven't been seen before, and marks them as seen.
func (s *Store) FilterNew(ctx context.Context, articles []model.Article) ([]model.Article, error) {
	if len(articles) == 0 {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var newArticles []model.Article
	for _, a := range articles {
		var exists int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM seen_articles WHERE id = ?", a.ID).Scan(&exists)
		if err == sql.ErrNoRows {
			_, err = tx.ExecContext(ctx,
				"INSERT INTO seen_articles (id, source) VALUES (?, ?)",
				a.ID, string(a.Source))
			if err != nil {
				return nil, err
			}
			newArticles = append(newArticles, a)
		} else if err != nil {
			return nil, err
		}
	}

	return newArticles, tx.Commit()
}

func (s *Store) SaveScored(ctx context.Context, articles []model.ScoredArticle) error {
	if len(articles) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT OR REPLACE INTO scored_articles
		(id, source, title, url, description, source_score, llm_score, category, reason, published_at, scored_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, a := range articles {
		_, err := stmt.ExecContext(ctx,
			a.ID, string(a.Source), a.Title, a.URL, a.Description,
			a.Score, a.LLMScore, string(a.Category), a.Reason,
			formatTime(a.PublishedAt), formatTime(a.ScoredAt),
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UnsentByDigestType(ctx context.Context, dt model.DigestType) ([]model.ScoredArticle, error) {
	threshold := dt.ScoreThreshold()
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source, title, url, description, source_score,
		       llm_score, category, reason, published_at, scored_at
		FROM scored_articles
		WHERE sent = 0 AND llm_score >= ?
		ORDER BY llm_score DESC, scored_at DESC
	`, threshold)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var articles []model.ScoredArticle
	for rows.Next() {
		var a model.ScoredArticle
		var pubAt, scoredAt sql.NullString
		err := rows.Scan(
			&a.ID, &a.Source, &a.Title, &a.URL, &a.Description,
			&a.Score, &a.LLMScore, &a.Category, &a.Reason,
			&pubAt, &scoredAt,
		)
		if err != nil {
			return nil, err
		}
		if pubAt.Valid {
			a.PublishedAt = parseTime(pubAt.String)
		}
		if scoredAt.Valid {
			a.ScoredAt = parseTime(scoredAt.String)
		}
		articles = append(articles, a)
	}
	return articles, rows.Err()
}

func (s *Store) MarkSent(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf("UPDATE scored_articles SET sent = 1 WHERE id IN (%s)", strings.Join(placeholders, ",")),
		args...,
	)
	return err
}

func (s *Store) Cleanup(ctx context.Context, olderThan time.Duration) error {
	cutoff := time.Now().Add(-olderThan)
	_, err := s.db.ExecContext(ctx, "DELETE FROM seen_articles WHERE first_seen < ?", cutoff)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM scored_articles WHERE scored_at < ?", cutoff)
	return err
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func parseTime(s string) time.Time {
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05-07:00",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
