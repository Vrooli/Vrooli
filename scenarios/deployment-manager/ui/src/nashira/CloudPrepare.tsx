import { failureAdvice, needsLinuxSigner } from "./failureAdvice";
import { usePreset } from "./usePreset";
import { LatestCommit } from "./LatestCommit";
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { getCandidatePreparationContext } from "../lib/api";
import {
  cloudBuildKind,
  readDraft,
  writeDraft,
  preparationKey,
  prepareCloudBuild,
  type Draft,
  type CloudProps,
} from "./cloudPreparation";
import { ExistingCloudUpdateReview } from "../features/releases/ExistingCloudUpdateReview";
import {
  candidatePreparationLinkFromSearchParams,
  writeCandidatePreparationLinkToSearchParams,
} from "../features/releases/candidatePreparationLink";
import { OwnerLink } from "./CloudOwner";
import { Retry, Waiting } from "./feedback";

export function CloudPrepare(props: CloudProps) {
  switch (cloudBuildKind(props)) {
    case "switch-profile":
      return <StagingProfile {...props} />;
    case "unavailable":
      return (
        <p>
          Signed builds are available for Web Console staging and Landing Page
          Business Suite production. You can still inspect this server and its
          deployment history.
        </p>
      );
    default:
      return <SignedBuild key={preparationKey(props)} {...props} />;
  }
}

function StagingProfile({ profile, target }: CloudProps) {
  const [, navigate] = useSearchParams();
  const setup = usePreset(profile.scenario, "Web Console staging");
  const open = () =>
    setup.mutate("web-console/staging", {
      onSuccess: (saved) =>
        navigate({
          page: "cloud",
          app: saved.scenario,
          profile: saved.id,
          environment: "staging",
          ...(target ? { deployment: target.deployment_id } : {}),
        }),
    });
  return (
    <section className="cc-stack cc-prepare">
      <h3>Use the staging profile</h3>
      <p>
        Signed updates need a new review under Web Console staging. Opening it
        keeps this deployment selected and won’t order a server.
      </p>
      {setup.error ? (
        <Retry title="Couldn’t open staging" error={setup.error} retry={open} />
      ) : setup.isPending ? (
        <Waiting since={setup.submittedAt}>Opening staging…</Waiting>
      ) : (
        <div>
          <button className="b" onClick={open}>
            Open staging profile
          </button>
        </div>
      )}
    </section>
  );
}

