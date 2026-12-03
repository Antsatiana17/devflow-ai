package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"unicode/utf8"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
)

// Validateur JSON Schema minimal (stdlib). Il couvre le sous-ensemble utile
// aux arguments d'outils. Tout mot-clé non géré est refusé à la compilation :
// on n'ignore jamais silencieusement une contrainte (fail-closed).
//
// Mots-clés gérés : type (string, integer, number, boolean, array, object),
// properties, required, additionalProperties (booléen), items, enum (scalaires),
// minimum, maximum, minLength, maxLength, minItems, maxItems.
// Annotations ignorées : $schema, title, description, default.
//
// Choix de sécurité : additionalProperties absent équivaut à false (les
// champs en trop sont refusés). Il faut écrire true pour les autoriser.

type schema struct {
	typ        string
	props      map[string]*schema
	required   []string
	additional bool
	items      *schema
	enum       []any
	min, max   *float64
	minLen     *int
	maxLen     *int
	minItems   *int
	maxItems   *int
}

func compileSchema(raw []byte) (*schema, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("schéma invalide: %w", err)
	}
	s, err := compileNode(m, "$")
	if err != nil {
		return nil, err
	}
	if s.typ != "object" {
		return nil, fmt.Errorf("schéma invalide: la racine doit être de type object")
	}
	return s, nil
}

func compileNode(m map[string]any, path string) (*schema, error) {
	s := &schema{}
	for k, v := range m {
		switch k {
		case "$schema", "title", "description", "default":
		case "type":
			t, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("schéma %s: type doit être une chaîne", path)
			}
			switch t {
			case "string", "integer", "number", "boolean", "array", "object":
				s.typ = t
			default:
				return nil, fmt.Errorf("schéma %s: type %q non supporté", path, t)
			}
		case "properties":
			pm, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("schéma %s: properties doit être un objet", path)
			}
			s.props = make(map[string]*schema, len(pm))
			for name, raw := range pm {
				sub, ok := raw.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("schéma %s.%s: doit être un objet", path, name)
				}
				node, err := compileNode(sub, path+"."+name)
				if err != nil {
					return nil, err
				}
				s.props[name] = node
			}
		case "required":
			arr, ok := v.([]any)
			if !ok {
				return nil, fmt.Errorf("schéma %s: required doit être un tableau", path)
			}
			for _, r := range arr {
				name, ok := r.(string)
				if !ok {
					return nil, fmt.Errorf("schéma %s: required ne contient que des chaînes", path)
				}
				s.required = append(s.required, name)
			}
		case "additionalProperties":
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("schéma %s: additionalProperties doit être un booléen", path)
			}
			s.additional = b
		case "items":
			im, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("schéma %s: items doit être un objet", path)
			}
			node, err := compileNode(im, path+"[]")
			if err != nil {
				return nil, err
			}
			s.items = node
		case "enum":
			arr, ok := v.([]any)
			if !ok || len(arr) == 0 {
				return nil, fmt.Errorf("schéma %s: enum doit être un tableau non vide", path)
			}
			for _, e := range arr {
				switch e.(type) {
				case string, bool, json.Number, nil:
				default:
					return nil, fmt.Errorf("schéma %s: enum n'accepte que des scalaires", path)
				}
			}
			s.enum = arr
		case "minimum", "maximum":
			f, err := numberToFloat(v)
			if err != nil {
				return nil, fmt.Errorf("schéma %s: %s: %w", path, k, err)
			}
			if k == "minimum" {
				s.min = &f
			} else {
				s.max = &f
			}
		case "minLength", "maxLength", "minItems", "maxItems":
			f, err := numberToFloat(v)
			if err != nil || f < 0 || f != math.Trunc(f) {
				return nil, fmt.Errorf("schéma %s: %s doit être un entier >= 0", path, k)
			}
			n := int(f)
			switch k {
			case "minLength":
				s.minLen = &n
			case "maxLength":
				s.maxLen = &n
			case "minItems":
				s.minItems = &n
			case "maxItems":
				s.maxItems = &n
			}
		default:
			return nil, fmt.Errorf("schéma %s: mot-clé %q non supporté", path, k)
		}
	}
	if s.typ == "" {
		return nil, fmt.Errorf("schéma %s: type manquant", path)
	}
	for _, r := range s.required {
		if _, ok := s.props[r]; !ok {
			return nil, fmt.Errorf("schéma %s: required %q absent de properties", path, r)
		}
	}
	return s, nil
}

