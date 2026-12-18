# MCP Registry projection

This package owns the shared parsing and safe display projection for public MCP
Registry pages used by API Library and its CLI. Callers retain their own network
policy, query intent, authentication boundaries, and install authority.

`ParsePage` accepts one already bounded upstream response and returns only
active, latest official records. It limits publisher text, removes control and
format characters, permits only HTTPS project links, validates identifiers and
timestamps, bounds opaque cursors, and labels every result `unreviewed`.
Registry status is metadata, not an endorsement or install decision. The package
does not fetch, install, launch, or probe servers.

The API Library proxies explicit browser searches through its fixed official
Registry endpoint. The standalone CLI makes a separate direct request because
it must remain useful without a running API Library service. Both use this
package for the same Registry response contract.
