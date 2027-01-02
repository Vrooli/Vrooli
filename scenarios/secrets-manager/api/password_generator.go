package main

import (
	"crypto/rand"
	"errors"
	"io"
	"strings"
)

func generatePassword(length int, upper, lower, digits, symbols bool) (string, error) {
	if length < 8 || length > 128 {
		return "", errors.New("password length must be between 8 and 128")
	}
	sets := passwordAlphabets(upper, lower, digits, symbols)
	if len(sets) == 0 {
		return "", errors.New("at least one character class is required")
	}
	all := strings.Join(sets, "")
	out := make([]byte, length)
	for i, set := range sets {
		n, err := randomIndex(len(set))
		if err != nil {
			return "", err
		}
		out[i] = set[n]
	}
	for i := len(sets); i < length; i++ {
		n, err := randomIndex(len(all))
		if err != nil {
			return "", err
		}
		out[i] = all[n]
	}
	for i := len(out) - 1; i > 0; i-- {
		n, err := randomIndex(i + 1)
		if err != nil {
			return "", err
		}
		out[i], out[n] = out[n], out[i]
	}
	return string(out), nil
}

func randomIndex(max int) (int, error) {
	if max <= 0 {
		return 0, errors.New("invalid random bound")
	}
	var b [1]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return 0, err
	}
	return int(b[0]) % max, nil
}

func maxInt(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func passwordAlphabets(upper, lower, digits, symbols bool) []string {
	sets := []string{}
	if upper {
		sets = append(sets, "ABCDEFGHJKLMNPQRSTUVWXYZ")
	}
	if lower {
		sets = append(sets, "abcdefghijkmnopqrstuvwxyz")
	}
	if digits {
		sets = append(sets, "23456789")
	}
	if symbols {
		sets = append(sets, "!@#$%^&*()-_=+")
	}
	return sets
}
