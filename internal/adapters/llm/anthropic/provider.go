package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

const (
	defaultBaseURL = "https://api.anthropic.com"
	apiVersion     = "2023-06-01"
	maxBodyBytes   = 4 << 20
)

// APIError représente une réponse HTTP en erreur de l'API.
type APIError struct {
	Status  int
	Type    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("anthropic: HTTP %d (%s): %s", e.Status, e.Type, e.Message)
}

// ErrMissingAPIKey est retournée si aucune clé n'est configurée.
var ErrMissingAPIKey = errors.New("anthropic: missing API key")

type Provider struct {
	apiKey    string
	baseURL   string
	maxTokens int
	client    *http.Client
}

var _ ports.LLMProvider = (*Provider)(nil)

// New crée un adaptateur. Le timeout s'applique à chaque requête HTTP.
func New(apiKey string, maxTokens int, timeout time.Duration) *Provider {
	return &Provider{
		apiKey:    apiKey,
		baseURL:   defaultBaseURL,
		maxTokens: maxTokens,
		client:    &http.Client{Timeout: timeout},
	}
}

func (p *Provider) Name() string { return "anthropic" }

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type requestBody struct {
	Model       string    `json:"model"`
	MaxTokens   int       `json:"max_tokens"`
	Temperature float64   `json:"temperature"`
	Messages    []message `json:"messages"`
}

type responseBody struct {
	Model   string `json:"model"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func (p *Provider) Generate(ctx context.Context, req ports.Request) (ports.Response, error) {
	if p.apiKey == "" {
		return ports.Response{}, ErrMissingAPIKey
	}
	payload, err := json.Marshal(requestBody{
		Model:       req.Model,
		MaxTokens:   p.maxTokens,
		Temperature: req.Temperature,
		Messages:    []message{{Role: "user", Content: req.Prompt}},
	})
	if err != nil {
		return ports.Response{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/v1/messages", bytes.NewReader(payload))
	if err != nil {
		return ports.Response{}, err
	}
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", apiVersion)

	start := time.Now()
	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return ports.Response{}, fmt.Errorf("anthropic: request failed: %w", err)
	}
	defer httpResp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, maxBodyBytes))
	if err != nil {
		return ports.Response{}, fmt.Errorf("anthropic: read body: %w", err)
	}

	var body responseBody
	jsonErr := json.Unmarshal(raw, &body)

	if httpResp.StatusCode < 200 || httpResp.StatusCode > 299 {
		msg := body.Error.Message
		if jsonErr != nil || msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return ports.Response{}, &APIError{Status: httpResp.StatusCode, Type: body.Error.Type, Message: msg}
	}
	if jsonErr != nil {
		return ports.Response{}, fmt.Errorf("anthropic: invalid JSON response: %w", jsonErr)
	}

	var text strings.Builder
	for _, c := range body.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	return ports.Response{
		Text:    text.String(),
		Model:   body.Model,
		Usage:   ports.Usage{TokensIn: body.Usage.InputTokens, TokensOut: body.Usage.OutputTokens},
		Latency: time.Since(start),
	}, nil
}
