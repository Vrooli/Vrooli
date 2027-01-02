import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { Cloud, KeyRound, RefreshCw } from "lucide-react";
import { openPreset } from "../api/profiles";
import { operatorApi } from "../api/operator";
import { type CloudDeploymentOption, listCloudDeployments } from "../lib/api";
import { CloudPrepare } from "./CloudPrepare";
import { OwnerLink } from "./CloudOwner";
import { failureAdvice, needsLinuxSigner } from "./failureAdvice";
import {
  inspectSite,
  landingApp,
  matchingServers,
  rememberSite,
} from "./websiteStatus";
import { Folio } from "./Folio";
import { WebsiteWizard } from "./WebsiteWizard";
import { websiteWizardPath } from "./websiteWizardOrigin";
import { recordedDeployment, useWebsiteRelease } from "./websiteRelease";
import { Row } from "./WebsiteRow";

export function SiteSetup({
  back,
  choose,
}: {
  back: () => void;
  choose: (host: string, isNew: boolean) => void;
}) {
  const [isNew, setNew] = useState(false);
  const [address, setAddress] = useState("");
  const query = useQueryClient();
  const find = useMutation({
    mutationFn: async () => {
      const result = await inspectSite(address.trim());
      if (!isNew && !result.live)
        throw new Error(
          "Couldn’t reach this HTTPS homepage. Check the address or choose New site.",
        );
      if (isNew && result.live)
        throw new Error(
          "This address already serves a website. Choose Existing site to connect it.",
        );
      return result;
    },
    onSuccess: (result) => {
      query.setQueryData(["website", result.domain], result);
      choose(result.domain, isNew);
    },
  });
  return (
    <Folio
      page="setup"
      newSite={isNew}
      title="Connect a website"
      sub="Start with an address or set up a new domain."
      back={back}
      backLabel="Website"
    >
      <div className="tabs">
        {["Existing site", "New site"].map((s, i) => (
          <button
            key={s}
            disabled={find.isPending}
            aria-pressed={isNew === !!i}
            onClick={() => {
              setNew(!!i);
              find.reset();
            }}
          >
            {s}
          </button>
        ))}
      </div>
      <form
        className="site-address"
        onSubmit={(e) => {
          e.preventDefault();
          if (!find.isPending && address.trim()) find.mutate();
        }}
      >
        <label>
          {isNew ? "Domain" : "Website URL"}
          <input
            required
            type="text"
            inputMode="url"
            autoCapitalize="none"
            value={address}
            maxLength={265}
            placeholder="https://vrooli.com"
            disabled={find.isPending}
            onChange={(e) => {
              setAddress(e.target.value);
              find.reset();
            }}
          />
        </label>
        {find.error && <p role="alert">{find.error.message}</p>}
        <button className="b pri" disabled={find.isPending || !address.trim()}>
          {find.isPending
            ? "Checking address…"
            : isNew
              ? "Choose server"
              : "Find website"}
        </button>
      </form>
    </Folio>
  );
}

