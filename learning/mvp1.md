# Carnet d'apprentissage — MVP 1

## Étape 1 — Workspace local en lecture seule

### Décisions prises

- **Chemin vide** : `Resolve("")` est traité comme `"."` (la racine).
- **Symlinks dans `ListFiles`** : listés avec `Size 0` et `IsDir false`, jamais suivis. La cible n'est pas exposée ; `ReadFile` et `ListFiles` sur le lien passent par `Resolve` et sont refusés s'il sort de la racine.
- **`.git/`** : listable. Pas de récursion dans `ListFiles` ; le sujet reviendra avec `search_text`.
- **Ordre des contrôles** : les `..` sont rejetés avant tout accès disque (pas d'oracle d'existence hors racine) ; le contrôle d'appartenance se fait après `EvalSymlinks`, avec `filepath.Rel` (pas de préfixe nu).
- **Troncature** : détectée par un octet (ou une entrée) sentinelle, donc pas de faux positif quand le résultat fait exactement la limite.

### Limites connues

- **TOCTOU** : entre `Resolve` et l'ouverture, un lien peut changer. Accepté au MVP 1 (lecture seule, dépôt local).
- **UTF-8** : une troncature d'octets peut couper un caractère multi-octets.
- **`os.ReadDir`** charge tout le dossier en mémoire : `maxEntries` borne la sortie, pas la mémoire.
- **Tests de symlinks** : ignorés (`SKIP`) sous Windows sans privilège. À exécuter sous Linux, WSL ou CI : ce sont les plus importants de l'étape.
- **`-race`** non exécuté (cgo indisponible sur la machine de développement).

### Observations / surprises

_à compléter_

## Étape 3 — Outils en lecture seule (`internal/tools/fs`)

### Décisions prises

- **Erreurs** : `toolError` à message fixe (sans chemin absolu), qui garde `errors.Is` via `Unwrap`. La boucle d'agent renverra `err.Error()` au modèle.
- **`search_text`** : récursion dans l'outil (largeur d'abord) avec `ListFiles` + `ReadFile` ; le port `Workspace` ne change pas.
- **Recherche littérale** (sous-chaîne), sensible à la casse par défaut. Pas de regex.
- **Exclusions de la recherche** : `.git`, `node_modules`, `traces`.
- **Fichiers sensibles** : `read_file` et `search_text` refusent `.env`, `.env.*` (sauf `.example` / `.sample`) et le contenu de `.git/`, sur le chemin demandé **et** le chemin canonique (un lien vers `.env` est refusé). `list_files` montre les noms.
- **Plafonds** : outils < registre. `read_file` 32 Ko max (8 Ko par défaut) ; registre à régler à `MaxOutputBytes` ≥ 40 000 (48 Ko) et `Timeout` ≈ 10 s.
- **Résultat partiel** : `search_text` dit toujours pourquoi (limite de résultats, de fichiers, d'octets, dossier partiel, fichier lu en partie).

### Limites connues

- Les fichiers de plus de 256 Ko ne sont cherchés que sur leurs 256 premiers Ko.
- La liste de noms sensibles ne détecte pas une copie d'un secret sous un autre nom.
- « n'est pas un dossier / un fichier » est rendu comme « accès impossible » (peu informatif pour le modèle).
- Le détail réel des erreurs n'est visible que dans la trace (à brancher à l'étape 5).
- `Resolve` est appelé plusieurs fois par recherche (coût accepté).
- Tests de symlinks de l'étape (`TestIntegrationSymlinks`) ignorés sous Windows sans privilège : à exécuter sous Linux, WSL ou CI.
- TOCTOU hérité de l'étape 1.

### À surveiller à l'étape 5

Configurer le registre comme ci-dessus ; renvoyer `err.Error()` (et non la chaîne complète) au modèle ; tracer le détail des erreurs.
