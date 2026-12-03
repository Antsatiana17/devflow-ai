# MVP 1, étape 3 : les trois outils (guide d'implémentation détaillé)

Ce guide est **tranché** : toutes les décisions sont prises (section 1) et motivées. Il s'appuie sur le code existant :

- `internal/ports/tool.go` (contrat `Tool`, `ToolResult`, `Permission`, erreurs) ;
- `internal/ports/workspace.go` (contrat `Workspace`, `FileInfo`, erreurs) ;
- `internal/adapters/workspace/local/` (étape 1) ;
- `internal/tools/registry.go` et `schema.go` (étape 2) ;
- `go.mod` : module `github.com/Antsatiana17/devflow-ai`, Go 1.26 (les builtins `min` et `max` sont disponibles).

---

## 1. Décisions tranchées

| # | Sujet | Décision | Pourquoi |
|---|---|---|---|
| D1 | Erreurs des outils | `Execute` renvoie une **erreur Go typée** (`toolError`), au message fixe et sans chemin absolu. La boucle d'agent (étape 5) la convertit en observation. | `errors.Is` reste utilisable dans les tests ; le message vu par le LLM est maîtrisé ; pas de convention de texte à parser. |
| D2 | `search_text` | **Récursion dans l'outil** avec `ListFiles` + `ReadFile`. Le port `Workspace` ne change pas. | La sécurité des chemins reste dans le workspace ; pas de nouvelle méthode à tester sur le port, le faux et l'adaptateur. |
| D3 | Type de recherche | **Littérale** (sous-chaîne), sensible à la casse par défaut. Pas de regex. | Le validateur n'a pas `pattern` ; une sous-chaîne suffit pour s'orienter ; coût borné et prévisible. |
| D4 | Exclusions de `search_text` | `.git`, `node_modules`, `traces` ne sont **pas parcourus**. | Bruit énorme et sans valeur pour le LLM ; `traces` contient les journaux de l'agent lui-même. |
| D5 | Fichiers sensibles (ajout) | `read_file` et `search_text` **refusent** `.env`, `.env.*` (sauf `.env.example`, `.env.sample`) et tout ce qui est sous `.git/`. `list_files` les montre (un nom n'est pas un secret). | Le modèle manipulé par un README piégé n'a pas besoin des clés API ; `docs/threat_model.md` les classe comme actif. Le workspace garantit « dans la racine », pas « non secret » : c'est une règle de **politique**, donc elle vit dans les outils. |
| D6 | Plafonds | Plafonds des outils **inférieurs** au plafond du registre (`MaxOutputBytes`). | Si l'outil tronque lui-même, il peut dire « reprendre à offset=N ». Si c'est le registre qui coupe, la coupe est aveugle. |

> D5 dépasse la liste de décisions initiale. C'est une recommandation de sécurité ; elle se retire en supprimant l'appel à `denySensitive` (section 3.3).

---

## 2. Principe et architecture

Chaque outil est une enveloppe de `ports.Workspace` qui implémente `ports.Tool`. Il fait quatre choses :

1. décoder le JSON d'entrée ;
2. appliquer ses plafonds et sa politique (D5) ;
3. appeler le workspace ;
4. formater un texte lisible par le modèle, avec la troncature signalée.

```
LLM ──JSON──▶ Registry.Execute ──▶ outil.Execute ──▶ Workspace.{ListFiles,ReadFile}
              (existence, perm.,    (décodage, plafonds,   (Resolve : racine, symlinks)
               schéma, timeout,      politique, format)
               plafond global)
```

**Règles fixes :**

- Le package n'importe jamais `os`. Les chemins sont de simples chaînes relatives à la racine, avec le séparateur `/`, manipulées avec le package `path` (jamais `path/filepath`, qui dépend de l'OS).
- Les trois outils ont `Permission() == ports.PermRead`.
- Un constructeur par outil, qui prend un `ports.Workspace`. Les tests injectent donc un faux.
- Le contenu lu est **non fiable**. Un outil le formate, ne l'interprète jamais.

### Organisation des fichiers

```
internal/tools/fs/
├── common.go          # plafonds, décodage, erreurs, politique D5, helpers de texte
├── list_files.go
├── read_file.go
├── search_text.go
├── fakews_test.go     # faux workspace en mémoire
├── fs_test.go         # tests unitaires des trois outils
└── integration_test.go  # registre réel + workspace local réel
```

