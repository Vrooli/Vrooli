# Product Requirements Document (PRD)

## 🎯 Overview

**Purpose** · An operator wants to use an app away from the computer that runs it. Tunnel Manager lets them choose the app, check who can open its address, set a duration and withdraw access. Web Console embeds the single-app path. The standalone manager covers all saved apps on the host.

Operators need to distinguish a saved address from an active grant, an available tunnel from a working app, and an accessible link from a protected one. Other scenarios need the same distinctions in typed responses. Each decision must survive a browser refresh, including failed or incomplete withdrawal.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability
- [x] OT-P0-001 | Exposure manifest (SSOT) | SQLite-backed manifest of routes: subdomain, scenario, domain (a field, not a constant), local UI port, tier (core/leased), lease expiry, enabled flag, health path — the single source of truth for what is publicly exposed
- [x] OT-P0-002 | Programmatic Cloudflare ingress management | Add/remove/sync a scenario's public hostname → `localhost:<fixed UI port>` via the Cloudflare API (remote mode), with hot-reload and no manual dashboard step
- [x] OT-P0-003 | Permanent exposure by choice | A person can publish a scenario for good (tier core); it never expires, and no scenario is published only because it is kept running
- [x] OT-P0-004 | Leased-tier on-demand exposure | Choose a relative duration, an explicit deadline or access until stopped. Allow a change or revocation. Reap only elapsed deadlines and preserve the disabled address.
- [x] OT-P0-005 | Exposure-request API | Other scenarios (and the operator) can request exposure of a scenario via API ("expose me, I'll be used soon")
- [x] OT-P0-006 | Ensure-running delegation | When exposing a scenario, ensure it is running through Vrooli lifecycle operations
- [x] OT-P0-007 | Port-compliance auditor | Verify each exposed scenario declares a fixed UI port in `service.json` matching the manifest; report violations
- [x] OT-P0-008 | Tunnel health monitor | Monitor the managed cloudflared resource, Prometheus metrics endpoint, and `/ready`
- [x] OT-P0-009 | Internal liveness probes | HTTP-probe each exposed route's local port to verify the scenario is listening
- [x] OT-P0-010 | External liveness probes | HTTP-probe each exposed route via its public URL to verify end-to-end connectivity
- [x] OT-P0-011 | Auto-recovery engine (live) | Automatically restart cloudflared / re-push config on `/ready` failure or HA-connections=0, with exponential backoff + circuit breaker; Tunnel Manager is the single authoritative owner of cloudflared restart
- [x] OT-P0-013 | Every published address asks for the sign-in | Check the Access setup and a stranger's request for every address; repair or take off what is proven open to everyone; publish a new address only once its sign-in is proven; everything that can open an address needs a person
- [x] OT-P0-012 | CLI surface | `tunnel`, `routes`, `exposure`, `probes`, `audit`, `recovery`, `config`, `access` and `drift` command groups — all with proto-typed `--json`

### 🟠 P1 – Should have post-launch
- [ ] OT-P1-001 | Failure classification | Categorize failures as tunnel-down / scenario-down / cloudflare-outage / dns-failure / config-drift to drive targeted recovery and alerts. Current implementation produces healthy / tunnel-down / scenario-down / config-drift from internal/external probe pairs; Cloudflare-outage and DNS-failure need additional resolver/upstream signals.
- [x] OT-P1-002 | Local config mode + switching | Generate/maintain `~/.cloudflared/config.yml` from the manifest as a fallback, with remote↔local mode switching and migration
- [x] OT-P1-003 | Prometheus metrics scraping | Scrape cloudflared's metrics endpoint for HA connections, request errors, RTT, active streams; persist time-series in SQLite
- [x] OT-P1-004 | Remote access by app | Browse and manage apps, hand off a link, investigate connection and activity evidence, and configure defaults.
- [x] OT-P1-005 | Recovery event log | Persist recovery attempts with timestamps, actions, and outcomes for post-incident review
- [x] OT-P1-006 | Degraded-mode detection | Detect HA connections < 4 or RTT spikes and report degraded status before full failure
- [x] OT-P1-007 | Exposure-query API for app-monitor | `is-<scenario>-exposed?` + create-lease-and-return-tunnel-URL, consumed by app-monitor's "open in new tab" feature (the app-monitor-side change is a separate task)
- [x] OT-P1-008 | Public-asset Access bypass (`/public/*` convention) | A guard-railed Cloudflare Access **Bypass-Everyone** reconciler scoped to `<host>/public` per active exposed host, so branding/PWA/OG assets are fetchable by anonymous system fetchers (iOS A2HS, OG crawlers) without weakening Access elsewhere. Default-off global switch × per-route `inherit/enabled/disabled` override; ownership ledger; dry-run; hard scope ceiling (only `/public`, only Bypass, the primary app is `access`'s concern). Compound-value seam for the fleet (see [`docs/concepts/PUBLIC_ASSETS.md`](../../docs/concepts/PUBLIC_ASSETS.md))

### 🟢 P2 – Future / expansion
- [ ] OT-P2-001 | Hostname-budget management | Track exposed-hostname count vs the Cloudflare cap; warn near cap; evict LRU expired/idle leased routes to make room
- [ ] OT-P2-002 | Multi-tunnel / multi-domain support | Manage multiple tunnels/domains for different server roles (networking control plane for multi-server)
- [ ] OT-P2-003 | Usage-based idle spin-down | Spin down idle leased scenarios before TTL based on observed usage
- [ ] OT-P2-004 | Webhook / notification alerts | Alert to Slack/Discord/email on tunnel failures, route outages, or port-compliance violations
- [ ] OT-P2-005 | Cloudflare dashboard deep-link | Deep-link to the Zero Trust dashboard for the managed tunnel
- [ ] OT-P2-006 | Certificate monitoring | Monitor tunnel/SSL certificate expiration and warn before renewal
- [ ] OT-P2-007 | Per-route analytics | Track per-route request volumes and bandwidth from cloudflared metrics
- [ ] OT-P2-008 | Grafana dashboard export | Generate Grafana dashboard JSON for cloudflared metrics visualization

## 🧱 Tech Direction Snapshot

**Preferred stack** · Go domains own the SQLite manifest, leases, probe samples, recovery events and sign-in evidence. Connect services expose typed operations to the Go CLI, React UI and host apps. The UI combines those results by app. A local preference or a displayed QR code cannot establish authorization.

## 🤝 Dependencies & Launch Plan

Vrooli manages scenario lifecycle and cloudflared. Structure Health assigns fixed ports where needed. The credential authority supplies Cloudflare credentials. Remote publishing depends on DNS, ingress and a verified sign-in policy. Keep local inspection available during setup and report partial failures, including a failed withdrawal.

Before release, exercise a stopped app, a new grant, a changed deadline, a failed policy check and a revoked grant. Verify that the host app and the manager report the same address and outcome. Test live operations only on an authorized installation.

## 🎨 UX & Branding

[Atlas 3](DESIGN.md) keeps navigation independent of app count. The overview emphasizes current access and exceptions. The full list owns search and management. Pocket 3 keeps the host app selected inside Web Console settings. Both use plain language for deadlines, sign-in requirements and uncertainty.

**Accessibility** · Make every decision reachable by keyboard, identify status in words and provide a readable link beside the QR code.

## 📎 Appendix

See the [requirement registry](requirements/index.json), [experience index](experience/index.json) and [domain map](docs/concepts/DOMAINS.md).
