package fs

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Antsatiana17/devflow-ai/internal/ports"
	"github.com/Antsatiana17/devflow-ai/internal/tools"
)

func run(t *testing.T, tool ports.Tool, in string) (ports.ToolResult, error) {
	t.Helper()
	return tool.Execute(context.Background(), json.RawMessage(in))
}

func mustRun(t *testing.T, tool ports.Tool, in string) ports.ToolResult {
	t.Helper()
	res, err := run(t, tool, in)
	if err != nil {
		t.Fatalf("Execute(%s): %v", in, err)
	}
	return res
}

// --- communs ---------------------------------------------------------------

func TestToolsContract(t *testing.T) {
	ws := &fakeWS{}
	reg, err := tools.NewRegistry(tools.Config{MaxPermission: ports.PermRead, Timeout: time.Second, MaxOutputBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []ports.Tool{NewListFiles(ws), NewReadFile(ws), NewSearchText(ws)} {
		if tool.Name() == "" || tool.Description() == "" {
			t.Errorf("%T: nom ou description vide", tool)
		}
		if tool.Permission() != ports.PermRead {
			t.Errorf("%s: permission = %q, attendu read", tool.Name(), tool.Permission())
		}
		// Prouve que le schéma n'utilise que des mots-clés gérés par le validateur.
		if err := reg.Register(tool); err != nil {
			t.Errorf("%s: Register: %v", tool.Name(), err)
		}
	}
}

func TestDecode(t *testing.T) {
	var v struct {
		A int `json:"a"`
	}
	for _, in := range []string{``, `null`, `  `, `{}`} {
		if err := decode(json.RawMessage(in), &v); err != nil {
			t.Errorf("decode(%q) = %v, attendu nil", in, err)
		}
	}
	for _, in := range []string{`{"b":1}`, `{"a":"x"}`, `[1]`, `{`} {
		if err := decode(json.RawMessage(in), &v); !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("decode(%q) = %v, attendu ErrInvalidInput", in, err)
		}
	}
}

func TestMapError(t *testing.T) {
	secret := errors.New(`open C:\Users\alice\repo\x: boom`)
	cases := []struct {
		in   error
		is   error
		want string
	}{
		{ports.ErrOutsideWorkspace, ports.ErrOutsideWorkspace, "chemin refusé : hors du dépôt"},
		{ports.ErrNotFound, ports.ErrNotFound, "chemin introuvable"},
		{secret, secret, "accès impossible"},
		{context.Canceled, context.Canceled, context.Canceled.Error()},
		{context.DeadlineExceeded, context.DeadlineExceeded, context.DeadlineExceeded.Error()},
	}
	for _, c := range cases {
		got := mapError(c.in)
		if !errors.Is(got, c.is) {
			t.Errorf("mapError(%v) ne wrappe pas %v", c.in, c.is)
		}
		if got.Error() != c.want {
			t.Errorf("mapError(%v) = %q, attendu %q", c.in, got.Error(), c.want)
		}
	}
	if mapError(nil) != nil {
		t.Error("mapError(nil) != nil")
	}
	if strings.Contains(mapError(secret).Error(), "alice") {
		t.Error("le détail système fuit dans le message")
	}
}

func TestIsSensitive(t *testing.T) {
	cases := map[string]bool{
		".env":                true,
		".ENV":                true,
		"a/.env.local":        true,
		".env.production":     true,
		".env.example":        false,
		".env.sample":         false,
		".git/config":         true,
		"sub/.git/HEAD":       true,
		".git":                false, // le dossier se liste, son contenu non
		".gitignore":          false,
		"src/env.go":          false,
		"environment.md":      false,
		`C:\repo\.env`:        true,
		"/root/src/main.go":   false,
		"/root/.git/objects/": true,
	}
	for p, want := range cases {
		if got := isSensitive(p); got != want {
			t.Errorf("isSensitive(%q) = %v, attendu %v", p, got, want)
		}
	}
}

func TestTrimPartialRune(t *testing.T) {
	euro := []byte("€") // 3 octets
	cases := []struct {
		in   []byte
		want string
	}{
		{[]byte("abc"), "abc"},
		{append([]byte("ab"), euro...), "ab€"},
		{append([]byte("ab"), euro[:2]...), "ab"},
		{append([]byte("ab"), euro[:1]...), "ab"},
		{euro[:2], string(euro[:2])}, // retrait qui viderait : on garde, pour que la pagination avance
	}
	for _, c := range cases {
		if got := string(trimPartialRune(c.in)); got != c.want {
			t.Errorf("trimPartialRune(%q) = %q, attendu %q", c.in, got, c.want)
		}
	}
}

// --- list_files ------------------------------------------------------------

func listFixture() *fakeWS {
	return &fakeWS{files: map[string]string{
		"README.md":    "hello",
		"src/a.go":     "package a",
		"src/b.go":     "package b",
		"src/sub/c.go": "package c",
		"empty/.keep":  "",
	}, dirs: map[string]bool{"vide": true}}
}

func TestListFilesRoot(t *testing.T) {
	res := mustRun(t, NewListFiles(listFixture()), `{}`)
	// Tri par chemin : "README.md" < "empty" (majuscule avant minuscule).
	want := "[list_files path=\".\" : 4 entrées]\n" +
		"file  README.md  5 octets\n" +
		"dir   empty/\n" +
		"dir   src/\n" +
		"dir   vide/"
	if res.Output != want {
		t.Errorf("sortie:\n%s\nattendu:\n%s", res.Output, want)
	}
	if res.Truncated {
		t.Error("Truncated inattendu")
	}
}

func TestListFilesSubdirAndLimit(t *testing.T) {
	tool := NewListFiles(listFixture())
	res := mustRun(t, tool, `{"path":"src"}`)
	if !strings.Contains(res.Output, "file  src/a.go  9 octets") || !strings.Contains(res.Output, "dir   src/sub/") {
		t.Errorf("sortie inattendue: %s", res.Output)
	}
	if res.Truncated {
		t.Error("3 entrées avec max 200 : pas tronqué")
	}

	res = mustRun(t, tool, `{"path":"src","max_entries":3}`)
	if res.Truncated {
		t.Error("exactement 3 entrées avec max 3 : pas tronqué")
	}
	res = mustRun(t, tool, `{"path":"src","max_entries":2}`)
	if !res.Truncated || !strings.Contains(res.Output, "[tronqué") || !strings.Contains(res.Output, "2 entrées") {
		t.Errorf("attendu tronqué à 2 entrées: %s", res.Output)
	}
}

func TestListFilesEmptyDirAndErrors(t *testing.T) {
	ws := listFixture()
	tool := NewListFiles(ws)
	res := mustRun(t, tool, `{"path":"vide"}`)
	if res.Output != "[list_files path=\"vide\" : 0 entrée]" {
		t.Errorf("sortie: %q", res.Output)
	}
	if _, err := run(t, tool, `{"path":"../x"}`); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("attendu ErrOutsideWorkspace, obtenu %v", err)
	}
	if _, err := run(t, tool, `{"path":"nope"}`); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("attendu ErrNotFound, obtenu %v", err)
	}
	if _, err := run(t, tool, `{"path":"README.md"}`); err == nil || err.Error() != "accès impossible" {
		t.Errorf("attendu « accès impossible », obtenu %v", err)
	}
	for _, bad := range []string{`{"max_entries":0}`, `{"zzz":1}`} {
		if _, err := run(t, tool, bad); !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("%s : attendu ErrInvalidInput, obtenu %v", bad, err)
		}
	}
}

