package main

import (
	"errors"
	"sort"
	"strings"
	"unicode/utf16"
)

// Windows compares names case-insensitively. Preserve the winning spelling
// and drive-specific entries such as =C:=C:\work.
func foldConPTYEnvironment(base []string, extra map[string]string) []string {
	values := make(map[string]string, len(base)+len(extra))
	for _, entry := range base {
		key := entry
		if len(entry) > 0 {
			if i := strings.IndexByte(entry[1:], '='); i >= 0 {
				key = entry[:i+1]
			}
		}
		values[strings.ToUpper(key)] = entry
	}
	for key, value := range extra {
		values[strings.ToUpper(key)] = key + "=" + value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for i, key := range keys {
		keys[i] = values[key]
	}
	return keys
}

// CreateProcessW consumes a block of individually terminated strings and a
// final NUL. UTF16FromString rejects the separators in a pre-joined block.
func conPTYEnvironmentBlock(environment []string) ([]uint16, error) {
	if len(environment) == 0 {
		return []uint16{0, 0}, nil
	}
	var block []uint16
	for _, entry := range foldConPTYEnvironment(environment, nil) {
		if entry == "" || strings.IndexByte(entry, 0) >= 0 || !strings.Contains(entry[1:], "=") {
			return nil, errors.New("invalid Windows environment entry")
		}
		for _, c := range entry {
			block = utf16.AppendRune(block, c)
		}
		block = append(block, 0)
	}
	return append(block, 0), nil
}
