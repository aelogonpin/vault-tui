package i18n

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// sourceMessages collects every string literal passed to i18n.T or i18n.N
// in the module's non-test Go files.
func sourceMessages(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join("..", "..")
	msgs := map[string]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			var name string
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				if pkg, ok := fn.X.(*ast.Ident); ok && pkg.Name == "i18n" {
					name = fn.Sel.Name
				}
			case *ast.Ident: // inside this package
				if f.Name.Name == "i18n" {
					name = fn.Name
				}
			}
			if name != "T" && name != "N" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true // T(variable): the literal is marked with N elsewhere
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatalf("%s: %v", fset.Position(lit.Pos()), err)
			}
			msgs[s] = fset.Position(lit.Pos()).String()
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) < 100 {
		t.Fatalf("found only %d messages; is the source walk broken?", len(msgs))
	}
	return msgs
}

var verbRE = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*\d*(\.\d+)?[a-zA-Z%]`)

// verbs returns the formatting verbs of s (ignoring %% and explicit
// argument indexes), sorted, so translations may reorder them.
func verbs(s string) []string {
	var out []string
	for _, m := range verbRE.FindAllStringSubmatch(s, -1) {
		v := m[0]
		if v == "%%" {
			continue
		}
		if m[1] != "" {
			v = strings.Replace(v, m[1], "", 1)
		}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func TestSpanishCatalogIsComplete(t *testing.T) {
	msgs := sourceMessages(t)

	var missing []string
	for m := range msgs {
		if _, ok := spanish[m]; !ok {
			missing = append(missing, m)
		}
	}
	sort.Strings(missing)
	if out := os.Getenv("I18N_DUMP_MISSING"); out != "" && len(missing) > 0 {
		b, _ := json.MarshalIndent(missing, "", "  ")
		_ = os.WriteFile(out, b, 0o644)
	}
	for _, m := range missing {
		t.Errorf("no Spanish translation for %q (%s)", m, msgs[m])
	}

	for m, tr := range spanish {
		if _, used := msgs[m]; !used {
			t.Errorf("Spanish catalog has an entry no code uses: %q", m)
			continue
		}
		if strings.TrimSpace(tr) == "" {
			t.Errorf("empty Spanish translation for %q", m)
		}
		if a, b := verbs(m), verbs(tr); strings.Join(a, " ") != strings.Join(b, " ") {
			t.Errorf("format verbs differ for %q: English %v, Spanish %v", m, a, b)
		}
	}
}

func TestTFallsBackToEnglish(t *testing.T) {
	defer Set(Current())
	Set(Spanish)
	if got := T("this message has no translation %d", 7); got != "this message has no translation 7" {
		t.Fatalf("got %q", got)
	}
	if got := T("Cancelled."); got == "Cancelled." {
		t.Fatalf("expected a Spanish translation, got %q", got)
	}
	Set(English)
	if got := T("Cancelled."); got != "Cancelled." {
		t.Fatalf("English: got %q", got)
	}
}

func TestDetect(t *testing.T) {
	for _, k := range []string{"VAULT_TUI_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(k, "")
	}
	if got := Detect(""); got != English {
		t.Fatalf("no env: got %s", got)
	}
	t.Setenv("LANG", "es_ES.UTF-8")
	if got := Detect(""); got != Spanish {
		t.Fatalf("LANG=es_ES: got %s", got)
	}
	t.Setenv("VAULT_TUI_LANG", "en")
	if got := Detect(""); got != English {
		t.Fatalf("VAULT_TUI_LANG overrides LANG: got %s", got)
	}
	if got := Detect("es"); got != Spanish {
		t.Fatalf("explicit flag wins: got %s", got)
	}
	t.Setenv("VAULT_TUI_LANG", "fr")
	if got := Detect(""); got != Spanish {
		t.Fatalf("unsupported VAULT_TUI_LANG falls through to LANG: got %s", got)
	}
}

func TestLangFromArgs(t *testing.T) {
	cases := map[string][]string{
		"es": {"kv", "ls", "--lang", "es", "acme/"},
		"en": {"--lang=en"},
		"":   {"kv", "put", "x", "--", "--lang", "es"},
	}
	for want, args := range cases {
		if got := LangFromArgs(args); got != want {
			t.Errorf("%v: got %q, want %q", args, got, want)
		}
	}
	if got := LangFromArgs([]string{"-lang", "es"}); got != "es" {
		t.Errorf("-lang: got %q", got)
	}
}

func TestStripLeadingLang(t *testing.T) {
	cases := []struct{ in, want []string }{
		{[]string{"--lang", "es", "kv", "ls"}, []string{"kv", "ls"}},
		{[]string{"-lang=en", "approle"}, []string{"approle"}},
		{[]string{"kv", "--lang", "es"}, []string{"kv", "--lang", "es"}},
		{[]string{"--lang"}, []string{"--lang"}},
		{nil, nil},
	}
	for _, c := range cases {
		if got := StripLeadingLang(c.in); strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("%v: got %v, want %v", c.in, got, c.want)
		}
	}
}