func TestListFilesShowsSensitiveNames(t *testing.T) {
	ws := &fakeWS{files: map[string]string{".env": "SECRET=1", "a.go": "x"}}
	res := mustRun(t, NewListFiles(ws), `{}`)
	if !strings.Contains(res.Output, ".env") || strings.Contains(res.Output, "SECRET") {
		t.Errorf("le nom doit apparaître, pas le contenu: %s", res.Output)
	}
}

// --- read_file -------------------------------------------------------------

func TestReadFileBasics(t *testing.T) {
	ws := &fakeWS{files: map[string]string{"a.txt": "0123456789"}}
	tool := NewReadFile(ws)

	res := mustRun(t, tool, `{"path":"a.txt"}`)
	if res.Output != "[read_file path=\"a.txt\" octets 0-9]\n0123456789" || res.Truncated {
		t.Errorf("lecture complète: %q (tronqué=%v)", res.Output, res.Truncated)
	}

	// Exactement à la limite : pas tronqué.
	res = mustRun(t, tool, `{"path":"a.txt","max_bytes":10}`)
	if res.Truncated || strings.Contains(res.Output, "tronqué") {
		t.Errorf("limite exacte ne doit pas être tronquée: %q", res.Output)
	}
	// Limite - 1 : tronqué, avec l'offset suivant.
	res = mustRun(t, tool, `{"path":"a.txt","max_bytes":9}`)
	if !res.Truncated || !strings.HasSuffix(res.Output, "[tronqué : reprendre avec offset=9]") {
		t.Errorf("attendu tronqué à offset=9: %q", res.Output)
	}
	// Offset au milieu.
	res = mustRun(t, tool, `{"path":"a.txt","offset":4,"max_bytes":3}`)
	if !strings.HasPrefix(res.Output, "[read_file path=\"a.txt\" octets 4-6]\n456") {
		t.Errorf("offset: %q", res.Output)
	}
	// Offset == taille et au-delà : fin de fichier, sans erreur.
	for _, off := range []string{"10", "999"} {
		res = mustRun(t, tool, `{"path":"a.txt","offset":`+off+`}`)
		if !strings.Contains(res.Output, "fin de fichier") || res.Truncated {
			t.Errorf("offset %s: %q", off, res.Output)
		}
	}
}

