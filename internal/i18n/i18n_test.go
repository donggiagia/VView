package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestDictionary(t *testing.T) {
	for k, w := range words {
		if len(w) != len(Langs)-1 {
			t.Errorf("%q has %d translations", k, len(w))
		}
		want := holes.FindAllString(k, -1)
		slices.Sort(want)
		for i, s := range w {
			got := holes.FindAllString(s, -1)
			slices.Sort(got)
			if !slices.Equal(got, want) || strings.TrimSpace(s) != s || s == "" {
				t.Errorf("%s of %q: %q", Langs[i+1][0], k, s)
			}
		}
	}
}

func TestLookup(t *testing.T) {
	defer Set("vi")
	if got := T("Phiên bản {0}", "1"); got != "Phiên bản 1" {
		t.Error(got)
	}
	Set("de")
	Set("xx") // ignored
	if got := T("Sai mật khẩu"); Current() != "de" || got != "Falsches Passwort" {
		t.Error(Current(), got)
	}
	if got := T("{1} (máy {0}) đang điều khiển máy này", "7", "a"); got != "a (Computer 7) steuert diesen" {
		t.Error(got)
	}
	if got := T("không có trong từ điển"); got != "không có trong từ điển" {
		t.Error(got)
	}
	for _, c := range [][]string{{"vi", "vi-VN", "en-US"}, {"zh", "zh-Hans-CN"}, {"fr", "th-TH", "fr-CA"}, {"en", "th-TH"}, {"en"}} {
		if got := Pick(c[1:]...); got != c[0] {
			t.Errorf("Pick(%v) = %s", c[1:], got)
		}
	}
	if d := Detect(); !Known(d) {
		t.Error(d)
	}
}

var (
	viet    = regexp.MustCompile(`[À-ÖØ-öø-ỹ]`)
	comment = regexp.MustCompile(`(?m)(^|\s)//.*$`)
	jsText  = regexp.MustCompile("'((?:[^'\\\\\n]|\\\\.)*)'|`([^`]*)`")
	called  = regexp.MustCompile(`\bt\($`)
	tagged  = regexp.MustCompile(`(?:title|placeholder|aria-label)="([^"]+)"`)
	between = regexp.MustCompile(`>([^<>]+)<`)
	verb    = regexp.MustCompile(`%[ds]`)
)

// Names that are the same everywhere.
var same = regexp.MustCompile(`^(VView|VView – Chat|ID|— — —|[•]+|Alt \+ .*|Ctrl \+ Alt \+ Del|Windows \+ .|Print Screen|Website:|×|»)$`)

// TestCoverage looks for text that would stay Vietnamese in other languages,
// and for translations nothing uses.
func TestCoverage(t *testing.T) {
	used := map[string]bool{}
	need := func(where, key string) {
		used[key] = true
		if words[key] == nil {
			t.Errorf("%s: no translation of %q", where, key)
		}
	}
	files, _ := filepath.Glob("../ui/web/*")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		switch filepath.Ext(f) {
		case ".html":
			for _, re := range []*regexp.Regexp{tagged, between} {
				for _, m := range re.FindAllStringSubmatch(src, -1) {
					if s := strings.TrimSpace(m[1]); s != "" && !same.MatchString(s) {
						need(f, s)
					}
				}
			}
		case ".js":
			src = comment.ReplaceAllString(src, "")
			for _, m := range jsText.FindAllStringSubmatchIndex(src, -1) {
				s := src[m[0]+1 : m[1]-1]
				if called.MatchString(src[:m[0]]) || viet.MatchString(s) {
					need(f, s)
				}
			}
		}
	}
	for _, root := range []string{"..", "../../cmd/vview"} {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") ||
				strings.Contains(filepath.ToSlash(p), "/i18n/") || strings.HasPrefix(filepath.Base(p), "i18n") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
					s, _ := strconv.Unquote(l.Value)
					i := -1
					s = verb.ReplaceAllStringFunc(s, func(string) string { i++; return "{" + strconv.Itoa(i) + "}" })
					if viet.MatchString(s) || words[s] != nil {
						if !strings.ContainsAny(s, "¹²³") {
							need(p, s)
						}
					}
				}
				return true
			})
			return nil
		})
	}
	for k := range words {
		if !used[k] {
			t.Logf("unused: %q", k)
		}
	}
}
