# MVP 1 — Rôle de chaque élément

Le MVP 1 construit une boucle où le LLM propose et où le code décide et exécute. Tout est en lecture seule.

```
Question -> [Agent] -> LLM -> JSON "action" -> [Validation] -> [Registre] -> [Outil] -> [Workspace] -> fichiers
                       ^                                                        |
                       +------------- observation (donnée non fiable) <---------+
```

## Briques de base (déjà écrites)

| Élément | Rôle |
|---|---|
| `LLMProvider` | Envoie un prompt au modèle et renvoie le texte, les tokens et la latence. L'agent ne connaît pas le fournisseur (mock, Anthropic, Gemini). |
| `Tool` (`ports/tool.go`) | Contrat d'une capacité : nom, description montrée au LLM, schéma JSON des arguments, niveau de permission, `Execute`. C'est le code qui exécute, jamais le modèle. |
| `Permission` | Classe un outil (`read`, `write`, `destructive`, `exec`). Le registre refuse tout ce qui dépasse la phase en cours. Au MVP 1, seul `read` passe. |
| `ToolResult` | Sortie d'un outil, avec un indicateur « tronquée ». Elle revient au LLM comme observation, donc comme donnée non fiable. |
| `Workspace` (`ports/workspace.go`) | Seule porte d'accès aux fichiers du dépôt cible, cantonnée à une racine. Les outils n'importent jamais `os`, ce qui centralise la sécurité des chemins. |
| `Tracer` | Écrit le journal JSONL (`agent_step`, `tool_call`, …) pour rejouer et diagnostiquer une exécution. |

## Éléments à construire

### Étape 1 — Workspace local en lecture seule
- **Rôle :** implémente `Workspace` sur le disque.
- **`Resolve` :** transforme un chemin demandé en chemin réel (`EvalSymlinks`) et refuse ce qui sort de la racine : `../`, chemin absolu, lien symbolique malveillant.
- **`ListFiles` et `ReadFile` :** bornent le nombre d'entrées et les octets lus, et signalent une troncature.
- **Pourquoi d'abord :** menace T3 du modèle de menace. Tout le reste repose sur cette barrière.

### Étape 2 — Registre d'outils
- **Rôle :** contrôleur d'accès entre le LLM et les outils. À chaque demande, il vérifie :
  1. l'outil existe (`ErrUnknownTool`) ;
  2. sa permission est autorisée (`ErrDenied`) ;
  3. les arguments respectent le schéma JSON (`ErrInvalidInput`) ;
  4. un timeout et une taille maximale de sortie sont appliqués.
- **Pourquoi centralisé :** les règles sont écrites une fois ; un outil mal écrit ne peut pas les contourner. Le test « aucun outil d'écriture » s'y fait facilement.

### Étape 3 — Les trois outils
- `list_files` : lister un dossier pour s'orienter.
- `read_file` : lire une plage d'un fichier (offset et longueur max).
- `search_text` : chercher un motif dans le dépôt, avec un nombre de résultats borné.
- Chacun a un contrat d'entrée/sortie en JSON Schema, un timeout, une limite de taille et une politique d'erreur.

### Étape 4 — Protocole et prompt
- **Protocole :** le LLM répond par un JSON `tool_call` (outil et arguments) ou `final` (réponse). Validation en trois niveaux : JSON valide, conforme au schéma, cohérent métier (l'outil existe, les arguments ont du sens). Un JSON valide n'est pas forcément correct.
- **Prompt système :** donne le rôle, les outils avec leurs schémas et le format de réponse. Il encadre chaque observation dans un bloc « données non fiables » sans autorité. Cela atténue l'injection de prompt sans l'éliminer.

### Étape 5 — Boucle d'agent
Le cœur : décision -> validation -> outil -> observation, jusqu'à `final`.

| Garde-fou | Mode d'échec évité |
|---|---|
| 10 itérations max | Agent qui tourne sans fin |
| Budget de tokens et timeout global | Dérive des coûts et de la durée |
| 2 reprises sur JSON mal formé | Modèle qui ne respecte pas le format, sans reprise infinie |
| Arrêt après 3 appels ou erreurs identiques | Répétition |
| Annulation par `context` | Interruption propre |

Chaque tour est journalisé.

### Étape 6 — CLI `explore`
Point d'entrée utilisateur : un dépôt et une question en entrée, la réponse et un résumé (itérations, tokens, outils) en sortie. Un garde-fou déclenché donne un code de sortie non nul.

### Étape 7 — Évaluation
- Au moins 20 cas versionnés avec l'outil attendu, dont demandes ambiguës et pièges de mauvais choix d'outil.
- Un runner calcule le taux de bons choix d'outils.
- Le seuil de 80 % ne se mesure qu'avec un vrai LLM ; avec le mock on teste seulement la mécanique.

### Étape 8 — Tests adversariaux
- **Injection :** un `README.md` piégé. Un mock scripté qui obéit à l'injection prouve que le code (workspace, registre) bloque, pas la bonne volonté du modèle.
- **Contournements :** arguments avec `..`, chemin absolu, outil inventé, champ en trop.

### Étape 9 — Documentation
`learning/mvp1.md` (carnet d'apprentissage) et mise à jour du modèle de menace : T1, T3, T5 et T7 passent de « prévu » à « couvert ».

## Deux choix propres à ce plan
- **Mock scripté :** le mock actuel associe un prompt exact à une réponse. Dans une boucle, le prompt change à chaque tour, donc il faut un mock qui rejoue une liste ordonnée de réponses.
- **JSON dans le texte (option A) :** pas de tool calling natif. On ne modifie ni `LLMProvider` ni les adaptateurs, et le comportement est identique chez tous les fournisseurs. En contrepartie, on gère nous-mêmes le parsing et les reprises.
