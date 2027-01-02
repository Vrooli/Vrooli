import { useMutation, useQuery } from "@tanstack/react-query";
import { ArrowRight, Check, CircleAlert } from "lucide-react";
import type { DeploymentProfile } from "../api/profiles";
import {
  checkReleaseGate,
  createApproval,
  decideApproval,
  listApprovals,
} from "../lib/api";
import { Hold } from "./Hold";
import { Waiting, Retry } from "./feedback";
import { readShops } from "./shops";
import {
  commit,
  isConfigured,
  type Candidate,
  type Preparation,
} from "./pluginPreparation";

function Step({
  ok,
  title,
  detail,
  blocked = false,
}: {
  ok?: boolean;
  title: string;
  detail: string;
  blocked?: boolean;
}) {
  return (
    <li className={ok ? "passed" : blocked ? "blocked" : ""}>
      <span>
        {ok ? (
          <Check size={18} aria-label="Passed" />
        ) : blocked ? (
          <CircleAlert size={18} aria-label="Blocked" />
        ) : null}
      </span>
      <div>
        <strong>{title}</strong>
        <p>{detail}</p>
      </div>
    </li>
  );
}

function Approval({
  profile,
  candidate,
  shopLink,
}: {
  profile: DeploymentProfile;
  candidate: Candidate;
  shopLink: string;
}) {
  const revision = candidate.source_revision;
  const approval = useQuery({
    queryKey: ["plugin-approval", profile.id, revision, candidate.id],
    queryFn: async () => {
      const [gate, records] = await Promise.all([
        checkReleaseGate(profile.id, revision),
        listApprovals(profile.id, revision),
      ]);
      if (
        gate.profile_id !== profile.id ||
        gate.git_commit_hash !== revision ||
        !Array.isArray(records)
      )
        throw new Error("Unconfirmed release decision.");
      return {
        gate,
        record: records.find(
          (item) =>
            item.profile_id === profile.id &&
            item.git_commit_hash === revision &&
            item.platform === "tool",
        ),
      };
    },
    retry: false,
  });
  const decision = useMutation({
    mutationFn: async (action: "request" | "approved" | "rejected") => {
      const record = approval.data?.record;
      if (action === "request")
        return createApproval(profile.id, {
          platform: "tool",
          git_commit_hash: revision,
          validation_id: candidate.id,
        });
      if (!record || record.status !== "pending")
        throw new Error("Check the latest approval first.");
      return decideApproval(record.id, {
        decision: action,
        reviewer: "",
        notes: "Agent plugin " + candidate.id + " · " + candidate.digest,
      });
    },
    retry: false,
    onSettled: async () => {
      await approval.refetch();
    },
  });
  const busy = approval.isFetching || decision.isPending;
  const record = approval.data?.record;
  if (approval.isError)
    return (
      <Retry
        title="Couldn’t read this revision’s approval"
        error={approval.error}
        retry={() => void approval.refetch()}
      />
    );
  if (!approval.data) return <Waiting>Checking the release decision…</Waiting>;
  const target = approval.data.gate.targets?.find(
    ({ target }) =>
      target.ramp === "scenario-to-plugin" &&
      target.platform === "tool" &&
      target.os === "linux",
  );
  const verified =
    target?.evidence_run_id === candidate.id &&
    target.evidence_disposition === "DISPOSITION_PASSED";
  return (
    <div className="plugin-approval">
      <h3>Release approval</h3>
      {decision.isError && (
        <Retry
          title="Couldn’t confirm the decision"
          error={decision.error}
          retry={() => {
            decision.reset();
            void approval.refetch();
          }}
        />
      )}
      {decision.isPending && (
        <Waiting>Saving and checking the decision…</Waiting>
      )}
      {record && record.validation_id !== candidate.id ? (
        <p role="alert">
          This commit already has a review for a different package. Use the
          original package or build a new commit for review.
        </p>
      ) : !verified ? (
        <p role="alert">
          This release check does not match the package. Recheck the package and
          link the evidence again.
        </p>
      ) : !record ? (
        <button
          disabled={busy}
          className="b pri"
          onClick={() => decision.mutate("request")}
        >
          Request approval
        </button>
      ) : record.status === "pending" ? (
        <>
          <p>
            Approve this source revision for the plugin. Publishing still
            requires your confirmation in AI directories.
          </p>
          <div className="plugin-buttons">
            <Hold
              label="approve"
              disabled={busy}
              confirm={() => decision.mutate("approved")}
            />
            <button
              disabled={busy}
              type="button"
              className="b"
              onClick={() => decision.mutate("rejected")}
            >
              Reject revision
            </button>
          </div>
        </>
      ) : record.status === "approved" ? (
        <p>
          {approval.data.gate.ready && target?.approval_status === "approved"
            ? "Approved for release. Check the listing before you open."
            : "Plugin approved. Other required release checks are still outstanding."}
        </p>
      ) : (
        <p>
          This revision is {record.status}. Prepare a new commit for review.
        </p>
      )}
      <div className="plugin-buttons">
        <a className="b" href={shopLink}>
          AI directories <ArrowRight size={17} />
        </a>
        <button
          type="button"
          disabled={busy}
          className="b txt"
          onClick={() => void approval.refetch()}
        >
          Refresh approval
        </button>
      </div>
    </div>
  );
}

