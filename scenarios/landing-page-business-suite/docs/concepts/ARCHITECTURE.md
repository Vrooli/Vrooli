---
title: "Architecture"
description: "System design, components, and deployment topology"
category: "concepts"
order: 4
audience: ["developers"]
---

# Architecture

This document describes the architecture of the Landing Page Business Suite: a
subscription, credit, customer, download, and admin-operations service.

**Key Implementation Files:**
- [CODE: api/main.go] - API server entry point and service initialization
- [CODE: api/routes.go] - Per-domain HTTP route registration
- [CODE: ui/src/App.tsx] - React application entry point and routing
- [CODE: ui/src/app/routes/publicRoutes.tsx] - Public-surface route table
- [CODE: ui/src/app/routes/adminRoutes.tsx] - Admin-portal route table
- [CODE: ui/src/app/routes/userAuthRoutes.tsx] - User-auth surface route table
- [CODE: api/internal/landing/landing_config_service.go] - Landing page configuration orchestration service
- [CODE: api/internal/intelligence/metered_inference_service.go] - metered inference request routing + credit accounting
- [CODE: api/internal/administration/user_auth_service.go] - End-user JWT sessions
- [CODE: api/internal/administration/user_auth_signin.go] - End-user sign-in by emailed code or one-use link
- [CODE: api/internal/administration/auth_throttle.go] - Durable authentication throttles
- [CODE: api/internal/administration/admin_mfa.go] - Admin TOTP two-factor authentication and recovery codes
- [CODE: api/internal/administration/remote_profile_service.go] - Remote profile storage + proxy service
- [CODE: api/internal/commerce/plan_store.go] - File-based plan catalog (pricing source of truth)
- [CODE: cli/main.go] - Operator CLI surface
- [CODE: api/internal/schema/schema.go] - Ordered registry for authoritative, domain-owned database DDL

## Table of Contents

