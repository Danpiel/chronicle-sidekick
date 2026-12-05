// Package i18n holds Sidekick's interface texts: English, the default, and Russian.
//
// A text is looked up by its key; a key missing from Russian falls back to English, and a key missing from both
// is shown as itself, so a forgotten translation is visible but never breaks the window. Texts with %s/%d take
// fmt arguments.
package i18n

import (
	"fmt"
	"strings"
)

// The languages Sidekick speaks.
const (
	English = "en"
	Russian = "ru"
)

// Languages lists the languages in the order the settings show them, with their own names.
var Languages = []struct{ Code, Name string }{
	{English, "English"},
	{Russian, "Русский"},
}

// Normalize returns a supported language code for lang, English when it is not one.
func Normalize(lang string) string {
	if strings.EqualFold(lang, Russian) {
		return Russian
	}
	return English
}

// T returns the text for key in lang, formatted with args when given.
func T(lang, key string, args ...any) string {
	s, ok := texts[Normalize(lang)][key]
	if !ok {
		if s, ok = texts[English][key]; !ok {
			s = key
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Has reports whether lang has its own text for key (not the English fallback).
func Has(lang, key string) bool {
	_, ok := texts[Normalize(lang)][key]
	return ok
}

// Plural picks the Russian plural form for n (one, few, many); English uses one and many.
func Plural(lang string, n int, one, few, many string) string {
	if Normalize(lang) != Russian {
		if n == 1 {
			return one
		}
		return many
	}
	n %= 100
	if n >= 11 && n <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

var texts = map[string]map[string]string{English: en, Russian: ru}

// N returns n with its noun in the right plural form, from the key's .one, .few and .many texts.
func N(lang string, n int, key string) string {
	return fmt.Sprintf("%d %s", n, T(lang, key+"."+Plural(lang, n, "one", "few", "many")))
}

// Sentence translates one of the app's own English sentences: engine status, sign-in outcomes, sync errors. A
// sentence is keyed "s:" followed by itself; a sentence with one varying part matches one of patterns, and its
// translation is keyed "s:" followed by the pattern. A sentence nobody translated stays English.
func Sentence(lang, s string) string {
	lang = Normalize(lang)
	if s == "" || lang == English {
		return s
	}
	if t, ok := texts[lang]["s:"+s]; ok {
		return t
	}
	for _, p := range patterns {
		prefix, suffix, _ := strings.Cut(p, "%s")
		if len(s) > len(prefix)+len(suffix) && strings.HasPrefix(s, prefix) && strings.HasSuffix(s, suffix) {
			if t, ok := texts[lang]["s:"+p]; ok {
				return fmt.Sprintf(t, s[len(prefix):len(s)-len(suffix)])
			}
		}
	}
	return s
}
