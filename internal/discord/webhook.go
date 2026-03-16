package discord

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

type Client struct {
	username  string
	avatarURL string
	http      *http.Client
}

func NewClient(username, avatarURL string) *Client {
	return &Client{
		username:  username,
		avatarURL: avatarURL,
		http:      &http.Client{Timeout: 10 * time.Second},
	}
}

// Embed represents a Discord embed object.
type Embed struct {
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	URL         string       `json:"url,omitempty"`
	Color       int          `json:"color,omitempty"`
	Footer      *EmbedFooter `json:"footer,omitempty"`
	Timestamp   string       `json:"timestamp,omitempty"`
}

type EmbedFooter struct {
	Text string `json:"text"`
}

type webhookPayload struct {
	Username  string  `json:"username,omitempty"`
	AvatarURL string  `json:"avatar_url,omitempty"`
	Content   string  `json:"content,omitempty"`
	Embeds    []Embed `json:"embeds,omitempty"`
}

// SendEmbeds sends up to 10 embeds to a Discord webhook URL.
func (c *Client) SendEmbeds(webhookURL string, embeds []Embed) error {
	// Discord limit: 10 embeds per message
	for i := 0; i < len(embeds); i += 10 {
		end := i + 10
		if end > len(embeds) {
			end = len(embeds)
		}

		payload := webhookPayload{
			Username:  c.username,
			AvatarURL: c.avatarURL,
			Embeds:    embeds[i:end],
		}

		if err := c.send(webhookURL, payload); err != nil {
			return err
		}

		// Respect rate limits between batches
		if end < len(embeds) {
			time.Sleep(1 * time.Second)
		}
	}
	return nil
}

// SendText sends a plain text message to a Discord webhook URL.
func (c *Client) SendText(webhookURL, content string) error {
	payload := webhookPayload{
		Username:  c.username,
		AvatarURL: c.avatarURL,
		Content:   content,
	}
	return c.send(webhookURL, payload)
}

func (c *Client) send(webhookURL string, payload webhookPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	resp, err := c.http.Post(webhookURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("send webhook: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := resp.Header.Get("Retry-After")
		if secs, err := strconv.Atoi(retryAfter); err == nil {
			slog.Warn("discord rate limited, waiting", "retry_after", secs)
			time.Sleep(time.Duration(secs) * time.Second)
			// Retry once
			resp2, err := c.http.Post(webhookURL, "application/json", bytes.NewReader(body))
			if err != nil {
				return fmt.Errorf("retry webhook: %w", err)
			}
			defer resp2.Body.Close()
			if resp2.StatusCode >= 400 {
				b, _ := io.ReadAll(resp2.Body)
				return fmt.Errorf("retry failed: status %d: %s", resp2.StatusCode, string(b))
			}
			return nil
		}
	}

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("webhook error: status %d: %s", resp.StatusCode, string(b))
	}

	return nil
}
