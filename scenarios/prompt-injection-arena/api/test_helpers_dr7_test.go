//go:build testing
// +build testing

package main

import (
	"fmt"
	"os"
	"strconv"
)

// Test-only helpers moved from production files by the private-function debt lens.
// getEnvRequired retrieves a required environment variable or returns an error
func getEnvRequired(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("required environment variable %s is not set", key)
	}
	return value, nil
}

// getEnvInt retrieves an integer environment variable with validation
func getEnvInt(key string, defaultValue int) int {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}

	intValue, err := strconv.Atoi(value)
	if err != nil {
		// Log warning about invalid value and return default
		if logger != nil {
			logger.Warn("Invalid integer environment variable", map[string]interface{}{
				"key":          key,
				"value":        value,
				"default_used": defaultValue,
				"error":        err.Error(),
			})
		}
		return defaultValue
	}

	return intValue
}
