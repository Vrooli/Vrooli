import { useQuery } from "@tanstack/react-query";
import type { CloudDeploymentOption } from "../lib/api";
import { request } from "./shops";
import type { WebsiteStatus } from "./websiteStatus";

type Receipt = {
  commit?: string;
  observed_at: string;
  target_id: string;
  bundle_sha256: string;
};

// This chooses which history to read, never a destination for a write.
// Require an explicit server choice for undated or tied deployments.
export function historyServer(rows: CloudDeploymentOption[]) {
  if (rows.length <= 1) return rows[0];
  const dated = rows
    .filter((row) => Number.isFinite(Date.parse(row.last_deployed_at || "")))
    .sort(
      (a, b) =>
        Date.parse(b.last_deployed_at || "") -
        Date.parse(a.last_deployed_at || ""),
    );
  if (
    !dated[0] ||
    Date.parse(dated[0].last_deployed_at || "") ===
      Date.parse(dated[1]?.last_deployed_at || "")
  )
    return;
  return dated[0];
}

export function recordedDeployment(server?: CloudDeploymentOption) {
  const when = Date.parse(server?.last_deployed_at || "");
  if (!Number.isFinite(when)) return;
  return "Cloud record · " + new Date(when).toLocaleString();
}

const commitID = /^[0-9a-f]{40}$/;
const digest = /^[0-9a-f]{64}$/;

export function buildComparison(status?: WebsiteStatus) {
  if (
    !status?.build ||
    !status.local_build ||
    !digest.test(status.build) ||
    !digest.test(status.local_build)
  )
    return;
  return status.build === status.local_build
    ? "Public and local builds match"
    : "Public and local builds differ";
}

export function useWebsiteRelease(
  domain: string,
  server: CloudDeploymentOption | undefined,
) {
  return useQuery({
    queryKey: [
      "website-release",
      domain,
      server?.environment,
      server?.deployment_id,
      server?.target_id,
      server?.last_deployed_at,
    ],
    enabled: !!server,
    retry: false,
    staleTime: 30000,
    queryFn: async () => {
      if (!server) throw new Error("Choose a server.");
      const params = new URLSearchParams({
        domain,
        deployment: server.deployment_id,
      });
      if (server.environment === "staging")
        params.set("environment", "staging");
      const [receipt, latest] = await Promise.all([
        request<Receipt>("website/release?" + params.toString()),
        request<{ commit: string }>("shops/source").catch(() => undefined),
      ]);
      const date = new Date(receipt.observed_at);
      if (
        receipt.target_id !== server.target_id ||
        !digest.test(receipt.bundle_sha256) ||
        !Number.isFinite(date.valueOf()) ||
        (receipt.commit !== undefined && !commitID.test(receipt.commit))
      )
        throw new Error("Deployment evidence does not match this server.");
      const commit = receipt.commit;
      const head =
        latest && commitID.test(latest.commit) ? latest.commit : undefined;
      return {
        matches: commit && head ? commit === head : undefined,
        label:
          commit && head
            ? "Last deployment " +
              commit.slice(0, 7) +
              " · Latest commit " +
              head.slice(0, 7)
            : commit
              ? "Last deployment " +
                commit.slice(0, 7) +
                " · Local commit unavailable"
              : "Signed deployment · Source unverified",
        details:
          "Bundle " +
          receipt.bundle_sha256.slice(0, 7) +
          " · " +
          date.toLocaleString(),
      };
    },
  });
}
