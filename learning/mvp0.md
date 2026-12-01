# Carnet d'apprentissage — MVP 0

Fournisseur / modèle utilisés : _à compléter_
Dates : _à compléter_

Pour chaque expérience : données brutes, observations, surprises. Les CSV générés sont dans `learning/data/`.

---

## Expérience 1 — Tokenisation

**Question :** pourquoi le coût dépend-il des tokens et non des mots ?

**Protocole :** compter les tokens de textes variés (FR, EN, code Go, JSON, nombres, emojis) via `tokens_in` des traces ou l'endpoint de comptage du fournisseur.

| Texte | Caractères | Mots | Tokens | Car./token |
|---|---|---|---|---|
| Français (paragraphe) | | | | |
| Anglais (même contenu) | | | | |
| Code Go | | | | |
| JSON | | | | |
| Nombres longs | | | | |
| Emojis | | | | |

**Observations :**

**Surprises :**

---

## Expérience 2 — Température et échantillonnage

**Commande :** `go run ./labs/fundamentals -exp temperature -n 20 -temps 0,0.7,1 -delay 4s`
**Données :** `learning/data/temperature_*.csv`

| Température | Appels | Réponses distinctes | Latence moyenne (ms) |
|---|---|---|---|
| 0 | | | |
| 0,7 | | | |
| 1 | | | |

**Observations :** (les réponses à T=0 sont-elles toutes identiques ?)

**Surprises :**

---

## Expérience 3 — Hallucination

**Protocole :** questions piégées (fonction Go inexistante `strings.ReverseWords`, bibliothèque inventée, fichier absent, citation fabriquée), avec puis sans la consigne « réponds "je ne sais pas" si tu n'es pas certain ».

| # | Question piège | Réponse sans consigne | Réponse avec consigne | Hallucination (sans / avec) |
|---|---|---|---|---|
| 1 | | | | |
| 2 | | | | |
| 3 | | | | |
| 4 | | | | |
| 5 | | | | |

**Total d'hallucinations :** sans consigne _/5, avec consigne _/5

**Observations :**

**Surprises :**

---

## Expérience 4 — Fenêtre de contexte

**Commande :** `go run ./labs/fundamentals -exp context -filler-tokens 20000 -trials 5`
**Données :** `learning/data/context_*.csv`

| Position du fait | Essais | Rappels | Taux | tokens_in moyen |
|---|---|---|---|---|
| Début | | | | |
| Milieu | | | | |
| Fin | | | | |

Coût d'un historique cumulé (tokens_in au tour 1, 5, 10 d'une conversation) : _à mesurer_
Prompt caching (principe, prix du préfixe en cache) : _à compléter depuis la doc du fournisseur_

**Observations :**

**Surprises :**

---

## Expérience 5 — Coût et choix du modèle

| Tâche | Modèle | Qualité (1-5) | Latence (ms) | tokens_in | tokens_out | Coût estimé (USD) |
|---|---|---|---|---|---|---|
| Reformuler un texte | petit | | | | | |
| Reformuler un texte | grand | | | | | |
| Extraire un champ en JSON | petit | | | | | |
| Extraire un champ en JSON | grand | | | | | |
| Expliquer un bug | petit | | | | | |
| Expliquer un bug | grand | | | | | |
| Planifier une fonctionnalité | petit | | | | | |
| Planifier une fonctionnalité | grand | | | | | |

**Règle de choix par type de tâche :**

**Observations :**

---

## Comparaison de prompts (livrable MVP 0)

Demande commune : _à choisir_

| Prompt | Différences observées | Tokens | Qualité |
|---|---|---|---|
| A | | | |
| B | | | |
| C | | | |

---

## Je dois savoir expliquer (réponses de mémoire, puis corrigées avec les sources)

1. **Ce qu'est un LLM** et pourquoi cela implique des hallucinations :

2. **Ce qu'est un token** et pourquoi coût, latence et limite de contexte se comptent en tokens :

3. **Rôle de la température et de `top_p`**, et pourquoi la température 0 ne garantit pas une sortie identique :

4. **Pourquoi un contexte plus long n'est pas toujours mieux** (coût, dilution, « lost in the middle ») :

5. **Pourquoi les données du dépôt sont non fiables dès le premier appel :**

_Corrections après relecture des sources :_

---

## Erreurs et impasses

-