func TestReadFileCapsMaxBytes(t *testing.T) {
	ws := &fakeWS{files: map[string]string{"big.txt": strings.Repeat("a", maxReadBytes+100)}}
	// Appel direct (sans registre) avec une demande démesurée : plafonné.
	res := mustRun(t, NewReadFile(ws), `{"path":"big.txt","max_bytes":1099511627776}`)
	if !res.Truncated || !strings.Contains(res.Output, "offset="+strconv.Itoa(maxReadBytes)+"]") {
		t.Errorf("le plafond n'est pas appliqué: %.80q…", res.Output)
	}
}

var offsetRe = regexp.MustCompile(`reprendre avec offset=(\d+)\]$`)

// body retire l'entête et le pied éventuel d'une sortie de read_file.
func body(out string) string {
	lines := strings.Split(out, "\n")
	lines = lines[1:]
	if n := len(lines); n > 0 && strings.HasPrefix(lines[n-1], "[tronqué") {
		lines = lines[:n-1]
	}
	return strings.Join(lines, "\n")
}

func TestReadFileUTF8AndPagination(t *testing.T) {
	content := "a€b€€c" + strings.Repeat("é€x", 20) + "fin"
	ws := &fakeWS{files: map[string]string{"u.txt": content}}
	tool := NewReadFile(ws)

	// Coupure pile au milieu d'un « € » (3 octets) : jamais d'UTF-8 invalide.
	res := mustRun(t, tool, `{"path":"u.txt","max_bytes":3}`)
	if strings.Contains(res.Output, "\uFFFD") {
		t.Errorf("rune coupée en sortie: %q", res.Output)
	}

	// Pagination : on rejoue avec l'offset du pied et on retrouve le fichier.
	for _, size := range []int{4, 7, 10} {
		var got strings.Builder
		offset := 0
		for i := 0; i < 500; i++ {
			in := `{"path":"u.txt","offset":` + strconv.Itoa(offset) + `,"max_bytes":` + strconv.Itoa(size) + `}`
			res := mustRun(t, tool, in)
			got.WriteString(body(res.Output))
			m := offsetRe.FindStringSubmatch(res.Output)
			if m == nil {
				break
			}
			next, _ := strconv.Atoi(m[1])
			if next <= offset {
				t.Fatalf("max_bytes=%d : la pagination ne progresse pas (offset %d -> %d)", size, offset, next)
			}
			offset = next
		}
		if got.String() != content {
			t.Errorf("max_bytes=%d : contenu reconstitué différent\n got: %q\nwant: %q", size, got.String(), content)
		}
	}
}

