import type { Shop } from "./shops";
import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { operatorApi } from "../api/operator";
import { Link } from "react-router-dom";
import { DesktopRelease } from "./DesktopRelease";
import type {
  ReleaseListResponse,
  LPBSReleaseConfig,
} from "../api/releaseContracts";

const coordinate = /^[a-z0-9][a-z0-9._-]{0,127}$/i;
const read = async (profile: string) => {
  const data = (await operatorApi.lpbsConfig(profile)) as LPBSReleaseConfig;
  if (!data || data.profile_id !== profile)
    throw new Error("Wrong release profile.");
  return data;
};

function website(raw: string, origin: boolean) {
  try {
    const url = new URL(raw.includes("://") ? raw : "https://" + raw);
    if (
      url.protocol !== "https:" ||
      url.username ||
      url.password ||
      url.hash ||
      url.search ||
      !url.hostname.includes(".") ||
      (origin && url.pathname !== "/")
    )
      return "";
    return origin ? url.origin : url.href;
  } catch {
    return "";
  }
}

function ReleaseSteps({
  app,
  cfg,
  sourceCommit,
  targetID,
}: {
  targetID?: string;
  app: string;
  sourceCommit?: string;
  cfg: LPBSReleaseConfig;
}) {
  const history = useQuery({
    queryKey: ["releases", cfg.profile_id],
    queryFn: () =>
      operatorApi.releases(cfg.profile_id, 50) as Promise<ReleaseListResponse>,
    retry: false,
  });
  const previous = history.data?.releases?.find(
    (release) =>
      release.id &&
      release.profile_id === cfg.profile_id &&
      release.status === "published" &&
      release.destination_revision?.kind === "lpbs" &&
      release.destination_revision.destination_id === cfg.lpbs_remote_profile &&
      release.channel === (cfg.default_channel || "stable"),
  );
  return (
    <>
      <p>
        A release needs an exact source revision, a signed installer, a shopper
        check and separate approval.
      </p>
      {history.isError && (
        <p role="alert">
          Couldn’t check previous releases.{" "}
          <button className="b" onClick={() => void history.refetch()}>
            Try again
          </button>
        </p>
      )}
      {history.isPending && <p role="status">Checking previous releases…</p>}
      <div className="desktop-controls">
        <DesktopRelease
          key={JSON.stringify([
            app,
            cfg.profile_id,
            cfg.updated_at,
            sourceCommit,
          ])}
          sourceCommit={sourceCommit}
          targetID={targetID}
          app={app}
          cfg={cfg}
        />
        {previous && (
          <Link
            className="b"
            to={"/releases/" + encodeURIComponent(previous.id) + "?prepare=1"}
          >
            Prepare an update from {previous.release_version}
          </Link>
        )}
      </div>
    </>
  );
}

export function DesktopDestination({
  app,
  sourceCommit,
  profile,
  candidate,
  platform = candidate?.platform ?? "linux",
}: {
  platform?: string;
  app: string;
  sourceCommit?: string;
  profile: string;
  candidate?: Shop["desktop_candidate"];
}) {
  const windows = platform === "windows";
  if (
    candidate?.format !== (windows ? "nsis" : "appimage") ||
    candidate?.blocker ||
    (windows && !candidate?.target_id)
  )
    return (
      <p className="installer-availability">
        <strong>Private {windows ? "Windows" : "Linux"} builds only.</strong>{" "}
        {candidate?.blocker ||
          "Signed desktop release support hasn’t been confirmed for this profile."}
      </p>
    );
  return (
    <WebsiteConfiguration
      targetID={candidate.target_id}
      sourceCommit={sourceCommit}
      app={app}
      profile={profile}
    />
  );
}

