CREATE INDEX IF NOT EXISTS idx_secret_validations_current
    ON secret_validations(resource_secret_id, validation_timestamp DESC, id DESC);

CREATE VIEW latest_secret_validation AS
SELECT sv.resource_secret_id, sv.validation_status, sv.validation_timestamp, sv.error_message
FROM resource_secrets rs
JOIN secret_validations sv ON sv.id = (
    SELECT id FROM secret_validations
    WHERE resource_secret_id = rs.id
    ORDER BY validation_timestamp DESC NULLS LAST, id DESC LIMIT 1
);

-- View for current secret status summary
CREATE VIEW secret_health_summary AS
SELECT
    rs.resource_name,
    COUNT(rs.id) as total_secrets,
    COUNT(CASE WHEN rs.required = true THEN 1 END) as required_secrets,
    COUNT(CASE WHEN sv.validation_status = 'valid' THEN 1 END) as valid_secrets,
    COUNT(CASE WHEN COALESCE(sv.validation_status, 'missing') = 'missing' AND rs.required = true THEN 1 END) as missing_required_secrets,
    COUNT(CASE WHEN sv.validation_status = 'invalid' THEN 1 END) as invalid_secrets,
    MAX(sv.validation_timestamp) as last_validation
FROM resource_secrets rs
LEFT JOIN latest_secret_validation sv ON rs.id = sv.resource_secret_id
GROUP BY rs.resource_name
ORDER BY rs.resource_name;

CREATE VIEW secret_tier_strategies AS
SELECT resource_secret_id, json_object_agg(tier, handling_strategy) AS strategies
FROM secret_deployment_strategies
GROUP BY resource_secret_id;
