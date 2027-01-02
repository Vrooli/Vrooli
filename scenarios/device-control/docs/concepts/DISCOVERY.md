# LAN discovery

Device Control browses the local network with multicast DNS service discovery
(DNS-SD). The browse is read-only and is implemented by the shared
`packages/mdns-go` package; it does not publish records and does not invoke an
OS command or the host unicast resolver.

For each caller-supplied service type, the browser sends a PTR query to
`224.0.0.251:5353`. Every returned service instance is then resolved through
its SRV and TXT records, followed by A and AAAA address records for the SRV
target. A service instance therefore contains its instance name, service type,
host, addresses, port, and TXT key map.

The host's ordinary unicast resolver does not perform this multicast browse.
On the development host a unicast lookup of `_androidtvremote2._tcp.local`
returned zero records with `server misbehaving`, while an independent DNS-SD
browse at the same time returned the television, its port 6466, and its `bt`
TXT key.

The television transports browse these service types:

- `_androidtvremote2._tcp`
- `_androidtvremote._tcp`
- `_googlecast._tcp`

mDNS is link-local. It does not cross a subnet or VLAN boundary, so a guest
network or a separate access-point network requires a manually configured
endpoint rather than discovery.

```mermaid
sequenceDiagram
    participant C as Control host
    participant M as 224.0.0.251:5353
    participant D as Device
    C->>M: PTR _googlecast._tcp.local
    M->>D: multicast query
    D-->>M: PTR instance
    C->>M: SRV + TXT instance
    D-->>M: host, port, TXT identity keys
    C->>M: A + AAAA host
    D-->>M: reachable addresses
```

## Platform sockets and diagnostics

Linux, macOS and Windows each have an explicit multicast socket
implementation. Linux and macOS share UDP 5353 (`SO_REUSEADDR` plus
`SO_REUSEPORT` on macOS) so a browse can coexist with another DNS-SD daemon;
Windows uses address reuse and reports firewall/private-network permission
failures. A failed browse carries a machine-readable `Diagnostic`
(`code`, `reason`, `next_action`) from `mdns.Diagnose`; Device Control appends
the actionable hint to discovery errors and onboarding guidance:

| Platform | Common failure | Guided action |
|---|---|---|
| macOS | Local Network permission denied | System Settings > Privacy & Security > Local Network > enable Device Control |
| Windows | Firewall/private-network blocked | Windows Security > Firewall & network protection > allow Device Control on Private networks |
| Any | no running multicast interface or different subnet | join the device's Wi-Fi/LAN, or enter the device endpoint manually |
| Any | UDP 5353 listener conflict | stop the conflicting listener or allow address reuse; manual endpoint remains available |

Multicast remains best-effort and link-local; manual endpoint onboarding is
always retained.