function WebsiteConfiguration({
  app,
  sourceCommit,
  profile,
  targetID,
}: {
  targetID?: string;
  app: string;
  sourceCommit?: string;
  profile: string;
}) {
  const [open, setOpen] = useState(false);
  const [validation, setValidation] = useState("");
  const cache = useQueryClient();
  const queryKey = ["desktop-website", profile];
  const query = useQuery({
    queryKey,
    queryFn: () => read(profile),
    enabled: open,
    retry: false,
  });
  const save = useMutation({
    mutationFn: async (config: Partial<LPBSReleaseConfig>) => {
      const current = await read(profile);
      if (current.updated_at !== query.data?.updated_at)
        throw new Error("This destination changed. Check again.");
      const saved = (await operatorApi.saveLpbsConfig(
        profile,
        config,
      )) as LPBSReleaseConfig;
      if (
        saved?.profile_id !== profile ||
        Object.entries(config).some(
          ([field, value]) => saved[field as keyof LPBSReleaseConfig] !== value,
        )
      ) {
        throw new Error("Save unconfirmed");
      }
      return saved;
    },
    onSuccess: (saved) => {
      cache.setQueryData(queryKey, saved);
      void cache.invalidateQueries({ queryKey: ["shops", app] });
    },
    retry: false,
  });
  const cfg = query.data;
  const configured =
    cfg?.lpbs_domain && cfg.lpbs_remote_profile && cfg.lpbs_app_key;
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (configured || !cfg || save.isPending) return;
    const form = new FormData(event.currentTarget);
    const field = (name: string) => {
      const value = form.get(name);
      return typeof value === "string" ? value.trim() : "";
    };
    const domain = website(field("domain"), true);
    const feed = field("feed") && website(field("feed"), false);
    if (!domain)
      return setValidation(
        "Enter the website’s HTTPS address without a path, login or query.",
      );
    if (!coordinate.test(field("remote")) || !coordinate.test(field("app")))
      return setValidation(
        "Use the profile name and app key from the website. Leave out URLs, spaces and access tokens.",
      );
    if (field("feed") && !feed)
      return setValidation(
        "Enter a public HTTPS update URL without credentials or query parameters.",
      );
    setValidation("");
    save.mutate({
      lpbs_domain: domain,
      lpbs_app_key: field("app"),
      lpbs_remote_profile: field("remote"),
      default_channel: cfg.default_channel || "stable",
      update_url: feed,
    });
  }

  return (
    <details
      id="desktop-website"
      tabIndex={-1}
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>Website for releases</summary>
      {query.isError || save.isError ? (
        <p role="alert">
          Couldn’t confirm the saved website.{" "}
          <button
            className="b"
            disabled={query.isFetching}
            onClick={() => {
              save.reset();
              void query.refetch();
            }}
          >
            Check again
          </button>
        </p>
      ) : !cfg ? (
        <p role="status">Checking this profile…</p>
      ) : configured ? (
        <>
          <p role="status">
            {save.isSuccess ? "Saved. " : ""}Use Check status to verify the
            connection.
          </p>
          <p>
            {cfg.lpbs_domain} · {cfg.lpbs_remote_profile} · {cfg.lpbs_app_key} ·{" "}
            {cfg.default_channel || "stable"}
          </p>
          {open && (
            <ReleaseSteps
              sourceCommit={sourceCommit}
              targetID={targetID}
              app={app}
              cfg={cfg}
            />
          )}
        </>
      ) : (
        <form onSubmit={submit}>
          <p>
            Use the names from Landing Page Business Suite. Saving only connects
            this profile to a destination. Public releases need separate checks
            and your approval.
          </p>
          <div className="installer-fields">
            <label>
              Public website
              <input
                name="domain"
                placeholder="https://example.com"
                defaultValue={cfg.lpbs_domain}
                required
                autoComplete="off"
              />
            </label>
            <label>
              Remote profile name
              <input
                name="remote"
                defaultValue={cfg.lpbs_remote_profile}
                required
                autoComplete="off"
              />
            </label>
            <label>
              App key
              <input
                name="app"
                defaultValue={cfg.lpbs_app_key || app}
                required
                autoComplete="off"
              />
            </label>
            <label>
              Update URL (optional)
              <input
                name="feed"
                defaultValue={cfg.update_url}
                autoComplete="off"
              />
            </label>
          </div>
          {validation && <p role="alert">{validation}</p>}
          <button
            className="b pri"
            disabled={save.isPending || query.isFetching}
          >
            {save.isPending ? "Saving…" : "Save website"}
          </button>
        </form>
      )}
    </details>
  );
}
