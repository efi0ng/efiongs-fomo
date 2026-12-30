// Package scrub removes secrets' text from whatever the review keeps or shows. A multi-line secret (a private key) is
// removed whole and line by line, since a tool may print it one line at a time.
package scrub

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Replacement stands where a secret was.
const Replacement = "[key removed]"

// MaxFileBytes and MaxTotalBytes bound what is scrubbed in memory; a record past them cannot be cleared and is not kept.
const (
	MaxFileBytes  = 16 << 20
	MaxTotalBytes = 64 << 20
)

// Clean is a secret as it is matched: without surrounding whitespace.
func Clean(key string) string { return strings.TrimSpace(key) }

// needles are the strings to remove for the secrets: each whole, and the lines of a multi-line one.
func needles(keys []string) [][]byte {
	var out [][]byte
	for _, key := range keys {
		key = Clean(key)
		if key == "" {
			continue
		}
		out = append(out, []byte(key))
		if strings.Contains(key, "\n") {
			for _, line := range strings.Split(key, "\n") {
				if line = strings.TrimSpace(line); len(line) >= 16 && !strings.HasPrefix(line, "-----") {
					out = append(out, []byte(line))
				}
			}
		}
	}
	return out
}

// Bytes is data with every secret removed.
func Bytes(data []byte, keys ...string) []byte {
	for _, n := range needles(keys) {
		data = bytes.ReplaceAll(data, n, []byte(Replacement))
	}
	return data
}

// Text is text with every secret removed.
func Text(text string, keys ...string) string { return string(Bytes([]byte(text), keys...)) }

// Files scrubs a record's files, their names and their contents. It fails, giving nothing back, for a record too large to
// scrub, and checks that no secret is left in what it returns. No error quotes a name a secret is still in.
func Files(files map[string][]byte, keys ...string) (map[string][]byte, error) {
	held := func(data []byte) bool {
		return slices.ContainsFunc(needles(keys), func(n []byte) bool { return bytes.Contains(data, n) })
	}
	names := slices.Sorted(maps.Keys(files))
	total := 0
	for _, name := range names {
		shown := Text(name, keys...)
		if held([]byte(shown)) {
			return nil, errors.New("a secret is still in a file's name")
		}
		total += len(files[name])
		if len(files[name]) > MaxFileBytes || total > MaxTotalBytes {
			return nil, fmt.Errorf("%s is too large to scrub", shown)
		}
	}
	out := make(map[string][]byte, len(files))
	for _, name := range names {
		shown, clean := Text(name, keys...), Bytes(files[name], keys...)
		if held(clean) {
			return nil, errors.New("a secret is still in " + shown)
		}
		for _, taken := out[shown]; taken; _, taken = out[shown] { // two names that differ only in a key are two files still
			shown += "_"
		}
		out[shown] = clean
	}
	return out, nil
}
