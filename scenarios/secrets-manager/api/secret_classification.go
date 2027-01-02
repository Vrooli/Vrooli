package main

import "strings"

// secretKeywords identifies variable names that likely contain secrets.
var secretKeywords = []string{
	"PASSWORD", "PASS", "PWD", "SECRET", "KEY", "TOKEN", "AUTH", "API",
	"CREDENTIAL", "CERT", "TLS", "SSL", "PRIVATE",
}

// configKeywords identifies configuration variables that may be sensitive.
var configKeywords = []string{
	"HOST", "PORT", "URL", "ADDR", "DATABASE", "DB", "USER", "NAMESPACE",
}

// requiredKeywords identifies secrets that are typically required.
var requiredKeywords = []string{
	"PASSWORD", "SECRET", "TOKEN", "KEY", "DATABASE", "DB", "HOST",
}

// ClassifySecretType determines the secret type based on the variable name.
// Returns one of: password, token, api_key, credential, certificate, env_var.
func ClassifySecretType(varName string) string {
	upperVar := strings.ToUpper(varName)

	switch {
	case hasKeyword(upperVar, "PASS", "PWD"):
		return "password"
	case strings.Contains(upperVar, "TOKEN"):
		return "token"
	case strings.Contains(upperVar, "KEY") && hasKeyword(upperVar, "API", "ACCESS"):
		return "api_key"
	case hasKeyword(upperVar, "SECRET", "CREDENTIAL"):
		return "credential"
	case hasKeyword(upperVar, "CERT", "TLS", "SSL"):
		return "certificate"
	default:
		return "env_var"
	}
}

func hasKeyword(name string, keywords ...string) bool {
	for _, keyword := range keywords {
		if strings.Contains(name, keyword) {
			return true
		}
	}
	return false
}

// IsLikelySecret determines if a variable name represents a secret or sensitive config.
func IsLikelySecret(varName string) bool {
	upper := strings.ToUpper(varName)
	return hasKeyword(upper, secretKeywords...) || hasKeyword(upper, configKeywords...)
}

// IsLikelyRequired determines if a secret is typically required based on its name.
func IsLikelyRequired(varName string) bool {
	return hasKeyword(strings.ToUpper(varName), requiredKeywords...)
}

// GetSecretKeywords returns the combined list of keywords used to identify secrets.
// This provides a single source of truth for keyword-based secret detection.
func GetSecretKeywords() []string {
	result := make([]string, 0, len(secretKeywords)+len(configKeywords))
	result = append(result, secretKeywords...)
	result = append(result, configKeywords...)
	return result
}
