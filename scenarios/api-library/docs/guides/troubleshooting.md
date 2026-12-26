# Troubleshooting

- Empty results: check query terms and source refresh timestamps, then inspect API Library health.
- Stale or failed directory source: inspect **Integrations → Directory sources** or run `api-library catalog sources --json`. Publisher checks run automatically at startup and on their saved schedule; there is no manual force-refresh command. A failed refresh retains the last successful snapshot and reports its next retry time.
- Missing key or failed provider check: manage the connection in Integration Hub; API Library cannot provision credentials.
- Community listing concerns: follow its attributed source link and treat the entry as unverified until reviewed.
