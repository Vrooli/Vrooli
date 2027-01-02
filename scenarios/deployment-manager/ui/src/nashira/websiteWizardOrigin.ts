import { landingApp } from "./websiteStatus";

export function websiteWizardPath(host: string, environment: string) {
  return (
    "/#wizard?" +
    new URLSearchParams({
      scenario: landingApp,
      domain: host,
      environment,
    }).toString()
  );
}

// The owner page must remain on its own origin. Never accept a proxy path,
// a same-origin page, or an arbitrary host as the credential entry surface.
export function cloudFrameOrigin(value: string, here: URL) {
  const target = new URL(value);
  if (
    target.origin === here.origin ||
    target.pathname !== "/" ||
    target.search ||
    target.hash ||
    target.username ||
    target.password
  )
    throw new Error("Invalid cloud setup origin");
  const loopback = (host: string) =>
    ["localhost", "127.0.0.1", "[::1]"].includes(host);
  const local =
    loopback(here.hostname) &&
    target.hostname === "localhost" &&
    !!target.port &&
    target.protocol === "http:" &&
    here.protocol === "http:";
  const parts = here.hostname.split(".");
  const tunnel =
    parts.length >= 3 &&
    here.protocol === "https:" &&
    target.origin === "https://scenario-to-cloud." + parts.slice(1).join(".");
  if (!local && !tunnel)
    throw new Error("Use the separate cloud window on this network.");
  return target.origin;
}
