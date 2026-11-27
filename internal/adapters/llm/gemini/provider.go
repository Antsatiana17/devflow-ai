package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

const (
	defaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"
	defaultModel   = "gemini-2.5-flash"
	maxBodyBytes   = 4 << 20
	// maxRetryAfter : au-delà, on n'attend pas et on remonte l'erreur.
	maxRetryAfter = 10 * time.Second
)

type Provider struct {
	apiKey    string
	baseURL   string
	maxTokens int
	client    *http.Client

	maxRetries int
	retryDelay time.Duration
}

// --- Requête ---

type part struct {
	Text string `json:"text"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type generationConfig struct {
	Temperature     float64 `json:"temperature"`
	MaxOutputTokens int     `json:"maxOutputTokens"`
}

type requestBody struct {
	Contents         []content        `json:"contents"`
	GenerationConfig generationConfig `json:"generationConfig"`
}

// Response.
type responseBody struct {
	Candidates []struct {
		Content      content `json:"content"`
		FinishReason string  `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	ModelVersion string `json:"modelVersion"`
	Error        struct {
		Code    int               `json:"code"`
		Status  string            `json:"status"`
		Message string            `json:"message"`
		Details []json.RawMessage `json:"details"`
	} `json:"error"`
}

// APIError représente une réponse HTTP en erreur de l'API.
type APIError struct {
	Status  int
	Code    int
	Message string
	// RetryAfter est le délai suggéré par l'API (RetryInfo), 0 si absent.
	RetryAfter time.Duration
	// DailyQuota est vrai si le quota journalier est épuisé (retry inutile).
	DailyQuota bool
}

// Error implements [error].
func (a *APIError) Error() string {
	return fmt.Sprintf("gemini: HTTP %d (%d): %s", a.Status, a.Code, a.Message)
}

// ErrMissingAPIKey est retournée si aucune clé n'est configurée.
var ErrMissingAPIKey = errors.New("gemini: missing API key")

var _ ports.LLMProvider = (*Provider)(nil)

// New crée un adaptateur. Le timeout s'applique à chaque requête HTTP.
func New(apiKey string, maxTokens int, timeout time.Duration) *Provider {
	return &Provider{
		apiKey:     apiKey,
		baseURL:    defaultBaseURL,
		maxTokens:  maxTokens,
		client:     &http.Client{Timeout: timeout},
		maxRetries: 3,
		retryDelay: 500 * time.Millisecond,
	}
}

// Generate implements [ports.LLMProvider].
func (p *Provider) Generate(ctx context.Context, req ports.Request) (ports.Response, error) {
	if p.apiKey == "" {
		return ports.Response{}, ErrMissingAPIKey
	}

	rqBody := requestBody{
		Contents: []content{
			{
				Role: "user",
				Parts: []part{
					{
						Text: req.Prompt,
					},
				},
			},
		},
		GenerationConfig: generationConfig{
			Temperature:     req.Temperature,
			MaxOutputTokens: p.maxTokens,
		},
	}

	payload, err := json.Marshal(rqBody)
	if err != nil {
		return ports.Response{}, err
	}

	modelName := req.Model
	if modelName == "" {
		modelName = defaultModel
	}
	endpoint := fmt.Sprintf(
		"%s/models/%s:generateContent",
		p.baseURL,
		url.PathEscape(modelName),
	)

	start := time.Now()
	var body responseBody
	for attempt := 0; ; attempt++ {
		body, err = p.doOnce(ctx, endpoint, payload)
		if err == nil || attempt >= p.maxRetries || !retryable(err) {
			break
		}
		delay := p.retryDelay << attempt
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
			delay = apiErr.RetryAfter
		}
		select {
		case <-ctx.Done():
			return ports.Response{}, ctx.Err()
		case <-time.After(delay):
		}
	}
	if err != nil {
		return ports.Response{}, err
	}

	var text strings.Builder

	if len(body.Candidates) == 0 {
		if body.PromptFeedback.BlockReason != "" {
			return ports.Response{}, fmt.Errorf("gemini: response blocked: %s", body.PromptFeedback.BlockReason)
		}
		return ports.Response{}, errors.New("gemini: response has no candidates")
	}

	for _, part := range body.Candidates[0].Content.Parts {
		text.WriteString(part.Text)
	}

	model := body.ModelVersion
	if model == "" {
		model = modelName
	}

	return ports.Response{
		Text:    text.String(),
		Model:   model,
		Usage:   ports.Usage{TokensIn: body.UsageMetadata.PromptTokenCount, TokensOut: body.UsageMetadata.CandidatesTokenCount},
		Latency: time.Since(start),
	}, nil
}

// Name implements [ports.LLMProvider].
func (p *Provider) Name() string {
	return "gemini"
}

// retryable indique si l'erreur est transitoire (surcharge, quota, erreur serveur).
func retryable(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.DailyQuota || apiErr.RetryAfter > maxRetryAfter {
		return false
	}
	switch apiErr.Status {
	case http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// doOnce exécute une requête HTTP et décode la réponse.
func (p *Provider) doOnce(ctx context.Context, endpoint string, payload []byte) (responseBody, error) {
	var body responseBody
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return body, err
	}
	httpReq.Header.Set("x-goog-api-key", p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return body, fmt.Errorf("gemini: request failed: %w", err)
	}
	defer httpResp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, maxBodyBytes))
	if err != nil {
		return body, fmt.Errorf("gemini: read body: %w", err)
	}

	jsonErr := json.Unmarshal(raw, &body)
	if httpResp.StatusCode < 200 || httpResp.StatusCode > 299 {
		msg := body.Error.Message
		if jsonErr != nil || msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		apiErr := &APIError{Status: httpResp.StatusCode, Code: body.Error.Code, Message: msg}
		apiErr.RetryAfter, apiErr.DailyQuota = parseErrorDetails(body.Error.Details, msg)
		return body, apiErr
	}
	if jsonErr != nil {
		return body, fmt.Errorf("gemini: invalid JSON response: %w", jsonErr)
	}
	return body, nil
}

// parseErrorDetails extrait le délai de retry (RetryInfo) et détecte un quota journalier.
func parseErrorDetails(details []json.RawMessage, msg string) (time.Duration, bool) {
	var retryAfter time.Duration
	daily := strings.Contains(strings.ToLower(msg), "per day")
	for _, raw := range details {
		var d struct {
			RetryDelay string `json:"retryDelay"`
			Violations []struct {
				QuotaID string `json:"quotaId"`
			} `json:"violations"`
		}
		if json.Unmarshal(raw, &d) != nil {
			continue
		}
		if d.RetryDelay != "" {
			if dur, err := time.ParseDuration(d.RetryDelay); err == nil {
				retryAfter = dur
			}
		}
		for _, v := range d.Violations {
			if strings.Contains(v.QuotaID, "PerDay") {
				daily = true
			}
		}
	}
	return retryAfter, daily
}