func TestReadFileBinary(t *testing.T) {
	ws := &fakeWS{files: map[string]string{"b.bin": "ab\x00cd"}}
	res := mustRun(t, NewReadFile(ws), `{"path":"b.bin"}`)
	if !strings.Contains(res.Output, "fichier binaire") || strings.Contains(res.Output, "ab") {
		t.Errorf("sortie: %q", res.Output)
	}
}

func TestReadFileSensitiveNeverRead(t *testing.T) {
	ws := &fakeWS{
		files:     map[string]string{".env": "SECRET=1", "link": "SECRET=1", ".git/config": "token", "ok.txt": "fine"},
		resolveTo: map[string]string{"link": "/root/.env"},
	}
	tool := NewReadFile(ws)
	for _, p := range []string{".env", ".ENV", "link", ".git/config"} {
		_, err := run(t, tool, `{"path":"`+p+`"}`)
		if !errors.Is(err, ports.ErrDenied) {
			t.Errorf("%s : attendu ErrDenied, obtenu %v", p, err)
		}
	}
	if ws.called("read:") {
		t.Errorf("un fichier protégé a été lu: %v", ws.calls)
	}
	mustRun(t, tool, `{"path":"ok.txt"}`)
}

func TestReadFileErrors(t *testing.T) {
	ws := &fakeWS{files: map[string]string{"d/a.txt": "x"}}
	tool := NewReadFile(ws)
	if _, err := run(t, tool, `{"path":"../x"}`); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("attendu ErrOutsideWorkspace, obtenu %v", err)
	}
	if _, err := run(t, tool, `{"path":"nope"}`); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("attendu ErrNotFound, obtenu %v", err)
	}
	if _, err := run(t, tool, `{"path":"d"}`); err == nil || err.Error() != "accès impossible" {
		t.Errorf("dossier: attendu « accès impossible », obtenu %v", err)
	}
	for _, bad := range []string{`{}`, `{"path":""}`, `{"path":"d/a.txt","offset":-1}`, `{"path":"d/a.txt","max_bytes":0}`, `{"path":"d/a.txt","x":1}`} {
		if _, err := run(t, tool, bad); !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("%s : attendu ErrInvalidInput, obtenu %v", bad, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tool.Execute(ctx, json.RawMessage(`{"path":"d/a.txt"}`)); !errors.Is(err, context.Canceled) {
		t.Errorf("attendu context.Canceled, obtenu %v", err)
	}
}

// --- search_text -----------------------------------------------------------

func searchFixture() *fakeWS {
	return &fakeWS{files: map[string]string{
		"a.go":                "package a\nfunc Resolve() {}\n",
		"src/b.go":            "// resolve things\nResolve(x)\n",
		".git/config":         "Resolve token",
		"node_modules/x/y.js": "Resolve",
		".env":                "Resolve=1",
		"bin.dat":             "Resolve\x00bin",
		"traces/t.jsonl":      "Resolve",
	}}
}

func TestSearchTextCaseSensitive(t *testing.T) {
	ws := searchFixture()
	res := mustRun(t, NewSearchText(ws), `{"query":"Resolve"}`)
	want := "[search_text query=\"Resolve\" path=\".\" : 2 résultats]\n" +
		"a.go:2: func Resolve() {}\n" +
		"src/b.go:2: Resolve(x)\n" +
		"[2 fichiers lus, 2 ignorés ; résultats complets]"
	if res.Output != want {
		t.Errorf("sortie:\n%s\nattendu:\n%s", res.Output, want)
	}
	if res.Truncated {
		t.Error("Truncated inattendu")
	}
	for _, p := range []string{"list:.git", "list:node_modules", "list:traces", "read:.env", "read:.git"} {
		if ws.called(p) {
			t.Errorf("appel interdit %q : %v", p, ws.calls)
		}
	}
}

func TestSearchTextCaseInsensitive(t *testing.T) {
	res := mustRun(t, NewSearchText(searchFixture()), `{"query":"resolve","case_sensitive":false}`)
	if !strings.Contains(res.Output, "3 résultats") || !strings.Contains(res.Output, "src/b.go:1: // resolve things") {
		t.Errorf("sortie: %s", res.Output)
	}
	res = mustRun(t, NewSearchText(searchFixture()), `{"query":"RESOLVE"}`)
	if !strings.Contains(res.Output, "aucun résultat") {
		t.Errorf("sensible à la casse par défaut: %s", res.Output)
	}
}

func TestSearchTextMaxResultsStopsEarly(t *testing.T) {
	ws := searchFixture()
	res := mustRun(t, NewSearchText(ws), `{"query":"Resolve","max_results":1}`)
	if !res.Truncated || !strings.Contains(res.Output, "1 résultat]") || !strings.Contains(res.Output, "limite de résultats atteinte") {
		t.Errorf("sortie: %s", res.Output)
	}
	if ws.called("list:src") {
		t.Errorf("la recherche a continué après la limite: %v", ws.calls)
	}
}

func lower[T int | int64](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func TestSearchTextBudgets(t *testing.T) {
	t.Run("fichiers", func(t *testing.T) {
		lower(t, &maxSearchFiles, 1)
		res := mustRun(t, NewSearchText(searchFixture()), `{"query":"Resolve"}`)
		if !res.Truncated || !strings.Contains(res.Output, "limite de fichiers lus atteinte") {
			t.Errorf("sortie: %s", res.Output)
		}
	})
	t.Run("octets au total", func(t *testing.T) {
		lower(t, &maxSearchTotalBytes, 1)
		res := mustRun(t, NewSearchText(searchFixture()), `{"query":"Resolve"}`)
		if !res.Truncated || !strings.Contains(res.Output, "limite d'octets lus atteinte") {
			t.Errorf("sortie: %s", res.Output)
		}
	})
	t.Run("octets par fichier", func(t *testing.T) {
		lower(t, &maxSearchFileBytes, 5)
		res := mustRun(t, NewSearchText(searchFixture()), `{"query":"Resolve"}`)
		if !res.Truncated || !strings.Contains(res.Output, "lus seulement en partie") {
			t.Errorf("sortie: %s", res.Output)
		}
	})
}

func TestSearchTextErrorsAndResilience(t *testing.T) {
	// Point de départ hors dépôt : refus immédiat, aucun parcours.
	ws := searchFixture()
	if _, err := run(t, NewSearchText(ws), `{"query":"x","path":"../x"}`); !errors.Is(err, ports.ErrOutsideWorkspace) {
		t.Errorf("attendu ErrOutsideWorkspace, obtenu %v", err)
	}
	if ws.called("list:") {
		t.Errorf("parcours malgré un départ refusé: %v", ws.calls)
	}

	// Un dossier illisible n'arrête pas la recherche.
	ws = searchFixture()
	ws.errs = map[string]error{"src": errors.New("boom")}
	res := mustRun(t, NewSearchText(ws), `{"query":"Resolve"}`)
	if !strings.Contains(res.Output, "a.go:2") || strings.Contains(res.Output, "boom") {
		t.Errorf("sortie: %s", res.Output)
	}

	// Contexte annulé.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewSearchText(searchFixture()).Execute(ctx, json.RawMessage(`{"query":"x"}`)); !errors.Is(err, context.Canceled) {
		t.Errorf("attendu context.Canceled, obtenu %v", err)
	}

	for _, bad := range []string{`{}`, `{"query":""}`, `{"query":"x","max_results":0}`, `{"query":"x","zzz":1}`} {
		if _, err := run(t, NewSearchText(searchFixture()), bad); !errors.Is(err, ports.ErrInvalidInput) {
			t.Errorf("%s : attendu ErrInvalidInput, obtenu %v", bad, err)
		}
	}
}

func TestSearchTextClipsLongLinesAndInvalidUTF8(t *testing.T) {
	ws := &fakeWS{files: map[string]string{
		"long.txt": "needle " + strings.Repeat("x", 500) + "\n",
		"bad.txt":  "needle \xff\xfe\n",
	}}
	res := mustRun(t, NewSearchText(ws), `{"query":"needle"}`)
	if strings.Contains(res.Output, strings.Repeat("x", 300)) || !strings.Contains(res.Output, "…") {
		t.Errorf("ligne non coupée: %s", res.Output)
	}
	if !strings.Contains(res.Output, "\uFFFD") {
		t.Errorf("octets invalides non remplacés: %q", res.Output)
	}
}
