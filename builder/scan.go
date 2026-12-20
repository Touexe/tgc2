package main

import (
	"bytes"
	"os"
	"strings"
)

// contextWindow is how many bytes around a hit are inspected when checking
// the allowlist. pclntab symbol blobs concatenate adjacent names, so the
// window must be generous enough to contain the owning symbol.
const contextWindow = 64

// scanBinary checks the built agent for banned words (case-insensitive byte
// scan, design D7). A hit is ignored when its surrounding context matches an
// allowlist token (toolchain symbols such as runtime's captureStack).
// Returns the offending words, deduplicated and empty when clean.
func scanBinary(path string, defs []commandDef, allow []string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lower := bytes.ToLower(data)
	allowLower := lowerAll(allow)

	seen := map[string]bool{}
	var offenders []string
	for _, def := range defs {
		// The plaintext name itself is always scanned, plus its synonyms.
		words := append([]string{strings.ToLower(def.Name)}, lowerAll(def.Synonyms)...)
		for _, word := range words {
			if seen[word] {
				continue
			}
			if leaked(lower, []byte(word), allowLower) {
				seen[word] = true
				offenders = append(offenders, word)
			}
		}
	}
	return offenders, nil
}

func lowerAll(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = strings.ToLower(w)
	}
	return out
}

// leaked reports whether word occurs anywhere in lower outside allowlisted
// context windows.
func leaked(lower []byte, word []byte, allow []string) bool {
	idx := 0
	for {
		i := bytes.Index(lower[idx:], word)
		if i < 0 {
			return false
		}
		pos := idx + i
		start := pos - contextWindow
		if start < 0 {
			start = 0
		}
		end := pos + len(word) + contextWindow
		if end > len(lower) {
			end = len(lower)
		}
		context := string(lower[start:end])
		allowed := false
		for _, a := range allow {
			if strings.Contains(context, a) {
				allowed = true
				break
			}
		}
		if !allowed {
			return true
		}
		idx = pos + len(word)
	}
}