type AccessProps = {
  domain: string;
  staging: boolean;
  first: boolean;
  choices: CloudDeploymentOption[];
  busy: boolean;
  failed: boolean;
  refresh: () => void;
  ask: (issues: string[]) => void;
  back: () => void;
};
export function SiteAccess({
  domain,
  staging,
  first,
  choices,
  busy,
  failed,
  refresh,
  ask,
  back,
}: AccessProps) {
  const [wizard, setWizard] = useState(false);
  const [ack, accept] = useState("");
  const [selected, pick] = useState<string>();
  const server =
    selected === undefined && choices.length === 1
      ? choices[0]
      : choices.find((row) => row.deployment_id === selected);
  const identity = server
    ? JSON.stringify([
        server.deployment_id,
        server.target_id,
        server.last_deployed_at,
      ])
    : "";
  const environment = staging ? "staging" : "production";
  const host = staging ? "staging." + domain : domain;
  const history = useWebsiteRelease(host, failed ? undefined : server);
  const cache = useQueryClient();
  const [, navigate] = useSearchParams();
  const prepare = useMutation({
    mutationFn: async (target: CloudDeploymentOption) => {
      const inventory = await listCloudDeployments(landingApp);
      const records = inventory.deployments.filter(
        (row) => row.deployment_id === target.deployment_id,
      );
      const current = matchingServers(records, host, environment)[0];
      if (
        inventory.scenario_id !== landingApp ||
        records.length !== 1 ||
        !current ||
        current.target_id !== target.target_id ||
        current.last_deployed_at !== target.last_deployed_at
      )
        throw new Error(
          "The server changed. Refresh the inventory and choose again.",
        );
      const profile = await openPreset(
        landingApp,
        "Landing Page Business Suite",
        "cloud",
      );
      if (profile.scenario !== landingApp)
        throw new Error("Check the landing page profile.");
      const result = await operatorApi.prepareCloudDestination({
        profileId: profile.id,
        expectedProfileVersion: profile.version,
        environment,
        deploymentId: current.deployment_id,
        targetId: current.target_id,
      });
      const revision = result.destination?.revision;
      if (
        !revision?.destinationRevisionId ||
        revision.destinationId !== current.deployment_id ||
        revision.channel !== (staging ? "staging" : "stable") ||
        revision.kind !== "cloud"
      )
        throw new Error("The server didn’t confirm the selected destination.");
      return { profile, current };
    },
    onSuccess: () => {
      rememberSite(domain);
      void cache.invalidateQueries({ queryKey: ["profiles"] });
    },
  });
  const prepared = prepare.data;
  const locked = busy || prepare.isPending;
  const issues = staging
    ? [
        "Configure private staging access",
        "Isolate the preview database",
        "Verify test payment credentials",
      ]
    : [
        "Verify server access",
        "Check domain ownership",
        "Confirm HTTPS certificate",
      ];
  return (
    <Folio
      page={staging ? "staging" : "access"}
      title={
        staging
          ? "Staging for " + domain
          : (first ? "Set up " : "Connect ") + domain
      }
      sub={
        staging
          ? "Private preview · Separate data and test payments"
          : first
            ? "Landing Page Business Suite · First release"
            : "Match the domain to a server before enabling updates."
      }
      back={back}
      backLabel="Website"
    >
      {wizard && (
        <WebsiteWizard
          host={host}
          environment={environment}
          close={() => {
            setWizard(false);
            refresh();
          }}
        />
      )}
      {prepared ? (
        <>
          <Row
            icon={Cloud}
            title={host}
            sub={"Connected · " + prepared.current.target_id}
          />
          <CloudPrepare
            profile={prepared.profile}
            target={prepared.current}
            environment={environment}
            expanded
          />
          <button
            className="b txt"
            onClick={() =>
              navigate({
                page: "cloud",
                app: landingApp,
                profile: prepared.profile.id,
                environment,
                deployment: prepared.current.deployment_id,
              })
            }
          >
            Release activity
          </button>
        </>
      ) : (
        <>
          <h2>{staging ? "Preview server" : "Server access"}</h2>
          <Row
            icon={Cloud}
            title="Server"
            sub={
              failed
                ? "Inventory unavailable"
                : busy
                  ? "Checking inventory…"
                  : choices.length
                    ? "Scenario to Cloud"
                    : "No matching deployment"
            }
          >
            {choices.length > 0 && (
              <select
                aria-label="Server"
                disabled={locked || failed || !choices.length}
                value={server?.deployment_id || ""}
                onChange={(e) => {
                  pick(e.target.value);
                  accept("");
                  prepare.reset();
                }}
              >
                <option value="">Choose a server</option>
                {choices.map((row) => (
                  <option key={row.deployment_id} value={row.deployment_id}>
                    {row.name || row.target_id} · {row.status}
                  </option>
                ))}
              </select>
            )}
          </Row>
          <Row
            icon={KeyRound}
            title={host}
            sub={server?.target_id || "Scenario to Cloud"}
          >
            <button className="b" onClick={() => ask(issues)}>
              Get help
            </button>
          </Row>
          {server && !failed ? (
            <>
              {history.isSuccess && (
                <Row
                  icon={Cloud}
                  title={history.data.label}
                  sub={history.data.details}
                />
              )}
              {history.isError && (
                <Row
                  icon={Cloud}
                  title={recordedDeployment(server) || "Server registered"}
                  sub="Signed history unavailable"
                >
                  <OwnerLink
                    owner="scenario-to-cloud"
                    path={
                      "/#deployments/" +
                      encodeURIComponent(server.deployment_id) +
                      "?tab=history"
                    }
                    label="Inspect history"
                  />
                </Row>
              )}
              <label>
                <input
                  type="checkbox"
                  checked={ack === identity}
                  disabled={locked}
                  onChange={(e) => accept(e.target.checked ? identity : "")}
                />
                {staging
                  ? "I confirmed private access, isolated data and test payments"
                  : "Verify this server and domain against cloud inventory"}
              </label>
              <button
                className="b pri"
                disabled={ack !== identity || locked}
                onClick={() => prepare.mutate(server)}
              >
                {prepare.isPending
                  ? "Verifying…"
                  : staging
                    ? "Prepare staging"
                    : first
                      ? "Prepare first release"
                      : "Verify and connect"}
              </button>
              {prepare.error && (
                <p role="alert">{failureAdvice(prepare.error)}</p>
              )}
              {needsLinuxSigner(prepare.error) && (
                <OwnerLink
                  owner="scenario-to-desktop"
                  path={"/?view=signing&scenario=" + landingApp}
                  label="Set up Linux signing"
                />
              )}
            </>
          ) : !busy && !failed && !choices.length ? (
            <>
              <p>
                {staging
                  ? "Check DNS ownership and private access before setting up the preview."
                  : "Choose a server and run checks before publishing."}{" "}
                Scenario to Cloud handles credentials and approval.
              </p>
              <div className="dbtn">
                <button
                  className="b pri"
                  aria-haspopup="dialog"
                  onClick={() => setWizard(true)}
                >
                  Prepare here
                </button>
                <OwnerLink
                  owner="scenario-to-cloud"
                  path={websiteWizardPath(host, environment)}
                  label="Open separately"
                />
                <OwnerLink
                  owner="compute-manager"
                  path="/get-more"
                  label="Choose a server"
                />
              </div>
            </>
          ) : null}
          {failed && (
            <>
              <p>
                Open Scenario to Cloud with deployment access, then refresh the
                server list.
              </p>
              <OwnerLink
                owner="scenario-to-cloud"
                path="/#deployments"
                label="Check cloud access"
              />
            </>
          )}
          <button
            className="b txt"
            disabled={locked}
            onClick={() => {
              refresh();
              if (server && !failed) void history.refetch();
            }}
          >
            <RefreshCw size={16} />
            Refresh servers
          </button>
        </>
      )}
    </Folio>
  );
}
