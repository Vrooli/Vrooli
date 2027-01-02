import { needsLinuxSigner, needsWindowsSigner } from "./failureAdvice";
import { lazy, Suspense, useState, type FormEvent } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { getCandidatePreparationContext } from "../lib/api";
import type {
  LPBSReleaseConfig,
  ReleaseDestinationRevision,
} from "../api/releaseContracts";
import { OwnerLink } from "./CloudOwner";
import { request } from "./shops";

const Prepare = lazy(async () => ({
  default: (await import("../features/releases/LPBSCandidatePreparation"))
    .LPBSCandidatePreparation,
}));

type Destination = {
  app: string;
  profile: string;
  profile_version: number;
  app_key: string;
  domain: string;
  update_url: string;
  destination: {
    destination_revision_id: string;
    revision: ReleaseDestinationRevision;
  };
};

export function DesktopRelease({
  app,
  sourceCommit,
  cfg,
  targetID,
}: {
  targetID?: string;
  app: string;
  sourceCommit?: string;
  cfg: LPBSReleaseConfig;
}) {
  const [opened, setOpened] = useState(false);
  const [owner, setOwner] = useState("");
  const [contact, setContact] = useState("");
  const profile = cfg.profile_id;
  const context = useQuery({
    queryKey: ["candidate-preparation-context", profile],
    queryFn: () => getCandidatePreparationContext(profile),
    enabled: opened,
    retry: false,
    refetchOnWindowFocus: "always",
  });
  const ctx = context.data;
  const ready =
    !context.isError &&
    ctx &&
    ctx.scenario === app &&
    ctx.profile_id === profile &&
    ctx.profile_version > 0 &&
    ctx.target &&
    (!targetID || ctx.target.id === targetID) &&
    ctx.signer_ref;
  const windowsSigner = needsWindowsSigner(context.error);
  const needsKey = needsLinuxSigner(context.error) || windowsSigner;
  const site = useMutation({
    retry: false,
    mutationFn: async () => {
      if (!ctx || !ready)
        throw new Error("Check the signing profile before continuing.");
      const result = await request<Destination>("shops/website/destination", {
        app,
        profile,
        profile_version: ctx.profile_version,
      });
      const d = result?.destination,
        rev = d?.revision;
      if (
        result?.profile !== profile ||
        result.app !== app ||
        result.profile_version !== ctx.profile_version ||
        result.app_key !== cfg.lpbs_app_key ||
        result.domain !== cfg.lpbs_domain ||
        (result.update_url || "") !== (cfg.update_url || "") ||
        !d?.destination_revision_id ||
        rev?.kind !== "lpbs" ||
        rev.destination_id !== cfg.lpbs_remote_profile ||
        rev.channel !== (cfg.default_channel || "stable") ||
        !/^sha256:[a-f0-9]{64}$/.test(rev.configuration_digest) ||
        !/^(0|[1-9][0-9]*)$/.test(rev.expected_channel_revision ?? "")
      )
        throw new Error(
          "The saved website changed. Reload this profile before preparing a release.",
        );
      const team = owner.trim();
      return {
        app,
        sourceCommit,
        profile_id: profile,
        authorization_epoch: ctx.profile_version,
        destination_revision: {
          ...rev,
          destination_revision_id: d.destination_revision_id,
        },
        owners: {
          customer_contact: contact.trim(),
          support_owner: team,
          incident_owner: team,
          release_authority: team,
          rollback_authority: team,
          degraded_mode_authority: team,
        },
      };
    },
  });
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (
      !owner.trim() ||
      !contact.trim() ||
      !ready ||
      site.isPending ||
      context.isFetching
    )
      return;
    site.mutate();
  };
  if (!opened)
    return (
      <button className="b pri" onClick={() => setOpened(true)}>
        Prepare a signed release
      </button>
    );
  return (
    <div className="desktop-release">
      {context.isPending ? (
        <p role="status">Checking the signing identity and release policy…</p>
      ) : !ready ? (
        <>
          <p role="alert">
            {windowsSigner
              ? "Select the Windows certificate store identity and timestamp server for this profile, then return here."
              : needsKey
                ? "Set up a managed Linux GPG key for this profile, then return here."
                : "Couldn’t confirm the current profile and release policy. Check your access and connection, then retry."}
          </p>
          <div className="desktop-controls">
            {needsKey && (
              <OwnerLink
                owner="scenario-to-desktop"
                path={
                  "/?" +
                  new URLSearchParams({
                    view: "signing",
                    scenario: app,
                  }).toString()
                }
                label={
                  windowsSigner
                    ? "Set up Windows signing"
                    : "Set up Linux signing"
                }
              />
            )}
            <button
              className="b"
              disabled={context.isFetching}
              onClick={() => void context.refetch()}
            >
              {context.isFetching
                ? "Checking…"
                : needsKey
                  ? "Check signing again"
                  : "Retry release checks"}
            </button>
          </div>
        </>
      ) : !site.data ? (
        <form onSubmit={submit}>
          <p>
            Choose the team responsible for support, incidents, release
            decisions and recovery. We’ll confirm the current website revision
            before building.
          </p>
          <div className="installer-fields">
            <label>
              Responsible team
              <input
                required
                disabled={site.isPending}
                autoComplete="off"
                value={owner}
                onChange={(e) => setOwner(e.target.value)}
              />
            </label>
            <label>
              Customer support contact
              <input
                required
                disabled={site.isPending}
                autoComplete="off"
                placeholder="support@example.com"
                value={contact}
                onChange={(e) => setContact(e.target.value)}
              />
            </label>
          </div>
          {site.error && <p role="alert">{site.error.message}</p>}
          <button
            className="b pri"
            disabled={
              site.isPending ||
              context.isFetching ||
              !owner.trim() ||
              !contact.trim()
            }
          >
            {site.isPending
              ? "Checking website revision…"
              : "Confirm website and continue"}
          </button>
        </form>
      ) : (
        <>
          <p>
            Website revision{" "}
            {site.data.destination_revision.expected_channel_revision} ·{" "}
            {owner.trim()} · {contact.trim()}
          </p>
          {site.data.destination_revision.expected_channel_revision === "0" && (
            <p>
              This website has no prior version. You can sign and review a first
              build here. Opening the shop still needs a shopper check against
              an existing version.
            </p>
          )}
          <button className="b txt" onClick={() => site.reset()}>
            Change team or recheck website
          </button>
          <Suspense fallback={<p role="status">Opening the build tools…</p>}>
            <Prepare website={site.data} />
          </Suspense>
        </>
      )}
    </div>
  );
}