func numberToFloat(v any) (float64, error) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, fmt.Errorf("nombre attendu")
	}
	return n.Float64()
}

// validate vérifie une valeur décodée (avec UseNumber) contre le schéma.
func (s *schema) validate(v any, path string) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s: %s", ports.ErrInvalidInput, path, fmt.Sprintf(format, a...))
	}
	switch s.typ {
	case "string":
		str, ok := v.(string)
		if !ok {
			return bad("string attendu, obtenu %s", kind(v))
		}
		n := utf8.RuneCountInString(str)
		if s.minLen != nil && n < *s.minLen {
			return bad("longueur %d < %d", n, *s.minLen)
		}
		if s.maxLen != nil && n > *s.maxLen {
			return bad("longueur %d > %d", n, *s.maxLen)
		}
	case "integer", "number":
		num, ok := v.(json.Number)
		if !ok {
			return bad("%s attendu, obtenu %s", s.typ, kind(v))
		}
		f, err := num.Float64()
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return bad("nombre invalide")
		}
		if s.typ == "integer" && f != math.Trunc(f) {
			return bad("entier attendu, obtenu %s", num.String())
		}
		if s.min != nil && f < *s.min {
			return bad("%s < minimum %v", num.String(), *s.min)
		}
		if s.max != nil && f > *s.max {
			return bad("%s > maximum %v", num.String(), *s.max)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return bad("boolean attendu, obtenu %s", kind(v))
		}
	case "array":
		arr, ok := v.([]any)
		if !ok {
			return bad("array attendu, obtenu %s", kind(v))
		}
		if s.minItems != nil && len(arr) < *s.minItems {
			return bad("%d éléments < %d", len(arr), *s.minItems)
		}
		if s.maxItems != nil && len(arr) > *s.maxItems {
			return bad("%d éléments > %d", len(arr), *s.maxItems)
		}
		if s.items != nil {
			for i, e := range arr {
				if err := s.items.validate(e, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			return bad("object attendu, obtenu %s", kind(v))
		}
		for _, r := range s.required {
			if _, ok := obj[r]; !ok {
				return bad("champ requis manquant: %q", r)
			}
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys) // erreurs déterministes
		for _, k := range keys {
			sub, known := s.props[k]
			if !known {
				if !s.additional {
					return bad("champ inattendu: %q", k)
				}
				continue
			}
			if err := sub.validate(obj[k], path+"."+k); err != nil {
				return err
			}
		}
	}
	if s.enum != nil {
		for _, e := range s.enum {
			if scalarEqual(e, v) {
				return nil
			}
		}
		return bad("valeur hors énumération")
	}
	return nil
}

func scalarEqual(a, b any) bool {
	an, aok := a.(json.Number)
	bn, bok := b.(json.Number)
	if aok || bok {
		if !(aok && bok) {
			return false
		}
		af, err1 := an.Float64()
		bf, err2 := bn.Float64()
		return err1 == nil && err2 == nil && af == bf
	}
	return a == b
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

// validateInput décode l'entrée (nombres préservés) et la valide.
// Une entrée vide ou null est traitée comme {}.
func (s *schema) validateInput(input []byte) error {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return fmt.Errorf("%w: JSON invalide: %v", ports.ErrInvalidInput, err)
	}
	if dec.More() {
		return fmt.Errorf("%w: données après le JSON", ports.ErrInvalidInput)
	}
	return s.validate(v, "$")
}