1. [System Overview](#system-overview)
2. [Component Architecture](#component-architecture)
3. [Data Architecture](#data-architecture)
4. [Request Flow](#request-flow)
5. [Deployment Topology](#deployment-topology)
6. [Technology Decisions](#technology-decisions)

---

## System Overview

```
+-----------------------------------------------------------------------------------+
|                              LANDING PAGE SYSTEM                                   |
+-----------------------------------------------------------------------------------+
|                                                                                   |
|    VISITORS                           OPERATORS                                   |
|        |                                  |                                       |
|        v                                  v                                       |
|  +-------------+                  +---------------+                               |
|  | Public      |                  | Admin Portal  |                               |
|  | Landing     |                  | /admin/*      |                               |
|  | /           |                  +-------+-------+                               |
|  +------+------+                          |                                       |
|         |                                 |                                       |
|         +----------------+----------------+                                       |
|                          |                                                        |
|                          v                                                        |
|              +-----------------------+                                            |
|              |     REACT + VITE      |                                            |
|              |     (UI Layer)        |                                            |
|              +-----------+-----------+                                            |
|                          |                                                        |
|                          | Generated Connect RPC + documented HTTP exceptions     |
|                          v                                                        |
|              +-----------------------+                                            |
|              |      GO API           |                                            |
|              |   (net/http + mux)    |                                            |
|              +-----------+-----------+                                            |
|                          |                                                        |
|            +-------------+-------------+                                          |
|            |             |             |                                          |
|            v             v             v                                          |
|     +----------+   +-----------+   +--------+                                     |
|     | Postgres |   |  Stripe   |   | File   |                                     |
|     | (Data)   |   |  (Billing)|   | System |                                     |
|     +----------+   +-----------+   +--------+                                     |
|                                                                                   |
+-----------------------------------------------------------------------------------+
```

### Key Boundaries

| Boundary | Purpose |
|----------|---------|
| **UI ↔ API** | Generated Connect RPC for proto-owned operations; REST only for external-shape, upload, webhook, and probe edges. All business logic remains server-side. |
| **API ↔ Database** | Direct PostgreSQL via `database/sql`. No ORM. |
| **API ↔ Stripe** | HTTPS to Stripe APIs. Webhook verification. |
| **Public ↔ Admin** | Route-based separation. Session auth for admin. |

### Identity, business accounts, and entitlements

LPBS has three related but distinct responsibilities:

| Responsibility | LPBS role |
|---|---|
| Person identity | Current compatibility owner of magic-link/JWT user sessions; target migration is to consume `scenario-authenticator` identity. |
| Business account | Owns customer/account membership and billing relationships. |
| Commercial authorization | Owns subscriptions, plans, download rights, feature entitlements, credits, and usage limits. |

LPBS sign-in is authentication for the website and authorization for LPBS
routes. It is not automatically a local Vrooli identity. A Git Control Tower
or other downloaded desktop app does not require an LPBS login in its default
`personal_local` mode.

When a user connects an LPBS account to a local Vrooli installation, the
connection uses an explicit one-time authorization-code/PKCE or device flow.
The result is an auditable, revocable link between a local principal and an
LPBS account. It is not an email match and it does not copy an LPBS website
session or administrator JWT into the desktop application.

See the project [identity and authentication contract](../../../../docs/concepts/IDENTITY-AND-AUTHENTICATION.md)
for the shared boundary and the subscription/entitlement integration document
for commercial authorization details.

### Deployment topology and administrator bootstrap

The placement of `scenario-authenticator` depends on the LPBS deployment:

| Deployment | Identity provider | Account boundary |
|---|---|---|
| Public hosted LPBS | A dedicated/shared hosted provider or explicitly configured external provider | Hosted LPBS identity tenant/product boundary |
| Self-hosted LPBS through `scenario-to-cloud` | `scenario-authenticator` bundled as a mini-Vrooli dependency | One installation-scoped local realm |
| Bundled desktop consumer | No provider in `personal_local`; local provider only after explicit multi-user setup | The private installation or configured remote provider |

The self-hosted case is valid because `scenario-to-cloud` deploys a scenario
and its dependency graph as one mini-Vrooli installation. It does not imply
that every public LPBS deployment should run a separate authenticator
instance, or that an installation-local realm is the global Vrooli account
database.

During an explicit bootstrap, the existing LPBS administrator can become the
first administrator in the local authenticator realm. This produces two
linked administrative records with separate authority:

- LPBS continues to authorize product administration, billing, downloads,
  business accounts, and entitlements.
- The authenticator authorizes identity operations such as credentials, MFA,
  sessions, and coarse capabilities.

LPBS administration screens that need identity operations call the
authenticator through a server-side generated Connect client resolved by
`api-core/discovery`. They pass explicit actor and target context, receive a
typed result, and retain a product-side audit record. The browser does not
call the authenticator directly, and LPBS does not write authenticator tables.
The target management surface is documented in the authenticator's [API
reference](../../../scenario-authenticator/docs/reference/api-endpoints.md);
until a method is shipped, LPBS must show that operation as unavailable.

---

## Component Architecture

### Frontend (React + Vite)

```
ui/src/
├── App.tsx                  # Thin composer: providers + per-surface route tables
├── main.tsx                 # Vite/React bootstrap
├── app/
│   ├── providers/           # Context providers
│   │   ├── LandingVariantProvider  # A/B test variant context
│   │   ├── AdminAuthProvider       # Admin session/auth
│   │   └── UserAuthProvider        # End-user (magic-link) auth
│   └── routes/              # Surface-aligned route tables consumed by App.tsx
│       ├── publicRoutes.tsx        # /, /checkout, /feedback (+ coming-soon guard)
│       ├── adminRoutes.tsx         # /admin/* (ProtectedRoute)
│       └── userAuthRoutes.tsx      # /admin/login, /auth/login, /auth/verify
├── surfaces/
│   ├── public-landing/      # Visitor-facing pages
│   │   ├── routes/          # Page components
│   │   ├── sections/        # Hero, Features, Pricing, etc.
│   │   └── components/      # Shared landing components
│   ├── admin-portal/        # Admin interface
│   │   ├── routes/          # Admin pages
│   │   ├── components/      # Admin UI components (incl. ProtectedRoute)
│   │   └── controllers/     # Thin orchestration layer
│   └── user-auth/           # End-user code/link sign-in, link confirmation, desktop consent
│       ├── routes/          # UserLogin, VerifyMagicLink
│       └── index.ts         # Surface barrel
└── shared/
    ├── api/                 # API client functions
    │   ├── landing.ts       # Public endpoints
    │   ├── variants.ts      # Variant management
    │   ├── metrics.ts       # Analytics tracking
    │   └── payments.ts      # Stripe integration
    ├── hooks/               # Custom React hooks
    ├── lib/                 # Utilities
    ├── consts/              # Shared constants
    ├── test-utils/          # Vitest helpers
    └── ui/                  # Shared UI primitives (ErrorBoundary, Toast, …)
```

### Backend (Go API + CLI)

The scenario ships **num[sot]:three runtime surfaces** that share the same database and config:

| Surface | Path | Purpose |
|---------|------|---------|
| **HTTP API** | `api/` | Public landing endpoints, admin portal APIs, billing/Stripe webhooks, metered inference |
| **Operator CLI** | `cli/` | Out-of-band admin operations (remote-profile management, service auth, scripted setup) |
| **Metered Inference** | `api/internal/intelligence/` with `api/handlers/intelligence/` | First-class subdomain inside the API: routes credit-accounted LLM traffic on behalf of authenticated end users |

```
api/
├── main.go                  # Server composition and lifecycle wiring only
├── routes.go                # Per-domain register*Routes() calls — single composer
├── auth.go                  # Admin session middleware (requireAdmin, requireAdminOrService)
├── user_auth_*.go           # End-user sign-in + JWT auth (middleware, client IP resolution)
├── csrf_guard.go            # Same-origin check for cookie-authenticated writes
├── auth_janitor.go          # Hourly purge of dead sign-in requests
├── account_*.go             # Subscription / credits / entitlements for end users
├── handlers/intelligence/   # Metered Inference transport plus commerce-usage adapter
├── billing_*.go             # Stripe checkout + portal + webhook
├── internal/commerce/        # Stripe transport, webhook, payment, and pricing policy
├── plan_catalog.go          # Commerce catalog composition adapter
├── download_*.go            # Download hosting, entitlement gating, S3 storage
├── handlers/content/        # Content HTTP + Connect transport: SEO and assets
├── handlers/experimentation/ # Variant and branding configuration transport
├── handlers/config/         # config.proto Connect transport for the landing aggregate
├── variant_*.go             # A/B testing variant config
├── metrics_*.go             # Analytics event ingestion + summary
├── feedback_*.go            # In-product feedback intake
├── waitlist_*.go            # Coming-soon waitlist capture
├── remote_profile*.go       # Remote-profile storage, proxy, session linking, revoke
├── internal/intelligence/credential_authority_api_key_service.go # Credential-authority adapter
├── internal/aidoor/         # Public AI keys, admission, private Gateway calls and receipt recovery
├── limits_service.go        # Cost-based credit limits per tier / app
├── internal/commerce/       # Usage rules/reservations; main.go supplies runtime policy
├── handlers/account/        # Generated AccountService Connect transport plus commerce reader
└── *_test.go                # Per-domain tests (currently colocated in `package main`)

cli/
├── main.go                  # Operator CLI entrypoint
├── app.go                   # Command wiring
├── domains/                 # Per-domain CLI commands (mirrors API domains)
└── internal/                # Shared CLI helpers (auth, config)

api/internal/
├── administration/          # Admin accounts, sessions, remote profiles + schema
├── commerce/                # Plans/catalog, Stripe, subscriptions, credits, usage/reservations + schema
├── delivery/                # Entitled download catalog/storage + schema
├── experimentation/         # Variant-selection policy, independent of config decoding
├── intelligence/            # AI-provider orchestration, role policy, streaming, and credit-accounted inference
├── metrics/                 # Analytics event persistence + schema
├── content/                 # Landing configuration/fallback, assets, feedback, waitlist, SEO + schema
├── schema/                  # Thin ordered schema registry (no business rules)
└── testutil/                # Test-only shared helpers; forbidden in production imports
```

#### Domain map

The HTTP API exposes ~8 logical domains, registered from `api/routes.go`:

| Domain | Routes | Currently grouped via |
|--------|--------|------------------------|
| `landing` | `LandingConfigService.GetLandingConfig`, `/api/v1/plans`, `VariantSpaceService`, `/api/v1/customize` | `registerLandingRoutes` |
| `billing` | `LandingPagePaymentsService`, `BundleAdminService`, `CouponAdminService`, `StripeSettingsService`, Stripe webhook, Stripe import, credits + remaining commerce-admin endpoints | `registerBillingRoutes`, `registerCommerceAdminRoutes`, `registerCreditsRoutes` |
| `downloads` | `/api/v1/downloads`, `/api/v1/admin/download-*`, content + branding + variant + update endpoints | `registerCommerceAdminRoutes`, `registerContentRoutes`, `registerVariantRoutes`, `registerUpdateRoutes` |
| `ai` | `/api/v1/ai/*` | `registerAIRoutes` |
| `metrics` | `/api/v1/metrics/*`, `FeedbackService`, `/api/v1/waitlist`, `/api/v1/admin/waitlist*` | `registerMetricsRoutes`, `registerFeedbackRoutes`, `registerWaitlistRoutes` |
| `admin` | `AdminAuthService`/`AdminResetService` Connect procedures, `/api/v1/admin/profile`, `/api/v1/admin/users*`, `/api/v1/admin/docs/*` | `registerAdminCoreRoutes`, `registerAdminUserRoutes`, `registerDocsRoutes` |
| `remote-profile` | `/api/v1/admin/remote-profiles*`, `/api/v1/admin/remote-profile-sessions*` | `registerRemoteProfileRoutes` |
| `user-auth` | `/api/v1/auth/*`, `/api/v1/me/*`, `/api/v1/entitlements` | `registerAuthRoutes`, `registerAccountRoutes` |
| `health` (cross-cutting) | `/health`, `/api/v1/health`, `/api/v1/deploy-readiness` | `registerHealthRoutes`, `registerDeployReadinessRoute` |

> **Migration state.** Runtime schema ownership has moved into domain packages.
> Proto-owned public pricing, payments, Stripe settings, landing configuration,
> branding, SEO, Variant Space, feedback, measures, and the admin bundle and coupon
> paths are now generated Connect procedures consumed by typed UI or CLI
> clients. Remaining REST paths are migration work unless they are a webhook,
> upload, third-party-shaped callback, or operational probe. Services and
> handlers remain partially colocated in `package main`; each move must preserve
> behavior and land with its tests. `main.go` is restricted to configuration,
> database wiring, schema registration, service composition, route registration,
> and process start.

> **Stable proto vocabulary.** The legacy `billing`, `download`, and `variant`
> proto folders remain wire-compatible public contracts. Their semantic owners
> are `commerce`, `delivery`, and `experimentation`, respectively, declared in
> `.vrooli/proto-domain-aliases.json` and enforced by Proto Health. This is a
> domain-ownership mapping, not a package rename; untyped `administration` and
> `deployment` handlers deliberately remain visible as migration debt.

### Target capability ownership

| Capability | Primary archetype | API owner | UI/CLI owner |
|---|---|---|---|
| Admin and remote profiles | CRUD + integration | `administration` | admin portal / `cli/domains/remoteprofiles` |
| Plans, subscriptions, Stripe, coupons | Temporal workflow + integration | `commerce` | billing portal / `cli/domains/billing` |
| Credits, usage, reservations, provider keys | Policy + temporal workflow | `commerce` | admin usage views / `cli/domains/credits` |
| Downloads and release hosting | Blob + entitlement policy | `delivery` | downloads views / `cli/domains/downloads` |
| Landing configuration aggregation | Orchestration | `landing` aggregation over experimentation, commerce, and delivery | public landing / `cli/domains/variants` |
| Metrics, feedback, waitlist | Reporting + CRUD | `metrics` and `content` | analytics/admin portal |
| End-user authentication | Temporal security workflow | `administration` and `commerce` | user-auth surface / `cli/domains/auth` |
| metered inference | Integration + credit orchestration | `intelligence` with commerce credit policy | API surface / `cli/domains/ai` |

### Responsibility Layers

```
+------------------------------------------------------------------+
|                        PRESENTATION LAYER                         |
|  Handlers: Parse requests, validate input, serialize responses    |
|  Location: api/*_handlers.go                                      |
+------------------------------------------------------------------+
                               |
                               v
+------------------------------------------------------------------+
|                          DOMAIN LAYER                             |
|  Services: Business rules, validation, orchestration              |
|  Location: api/*_service.go                                       |
+------------------------------------------------------------------+
                               |
                               v
+------------------------------------------------------------------+
|                      INFRASTRUCTURE LAYER                         |
|  Database: SQL queries, Stripe API calls                          |
|  Location: Within services (no separate repository layer)         |
+------------------------------------------------------------------+
```

---

## Data Architecture

### File-based Configuration (Source of Truth)

- `.vrooli/plans.json` — bundle + pricing catalog (PlanStore). Writes are atomic; Stripe imports batch updates via `PlanService`.
- Plan updates and Stripe imports enforce bundle↔Stripe product alignment to prevent cross-product contamination, plus tier invariants (free plans are $0; credits/donations are one-time).
- `config/variants/*.json` — landing variants + sections (ConfigStore)
- `config/branding.json` — public branding for the landing UI
- `.vrooli/fallback/fallback.json` — baked fallback variant payload

### Database Schema (Runtime State)

The database stores runtime state (sessions, subscriptions, metrics) rather than configuration:

- `admin_users`, `admin_sessions` — admin auth/session state (includes connector-attributed remote-profile sessions via user-agent metadata)
- `metrics_events` — analytics events
- `checkout_sessions` — Stripe checkout tracking
- `subscriptions`, `subscription_schedules` — subscription lifecycle cache
- `subscription_tier_limits` — per-tier usage limits
- `business_account_credit_lifecycle` — account credit reservation and settlement state for authorized apps
- Download tables (apps/artifacts/storage) for gated assets

The commerce schema declares the hosted credit lifecycle columns and their
defaults. Runtime startup locks the target PostgreSQL schema and reconciles
missing additive columns from that declaration. Existing settlement values
stay in place.

> **Note:** Legacy `bundle_products`/`bundle_prices` tables may still exist for migrations, but pricing is now sourced from `.vrooli/plans.json`.

### Data Flow Patterns

**Variant Selection:**
```
URL param → localStorage → API weight-based → Store in localStorage
     |            |              |
     v            v              v
   Force      Sticky         Random
  variant    returning      selection
```

**Content Loading:**
```
API Request → ConfigStore (JSON) → JSON assembly → Cache headers → Response
                  |
                  v
              Fallback (if config unavailable)
              .vrooli/fallback/fallback.json
```

**Event Tracking:**
```
User action → Frontend SDK → POST /metrics/track → Database INSERT
                   |
                   +→ Include variant_id for A/B attribution
```

---

## Request Flow

### Public Landing Page Load

```
┌─────────┐    ┌─────────┐    ┌─────────┐    ┌──────────┐
│ Browser │    │  Vite   │    │ Go API  │    │ Postgres │
└────┬────┘    └────┬────┘    └────┬────┘    └────┬─────┘
     │              │              │              │
     │ GET /        │              │              │
     │─────────────>│              │              │
     │              │              │              │
     │  index.html  │              │              │
     │<─────────────│              │              │
     │              │              │              │
     │ POST LandingConfigService.GetLandingConfig │
     │────────────────────────────>│              │
     │              │              │              │
     │              │              │ Read config  │
     │              │              │─────────────>│
     │              │              │              │
     │              │              │ variant,     │
     │              │              │ sections     │
     │              │              │<─────────────│
     │              │              │              │
     │  { variant, sections, ... } │              │
     │<────────────────────────────│              │
     │              │              │              │
     │ Render sections             │              │
     │              │              │              │
```

### Admin Section Update

```
┌─────────┐    ┌─────────┐    ┌─────────────────┐
│ Admin   │    │ Go API  │    │ Variant JSON    │
└────┬────┘    └────┬────┘    │ configuration   │
     │              │         └────────┬────────┘
     │ Connect VariantSectionService   │
     │ UpdateVariantSection            │
     │ + session cookie                │
     │─────────────>│                  │
     │              │                  │
     │              │ Verify admin     │
     │              │ session          │
     │              │                  │
     │              │ Find durable key │
     │              │ within variant   │
     │              │─────────────────>│
     │              │                  │
     │              │ Atomic JSON save │
     │              │<─────────────────│
     │              │                  │
     │ { updated section }             │
     │<─────────────│                  │
     │              │                  │
```

Landing sections are configuration entities, not database rows. Their durable
keys are scoped to a variant and are the only identifiers accepted by section
editing operations; the legacy numeric `/sections/{id}` REST routes do not
exist.

### Stripe Checkout Flow

```
┌─────────┐    ┌─────────┐    ┌─────────┐    ┌─────────┐
│ Browser │    │ Go API  │    │ Stripe  │    │Postgres │
└────┬────┘    └────┬────┘    └────┬────┘    └────┬────┘
     │              │              │              │
     │ POST /checkout/create       │              │
     │─────────────>│              │              │
     │              │              │              │
     │              │ Create       │              │
     │              │ session      │              │
     │              │─────────────>│              │
     │              │              │              │
     │              │ session_url  │              │
     │              │<─────────────│              │
     │              │              │              │
     │ { url }      │              │              │
     │<─────────────│              │              │
     │              │              │              │
     │ Redirect to Stripe          │              │
     │────────────────────────────>│              │
     │              │              │              │
     │   ... payment ...           │              │
     │              │              │              │
     │              │ Webhook      │              │
     │              │<─────────────│              │
     │              │              │              │
     │              │ INSERT subscription         │
     │              │────────────────────────────>│
     │              │              │              │
```

---

## Deployment Topology

### Local Development

```
┌─────────────────────────────────────────────────────┐
│                    DEVELOPER MACHINE                 │
├─────────────────────────────────────────────────────┤
│                                                     │
│  ┌─────────────┐    ┌─────────────┐                │
│  │ Vite Dev    │    │ Go API      │                │
│  │ :3000       │───>│ :8080       │                │
│  │ (HMR)       │    │             │                │
│  └─────────────┘    └──────┬──────┘                │
│                            │                        │
│                            v                        │
│                    ┌─────────────┐                 │
│                    │ PostgreSQL  │                 │
│                    │ :5432       │                 │
│                    └─────────────┘                 │
│                                                     │
└─────────────────────────────────────────────────────┘
```

### Production (Single Server)

```
┌─────────────────────────────────────────────────────┐
│                    PRODUCTION SERVER                 │
├─────────────────────────────────────────────────────┤
│                                                     │
│         ┌─────────────────────────┐                │
│         │  nginx / Cloudflare     │                │
│         │  (SSL termination)      │                │
│         └───────────┬─────────────┘                │
│                     │                               │
│     ┌───────────────┴───────────────┐              │
│     │                               │              │
│     v                               v              │
│  ┌─────────────┐           ┌─────────────┐        │
│  │ Static      │           │ Go API      │        │
│  │ Assets      │           │ :3000       │        │
│  │ (built UI)  │           │             │        │
│  └─────────────┘           └──────┬──────┘        │
│                                   │                │
│                                   v                │
│                           ┌─────────────┐         │
│                           │ PostgreSQL  │         │
│                           │ :5432       │         │
│                           └─────────────┘         │
│                                                    │
└─────────────────────────────────────────────────────┘
```

### Production (Vrooli Managed)

```
┌────────────────────────────────────────────────────────────────┐
│                         VROOLI SERVER                           │
├────────────────────────────────────────────────────────────────┤
│                                                                │
│  ┌──────────────────┐                                          │
│  │ Cloudflare       │                                          │
│  │ Tunnel           │<─── Internet traffic                     │
│  └────────┬─────────┘                                          │
│           │                                                    │
│           v                                                    │
│  ┌──────────────────┐    ┌──────────────────┐                 │
│  │ app-monitor      │───>│ Your Landing     │                 │
│  │ (routing)        │    │ Page Scenario    │                 │
│  └──────────────────┘    └────────┬─────────┘                 │
│                                   │                            │
│                                   v                            │
│  ┌──────────────────────────────────────────────────────────┐ │
│  │                    SHARED RESOURCES                       │ │
│  │  ┌────────────┐  ┌────────────┐  ┌────────────┐         │ │
│  │  │ PostgreSQL │  │ Redis      │  │ Ollama     │         │ │
│  │  │            │  │ (optional) │  │ (optional) │         │ │
│  │  └────────────┘  └────────────┘  └────────────┘         │ │
│  └──────────────────────────────────────────────────────────┘ │
│                                                                │
└────────────────────────────────────────────────────────────────┘
```

---

## Technology Decisions

### Why React + Vite?

| Consideration | Decision |
|---------------|----------|
| **Build speed** | Vite's esbuild is 10-100x faster than webpack |
| **HMR** | Sub-second updates during development |
| **Ecosystem** | Largest component ecosystem |
| **Type safety** | TypeScript-first with excellent tooling |

### Why Go + Gin?

| Consideration | Decision |
|---------------|----------|
| **Performance** | High throughput for metrics ingestion |
| **Deployment** | Single binary, easy containerization |
| **Type safety** | Compile-time checks reduce payment bugs |
| **Concurrency** | Goroutines for parallel Stripe/DB calls |

### Why PostgreSQL?

| Consideration | Decision |
|---------------|----------|
| **JSONB** | Flexible section content without migrations |
| **Reliability** | Battle-tested for financial data |
| **Shared resource** | Vrooli's default database |
| **Features** | CTEs, window functions for analytics |

### Why No ORM?

| Consideration | Decision |
|---------------|----------|
| **Performance** | Direct SQL avoids N+1 queries |
| **Transparency** | Queries are explicit and auditable |
| **Flexibility** | PostgreSQL-specific features easily used |
| **Trade-off** | More boilerplate, but fewer surprises |

### Why localStorage for Variants?

| Consideration | Decision |
|---------------|----------|
| **Simplicity** | No server-side session management |
| **Privacy** | Works without authentication |
| **Persistence** | Survives page refreshes |
| **Trade-off** | Doesn't sync across devices |

---

## Security Architecture

```
                              ┌─────────────────┐
                              │   Public Web    │
                              └────────┬────────┘
                                       │
                    ┌──────────────────┴──────────────────┐
                    │                                     │
                    v                                     v
           ┌───────────────┐                    ┌───────────────┐
           │ Public Routes │                    │ Admin Routes  │
           │ No auth       │                    │ Session auth  │
           └───────────────┘                    └───────┬───────┘
                    │                                   │
                    │                           ┌───────┴───────┐
                    │                           │ Auth          │
                    │                           │ Middleware    │
                    │                           │ - Cookie      │
                    │                           │ - bcrypt      │
                    │                           └───────┬───────┘
                    │                                   │
                    └──────────────────┬────────────────┘
                                       │
                                       v
                              ┌─────────────────┐
                              │ Stripe Webhook  │
                              │ Signature       │
                              │ Verification    │
                              └─────────────────┘
```

### Security Measures

| Layer | Measure |
|-------|---------|
| **Authentication** | bcrypt password hashing, session cookies |
| **Authorization** | Admin-only routes behind middleware |
| **Webhooks** | Stripe signature verification |
| **Inputs** | JSON schema validation, SQL parameterization |
| **Secrets** | Environment variables, never in code |
| **CORS** | Configured for production domains |

---

## Scaling Considerations

### Bottleneck Analysis

| Component | Bottleneck | Mitigation |
|-----------|------------|------------|
| **API** | CPU (Go handles well) | Horizontal scaling |
| **Database** | Connection limits | Connection pooling |
| **Metrics** | Write volume | Batch inserts, Redis buffer |
| **Static assets** | Bandwidth | CDN (Cloudflare) |

### Future Scaling Path

1. **Redis caching** - Session and subscription verification
2. **Read replicas** - Analytics queries off primary
3. **Message queue** - Async metric processing
4. **CDN** - Static asset distribution

---

## Zone Map

The API is in an incremental migration: legacy root files remain the composition
edge, while new work follows this zone map. Domain packages must remain
transport-free; `handlers/` translates HTTP and receives generic response
behavior from the root.

| Directory | Zone | May Import | Enforcement |
|---|---|---|---|
| `api/handlers/metrics/` | transport edge | `internal/metrics`, standard library | `internal/testutil/no_prod_import_test.go` and handler tests |
| `api/handlers/delivery/` | transport edge | `internal/delivery`, standard library | handler tests plus database-backed route-composition tests |
| `api/handlers/experimentation/` | transport edge | `internal/experimentation`, `internal/content`, generated proto, standard library | handler and Connect tests |
| `api/internal/administration/` | domain and persistence | standard library, database driver as needed | production-import test |
| `api/internal/clock/` | cross-cutting substrate | standard library | seam-registry test |
| `api/internal/content/` | domain and persistence | standard library, database driver as needed | production-import test |
| `api/internal/commerce/` | domain and persistence | standard library, database driver as needed | production-import test |
| `api/internal/delivery/` | domain and persistence | standard library, database driver as needed | production-import test |
| `api/internal/experimentation/` | variant-selection policy | standard library | focused decision tests |
| `api/internal/intelligence/` | provider error semantics | standard library | focused error tests |
| `api/internal/landing/` | aggregation/orchestration domain | `internal/commerce`, `internal/delivery`, `internal/experimentation`, standard library | landing configuration and fallback tests; declared `aggregation` in `DOMAINS.md` |
| `api/internal/metrics/` | domain and persistence | `internal/clock`, standard library, database driver as needed | production-import and seam-registry tests |
| `api/internal/schema/` | schema registry substrate | domain schema packages and standard library | schema registry tests |
| `api/internal/testutil/` | test-only substrate | standard library | production imports are forbidden |
| `api/templates/` | embedded API templates | standard library | compile/test coverage |

### Boundary Maturity

| Zone | Level | Evidence | Remaining Drift |
|---|---|---|---|
| API transport/domain | 2 | Metrics and download-storage handlers live under `handlers/`; their domain logic is transport-free. | Most legacy handlers and catalog-promotion behavior remain in the root `main` package. |
| API substrate | 2 | Schema registry, clock, and test utility packages have named responsibilities. | Generic HTTP response and server composition seams are still root-owned. |
| UI | 3 | Surface-aligned routes, providers, and typed clients are documented and tested. | Keep consolidating legacy shared utility imports as files move. |
| CLI | 2 | Per-domain CLI packages and a manifest exist. | Continue migrating legacy command wiring to typed command contracts. |

## See Also

- [Core Concepts](CONCEPTS.md) - A/B testing, data flow
- [Seams & Testability](../internal/SEAMS.md) - Code organization
- [Configuration Guide](../guides/CONFIGURATION_GUIDE.md) - All config files
- [Deployment Guide](../guides/DEPLOYMENT.md) - Production setup
