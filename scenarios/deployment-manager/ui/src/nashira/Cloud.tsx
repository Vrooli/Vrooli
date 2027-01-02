import { useEffect } from "react";
import { skipToken, useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { ArrowLeft, ChevronRight, RefreshCw } from "lucide-react";
import { operatorApi } from "../api/operator";
import { listCloudDeployments, type DeploymentProfile, type ReleaseOperation } from "../lib/api";
import { Retry, Waiting } from "./feedback";
import { CloudActivity } from "./CloudActivity";
import { retiredTarget } from "./retirement";
import { CloudPrepare } from "./CloudPrepare";
import { OwnerLink } from "./CloudOwner";
import "./cloud.css";

function Skyline() {
  return (
    <svg className="cc-sky" viewBox="0 0 344 144" fill="none" aria-hidden>
      <circle cx="269" cy="57" r="36" fill="#ff8155" />
      <g className="cc-cloud" fill="#fff7df">
        <path d="M30 65a19 19 0 0 1 24-18 29 29 0 0 1 56-1 18 18 0 0 1 23 19Z" />
        <path d="M232 78a16 16 0 0 1 22-15 23 23 0 0 1 44 1 15 15 0 0 1 20 14Z" />
      </g>
      <path d="M0 145Q92 61 184 111Q265 65 358 116V145Z" fill="#535fd0" />
      <g stroke="#131a54" strokeWidth="3" strokeLinejoin="round">
        <path d="M176 79V31M164 79l12-48 12 48" strokeWidth="4" />
        <path
          d="M152 33q0-12 9-19M200 33q0-12-9-19M159 33q0-7 6-13M193 33q0-7-6-13"
          className="cc-wave"
          strokeLinecap="round"
        />
        <circle cx="176" cy="31" r="6" fill="#ff7352" />
        <path fill="#f76f46" d="M214 70l26 11v65h-26Z" />
        {[0, 1, 2].map((i) => (
          <g key={i} transform={"translate(0," + String(i * 24) + ")"}>
            <rect
              x="113"
              y="69"
              width="105"
              height="27"
              rx="6"
              fill="#fff1bd"
            />
            <path strokeLinecap="round" d="M128 82h36m26 0h3" />
            <circle
              cx="204"
              cy="82"
              r="4"
              fill="#49c491"
              className="cc-light"
            />
          </g>
        ))}
        <path d="M0 145q57-48 134 0M184 145q108-62 186-10v16Z" fill="#131a54" />
      </g>
    </svg>
  );
}

export function Cloud({
  profile,
  back,
}: {
  profile: DeploymentProfile;
  back: () => void;
}) {
  const [params, navigate] = useSearchParams();
  const fixed = profile.id === "web-console/staging";
  const environment = fixed
    ? "staging"
    : params.get("environment") ||
      (profile.scenario === "landing-page-business-suite"
        ? "production"
        : "staging");
  const selected = params.get("deployment");
  const pinned = params.get("operation_id");
  const inventory = useQuery({
    queryKey: ["cloud-deployments", profile.scenario],
    queryFn: () => listCloudDeployments(profile.scenario),
    retry: false,
    refetchOnWindowFocus: "always",
  });
  const operations = useInfiniteQuery({
    queryKey: ["cloud-operations", profile.id],
    queryFn: ({ pageParam, signal }) =>
      operatorApi.operationIndex(profile.id, pageParam, signal),
    initialPageParam: "",
    getNextPageParam: (page, _, _last, previous) =>
      page.nextPageToken && !previous.includes(page.nextPageToken)
        ? page.nextPageToken
        : undefined,
    retry: false,
    refetchOnWindowFocus: "always",
  });
  const ids = operations.data?.pages.flatMap((page) => page.operationIds) ?? [];
  const invalid =
    inventory.data &&
    (inventory.data.scenario_id !== profile.scenario ||
      !Array.isArray(inventory.data.deployments) ||
      new Set(inventory.data.deployments.map((d) => d.deployment_id)).size !==
        inventory.data.deployments.length ||
      inventory.data.deployments.some(
        (d) =>
          d.scenario_id !== profile.scenario ||
          !d.target_id ||
          !d.deployment_id ||
          !d.environment,
      ));
  const rows = invalid ? [] : (inventory.data?.deployments ?? []);
  const environments = fixed
    ? ["staging"]
    : [
        ...new Set([
          "staging",
          "production",
          ...rows.map((r) => r.environment.toLowerCase()),
        ]),
      ];
  const options = rows.filter(
    (d) => d.environment.toLowerCase() === environment,
  );
  const target = selected
    ? options.find((d) => d.deployment_id === selected)
    : options.length === 1
      ? options[0]
      : undefined;
  // A later update can push the originating purchase off every loaded page.
  const order = fixed ? inventory.data?.staging_order_id : undefined;
  const operation = pinned || ids[0] || order;
  const orderRetired = !!order && inventory.data?.staging_order_retired === true;
  // Observe the same activity read. A pending row can outlive its server.
  const activity = useQuery<ReleaseOperation>({
    queryKey: ["cloud-operation", profile.id, operation],
    queryFn: skipToken,
  });
  function choose(env: string, id?: string, pinnedId?: string) {
    navigate({
      page: "cloud",
      app: profile.scenario,
      profile: profile.id,
      environment: env,
      ...(id ? { deployment: id } : {}),
      ...(pinnedId ? { operation_id: pinnedId } : {}),
    });
  }
  const refresh = () => {
    void inventory.refetch();
    void operations.refetch();
  };
  const stale =
    !!invalid ||
    !environments.includes(environment) ||
    !!(selected && !target) ||
    !!(
      fixed &&
      params.get("environment") &&
      params.get("environment") !== "staging"
    );
  // Once a server is shown, a background inventory refresh must not replace
  // it with a different server or turn an update into a new order. Never
  // supply a missing deployment binding on a prepared review link.
  useEffect(() => {
    if (
      selected ||
      !target ||
      stale ||
      !inventory.isSuccess ||
      params.has("cloud_revision") ||
      params.has("cloud_version")
    )
      return;
    const next = new URLSearchParams(params);
    next.set("deployment", target.deployment_id);
    navigate(next, { replace: true });
  }, [inventory.isSuccess, navigate, params, selected, stale, target]);

  return (
    <section className="pg cc">
      <button className="back" onClick={back}>
        <ArrowLeft size={20} />
        Deployment options
      </button>
      <header className="cc-header">
        <div>
          <span>{profile.name}</span>
          <h1>Cloud deployment</h1>
        </div>
        <Skyline />
      </header>
      <div className="cc-columns">
        <section className="cc-destination">
          <div className="cc-row">
            <div className="cc-tabs" role="group" aria-label="Environment">
              {environments.map((env) => (
                <button
                  key={env}
                  aria-pressed={environment === env}
                  onClick={() => choose(env)}
                >
                  {env.charAt(0).toUpperCase() + env.slice(1)}
                </button>
              ))}
            </div>
            <button
              type="button"
              className="b txt"
              onClick={refresh}
              disabled={inventory.isFetching || operations.isFetching}
            >
              <RefreshCw size={16} />
              Refresh
            </button>
          </div>
          {inventory.isPending ? (
            <Waiting>Looking for deployments…</Waiting>
          ) : inventory.error ? (
            <Retry
              title="Couldn’t check existing deployments"
              error={inventory.error}
              retry={refresh}
            />
          ) : stale ? (
            <>
              <p role="alert">
                This selection no longer matches the app’s cloud inventory.
                Check the environment and target before continuing.
              </p>
              <button
                className="b"
                onClick={() => choose(environments[0] || "staging")}
              >
                Show available targets
              </button>
            </>
          ) : (
            <>
              {target ? (
                <div className="cc-stack">
                  <h2>
                    {target.domain || target.name || target.deployment_id}
                  </h2>
                  <p>
                    {target.retired_by_operation_id ? "Retired" : target.status} · {target.environment}
                    {target.last_deployed_at
                      ? " · Last deployed " +
                        new Date(target.last_deployed_at).toLocaleString()
                      : ""}
                  </p>
                  <div className="cc-actions">
                    <OwnerLink
                      owner="scenario-to-cloud"
                      path={
                        "/#deployments/" +
                        encodeURIComponent(target.deployment_id)
                      }
                      label="Inspect deployment"
                    />
                    {options.length > 1 && (
                      <button className="b" onClick={() => choose(environment)}>
                        Change server
                      </button>
                    )}
                  </div>
                  <details>
                    <summary>Target details</summary>
                    <p>
                      Deployment <code>{target.deployment_id}</code>
                    </p>
                    <p>
                      Target <code>{target.target_id}</code>
                    </p>
                  </details>
                  {target.retired_by_operation_id || (!order && retiredTarget(activity.data, target)) ? (
                    <p>This server has been retired. Check Release activity before ordering a replacement.</p>
                  ) : <CloudPrepare
                    key={target.deployment_id + target.target_id}
                    profile={profile}
                    target={target}
                    environment={environment}
                  />}
                </div>
              ) : options.length > 1 ? (
                <>
                  <h2>Choose a deployment</h2>
                  {options.map((d) => (
                    <button
                      className="cc-picker"
                      key={d.deployment_id}
                      onClick={() => choose(environment, d.deployment_id)}
                    >
                      <span>
                        <b>{d.domain || d.name || d.deployment_id}</b>
                        <small>
                          {d.target_id} · {d.retired_by_operation_id ? "Retired" : d.status}
                        </small>
                      </span>
                      <ChevronRight size={20} />
                    </button>
                  ))}
                </>
              ) : (
                <div className="cc-stack">
                  <h2>
                    {fixed
                      ? "Set up staging.vrooli.com"
                      : "Connect a " + environment + " server"}
                  </h2>
                  <p>
                    {fixed
                      ? "Connect Hetzner in Compute Manager and verify Cloudflare DNS access in Tunnel Manager. Review the build and price limit before ordering."
                      : "No " +
                        environment +
                        " deployment is registered for this app. Start with an existing server or choose a provider in Compute Manager."}
                  </p>
                  <div className="cc-actions">
                    <OwnerLink
                      primary={!fixed}
                      owner="compute-manager"
                      path="/accounts"
                      label="Connect a provider"
                    />
                    {fixed ? (
                      <OwnerLink
                        owner="tunnel-manager"
                        path="/settings"
                        label="Check DNS access"
                      />
                    ) : (
                      <OwnerLink
                        owner="compute-manager"
                        path="/get-more"
                        label="Choose a server"
                      />
                    )}
                  </div>
                  {fixed ? (
                    ids.length ||
                    operations.isError ||
                    operations.isPending ||
                    operation ? (
                      <p>
                        Check Release activity for the saved order and available next steps.
                      </p>
                    ) : (
                      <CloudPrepare
                        key={environment}
                        profile={profile}
                        environment={environment}
                      />
                    )
                  ) : (
                    <>
                      <h3>Already have a server?</h3>
                      <p>
                        Open Scenario to Cloud, select{" "}
                        <strong>{profile.scenario}</strong>, then choose your
                        enrolled machine and {environment} domain. Review the
                        first deployment there. Return here to check its status
                        and prepare updates.
                      </p>
                      <div>
                        <OwnerLink
                          owner="scenario-to-cloud"
                          path="/#wizard"
                          label="Set up the first deployment"
                        />
                      </div>
                    </>
                  )}
                </div>
              )}
            </>
          )}
        </section>
        <aside className={"cc-activity" + (pinned ? " cc-pinned" : "")}>
          <h2>Release activity</h2>
          {operations.isPending && (
            <Waiting>Checking saved operations…</Waiting>
          )}
          {operations.error && (
            <Retry
              title="Couldn’t load activity"
              error={operations.error}
              retry={() => void operations.refetch()}
            />
          )}
          {!operation && operations.data && !operations.error && (
            <p>
              No releases have started for this profile. Progress, health checks
              and recovery will appear here.
            </p>
          )}
          {order && order !== operation && (
            <button className="b" onClick={() => choose(environment, target?.deployment_id, order)}>
              {orderRetired ? "View retirement receipt" : "View staging order"}
            </button>
          )}
          {operation && (
            <CloudActivity
              key={operation}
              id={operation}
              replacement={
                fixed && operations.isSuccess && (operation === (order || ids[0]) || orderRetired) &&
                <CloudPrepare profile={profile} environment={environment} />
              }
              latestOrderRetired={order ? orderRetired : undefined}
              profileId={profile.id}
              scenario={profile.scenario}
              environment={environment}
              selected={target}
              inventory={
                inventory.isSuccess
                  ? rows.filter((d) =>
                      environments.includes(d.environment.toLowerCase()),
                    )
                  : []
              }
              ready={inventory.isSuccess && !stale}
              checking={inventory.isFetching}
              select={(d) =>
                choose(d.environment.toLowerCase(), d.deployment_id, operation)
              }
            />
          )}
          {(ids.length > 1 || pinned || operations.hasNextPage) && (
            <details>
              <summary>Other operations</summary>
              {ids
                .filter((id) => id !== operation)
                .map((id) => (
                  <button
                    className="cc-picker"
                    key={id}
                    onClick={() => {
                      const next = new URLSearchParams(params);
                      next.set("operation_id", id);
                      navigate(next);
                    }}
                  >
                    <code>{id}</code>
                    <ChevronRight size={17} />
                  </button>
                ))}
              {operations.hasNextPage && (
                <button
                  className="b"
                  disabled={operations.isFetching}
                  onClick={() => void operations.fetchNextPage()}
                >
                  Load earlier operations
                </button>
              )}
              {pinned && (
                <button
                  className="b"
                  onClick={() => {
                    const next = new URLSearchParams(params);
                    next.delete("operation_id");
                    navigate(next);
                  }}
                >
                  Follow latest
                </button>
              )}
            </details>
          )}
          <div className="cc-actions">
            <OwnerLink
              owner="compute-manager"
              path="/costs"
              label="Server costs"
            />
          </div>
        </aside>
      </div>
    </section>
  );
}
