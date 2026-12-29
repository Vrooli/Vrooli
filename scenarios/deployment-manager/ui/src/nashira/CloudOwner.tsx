import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight } from "lucide-react";
import { discoverOwner, type Owner } from "./ownerDiscovery";
const names = {
  "tunnel-manager": "Tunnel Manager",
  "compute-manager": "Compute Manager",
  "scenario-to-cloud": "Scenario to Cloud",
  "scenario-to-desktop": "Scenario to Desktop",
};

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
