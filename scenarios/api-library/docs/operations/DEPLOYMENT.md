# Deployment

API Library depends on PostgreSQL. Qdrant and Ollama are optional and must remain optional in startup health. Configure API and UI ports through the scenario lifecycle manifest. Before release, verify database schema initialization, source refresh health, security scan, and a restore path for PostgreSQL.