export function PluginRelease({
  profile,
  data,
  shopLink,
  blocked,
}: {
  profile: DeploymentProfile;
  data: Preparation;
  shopLink: string;
  blocked: boolean;
}) {
  const app = profile.scenario;
  const draft = data.candidate;
  const code = data.blocker || draft?.blocker;
  const release = !!draft && commit.test(draft.source_revision);
  const configured = isConfigured(data);
  const shops = useQuery({
    queryKey: ["shops", app, profile.id],
    queryFn: () => readShops(app, profile.id),
    enabled: data.linked,
    retry: false,
  });
  const directory = shops.data?.shops.find((s) => s.id === "dir");
  const listed =
    data?.linked &&
    !shops.isError &&
    directory?.state === "listed" &&
    directory.digest === draft?.digest.slice(7);
  return (
    <section aria-labelledby="release-title">
      <h2 id="release-title">Path to AI directories</h2>
      <ol>
        <Step
          title="Local checks"
          ok={draft?.rehearsed}
          blocked={!!code && !draft?.rehearsed}
          detail={
            draft?.rehearsed
              ? "Package, installer and tool discovery passed."
              : "Check the files, skills and offline installation."
          }
        />
        <Step
          title="Source commit"
          ok={draft?.source_verified}
          blocked={code === "PLG-ATTEST-PROVENANCE"}
          detail={
            draft?.source_verified
              ? "Signed build record verified for this app, commit and archive."
              : release
                ? "Commit supplied. Verify its signed build record before linking."
                : "Add a commit when you’re ready to release."
          }
        />
        <Step
          title="Stable registry"
          ok={!!data.coordinate}
          detail={
            data.coordinate || "Set the HTTPS repository in Scenario to Plugin."
          }
        />
        <Step
          title="Managed evidence"
          ok={draft?.reported && draft.source_verified}
          detail={
            draft?.reported && draft.source_verified
              ? "Recorded for this profile and commit."
              : configured
                ? "Verify the scan and signed files to link this package to the shop. This replaces the selected build without publishing."
                : "Connect this profile, scanner and signing service."
          }
        />
        <Step
          title="Registry listing"
          ok={listed}
          detail={
            listed
              ? "Registry copy confirmed. Try the tool in a fresh assistant session."
              : data.linked
                ? shops.isError
                  ? "Couldn’t read the registry status."
                  : directory?.state === "waiting" ||
                      directory?.state === "not_sure"
                    ? "Check the registry copy before trying again."
                    : "Approve the revision, confirm opening and check the registry copy."
                : "You decide when to publish after the checks pass."
          }
        />
      </ol>
      {!configured && (
        <details>
          <summary>What to configure</summary>
          <p>
            In Scenario to Plugin, set the missing values and refresh here. Keep
            credentials with that service.
          </p>
          <ul>
            {!data.coordinate && (
              <li>
                <code>PLUGIN_REGISTRY</code> · HTTPS host and repository
              </li>
            )}
            {!data.profile_configured && (
              <li>
                <code>PLUGIN_DEPLOYMENT_PROFILES</code> · include{" "}
                <code>{JSON.stringify({ [app]: profile.id })}</code>
              </li>
            )}
            {!data.manager_configured && (
              <li>
                <code>DEPLOYMENT_MANAGER_API_BASE</code> · release service
                address
              </li>
            )}
            {!data.scanner_configured && (
              <li>
                <code>SCENARIO_TO_PLUGIN_SCANNER_FINDINGS</code> and{" "}
                <code>SCENARIO_TO_PLUGIN_SCANNER_DIGEST</code> · report and
                matching archive digest
              </li>
            )}
            {!data.provenance_configured && (
              <li>
                <code>SCENARIO_TO_PLUGIN_PROVENANCE_PUBLIC_KEY</code> · trusted
                Ed25519 public key for the build pipeline. The pipeline must
                sign <code>provenance.intoto.json</code>
                for this app, commit and archive. Place its detached
                <code> .sig</code> file beside the record.
              </li>
            )}
            {!data.signing_configured && (
              <li>
                <code>SCENARIO_TO_PLUGIN_ATTESTATION_DIR</code> · managed
                signature, provenance and software inventory
              </li>
            )}
          </ul>
        </details>
      )}
      {draft &&
      data.linked &&
      draft.reported &&
      draft.source_verified &&
      !blocked &&
      !listed ? (
        <Approval
          key={draft.id}
          candidate={draft}
          profile={profile}
          shopLink={shopLink}
        />
      ) : (
        <a className="b" href={shopLink}>
          View AI directories <ArrowRight size={16} />
        </a>
      )}
    </section>
  );
}
