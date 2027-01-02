# OE1 rule-case contract

Case fixtures exercise the live Content Desk rule engine in a fresh temporary SQLite store for each row. They contain no recipient identity and perform no external action. Worker rows and independently authored held-out rows live in separate files; the held-out author must not inspect `worker-cases.json` or its results.

Schema: `{"schema":"oe1.rule-cases/v1","author":"...","cases":[...]}`. Each case has a unique `id`, a concise `basis`, optional `mutations`, and an `expect` object with `status` plus optional `blocks_all`, `pending_all`, and `checks` (`{check_id: status}`).

Mutations are data-only:

- `{"target":"route","field":"channel|jurisdiction|stage","value":"..."}`
- `{"target":"lead","field":"origin|source_family|recipient_language|recipient_type|audience_evidence_ref","value":"..."}`
- `{"target":"register","op":"remove-platform|duplicate-platform|set-platform-field","platform":"...","field_path":"checked_on|clause|route_gate.allowed_channels","value":...}`
- `{"target":"suppression","kind":"lead_id","value":"AQ-001"}`

The campaign registry imports an optional lead-level `audience_profile` object into `gates_json.audience_profile_json`, separate from qualification statuses. The replay runner seeds only the synthetic eligible profile (`en`, `business`, HTTPS evidence reference); a real lead without all three explicit fields is held at prepare and blocked at send. The runner is `scenarios/content-desk/scripts/oe1_case_replay.py`. A case passes only when the live gate matches its independently stated expected decision and the result keeps `external_effects=disabled` and `send_credential=none`.
