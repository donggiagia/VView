// Package i18n puts VView's text into the user's language. Text is written in
// Vietnamese throughout the code and serves as the key to its translations,
// so what another machine sends can be translated here as well.
package i18n

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
)

//go:embed words.json
var raw []byte

// Langs lists the languages by code and by their own name. The first is the
// language of the keys; the others are in the order of words.json.
var Langs = [][2]string{
	{"vi", "Tiếng Việt"}, {"en", "English"}, {"zh", "中文（简体）"}, {"ja", "日本語"},
	{"ko", "한국어"}, {"ru", "Русский"}, {"fr", "Français"}, {"de", "Deutsch"},
}

var words = func() map[string][]string {
	m := map[string][]string{}
	if err := json.Unmarshal(raw, &m); err != nil {
		panic(err)
	}
	return m
}()

var current atomic.Int32 // index in Langs

func index(code string) int {
	return slices.IndexFunc(Langs, func(l [2]string) bool { return l[0] == code })
}

// Known reports whether there is a language with this code.
func Known(code string) bool { return index(code) >= 0 }

// Set chooses the language of this process. Unknown codes change nothing.
func Set(code string) {
	if i := index(code); i >= 0 {
		current.Store(int32(i))
	}
}

// Current is the code of the language in use.
func Current() string { return Langs[current.Load()][0] }

// T returns the text for key, with {0}, {1}… replaced by args.
func T(key string, args ...string) string {
	s := key
	if i := int(current.Load()); i > 0 {
		if w := words[key]; i <= len(w) {
			s = w[i-1]
		}
	}
	for i, a := range args {
		s = strings.ReplaceAll(s, fmt.Sprintf("{%d}", i), a)
	}
	return s
}

// Pick chooses the language for a new installation from names like "vi-VN",
// most important first.
func Pick(locales ...string) string {
	for _, l := range locales {
		code, _, _ := strings.Cut(strings.ToLower(l), "-")
		if Known(code) {
			return code
		}
	}
	return "en"
}

// Script is the same dictionary for our pages.
func Script() []byte {
	l, _ := json.Marshal(Langs)
	return fmt.Appendf(nil, "'use strict';\nconst LANG = %q, LANGS = %s, WORDS = %s;\n", Current(), l, raw)
}

var holes = regexp.MustCompile(`\{\d\}`)
