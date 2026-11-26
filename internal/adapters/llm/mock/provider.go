package mock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

var (
	// ErrNoFixture est retournée quand aucun enregistrement ne correspond au prompt.
	ErrNoFixture = errors.New("mock: no fixture for prompt")
	// ErrSimulatedAPI est retournée pour une fixture qui simule une erreur API.
	ErrSimulatedAPI = errors.New("mock: simulated API error")
)

// Fixture est une réponse enregistrée, rejouée de façon déterministe.
type Fixture struct {
	Prompt    string `json:"prompt"`
	Response  string `json:"response"`
	Model     string `json:"model"`
	TokensIn  int    `json:"tokens_in"`
	TokensOut int    `json:"tokens_out"`
	// Error non vide : l'appel échoue avec ErrSimulatedAPI.
	Error string `json:"error"`
}

// MockLLMProvider rejoue des réponses depuis des fixtures, sans réseau ni clé API.
type MockLLMProvider struct {
	fixtures map[string]Fixture
}

var _ ports.LLMProvider = (*MockLLMProvider)(nil)

// New construit un mock à partir d'une liste de fixtures.
func New(fixtures []Fixture) *MockLLMProvider {
	m := &MockLLMProvider{fixtures: make(map[string]Fixture, len(fixtures))}
	for _, f := range fixtures {
		m.fixtures[f.Prompt] = f
	}
	return m
}

// NewFromFile charge les fixtures depuis un fichier JSON (tableau de Fixture).
func NewFromFile(path string) (*MockLLMProvider, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("mock: read fixtures: %w", err)
	}
	var fixtures []Fixture
	if err := json.Unmarshal(data, &fixtures); err != nil {
		return nil, fmt.Errorf("mock: parse fixtures %s: %w", path, err)
	}
	return New(fixtures), nil
}

func (m *MockLLMProvider) Name() string { return "mock" }

func (m *MockLLMProvider) Generate(ctx context.Context, req ports.Request) (ports.Response, error) {
	if err := ctx.Err(); err != nil {
		return ports.Response{}, err
	}
	f, ok := m.fixtures[req.Prompt]
	if !ok {
		return ports.Response{}, fmt.Errorf("%w: %q", ErrNoFixture, req.Prompt)
	}
	if f.Error != "" {
		return ports.Response{}, fmt.Errorf("%w: %s", ErrSimulatedAPI, f.Error)
	}
	return ports.Response{
		Text:  f.Response,
		Model: f.Model,
		Usage: ports.Usage{TokensIn: f.TokensIn, TokensOut: f.TokensOut},
	}, nil
}