Le sous-package `fs` importe `ports` seulement, pas `tools` : pas de cycle, et `registry.go` reste générique. Le câblage (`reg.Register(fs.NewListFiles(ws))`) se fera dans `cmd/devflow` à l'étape 5.

---

## 3. `common.go`

### 3.1 Plafonds

Les valeurs sont des **constantes nommées**, regroupées et commentées. On les change en un seul endroit.

| Constante | Valeur | Rôle |
|---|---|---|
| `maxListEntries` | 200 | entrées renvoyées par `list_files` |
| `defaultReadBytes` | 8 Ko (8192) | lecture par défaut de `read_file` |
| `maxReadBytes` | 32 Ko (32768) | plafond de `read_file` |
| `maxSearchResults` | 50 | correspondances renvoyées |
| `defaultSearchResults` | 20 | si `max_results` est absent |
| `maxSearchFiles` | 2000 | fichiers lus par recherche |
| `maxSearchFileBytes` | 256 Ko | octets lus par fichier |
| `maxSearchTotalBytes` | 16 Mo | octets lus au total par recherche |
| `maxSearchDepth` | 20 | profondeur de récursion |
| `maxSearchDirEntries` | 1000 | entrées lues par dossier pendant une recherche |
| `maxMatchLineRunes` | 200 | longueur d'une ligne affichée |

**Cohérence avec le registre (D6).** La sortie la plus grosse d'un outil est celle de `read_file` : 32 768 octets de contenu, plus un entête et un pied d'environ 200 octets. Le registre doit donc être configuré avec `MaxOutputBytes` **au moins égal à 40 000** (proposition : 48 Ko), et `Timeout` d'environ 10 s. À noter dans le câblage de l'étape 5. Si `MaxOutputBytes` est plus petit que le plafond d'un outil, c'est le registre qui coupe et le conseil « reprendre à offset=N » disparaît.

Un test (section 8) garantit cette cohérence en exécutant le pire cas de chaque outil à travers un registre configuré comme prévu.

### 3.2 Décodage strict

```go
// decode remplit v depuis l'entrée JSON de l'outil. Le registre a déjà validé
// le schéma ; ce décodage est une seconde ceinture (champs inconnus refusés,
// entrée vide ou null traitée comme {}).
func decode(input json.RawMessage, v any) error {
	if len(bytes.TrimSpace(input)) == 0 || string(bytes.TrimSpace(input)) == "null" {
		input = json.RawMessage(`{}`)
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &toolError{kind: ports.ErrInvalidInput, msg: "arguments invalides"}
	}
	return nil
}
```

Les structs d'entrée utilisent des **pointeurs** pour les champs facultatifs (`*int64`, `*bool`). On distingue ainsi « absent » de « zéro » : `offset: 0` est valide, `max_bytes: 0` ne l'est pas (le schéma le refuse déjà avec `minimum: 1`).

### 3.3 Erreurs (D1)

```go
// toolError est l'erreur renvoyée au registre puis à la boucle d'agent.
// msg est le seul texte destiné au LLM : fixe, sans chemin absolu ni détail système.
// kind permet errors.Is (ports.ErrOutsideWorkspace, ports.ErrNotFound, ...).
type toolError struct {
	kind error
	msg  string
}

func (e *toolError) Error() string { return e.msg }
func (e *toolError) Unwrap() error { return e.kind }
```

Mapping des erreurs du workspace (une seule fonction, utilisée par les trois outils) :

```go
func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err // le registre sait les distinguer
	case errors.Is(err, ports.ErrOutsideWorkspace):
		return &toolError{kind: ports.ErrOutsideWorkspace, msg: "chemin refusé : hors du dépôt"}
	case errors.Is(err, ports.ErrNotFound):
		return &toolError{kind: ports.ErrNotFound, msg: "chemin introuvable"}
	default:
		// Le détail (souvent un chemin absolu) ne sort pas. Il faudra le tracer
		// côté agent (étape 5) ; ici on ne garde qu'un message générique.
		return &toolError{kind: err, msg: "accès impossible"}
	}
}
```

Erreurs de **politique** (D5) : `&toolError{kind: ports.ErrDenied, msg: "fichier protégé : lecture refusée"}`. Les erreurs « c'est un dossier » ou « binaire » ne sont pas des erreurs : ce sont des sorties normales (sections 5 et 6).

