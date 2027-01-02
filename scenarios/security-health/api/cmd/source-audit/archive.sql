-- One-time historical export. Keep only locating and triage metadata.
-- COPY in CSV mode with a quote absent from JSON preserves JSON backslashes.
COPY (
  SELECT row_to_json(history)
  FROM (
    SELECT id, scan_run_id, component_type, component_name,
           CASE WHEN component_type = 'file' THEN regexp_replace(file_path, '^.*/', '') ELSE regexp_replace(file_path, '^.*/(scenarios|resources)/', '\1/') END AS path,
           line_number, severity, vulnerability_type, status, first_observed_at, last_observed_at
    FROM security_vulnerabilities
    ORDER BY id
  ) history
) TO STDOUT WITH (FORMAT csv, DELIMITER E'\t', QUOTE E'\x01');
