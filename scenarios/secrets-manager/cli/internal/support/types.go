package support

import "time"

const CLIName = "secrets-manager"

type HealthResponse struct {
	Status       string    `json:"status"`
	Service      string    `json:"service"`
	Version      string    `json:"version"`
	Timestamp    time.Time `json:"timestamp"`
	Readiness    bool      `json:"readiness"`
	StatusNotes  []string  `json:"status_notes"`
	Dependencies struct {
		Database struct {
			Connected bool    `json:"connected"`
			LatencyMS float64 `json:"latency_ms"`
			Error     *struct {
				Code      string `json:"code"`
				Message   string `json:"message"`
				Category  string `json:"category"`
				Retryable bool   `json:"retryable"`
			} `json:"error"`
		} `json:"database"`
	} `json:"dependencies"`
}

type MissingCredential struct {
	ResourceName string `json:"resource_name"`
	SecretName   string `json:"secret_name"`
	SecretPath   string `json:"secret_path"`
	Required     bool   `json:"required"`
	Description  string `json:"description"`
}

type CredentialResourceStatus struct {
	ResourceName    string    `json:"resource_name"`
	SecretsTotal    int       `json:"secrets_total"`
	SecretsFound    int       `json:"secrets_found"`
	SecretsMissing  int       `json:"secrets_missing"`
	SecretsOptional int       `json:"secrets_optional"`
	HealthStatus    string    `json:"health_status"`
	LastChecked     time.Time `json:"last_checked"`
}

type CredentialCoverageStatus struct {
	TotalResources      int                        `json:"total_resources"`
	ConfiguredResources int                        `json:"configured_resources"`
	MissingSecrets      []MissingCredential        `json:"missing_secrets"`
	ResourceStatuses    []CredentialResourceStatus `json:"resource_statuses"`
	LastUpdated         time.Time                  `json:"last_updated"`
}

type SecretValidation struct {
	ID               string `json:"id"`
	ValidationStatus string `json:"validation_status"`
	ErrorMessage     string `json:"error_message"`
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

type ValidationResponse struct {
	ValidationID   string                `json:"validation_id"`
	TotalSecrets   int                   `json:"total_secrets"`
	ValidSecrets   int                   `json:"valid_secrets"`
	MissingSecrets []SecretValidation    `json:"missing_secrets"`
	InvalidSecrets []SecretValidation    `json:"invalid_secrets"`
	HealthSummary  []SecretHealthSummary `json:"health_summary"`
}

type ProvisionDetail struct {
	EnvKey    string `json:"env_key"`
	LogicalID string `json:"logical_id"`
	Field     string `json:"field"`
	Status    string `json:"status"`
	Error     string `json:"error"`
}

type ProvisionResponse struct {
	Success       bool              `json:"success"`
	Resource      string            `json:"resource"`
	StoredSecrets int               `json:"stored_secrets"`
	Details       []ProvisionDetail `json:"details"`
	Message       string            `json:"message"`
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

type ScenarioSummary struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	Status      string   `json:"status"`
	Tags        []string `json:"tags"`
	Path        string   `json:"path"`
}

type ScenarioListResponse struct {
	Scenarios []ScenarioSummary `json:"scenarios"`
	Count     int               `json:"count"`
}