> Pour l'étape 5 : la boucle d'agent doit renvoyer `err.Error()` au modèle comme observation, pas `fmt.Sprintf("%+v", err)`. Le message complet de la chaîne `Unwrap` ne doit pas fuiter.

### 3.4 Politique des fichiers sensibles (D5)

```go
// denySensitive refuse la lecture de fichiers qui contiennent typiquement des
// secrets. rel est le chemin demandé ; resolved est le chemin canonique renvoyé
// par ws.Resolve (il capte un lien symbolique dont la cible est .env).
func denySensitive(rel, resolved string) error {
	if isSensitive(rel) || isSensitive(resolved) {
		return &toolError{kind: ports.ErrDenied, msg: "fichier protégé : lecture refusée"}
	}
	return nil
}

func isSensitive(p string) bool {
	p = strings.ReplaceAll(p, `\`, "/")
	segs := strings.Split(p, "/")
	for i, s := range segs {
		low := strings.ToLower(s)
		if low == ".git" && i < len(segs)-1 { // contenu de .git ; le dossier lui-même se liste
			return true
		}
		if low == ".env" || (strings.HasPrefix(low, ".env.") &&
			low != ".env.example" && low != ".env.sample") {
			return true
		}
	}
	return false
}
```

Points d'attention :

- On teste **le chemin demandé et le chemin canonique**. Ainsi `notes.txt` (lien vers `.env`) est refusé. Le chemin canonique est absolu : c'est acceptable ici, car on le compare seulement par segments, on ne l'affiche jamais.
- Casse : `.ENV` doit être refusé (Windows ignore la casse), d'où `ToLower`.
- Limite assumée : une **copie** du secret sous un autre nom (`config.bak`) n'est pas détectée. Une liste de noms n'est pas une garantie. À noter dans le carnet.
- `list_files` ne l'applique pas : voir qu'un `.env` existe est utile et sans risque.

### 3.5 Helpers de texte

```go
// formatBytes : "1204 octets" (pas d'unité abrégée : le modèle lit mieux le décimal).
// toValidUTF8 : remplace les octets invalides par U+FFFD avant affichage.
// clip(line, n) : coupe à n runes et ajoute "…" ; ne coupe jamais au milieu d'une rune.
// hasNUL(b) : bytes.IndexByte(b, 0) >= 0 ; sert à détecter un fichier binaire.
```

