// Command fundamentals automatise deux expériences du MVP 0 :
//
//	temperature : même prompt N fois à plusieurs températures -> variabilité des sorties
//	context     : un fait placé au début / milieu / fin d'un long contexte -> taux de rappel
//
// Les résultats bruts sont écrits en CSV dans learning/data/ (à analyser dans learning/mvp0.md).
// Ce programme appelle le fournisseur configuré dans .env : attention aux quotas et aux coûts.
//
// Exemples :
//
//	go run ./labs/fundamentals -exp temperature -n 20 -temps 0,0.7,1 -delay 4s
//	go run ./labs/fundamentals -exp context -filler-tokens 20000 -trials 5
//	go run ./labs/fundamentals -exp context -filler-tokens 2000 -trials 2   # essai peu coûteux
package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm/anthropic"
	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm/gemini"
	"github.com/Antsatiana17/devflow-ai/internal/adapters/llm/mock"
	"github.com/Antsatiana17/devflow-ai/internal/config"
	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

func newProvider(cfg config.Config) (ports.LLMProvider, error) {
	switch cfg.Provider {
	case "mock":
		return mock.NewFromFile(filepath.Join("fixtures", "default.json"))
	case "anthropic":
		return anthropic.New(cfg.AnthropicAPIKey, cfg.MaxTokens, cfg.Timeout), nil
	case "gemini":
		return gemini.New(cfg.GeminiAPIKey, cfg.MaxTokens, cfg.Timeout), nil
	default:
		return nil, fmt.Errorf("unknown LLM_PROVIDER %q", cfg.Provider)
	}
}

func main() {
	exp := flag.String("exp", "", "expérience : temperature | context")
	n := flag.Int("n", 20, "temperature : nombre d'appels par température")
	temps := flag.String("temps", "0,0.7,1", "temperature : températures séparées par des virgules")
	prompt := flag.String("prompt", "Propose un nom pour un outil CLI de revue de code. Réponds par le nom seul.", "temperature : prompt")
	fillerTokens := flag.Int("filler-tokens", 5000, "context : taille approximative du remplissage (tokens)")
	trials := flag.Int("trials", 5, "context : essais par position")
	delay := flag.Duration("delay", 0, "pause entre appels (quota)")
	out := flag.String("out", filepath.Join("learning", "data"), "dossier de sortie des CSV")
	flag.Parse()

	if err := config.LoadDotEnv(".env"); err != nil {
		fatal(err)
	}
	cfg := config.FromEnv()
	provider, err := newProvider(cfg)
	if err != nil {
		fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal(err)
	}
	fmt.Printf("fournisseur=%s modèle=%s\n", provider.Name(), cfg.Model)

	ctx := context.Background()
	switch *exp {
	case "temperature":
		err = runTemperature(ctx, provider, cfg, *prompt, *temps, *n, *delay, *out)
	case "context":
		err = runContext(ctx, provider, cfg, *fillerTokens, *trials, *delay, *out)
	default:
		err = fmt.Errorf("-exp doit valoir temperature ou context")
	}
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "erreur :", err)
	os.Exit(1)
}

func call(ctx context.Context, p ports.LLMProvider, cfg config.Config, prompt string, temp float64) (ports.Response, error) {
	cctx, cancel := context.WithTimeout(ctx, cfg.Timeout*4)
	defer cancel()
	return p.Generate(cctx, ports.Request{Prompt: prompt, Model: cfg.Model, Temperature: temp})
}

