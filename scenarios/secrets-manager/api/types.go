package main

import (
	"time"
)

// Data models
type ResourceSecret struct {
	ID                string    `json:"id" db:"id"`
	ResourceName      string    `json:"resource_name" db:"resource_name"`
	SecretKey         string    `json:"secret_key" db:"secret_key"`
	SecretType        string    `json:"secret_type" db:"secret_type"`
	Required          bool      `json:"required" db:"required"`
	Description       *string   `json:"description" db:"description"`
	ValidationPattern *string   `json:"validation_pattern" db:"validation_pattern"`
	DocumentationURL  *string   `json:"documentation_url" db:"documentation_url"`
	DefaultValue      *string   `json:"default_value" db:"default_value"`
	CreatedAt         time.Time `json:"created_at" db:"created_at"`
	UpdatedAt         time.Time `json:"updated_at" db:"updated_at"`
}

type SecretValidation struct {
	ID                  string    `json:"id" db:"id"`
	ResourceSecretID    string    `json:"resource_secret_id" db:"resource_secret_id"`
	ValidationStatus    string    `json:"validation_status" db:"validation_status"`
	ValidationMethod    string    `json:"validation_method" db:"validation_method"`
	ValidationTimestamp time.Time `json:"validation_timestamp" db:"validation_timestamp"`
	ErrorMessage        *string   `json:"error_message" db:"error_message"`
	ValidationDetails   *string   `json:"validation_details" db:"validation_details"`
}

type SecretHealthSummary struct {
	ResourceName           string     `json:"resource_name"`
	TotalSecrets           int        `json:"total_secrets"`
	RequiredSecrets        int        `json:"required_secrets"`
	ValidSecrets           int        `json:"valid_secrets"`
	MissingRequiredSecrets int        `json:"missing_required_secrets"`
	InvalidSecrets         int        `json:"invalid_secrets"`
	LastValidation         *time.Time `json:"last_validation"`
}

// Credential-authority coverage data structures.
type CredentialCoverageStatus struct {
	TotalResources      int                        `json:"total_resources"`
	ConfiguredResources int                        `json:"configured_resources"`
	MissingSecrets      []MissingCredential        `json:"missing_secrets"`
	ResourceStatuses    []CredentialResourceStatus `json:"resource_statuses"`
	LastUpdated         time.Time                  `json:"last_updated"`
}

type MissingCredential struct {
	ResourceName string `json:"resource_name"`
	SecretName   string `json:"secret_name"`
	SecretPath   string `json:"secret_path"`
	Required     bool   `json:"required"`
	Description  string `json:"description"`
}

type CredentialStatus struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	Configured  bool   `json:"configured"`
	SecretType  string `json:"type"` // api_key, endpoint, quota
	// Guidance fields for user assistance
	DocumentationURL  string `json:"documentation_url,omitempty"`
	AcquisitionURL    string `json:"acquisition_url,omitempty"`
	SetupInstructions string `json:"setup_instructions,omitempty"`
	Example           string `json:"example,omitempty"`
	ValidationHint    string `json:"validation_hint,omitempty"`
}

type CredentialResourceStatus struct {
	ResourceName    string             `json:"resource_name"`
	SecretsTotal    int                `json:"secrets_total"`
	SecretsFound    int                `json:"secrets_found"`
	SecretsMissing  int                `json:"secrets_missing"`
	SecretsOptional int                `json:"secrets_optional"`
	HealthStatus    string             `json:"health_status"` // healthy, degraded, critical
	LastChecked     time.Time          `json:"last_checked"`
	AllSecrets      []CredentialStatus `json:"all_secrets,omitempty"` // All secrets for this resource
}

type CredentialValidationSummary struct {
	ConfiguredCount int                 `json:"configured_count"`
	MissingSecrets  []MissingCredential `json:"missing_secrets"`
}

type secretProvisionResult struct {
	EnvKey    string `json:"env_key"`
	LogicalID string `json:"logical_id"`
	Field     string `json:"field"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

type ResourceSecretDetail struct {
	ID              string     `json:"id"`
	SecretKey       string     `json:"secret_key"`
	SecretType      string     `json:"secret_type"`
	Description     string     `json:"description"`
	Classification  string     `json:"classification"`
	Required        bool       `json:"required"`
	OwnerTeam       string     `json:"owner_team"`
	OwnerContact    string     `json:"owner_contact"`
	ValidationState string     `json:"validation_state"`
	LastValidated   *time.Time `json:"last_validated"`
}

type ResourceDetail struct {
	ResourceName   string                 `json:"resource_name"`
	ValidSecrets   int                    `json:"valid_secrets"`
	MissingSecrets int                    `json:"missing_secrets"`
	TotalSecrets   int                    `json:"total_secrets"`
	LastValidation *time.Time             `json:"last_validation"`
	Secrets        []ResourceSecretDetail `json:"secrets"`
}

type ValidationRequest struct {
	Resource string `json:"resource"`
}

type ValidationResponse struct {
	ValidationID   string                `json:"validation_id"`
	TotalSecrets   int                   `json:"total_secrets"`
	ValidSecrets   int                   `json:"valid_secrets"`
	MissingSecrets []SecretValidation    `json:"missing_secrets"`
	InvalidSecrets []SecretValidation    `json:"invalid_secrets"`
	HealthSummary  []SecretHealthSummary `json:"health_summary"`
}

type ProvisionRequest struct {
	Resource      string            `json:"resource"`
	Secrets       map[string]string `json:"secrets"`
	SecretKey     string            `json:"secret_key"`
	SecretValue   string            `json:"secret_value"`
	StorageMethod string            `json:"storage_method"`
}

type ProvisionResponse struct {
	Success       bool                    `json:"success"`
	Resource      string                  `json:"resource,omitempty"`
	StoredSecrets int                     `json:"stored_secrets"`
	Details       []secretProvisionResult `json:"details,omitempty"`
	Message       string                  `json:"message,omitempty"`
}