function SignedBuild({ profile, environment, target }: CloudProps) {
  const [params, navigate] = useSearchParams();
  const key = preparationKey({ profile, environment, target });
  const [saved, setSaved] = useState(() => readDraft(key));
  const [commit, setCommit] = useState(saved?.commit ?? "");
  const [version, setVersion] = useState(saved?.version ?? "");
  const [owner, setOwner] = useState("");
  const [contact, setContact] = useState("");
  const [region, setRegion] = useState(saved?.region ?? "nbg1");
  const [phase, setPhase] = useState("");
  const [opened, setOpened] = useState(!!saved);
  const selection = candidatePreparationLinkFromSearchParams(params);
  const revision = params.get("cloud_revision");
  const preparedVersion = params.get("cloud_version");
  const activeRegion = params.get("region") || "";
  const channel = environment === "production" ? "stable" : environment;
  const scope = {
    page: "cloud",
    app: profile.scenario,
    profile: profile.id,
    environment,
    ...(target ? { deployment: target.deployment_id } : {}),
  };
  const context = useQuery({
    queryKey: ["candidate-preparation-context", profile.id],
    queryFn: () => getCandidatePreparationContext(profile.id),
    retry: false,
    enabled: opened || !!selection,
    refetchOnWindowFocus: "always",
  });
  const validCommit = /^[0-9a-f]{40}$/.test(commit);
  const prepare = useMutation({
    retry: false,
    mutationFn: async () => {
      if (!context.data)
        throw new Error("Confirm your current release policy to resume.");
      const draft = saved ?? { commit, version: version.trim(), region };
      const save = (value: Draft) => {
        writeDraft(key, value);
        setSaved(value);
      };
      const { revision, link } = await prepareCloudBuild({
        profile,
        environment,
        target,
        ctx: context.data,
        draft,
        team: owner.trim(),
        contact: contact.trim(),
        phase: setPhase,
        save,
      });
      const next = new URLSearchParams({
        ...scope,
        cloud_revision: revision,
        cloud_version: draft.version,
        ...(!target ? { region: draft.region } : {}),
      });
      return writeCandidatePreparationLinkToSearchParams(next, link);
    },
  });
  const resume = () =>
    prepare.mutate(undefined, { onSuccess: (next) => navigate(next) });
  const changeBuild = () => {
    writeDraft(key, null);
    setSaved(null);
    prepare.reset();
    if (selection) navigate(scope);
  };
  if (selection) {
    const valid =
      revision &&
      preparedVersion &&
      (target
        ? params.get("deployment") === target.deployment_id && !activeRegion
        : profile.id === "web-console/staging" &&
          ["nbg1", "fsn1"].includes(activeRegion));
    return (
      <section className="cc-stack cc-prepare">
        <div className="cc-row">
          <h3>Review {preparedVersion}</h3>
          <button className="b txt" onClick={changeBuild}>
            Change build
          </button>
        </div>
        {valid ? (
          <ExistingCloudUpdateReview
            release={{
              id: revision,
              profile_id: profile.id,
              git_commit_hash: "",
              channel,
              release_version: preparedVersion,
              authorization_epoch: profile.version,
              destination_revision_id: revision,
              destination_revision: {
                destination_id:
                  target?.deployment_id || "staging.vrooli.com/" + activeRegion,
                kind: target ? "cloud" : "cloud-provision",
                configuration_digest: "",
                channel,
              },
            }}
            acquireRegion={activeRegion}
          />
        ) : (
          <p role="alert">
            This saved review no longer matches the selected server. Choose the
            build again.
          </p>
        )}
      </section>
    );
  }
  if (!opened)
    return (
      <div>
        <button className="b pri" onClick={() => setOpened(true)}>
          {target ? "Prepare an update" : "Prepare staging"}
        </button>
      </div>
    );
  return (
    <section className="cc-stack cc-prepare">
      <h3>Prepare a signed build</h3>
      <p>
        Run customer journey checks before review. This step won’t deploy or
        order a server.
      </p>
      {context.isPending ? (
        <Waiting>Checking signing and release policy…</Waiting>
      ) : context.error ? (
        <>
          <Retry
            title="Couldn’t confirm the Linux signer"
            error={context.error}
            retry={() => void context.refetch()}
          />
          {needsLinuxSigner(context.error) && (
            <div>
              <OwnerLink
                owner="scenario-to-desktop"
                path={
                  "/?view=signing&scenario=" +
                  encodeURIComponent(profile.scenario)
                }
                label="Set up Linux signing"
              />
            </div>
          )}
        </>
      ) : (
        <>
          <form
            className="cc-stack"
            onSubmit={(event) => {
              event.preventDefault();
              if (!prepare.isPending) resume();
            }}
          >
            <fieldset className="cc-stack" disabled={prepare.isPending}>
              {saved && (
                <div className="cc-stack">
                  <strong>
                    {saved.version} · {saved.commit.slice(0, 10)}
                  </strong>
                  {!prepare.isPending && (
                    <p>
                      {saved.link
                        ? "Your checks have started. Reopen the saved review."
                        : saved.intent
                          ? "The build request is saved. We’ll check for a signed copy before continuing."
                          : saved.digest
                            ? "The bundle is ready. Confirm who owns this release to continue."
                            : "The source selection is saved. Resume to retry the unfinished step."}
                    </p>
                  )}
                  <div>
                    <button
                      className="b txt"
                      type="button"
                      onClick={changeBuild}
                    >
                      Change build
                    </button>
                  </div>
                </div>
              )}
              {!saved && (
                <>
                  {!target && (
                    <label>
                      Staging server
                      <select
                        value={region}
                        onChange={(e) => setRegion(e.target.value)}
                      >
                        <option value="nbg1">Nuremberg · NBG1</option>
                        <option value="fsn1">Falkenstein · FSN1</option>
                      </select>
                      <small>
                        One Hetzner CX23 with IPv4 · $7.09/month limit before
                        tax · one hour requested
                      </small>
                    </label>
                  )}
                  <label>
                    Source commit
                    <input
                      required
                      pattern="[a-f0-9]{40}"
                      spellCheck={false}
                      autoComplete="off"
                      placeholder="Full 40-character commit ID"
                      value={commit}
                      onChange={(e) => {
                        setCommit(e.target.value.trim().toLowerCase());
                      }}
                    />
                  </label>
                  {!commit && <LatestCommit select={setCommit} />}
                  {validCommit && (
                    <p>
                      Scenario to Cloud will build and verify {profile.scenario}{" "}
                      from this exact commit for Linux. Uncommitted edits stay
                      out.
                    </p>
                  )}
                  <label>
                    Release version
                    <input
                      required
                      maxLength={80}
                      placeholder="1.0.0"
                      value={version}
                      onChange={(e) => setVersion(e.target.value)}
                    />
                  </label>
                </>
              )}
              {!saved?.intent && (
                <>
                  <label>
                    Responsible team
                    <input
                      required
                      maxLength={160}
                      value={owner}
                      onChange={(e) => setOwner(e.target.value)}
                    />
                    <small>
                      Owns support, incidents, release, rollback and degraded
                      service decisions for this build.
                    </small>
                  </label>
                  <label>
                    Customer support contact
                    <input
                      required
                      maxLength={240}
                      value={contact}
                      onChange={(e) => setContact(e.target.value)}
                    />
                  </label>
                </>
              )}
              <div>
                <button
                  className="b pri"
                  type="submit"
                  disabled={
                    !validCommit ||
                    !version.trim() ||
                    (!saved?.intent && (!owner.trim() || !contact.trim()))
                  }
                >
                  {prepare.isPending
                    ? "Preparing…"
                    : saved?.link
                      ? "Open saved review"
                      : saved
                        ? "Resume preparation"
                        : "Sign and run checks"}
                </button>
              </div>
            </fieldset>
          </form>
          {prepare.isPending && <Waiting>{phase}</Waiting>}
          {prepare.error && (
            <p role="alert">
              {failureAdvice(
                prepare.error,
                saved?.intent
                  ? "The signing service or check runner didn’t confirm its result. Resume to check the saved request."
                  : "Preparation wasn’t confirmed. Check your connection before continuing.",
              )}
            </p>
          )}
        </>
      )}
    </section>
  );
}