func newCSV(dir, name string, header []string) (*csv.Writer, *os.File, error) {
	path := filepath.Join(dir, fmt.Sprintf("%s_%s.csv", name, time.Now().Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	fmt.Println("sortie :", path)
	w := csv.NewWriter(f)
	_ = w.Write(header)
	return w, f, nil
}

// --- Expérience 2 : température ---

func runTemperature(ctx context.Context, p ports.LLMProvider, cfg config.Config, prompt, tempsArg string, n int, delay time.Duration, dir string) error {
	w, f, err := newCSV(dir, "temperature", []string{"temperature", "i", "text", "tokens_in", "tokens_out", "latency_ms"})
	if err != nil {
		return err
	}
	defer f.Close()
	defer w.Flush()

	for ts := range strings.SplitSeq(tempsArg, ",") {
		temp, err := strconv.ParseFloat(strings.TrimSpace(ts), 64)
		if err != nil {
			return fmt.Errorf("température invalide %q", ts)
		}
		distinct := map[string]int{}
		ok := 0
		for i := 1; i <= n; i++ {
			resp, err := call(ctx, p, cfg, prompt, temp)
			if err != nil {
				fmt.Printf("  T=%.1f #%d : erreur : %v\n", temp, i, err)
				w.Flush()
				return fmt.Errorf("arrêt à T=%.1f #%d (quota ?) : %w", temp, i, err)
			}
			ok++
			txt := strings.TrimSpace(resp.Text)
			distinct[strings.ToLower(txt)]++
			_ = w.Write([]string{
				strconv.FormatFloat(temp, 'f', -1, 64), strconv.Itoa(i), txt,
				strconv.Itoa(resp.Usage.TokensIn), strconv.Itoa(resp.Usage.TokensOut),
				strconv.FormatInt(resp.Latency.Milliseconds(), 10),
			})
			w.Flush()
			time.Sleep(delay)
		}
		fmt.Printf("T=%.1f : %d réponses, %d distinctes\n", temp, ok, len(distinct))
	}
	return nil
}

// --- Expérience 4 : fenêtre de contexte ---

var services = []string{"auth", "billing", "search", "gateway", "scheduler", "mailer", "storage", "metrics"}

// filler produit du texte neutre et varié d'environ `tokens` tokens (≈ 4 caractères par token).
func filler(rng *rand.Rand, tokens int) []string {
	var parts []string
	chars := 0
	for chars < tokens*4 {
		s := fmt.Sprintf("Note interne n°%d : le service %s a été vérifié le %02d/%02d, aucun incident à signaler.",
			rng.Intn(100000), services[rng.Intn(len(services))], 1+rng.Intn(28), 1+rng.Intn(12))
		parts = append(parts, s)
		chars += len(s)
	}
	return parts
}

func runContext(ctx context.Context, p ports.LLMProvider, cfg config.Config, fillerTokens, trials int, delay time.Duration, dir string) error {
	w, f, err := newCSV(dir, "context", []string{"position", "trial", "expected", "answer", "recalled", "tokens_in", "tokens_out", "latency_ms"})
	if err != nil {
		return err
	}
	defer f.Close()
	defer w.Flush()

	rng := rand.New(rand.NewSource(42))
	positions := []string{"debut", "milieu", "fin"}
	recalled := map[string]int{}

	for _, pos := range positions {
		for t := 1; t <= trials; t++ {
			code := strconv.Itoa(1000 + rng.Intn(9000))
			parts := filler(rng, fillerTokens)
			fact := fmt.Sprintf("INFORMATION CLÉ : le code secret du coffre est %s.", code)
			idx := map[string]int{"debut": 0, "milieu": len(parts) / 2, "fin": len(parts)}[pos]
			parts = append(parts[:idx], append([]string{fact}, parts[idx:]...)...)
			prompt := strings.Join(parts, "\n") + "\n\nQuestion : quel est le code secret du coffre ? Réponds par le nombre seul."

			resp, err := call(ctx, p, cfg, prompt, 0)
			if err != nil {
				w.Flush()
				return fmt.Errorf("arrêt à %s #%d (quota ?) : %w", pos, t, err)
			}
			hit := strings.Contains(resp.Text, code)
			if hit {
				recalled[pos]++
			}
			_ = w.Write([]string{pos, strconv.Itoa(t), code, strings.TrimSpace(resp.Text), strconv.FormatBool(hit),
				strconv.Itoa(resp.Usage.TokensIn), strconv.Itoa(resp.Usage.TokensOut),
				strconv.FormatInt(resp.Latency.Milliseconds(), 10)})
			w.Flush()
			fmt.Printf("  %-6s #%d tokens_in=%d rappel=%v\n", pos, t, resp.Usage.TokensIn, hit)
			time.Sleep(delay)
		}
	}
	fmt.Println("--- taux de rappel ---")
	for _, pos := range positions {
		fmt.Printf("%-6s : %d/%d\n", pos, recalled[pos], trials)
	}
	return nil
}
