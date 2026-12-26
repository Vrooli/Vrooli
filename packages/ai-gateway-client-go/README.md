# AI Gateway client

This package owns the common AI Gateway `RoutingService` URL normalization and
typed client factory step. `ResolveBaseURL` resolves one base URL and normalizes
surrounding whitespace and trailing slashes. `NewClient` binds the caller's
HTTP transport to its generated client constructor. The package owns no role,
request, privacy, retry, or response-mapping policy; those remain at each
scenario adapter.

The caller resolves once and constructs one client. This package never retries
a route call. In particular, `ExecuteRoute` request IDs are correlation values,
not idempotency keys, and a media adapter keeps its single Submit and Wait
receipt flow.
