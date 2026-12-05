package tasks

import (
	"regexp"
	"strings"
)

// Redacted replaces sensitive values in task results.
const Redacted = "••••••••"

var sensitiveKey = regexp.MustCompile(`(?i)(pass(word|wd|phrase)?|secret|token|api[_.-]?key|access[_.-]?key|private[_.-]?key|credential|auth|cookie|session|dsn|connection[_.-]?string|jwt|signing|salt|license[_.-]?key|webhook)`)

// URLs with inline credentials: scheme://user:password@host
var urlCredentials = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^:/@\s]+:)([^@\s]+)(@)`)

// SensitiveKey reports whether a key / variable name looks like it holds a secret.
func SensitiveKey(k string) bool { return sensitiveKey.MatchString(k) }

// RedactValue hides a value when its key is sensitive and strips passwords
// embedded in URLs. It returns the new value and whether it changed.
func RedactValue(key, value string) (string, bool) {
	if value == "" {
		return value, false
	}
	if SensitiveKey(key) {
		return Redacted, true
	}
	if out := urlCredentials.ReplaceAllString(value, "${1}"+Redacted+"${3}"); out != value {
		return out, true
	}
	return value, false
}

// RedactEnv redacts KEY=value entries; it returns the count of hidden values.
func RedactEnv(env []string) ([]string, int) {
	out := make([]string, len(env))
	n := 0
	for i, e := range env {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			out[i] = e
			continue
		}
		nv, changed := RedactValue(k, v)
		if changed {
			n++
		}
		out[i] = k + "=" + nv
	}
	return out, n
}

// RedactMap redacts a string map in place; it returns the count of hidden values.
func RedactMap(m map[string]string) int {
	n := 0
	for k, v := range m {
		if nv, changed := RedactValue(k, v); changed {
			m[k] = nv
			n++
		}
	}
	return n
}
