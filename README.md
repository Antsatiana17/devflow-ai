# devflow-ai

Plateforme personnelle d'ingénierie logicielle agentique (orchestrateur en Go).
Roadmap : `docs/devflow_ai_roadmap_v2_4.md`.

## Démarrage

```sh
cp .env.example .env     # puis renseigner la clé du fournisseur choisi
go test ./...            # sans réseau ni clé (MockLLMProvider)
go run ./cmd/devflow "Explique le développement agentique"
```

## Configuration (`.env`)

| Variable | Défaut | Rôle |
|---|---|---|
| `LLM_PROVIDER` | `mock` | `mock`, `anthropic` ou `gemini` |
| `LLM_MODEL` | `claude-haiku-5-5` (`gemini-2.5-flash` pour gemini) | Modèle |
| `LLM_TEMPERATURE` | `0` | Température |
| `LLM_TIMEOUT_SECONDS` | `30` | Timeout par requête HTTP |
| `LLM_MAX_TOKENS` | `1024` | Tokens de sortie max |
| `ANTHROPIC_API_KEY` / `GEMINI_API_KEY` | | Clés (jamais committées) |

Gemini (free tier) : quota limité par modèle et par jour ; un quota journalier épuisé n'est pas retenté et renvoie une erreur (code de sortie 1).

Les traces JSONL de chaque exécution sont écrites dans `traces/<run_id>.jsonl`.
