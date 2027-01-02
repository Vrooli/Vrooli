import type { LinkDestination } from "../lib/consoleLinks";
import { authenticatedRestRequest } from "./client";

export async function getLinkDestinations(
  signal: AbortSignal,
): Promise<LinkDestination[]> {
  const response = await authenticatedRestRequest(
    "/api/v1/link-destinations",
    { signal },
    "Could not load link destinations",
  );
  const data = (await response.json()) as { destinations?: LinkDestination[] };
  return Array.isArray(data.destinations) ? data.destinations : [];
}
