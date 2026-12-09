// Package i18n translates the user-facing text of vault-tui.
//
// Messages are written in English in the code and looked up by that text
// (gettext style): T("Saved %s.", path) prints the English text unless the
// active language has a translation for it. Missing translations fall back
// to English, so a new message never shows up empty.
//
// Machine-readable output (--json, the key: value lines of the CLI, Vault
// paths and KV key names) is never translated.
package i18n

import (
	"fmt"
	"os"
	"strings"
)

// Lang is a supported language.
type Lang string

const (
	English Lang = "en"
	Spanish Lang = "es"
)

var (
	current  = English
	catalogs = map[Lang]map[string]string{
		Spanish: spanish,
	}
)

// Set switches the active language. Unknown languages fall back to English.
func Set(l Lang) {
	if _, ok := catalogs[l]; ok || l == English {
		current = l
		return
	}
	current = English
}

// Current returns the active language.
func Current() Lang { return current }

// Parse maps a language name or locale ("es", "es_ES.UTF-8", "spanish",
// "en-US") to a supported language.
func Parse(s string) (Lang, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case s == "":
		return "", false
	case strings.HasPrefix(s, "es"), s == "spanish", s == "español", s == "espanol":
		return Spanish, true
	case strings.HasPrefix(s, "en"), s == "english", s == "c", s == "posix":
		return English, true
	}
	return "", false
}

// Detect picks the language from, in order: an explicit choice (the --lang
// flag), VAULT_TUI_LANG, then the usual locale variables (LC_ALL,
// LC_MESSAGES, LANG). English when none of them names a supported language.
func Detect(explicit string) Lang {
	for _, v := range []string{explicit, os.Getenv("VAULT_TUI_LANG"), os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")} {
		if l, ok := Parse(v); ok {
			return l
		}
	}
	return English
}

// LangFromArgs finds a --lang/-lang flag (as "--lang es" or "--lang=es")
// in args, so the language can be set before any flag help is built.
func LangFromArgs(args []string) string {
	for i, a := range args {
		if a == "--" {
			break
		}
		for _, p := range []string{"--lang=", "-lang="} {
			if strings.HasPrefix(a, p) {
				return strings.TrimPrefix(a, p)
			}
		}
		if (a == "--lang" || a == "-lang") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// T translates msg into the active language and, when args are given,
// formats it with fmt.Sprintf.
func T(msg string, args ...interface{}) string {
	if cat, ok := catalogs[current]; ok {
		if tr, ok := cat[msg]; ok && tr != "" {
			msg = tr
		}
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// N marks msg as translatable without translating it, for text defined
// before the language is known (package-level tables); translate it later
// with T(msg).
func N(msg string) string { return msg }

// StripLeadingLang removes --lang flags (already applied by Detect) from
// the front of args, so "vault-tui --lang es kv ls" and
// "vault-tui kv --lang es ls" still find the command name.
func StripLeadingLang(args []string) []string {
	for len(args) > 0 {
		a := args[0]
		switch {
		case strings.HasPrefix(a, "--lang=") || strings.HasPrefix(a, "-lang="):
			args = args[1:]
		case (a == "--lang" || a == "-lang") && len(args) > 1:
			args = args[2:]
		default:
			return args
		}
	}
	return args
}
