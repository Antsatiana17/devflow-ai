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