Détecter un binaire avec les seuls premiers octets lus suffit au MVP : on teste les données déjà lues (jusqu'à `maxReadBytes` ou `maxSearchFileBytes`).

---

## 4. `list_files`

### 4.1 Contrat

- **Nom :** `list_files`
- **Description (vue par le LLM) :** « Liste le contenu d'un dossier du dépôt (non récursif). Les chemins renvoyés sont relatifs à la racine du dépôt et réutilisables tels quels avec read_file. »
- **Permission :** `PermRead`

**Schéma :**

```json
{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Dossier relatif à la racine. Défaut : '.' (la racine).",
      "maxLength": 1024
    },
    "max_entries": {
      "type": "integer",
      "description": "Nombre maximal d'entrées (défaut et maximum : 200).",
      "minimum": 1,
      "maximum": 200
    }
  },
  "additionalProperties": false
}
```

Aucun champ obligatoire. `additionalProperties: false` est aussi le défaut du validateur ; on l'écrit pour la lisibilité.

### 4.2 Squelette

```go
type ListFiles struct{ ws ports.Workspace }

func NewListFiles(ws ports.Workspace) *ListFiles { return &ListFiles{ws: ws} }

func (*ListFiles) Name() string               { return "list_files" }
func (*ListFiles) Permission() ports.Permission { return ports.PermRead }
func (*ListFiles) Description() string        { return "..." }
func (*ListFiles) InputSchema() []byte        { return []byte(listFilesSchema) }

type listFilesInput struct {
	Path       string `json:"path"`
	MaxEntries *int   `json:"max_entries"`
}
```

### 4.3 `Execute` pas à pas

1. `decode(input, &in)`.
2. `dir := in.Path` ; si vide, `"."`.
3. `n := maxListEntries` ; si `in.MaxEntries != nil`, `n = min(*in.MaxEntries, maxListEntries)`.
4. `entries, truncated, err := t.ws.ListFiles(ctx, dir, n)` ; en cas d'erreur, `return ports.ToolResult{}, mapError(err)`.
5. Construire la sortie (ci-dessous). Les entrées sont déjà triées par nom par le workspace : on ne retrie pas.
6. `return ports.ToolResult{Output: out, Truncated: truncated}, nil`.

Si `dir` est un fichier, le workspace renvoie une erreur « n'est pas un dossier » : `mapError` la rend en « accès impossible », peu utile pour le modèle. **Amélioration recommandée :** avant d'appeler le workspace, ne rien faire ; après une erreur `default`, ne pas deviner. Laissez ce cas tel quel au MVP 1 et notez-le dans le carnet. (Le modèle apprend en essayant `read_file`.)

### 4.4 Format de sortie

```
[list_files path="src" : 3 entrées]
dir   src/internal/
file  src/main.go  1204 octets
file  src/util.go  310 octets
```

- Première ligne : `[list_files path="<dir>" : N entrées]`.
- Un dossier : `dir   <Path>/` (barre finale). Un fichier : `file  <Path>  <taille> octets`.
- Les `Path` sont ceux du workspace (relatifs à la racine, `/`) : le modèle peut les passer tels quels à `read_file`.
- Dossier vide : `[list_files path="x" : 0 entrée]`.
- Troncature : ajouter une dernière ligne `[tronqué : d'autres entrées existent ; précisez un sous-dossier]`.
- Un symlink apparaît comme `file ... 0 octets` : le workspace ne le suit pas. Ne rien dire de plus.

---

## 5. `read_file`

### 5.1 Contrat

- **Nom :** `read_file`
- **Description :** « Lit une plage d'un fichier texte du dépôt. Renvoie au plus max_bytes octets à partir de offset. Si le résultat est tronqué, relancez avec l'offset indiqué pour lire la suite. »

**Schéma :**

```json
{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Fichier relatif à la racine du dépôt.",
      "minLength": 1,
      "maxLength": 1024
    },
    "offset": {
      "type": "integer",
      "description": "Position de départ en octets (défaut 0).",
      "minimum": 0
    },
    "max_bytes": {
      "type": "integer",
      "description": "Octets maximum à lire (défaut 8192, maximum 32768).",
      "minimum": 1,
      "maximum": 32768
    }
  },
  "required": ["path"],
  "additionalProperties": false
}
```

Le validateur accepte les entiers sans borne haute (`offset`) : `json.Number` est lu sans dépassement de `int64`, et un `offset` énorme donne simplement une lecture vide.

### 5.2 `Execute` pas à pas

1. `decode`.
2. Valeurs : `offset := int64(0)` (ou `*in.Offset`) ; `max := int64(defaultReadBytes)` (ou `*in.MaxBytes`) puis `max = min(max, maxReadBytes)`.
3. `resolved, err := t.ws.Resolve(in.Path)` ; en cas d'erreur, `mapError`.
4. `denySensitive(in.Path, resolved)` ; en cas de refus, le renvoyer **avant** toute lecture.
5. Lire `max+1` octets n'est pas nécessaire ici : le workspace signale déjà la troncature. `data, truncated, err := t.ws.ReadFile(ctx, in.Path, offset, max)`.
6. **Binaire :** si `hasNUL(data)`, renvoyer une sortie normale :
   `[read_file path="x" : fichier binaire, contenu non affiché]` avec `Truncated: false`.
7. **Coupure UTF-8 :** si `truncated`, la dernière rune peut être coupée en deux. Reculer jusqu'à un début de rune :
   ```go
   cut := len(data)
   for cut > 0 && !utf8.RuneStart(data[cut-1]) { cut-- }
   // si data[cut-1] est un début de rune multi-octets incomplète, le retirer aussi
   if cut > 0 && !utf8.Valid(data[:cut]) { cut = lastValidPrefix(data[:cut]) }
   data = data[:cut]
   ```
   On passe donc le **vrai** nombre d'octets rendus à l'étape 8. Ne pas le faire quand `truncated` est faux : on est à la fin du fichier, tout est rendu.
8. `next := offset + int64(len(data))`.
9. Construire la sortie, puis `return ports.ToolResult{Output: out, Truncated: truncated}, nil`.

Cas particuliers :

- **Offset au-delà de la fin** : le workspace renvoie `[]byte{}`, `false`, sans erreur → sortie `[read_file path="x" offset=N : fin de fichier, rien à lire]`.
- **Dossier ou fichier non régulier** : le workspace renvoie une erreur → « accès impossible ». Acceptable au MVP 1 (même remarque qu'en 4.3).
- **Offset au milieu d'une rune** : possible puisque le modèle choisit l'offset. Le contenu peut commencer par un octet de continuation ; `toValidUTF8` le remplace par U+FFFD. Pas d'erreur.
- **Fichier qui change** : TOCTOU accepté (carnet de l'étape 1).

### 5.3 Format de sortie

```
[read_file path="src/main.go" octets 0-8191]
package main
...
[tronqué : reprendre avec offset=8192]
```

- Entête : `[read_file path="<p>" octets <offset>-<next-1>]`. Si `data` est vide : voir « fin de fichier » ci-dessus.
- Corps : `toValidUTF8(string(data))`, tel quel (pas de numéros de ligne : l'offset en octets est la seule référence).
- Pied, uniquement si tronqué : `[tronqué : reprendre avec offset=<next>]`.
- Pas d'échappement du contenu : l'étape 4 (prompt) s'occupe de la délimitation entre instructions et données.

---

## 6. `search_text`

### 6.1 Contrat

- **Nom :** `search_text`
- **Description :** « Cherche un texte littéral (sous-chaîne, pas une expression régulière) dans les fichiers du dépôt, en parcourant les dossiers. Renvoie des lignes au format chemin:ligne: texte. Ignore .git, node_modules, traces et les fichiers binaires. »

**Schéma :**

```json
{
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "description": "Texte littéral à chercher.",
      "minLength": 1,
      "maxLength": 200
    },
    "path": {
      "type": "string",
      "description": "Dossier où commencer (défaut '.').",
      "maxLength": 1024
    },
    "max_results": {
      "type": "integer",
      "description": "Nombre maximal de correspondances (défaut 20, maximum 50).",
      "minimum": 1,
      "maximum": 50
    },
    "case_sensitive": {
      "type": "boolean",
      "description": "Sensible à la casse (défaut true)."
    }
  },
  "required": ["query"],
  "additionalProperties": false
}
```

### 6.2 Structures

```go
type searchInput struct {
	Query         string `json:"query"`
	Path          string `json:"path"`
	MaxResults    *int   `json:"max_results"`
	CaseSensitive *bool  `json:"case_sensitive"`
}

// searchState regroupe les compteurs d'une recherche et les raisons d'arrêt.
type searchState struct {
	matches      []string // lignes "chemin:n: texte"
	filesRead    int
	filesSkipped int // illisibles, binaires, refusés par la politique
	filesPartial int // lus partiellement (> maxSearchFileBytes)
	totalBytes   int64
	listPartial  bool // un dossier avait plus de maxSearchDirEntries entrées
	stop         string // "", "résultats", "fichiers", "octets"
}

type queueItem struct {
	dir   string
	depth int
}
```

### 6.3 Algorithme pas à pas

1. `decode`. Normaliser : `start := in.Path` (ou `"."`), `limit := defaultSearchResults` (ou `min(*in.MaxResults, maxSearchResults)`), `cs := true` (ou `*in.CaseSensitive`).
2. `needle := in.Query` ; si `!cs`, `needle = strings.ToLower(needle)`.
3. **Valider le point de départ une fois** : `t.ws.Resolve(start)`. Une erreur est renvoyée via `mapError` : on veut `ErrOutsideWorkspace` immédiatement, pas après une boucle vide.
4. File `[]queueItem{{start, 0}}`. Tant que la file n'est pas vide et `st.stop == ""` :
   - `ctx.Err() != nil` → `return ports.ToolResult{}, ctx.Err()` (le registre fait la différence entre timeout et annulation) ;
   - dépiler (FIFO : parcours **en largeur**, donc les résultats proches de la racine d'abord, et ordre déterministe puisque `ListFiles` trie) ;
   - `entries, trunc, err := ws.ListFiles(ctx, item.dir, maxSearchDirEntries)` ; si `err` : `st.filesSkipped++`, continuer (un dossier illisible n'arrête pas la recherche), sauf `ctx` ; si `trunc` : `st.listPartial = true` ;
   - pour chaque entrée `e` :
     - `name := path.Base(e.Path)` ;
     - si `e.IsDir` : ignorer si `name` ∈ {`.git`, `node_modules`, `traces`} (D4) ; sinon enfiler `{e.Path, item.depth+1}` si `item.depth+1 <= maxSearchDepth` ;
     - sinon (fichier) : `searchFile(ctx, e, ...)`.
5. Le résultat est construit à partir de `st` (6.5).

**`searchFile`** (corps de la boucle fichier) :

1. Budgets, dans cet ordre :
   - `st.filesRead >= maxSearchFiles` → `st.stop = "fichiers"` et sortir de la boucle ;
   - `st.totalBytes >= maxSearchTotalBytes` → `st.stop = "octets"` et sortir.
2. Politique D5 : `resolved, err := ws.Resolve(e.Path)` (une erreur, par exemple un symlink sortant → `skipped++`, continuer) ; `denySensitive(e.Path, resolved) != nil` → `skipped++`, continuer.
3. `data, trunc, err := ws.ReadFile(ctx, e.Path, 0, maxSearchFileBytes)` ; erreur → `skipped++`, continuer (sauf `ctx.Err()`).
4. `filesRead++` ; `totalBytes += len(data)` ; si `trunc` → `filesPartial++`.
5. Binaire : `hasNUL(data)` → `skipped++`, continuer.
6. Lignes : parcourir `data` avec `bytes.Split(data, []byte("\n"))` (jusqu'à 256 Ko, c'est borné). Pour la ligne `i` (numérotée à partir de 1) :
   - `s := toValidUTF8(string(line))`, `s = strings.TrimRight(s, "\r")` ;
   - comparaison : `hay := s` ; si `!cs`, `hay = strings.ToLower(s)` ; `strings.Contains(hay, needle)` ;
   - si oui : `st.matches = append(st.matches, fmt.Sprintf("%s:%d: %s", e.Path, i, clip(strings.TrimSpace(s), maxMatchLineRunes)))` ;
   - si `len(st.matches) >= limit` → `st.stop = "résultats"` et sortir de **toutes** les boucles.

Remarques :

- Le **plus gros risque** est le coût, pas la sécurité : d'où les quatre plafonds (fichiers, octets par fichier, octets au total, profondeur) et la vérification de `ctx` à chaque dossier **et** à chaque fichier.
- `ToLower` peut changer la longueur en octets pour certains caractères Unicode. On n'utilise `hay` que pour la comparaison ; l'affichage reprend toujours `s` d'origine.
- **Boucles de symlinks impossibles :** `ListFiles` liste les liens avec `IsDir=false`. On tente de les lire comme fichiers ; `Resolve` les refuse s'ils sortent, et un lien interne vers un dossier échoue à la lecture (erreur ignorée → `skipped`).
- Un fichier de plus de 256 Ko n'est lu que sur ses 256 premiers Ko. Ce n'est signalé que dans le pied de sortie (6.5). C'est une limite connue du MVP 1.

### 6.4 Cas où le résultat est partiel

La sortie doit **toujours** dire pourquoi elle est incomplète, pour que le modèle sache qu'« aucun résultat » ne signifie pas « absent du dépôt » :

| Condition | Mention |
|---|---|
| `stop == "résultats"` | `limite de résultats atteinte` |
| `stop == "fichiers"` | `limite de fichiers lus atteinte` |
| `stop == "octets"` | `limite d'octets lus atteinte` |
| `listPartial` | `certains dossiers contiennent plus de N entrées (non toutes parcourues)` |
| `filesPartial > 0` | `N fichiers lus seulement en partie` |

`Truncated` vaut `true` si l'une de ces conditions est vraie.

### 6.5 Format de sortie

```
[search_text query="Resolve" path="." : 3 résultats]
internal/a.go:12: func (w *Workspace) Resolve(rel string) (string, error) {
internal/b.go:40: // Resolve renvoie le chemin canonique
cmd/main.go:7: ws.Resolve(path)
[37 fichiers lus, 3 ignorés ; résultats complets]
```

- Aucun résultat : `[search_text query="x" path="." : aucun résultat]` puis le pied.
- Pied : `[N fichiers lus, M ignorés ; <mentions de 6.4 séparées par « ; », ou "résultats complets">]`.
- Les chemins sont ceux du workspace (relatifs, `/`).

---

## 7. Sécurité transversale

| Menace | Barrière |
|---|---|
| Sortie du dépôt (`../`, absolu, symlink) | `Workspace.Resolve`, appelé par chaque outil (directement ou via `ListFiles`/`ReadFile`). |
| Lecture de secrets (`.env`, `.git/`) | `denySensitive` (D5), appliqué sur le chemin demandé et le chemin canonique. |
| Injection par le contenu (README piégé) | Les outils ne l'interprètent jamais ; le format fixe (`[read_file …]`) aide à délimiter donnée et instruction à l'étape 4. |
| Appel coûteux (`max_bytes` énorme, dépôt géant) | Schéma (`maximum`), plafonds des outils, plafonds du registre, vérification de `ctx`. |
| Fuite d'un chemin de la machine dans une erreur | `toolError` à message fixe ; `mapError` ne propage jamais le texte système. |
| Nombre d'appels | Hors périmètre de l'étape : le nombre de tours maximal appartient à la boucle d'agent (étape 5). |

Les chemins affichés sont toujours relatifs à la racine. Le chemin canonique absolu ne sert qu'à `denySensitive`, jamais à l'affichage.

---

## 8. Tests

### 8.1 Faux workspace (`fakews_test.go`)

Implémentation en mémoire de `ports.Workspace`, pour tester les outils sans disque :

```go
type fakeWS struct {
	files map[string]string // "dir/a.txt" -> contenu ; "dir/" -> dossier vide
	errs  map[string]error  // chemin -> erreur à renvoyer (ex. ErrOutsideWorkspace)
	calls []string          // journal : "list:src", "read:src/a.txt"
}
```

- `Resolve(rel)` : applique `path.Clean`, renvoie `/root/<rel>` ; renvoie `errs[rel]` s'il existe, `ErrOutsideWorkspace` si `..`.
- `ListFiles` : déduit les enfants directs depuis `files`, **trie** par nom, respecte `maxEntries` et `truncated`.
- `ReadFile` : respecte `offset`, `maxBytes`, `truncated` (même sémantique que l'adaptateur réel).
- Le journal `calls` permet de vérifier qu'un outil **n'a pas** lu un fichier refusé (D5).

### 8.2 Tests unitaires (`fs_test.go`)

**Communs :**
- `Name`, `Description` non vide, `Permission() == PermRead`.
- Chaque schéma est accepté par `Registry.Register` (prouve l'usage exclusif de mots-clés gérés).
- `decode` : `null`, vide, champ inconnu → `ErrInvalidInput`.
- `mapError` : chaque cas du tableau, et l'absence de chemin absolu dans `err.Error()`.
- `isSensitive` : tableau de cas (`.env`, `.ENV`, `a/.env.local`, `.env.example`, `.git/config`, `.gitignore`, `src/env.go`, `.git` seul).

**`list_files` :**
- racine, sous-dossier, `path` absent → `"."` ;
- N entrées avec `max_entries = N` : pas tronqué ; `N-1` : tronqué + mention ;
- dossier vide ;
- erreur du workspace : `ErrOutsideWorkspace` conservé par `errors.Is`.

**`read_file` :**
- lecture complète ; lecture à `max_bytes` exact (non tronqué) et `+1` (tronqué, pied avec le bon `offset`) ;
- **pagination** : relire avec l'`offset` du pied, concaténer, retrouver le fichier d'origine ;
- caractère de 3 octets (par exemple « € ») à la frontière : pas d'UTF-8 invalide en sortie, et l'`offset` suivant retombe sur le début de la rune ;
- fichier binaire (octet nul) : message dédié, contenu absent ;
- offset au-delà de la fin : « fin de fichier », sans erreur ;
- `.env` : `ErrDenied`, et **`calls` ne contient aucune lecture** ;
- lien dont la cible est `.env` (faux `Resolve` renvoyant `/root/.env`) : refusé.

**`search_text` :**
- trouve, ne trouve pas, plusieurs fichiers, ordre déterministe (largeur d'abord) ;
- sensibilité à la casse activée et désactivée ;
- `max_results` atteint : `Truncated`, mention, arrêt effectif (`calls` ne continue pas) ;
- plafond de fichiers et plafond d'octets (réduits par variables de test, voir ci-dessous) ;
- `.git`, `node_modules`, `traces` non parcourus (aucun `list:` sur ces dossiers dans `calls`) ;
- `.env` non lu ;
- fichier binaire ignoré et compté dans « ignorés » ;
- dossier illisible : la recherche continue ;
- contexte annulé en cours de route : `context.Canceled` ;
- point de départ hors dépôt : `ErrOutsideWorkspace` immédiat, sans boucle.

Pour tester les plafonds sans créer 2000 fichiers, déclarer les limites comme **variables de package** (par exemple `var maxSearchFiles = 2000`) et les abaisser dans le test avec `t.Cleanup` pour restaurer. Ne pas les rendre configurables en production.

### 8.3 Tests d'intégration (`integration_test.go`)

Registre réel (`tools.NewRegistry` avec `PermRead`, `Timeout` 10 s, `MaxOutputBytes` 48 Ko) et vrai `local.Workspace` sur `t.TempDir()` :

- les trois outils s'enregistrent ;
- via `Registry.Execute` : champ en trop → `ErrInvalidInput` ; `max_bytes: 1099511627776` → `ErrInvalidInput` (schéma) ; outil inconnu → `ErrUnknownTool` ;
- `path` = `../x` → `ErrOutsideWorkspace`, et le message ne contient ni la racine du `TempDir` ni un chemin absolu ;
- **cohérence des plafonds (D6)** : un fichier de 100 Ko, `read_file` avec `max_bytes = 32768` → `Truncated` vient de l'outil (présence du pied `reprendre avec offset=`), pas du registre ;
- **symlink sortant** (`mustSymlink`, SKIP si privilège manquant) : `read_file` → `ErrOutsideWorkspace` ; `search_text` l'ignore sans échec global. Ces tests sont à exécuter au moins une fois sous Linux, WSL ou CI.

### 8.4 Non-régression d'architecture

Un test (ou un `grep` en CI) vérifie qu'aucun fichier de `internal/tools/fs/` n'importe `os` ni `path/filepath` :

```go
func TestNoOSImport(t *testing.T) {
	// parser les fichiers .go (go/parser, ImportsOnly) et refuser "os" et "path/filepath"
}
```

---

## 9. Ordre de travail (TDD)

1. `common.go` : plafonds, `toolError`, `mapError`, `decode`, `isSensitive`, helpers. Tests de ces fonctions.
2. `fakews_test.go`.
3. `list_files` : tests puis code.
4. `read_file` : tests puis code, dont pagination et UTF-8.
5. `search_text` : tests puis code, d'abord sans les plafonds, puis chaque plafond avec son test.
6. `integration_test.go`.
7. `gofmt -l internal/tools`, `go vet ./...`, `go test ./...`.
8. Mettre à jour `learning/mvp1.md` (section 11).
9. Commit : « Add read-only tools ».

---

## 10. Critères de fin

- Les trois outils s'enregistrent dans un registre réel sans erreur.
- Chaque sortie respecte ses plafonds ; la troncature et le caractère partiel d'une recherche sont **toujours** signalés.
- Aucune erreur renvoyée ne contient de chemin absolu.
- `.env*` et `.git/` ne sont jamais lus (tests avec journal d'appels).
- Aucun import de `os` ni de `path/filepath` dans `internal/tools/fs`.
- Les tests de symlinks ont été exécutés au moins une fois hors Windows (ou la limite est notée).
- Les décisions et limites sont dans `learning/mvp1.md`.

---

## 11. À ajouter dans `learning/mvp1.md` (« Étape 3 »)

**Décisions :** erreurs typées à message fixe (D1) ; recherche par récursion dans l'outil (D2) ; recherche littérale (D3) ; exclusions `.git`, `node_modules`, `traces` (D4) ; refus de `.env*` et `.git/` à la lecture (D5) ; plafonds des outils inférieurs à celui du registre (D6) ; valeurs des plafonds.

**Limites connues :**
- les fichiers de plus de 256 Ko ne sont cherchés que sur leurs 256 premiers Ko ;
- la liste de noms sensibles ne détecte pas une copie d'un secret sous un autre nom ;
- « n'est pas un dossier » / « n'est pas un fichier » sont rendus comme « accès impossible » (message peu informatif pour le modèle) ;
- le détail réel des erreurs n'est visible que dans la trace (à brancher à l'étape 5) ;
- `Resolve` est appelé plusieurs fois par recherche (coût accepté) ;
- TOCTOU hérité de l'étape 1.

**À surveiller à l'étape 5 :** configurer le registre avec `MaxOutputBytes` ≥ 40 000 et `Timeout` ≈ 10 s ; renvoyer `err.Error()` (et non la chaîne complète) au modèle ; tracer le détail des erreurs.
