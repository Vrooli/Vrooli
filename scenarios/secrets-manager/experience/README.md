# Protected workspaces

The [index](index.json) maps nine routes to three journeys. Home opens at `/` and `/home`. Passwords opens at `/vault`. The access queue and Timeline use `/access` and `/activity`.

Every route renders one main region. A locked vault replaces the page contents with a lock. The normal app can show waiting and session counts. A private vault service without a session may show only the unlock form.

The [observer cases](../bas/cases/experience-spec/) check the selected route and its main control or the lock. They do not enter credentials, approve requests or take screenshots. [App.test.tsx](../ui/src/App.test.tsx) exercises both branches on every route with synthetic data. The manual claims require separate human observation.

See [test instructions](../test-instructions.md) for the checks and the difference between source and served evidence.
