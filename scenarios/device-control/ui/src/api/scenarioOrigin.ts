// Navigate only to a co-installed sibling. The service supplies its origin,
// and the caller supplies an application path. Never pass through user info,
// queries, secret fragments or a different host from discovery.
export function scenarioOrigin(origin: string | undefined, scenario: "compute-manager" | "web-console") {
  if (!origin) return;
  let peer: URL;
  try {
    peer = new URL(origin);
  } catch {
    return;
  }
  const { hostname, protocol } = window.location;
  // Discovery uses localhost for every loopback alias. Keep the same site
  // for Studio opened via its numeric loopback address.
  if (peer.hostname === "localhost" && hostname === "127.0.0.1") peer.hostname = hostname;
  if (
    peer.username ||
    peer.password ||
    peer.origin === window.location.origin ||
    peer.pathname !== "/" ||
    peer.search ||
    peer.hash ||
    peer.protocol !== protocol
  )
    return;
  if (
    protocol === "http:" &&
    ["localhost", "127.0.0.1"].includes(hostname) &&
    peer.hostname === hostname &&
    peer.port
  )
    return peer;
  const sibling = hostname.split(".");
  sibling[0] = scenario;
  if (protocol === "https:" && sibling.length >= 3 && !peer.port && peer.hostname === sibling.join("."))
    return peer;
}
