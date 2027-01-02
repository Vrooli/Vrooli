CREATE TABLE IF NOT EXISTS resource_secrets (
		id TEXT PRIMARY KEY, resource_name TEXT NOT NULL, secret_key TEXT NOT NULL,
		secret_type TEXT NOT NULL, required BOOLEAN NOT NULL DEFAULT 1, description TEXT,
		validation_pattern TEXT, documentation_url TEXT, default_value TEXT,
		classification TEXT NOT NULL DEFAULT 'service', owner_team TEXT, owner_contact TEXT,
		rotation_period_days INTEGER DEFAULT 0, last_rotated_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(resource_name, secret_key)
	);

CREATE TABLE IF NOT EXISTS secret_validations (
		id TEXT PRIMARY KEY, resource_secret_id TEXT NOT NULL REFERENCES resource_secrets(id) ON DELETE CASCADE,
		validation_status TEXT NOT NULL, validation_method TEXT NOT NULL,
		validation_timestamp DATETIME DEFAULT CURRENT_TIMESTAMP, error_message TEXT, validation_details TEXT
	);

CREATE TABLE IF NOT EXISTS secret_provisions (
		id TEXT PRIMARY KEY, resource_secret_id TEXT NOT NULL REFERENCES resource_secrets(id) ON DELETE CASCADE,
		storage_method TEXT NOT NULL, storage_location TEXT NOT NULL,
		provisioned_at DATETIME DEFAULT CURRENT_TIMESTAMP, provisioned_by TEXT,
		provision_status TEXT NOT NULL DEFAULT 'active', expiration_date DATETIME
	);

CREATE VIEW IF NOT EXISTS secret_health_summary AS
	SELECT rs.resource_name,
		COUNT(rs.id) AS total_secrets,
		SUM(CASE WHEN rs.required THEN 1 ELSE 0 END) AS required_secrets,
		SUM(CASE WHEN (SELECT validation_status FROM secret_validations sv WHERE sv.resource_secret_id = rs.id ORDER BY sv.validation_timestamp DESC LIMIT 1) = 'valid' THEN 1 ELSE 0 END) AS valid_secrets,
		SUM(CASE WHEN rs.required AND COALESCE((SELECT validation_status FROM secret_validations sv WHERE sv.resource_secret_id = rs.id ORDER BY sv.validation_timestamp DESC LIMIT 1), 'missing') = 'missing' THEN 1 ELSE 0 END) AS missing_required_secrets,
		SUM(CASE WHEN (SELECT validation_status FROM secret_validations sv WHERE sv.resource_secret_id = rs.id ORDER BY sv.validation_timestamp DESC LIMIT 1) = 'invalid' THEN 1 ELSE 0 END) AS invalid_secrets,
		MAX((SELECT validation_timestamp FROM secret_validations sv WHERE sv.resource_secret_id = rs.id ORDER BY sv.validation_timestamp DESC LIMIT 1)) AS last_validation
	FROM resource_secrets rs GROUP BY rs.resource_name;

CREATE TRIGGER IF NOT EXISTS update_resource_secrets_updated_at
	AFTER UPDATE ON resource_secrets FOR EACH ROW BEGIN
		UPDATE resource_secrets SET updated_at = CURRENT_TIMESTAMP WHERE id = NEW.id;
	END;

