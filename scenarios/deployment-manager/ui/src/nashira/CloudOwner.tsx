import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight } from "lucide-react";
import { buildApiUrl } from "@vrooli/api-base";
import { scenarioApiBase } from "../api/transport";

type Owner =
  | "compute-manager"
  | "scenario-to-cloud"
  | "scenario-to-desktop"
  | "tunnel-manager";
const names = {
  "tunnel-manager": "Tunnel Manager",
  "compute-manager": "Compute Manager",
  "scenario-to-cloud": "Scenario to Cloud",
  "scenario-to-desktop": "Scenario to Desktop",
};

async function discoverOwner(owner: Owner) {
  const response = await fetch(
    buildApiUrl("/embedded/" + owner + "/external-url", {
      baseUrl: scenarioApiBase,
    }),
    { cache: "no-store", signal: AbortSignal.timeout(10000) },
  );
  if (!response.ok) throw new Error("Owner unavailable");
  const result: unknown = await response.json();
  if (
    !result ||
    typeof result !== "object" ||
    !("scenario" in result) ||
    result.scenario !== owner ||
    !("url" in result) ||
    typeof result.url !== "string"
  )
    throw new Error("Unexpected destination");
  const url = new URL(result.url, window.location.origin);
  if (
    !["https:", "http:"].includes(url.protocol) ||
    url.username ||
    url.password
  )
    throw new Error("Invalid destination");
  url.search = "";
  url.hash = "";
  return url.href.replace(/\/$/, "");
}

// Compute Manager's computer view covers rentals, discovered servers and
// nodes. Lifecycle requests still use the bare rental ID from the receipt.
export function RentalLink({ instance }: { instance: string }) {
  return (
    <OwnerLink
      owner="compute-manager"
      path={"/computers/" + encodeURIComponent("rental:" + instance)}
      label="View server"
    />
  );
}

export function OwnerLink({
  owner,
  path,
  label,
  primary = false,
}: {
  owner: Owner;
  path: string;
  label: string;
  primary?: boolean;
}) {
  const query = useQuery({
    queryKey: ["owner-url", owner],
    queryFn: () => discoverOwner(owner),
    retry: false,
    staleTime: 60000,
  });
  if (query.error)
    return (
      <button
        type="button"
        className="b"
        onClick={() => void query.refetch()}
        disabled={query.isFetching}
      >
        Reconnect to {names[owner]}
      </button>
    );
  if (!query.data) return <span role="status">Finding {names[owner]}…</span>;
  return (
    <a
      className={"b" + (primary ? " pri" : "")}
      href={query.data + path}
      target="_blank"
      rel="noopener noreferrer"
    >
      {label}
      <ArrowUpRight aria-hidden size={17} />
      <span className="sr"> in {names[owner]} in a new tab</span>
    </a>
  );
}
