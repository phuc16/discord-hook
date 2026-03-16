package scorer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/phucth/discord-hook/internal/model"
)

type Scorer struct {
	apiKey    string
	modelID   string
	batchSize int
	client    *http.Client
}

func New(apiKey, modelID string, batchSize int) *Scorer {
	if batchSize == 0 {
		batchSize = 10
	}
	return &Scorer{
		apiKey:    apiKey,
		modelID:   modelID,
		batchSize: batchSize,
		client:    &http.Client{Timeout: 30 * time.Second},
	}
}

type batchInput struct {
	Idx    int    `json:"idx"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Desc   string `json:"desc"`
	Source string `json:"source"`
	Tags   []string `json:"tags,omitempty"`
}

type batchOutput struct {
	Idx      int    `json:"idx"`
	Score    int    `json:"score"`
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

// ScoreBatch scores articles in batches and returns scored articles.
// If no API key is set, uses keyword-only mode (score=8, category inferred).
func (s *Scorer) ScoreBatch(ctx context.Context, articles []model.Article) ([]model.ScoredArticle, error) {
	if s.apiKey == "" {
		slog.Info("no API key, using keyword-only mode", "articles", len(articles))
		return s.keywordOnlyScore(articles), nil
	}

	var all []model.ScoredArticle

	for i := 0; i < len(articles); i += s.batchSize {
		end := i + s.batchSize
		if end > len(articles) {
			end = len(articles)
		}
		batch := articles[i:end]

		scored, err := s.scoreSingle(ctx, batch)
		if err != nil {
			slog.Warn("LLM scoring failed for batch, using fallback", "err", err)
			for _, a := range batch {
				all = append(all, model.ScoredArticle{
					Article:  a,
					LLMScore: 5,
					Category: inferCategory(a),
					Reason:   "scoring unavailable",
					ScoredAt: time.Now(),
				})
			}
			continue
		}
		all = append(all, scored...)
	}
	return all, nil
}

func (s *Scorer) keywordOnlyScore(articles []model.Article) []model.ScoredArticle {
	result := make([]model.ScoredArticle, len(articles))
	for i, a := range articles {
		result[i] = model.ScoredArticle{
			Article:  a,
			LLMScore: 8,
			Category: inferCategory(a),
			Reason:   "keyword match",
			ScoredAt: time.Now(),
		}
	}
	return result
}

func (s *Scorer) scoreSingle(ctx context.Context, articles []model.Article) ([]model.ScoredArticle, error) {
	inputs := make([]batchInput, len(articles))
	for i, a := range articles {
		inputs[i] = batchInput{
			Idx:    i + 1,
			Title:  a.Title,
			URL:    a.URL,
			Desc:   truncate(a.Description, 200),
			Source: string(a.Source),
			Tags:   a.Tags,
		}
	}

	inputJSON, _ := json.Marshal(inputs)
	userPrompt := fmt.Sprintf(userPromptTemplate, string(inputJSON))

	respText, err := s.callAPI(ctx, userPrompt)
	if err != nil {
		return nil, err
	}

	var outputs []batchOutput
	if err := json.Unmarshal([]byte(respText), &outputs); err != nil {
		return nil, fmt.Errorf("parse LLM response: %w (body: %s)", err, truncate(respText, 200))
	}

	// Map outputs back to articles
	outputMap := make(map[int]batchOutput)
	for _, o := range outputs {
		outputMap[o.Idx] = o
	}

	var result []model.ScoredArticle
	for i, a := range articles {
		o, ok := outputMap[i+1]
		if !ok {
			o = batchOutput{Score: 5, Category: string(inferCategory(a)), Reason: "not scored"}
		}
		score := clamp(o.Score, 1, 10)
		cat := model.Category(o.Category)
		if !validCategory(cat) {
			cat = inferCategory(a)
		}

		result = append(result, model.ScoredArticle{
			Article:  a,
			LLMScore: score,
			Category: cat,
			Reason:   o.Reason,
			ScoredAt: time.Now(),
		})
	}
	return result, nil
}

type apiRequest struct {
	Model     string       `json:"model"`
	MaxTokens int          `json:"max_tokens"`
	System    string       `json:"system"`
	Messages  []apiMessage `json:"messages"`
}

type apiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type apiResponse struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func (s *Scorer) callAPI(ctx context.Context, userPrompt string) (string, error) {
	reqBody := apiRequest{
		Model:     s.modelID,
		MaxTokens: 1024,
		System:    systemPrompt,
		Messages: []apiMessage{
			{Role: "user", Content: userPrompt},
		},
	}
	bodyBytes, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.anthropic.com/v1/messages", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", s.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("API call: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("API status %d: %s", resp.StatusCode, truncate(string(respBody), 200))
	}

	var apiResp apiResponse
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return "", fmt.Errorf("parse API response: %w", err)
	}
	if len(apiResp.Content) == 0 {
		return "", fmt.Errorf("empty API response")
	}
	return apiResp.Content[0].Text, nil
}

func inferCategory(a model.Article) model.Category {
	if a.Source == model.SourceGitHubTrending {
		return model.CategoryGitHubTrending
	}

	text := strings.ToLower(a.Title + " " + a.Description + " " + strings.Join(a.Tags, " "))

	switch {
	case containsAny(text, "llm", "gpt", "claude", "copilot", "cursor", "ai ", "machine learning", "transformer", "openai", "anthropic", "gemini"):
		return model.CategoryAITools
	case containsAny(text, "arxiv", "paper", "research", "algorithm", "theorem"):
		return model.CategoryResearch
	case containsAny(text, "system design", "architecture", "scalability", "distributed", "raft", "consensus", "microservice"):
		return model.CategorySystemDesign
	case containsAny(text, "iphone", "android", "samsung", "smartphone", "pixel", "galaxy", "apple watch"):
		return model.CategoryGadgets
	default:
		return model.CategoryCoreTech
	}
}

func containsAny(text string, keywords ...string) bool {
	for _, kw := range keywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

func validCategory(c model.Category) bool {
	for _, cat := range model.AllCategories {
		if c == cat {
			return true
		}
	}
	return false
}

func clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
