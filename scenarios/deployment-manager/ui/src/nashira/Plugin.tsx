import { LatestCommit } from "./LatestCommit";
import { useState } from "react";
import { buildApiUrl } from "@vrooli/api-base";
import { scenarioApiBase } from "../api/transport";
import {
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { ArrowLeft, Download, RefreshCw } from "lucide-react";
import type { DeploymentProfile } from "../api/profiles";
import { AppIcon } from "./BusinessScope";
import { DeliveryArt } from "./DeliveryArt";
import { Waiting, Retry } from "./feedback";
import { request } from "./shops";
import { PluginRelease } from "./PluginRelease";
import {
  commit,
  isConfigured,
  issue,
  progress,
  type Preparation,
  type Operation,
} from "./pluginPreparation";
import "./plugin.css";

export function Plugin({
  profile,
  back,
}: {
  profile: DeploymentProfile;
  back: () => void;
}) {
  return <Workspace key={profile.id} profile={profile} back={back} />;
}

function Workspace({
  profile,
  back,
}: {
  profile: DeploymentProfile;
  back: () => void;
}) {
  const [revision, setRevision] = useState("");
  const client = useQueryClient();
  const app = profile.scenario;
  const params = new URLSearchParams({ app, profile: profile.id });
  const path = "shops/dir/preparation?" + params.toString();
  const shopLink = "?page=street&shop=dir&" + params.toString();
  const queryKey = ["plugin", app, profile.id];
  const mutationKey = ["prepare-plugin", app, profile.id];
  const [running] = useMutationState({
    filters: { mutationKey, status: "pending" },
    select: (m) => ({
      action: m.state.variables as Operation,
      since: m.state.submittedAt,
    }),
  });
  const setup = useQuery({
    queryKey,
    queryFn: () => request<Preparation>(path),
    staleTime: 3000,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const data = setup.data;
  const draft = data?.candidate;
  const download = draft?.rehearsed
    ? buildApiUrl(
        "/api/v1/" +
          path +
          "&" +
          new URLSearchParams({
            download: draft.id,
            sha256: draft.digest.slice(7),
          }).toString(),
        { baseUrl: scenarioApiBase },
      )
    : "";
  const operation = useMutation({
    mutationKey,
    mutationFn: async (action: Operation) => {
      const selected =
        action === "compose"
          ? { source_revision: revision.trim() }
          : {
              package_id: draft?.id,
              digest: draft?.digest,
              source_revision: draft?.source_revision,
              ...(action === "qualify" ? { coordinate: data?.coordinate } : {}),
            };
      await client.cancelQueries({ queryKey });
      return request<Preparation>(path, {
        action,
        expected_version: data?.profile_version,
        ...selected,
      });
    },
    onSuccess: async (report) => {
      await client.cancelQueries({ queryKey });
      client.setQueryData(queryKey, report);
      void client.invalidateQueries({ queryKey: ["profiles"] });
      void client.invalidateQueries({ queryKey: ["shops", app, profile.id] });
      void client.invalidateQueries({
        queryKey: ["plugin-approval", profile.id],
      });
    },
    retry: false,
  });
  const busy = !!running || setup.isFetching || operation.isPending;
  const failure = operation.error || setup.error;
  const blocked = !!failure;
  const code = data?.blocker || draft?.blocker;
  const valid = !revision.trim() || commit.test(revision.trim());
  const release = !!draft && commit.test(draft.source_revision);
  const configured = isConfigured(data);
  const refresh = () => {
    operation.reset();
    void setup.refetch();
    if (data?.linked)
      void client.invalidateQueries({ queryKey: ["shops", app, profile.id] });
  };
  return (
    <article className="plugin">
      <header className="sky">
        <div className="plugin-wrap">
          <button className="back" onClick={back}>
            <ArrowLeft size={20} />
            Deployment options
          </button>
          <div className="plugin-title">
            <div>
              <p className="who">
                <AppIcon id={app} />
                {profile.name}
              </p>
              <h1>Agent plugin</h1>
              <p>
                {data?.tool || app}
                {data?.version ? " · " + data.version : ""}
              </p>
            </div>
            <div className={"plugin-art" + (running ? " busy" : "")}>
              <DeliveryArt target="plugin" />
            </div>
          </div>
        </div>
        <div className="pave" />
      </header>
      <div className="plugin-wrap plugin-work">
        <section aria-labelledby="package-title">
          <div className="plugin-row">
            <h2 id="package-title">
              {draft ? "Your package" : "Make a package"}
            </h2>
            <button
              type="button"
              className="b txt"
              disabled={busy}
              onClick={refresh}
            >
              <RefreshCw size={16} />
              {setup.isFetching ? "Checking…" : "Refresh"}
            </button>
          </div>
          {setup.isPending && !running && (
            <Waiting>Reading plugin requirements…</Waiting>
          )}
          {running && (
            <Waiting since={running.since}>{progress[running.action]}</Waiting>
          )}
          {failure && (
            <Retry
              title="Couldn’t confirm the package"
              error={failure}
              retry={refresh}
            />
          )}
          {code && (
            <div className="plugin-issue" role="alert">
              <p>{issue(code)}</p>
              <small>{code}</small>
            </div>
          )}
          {data && (
            <>
              {!draft && data.eligible && (
                <p>
                  {data.service_client
                    ? "Bundle the tool and skills. We’ll install it twice without network access and check that an assistant can find the tool."
                    : "Bundle the declared files and check the skills. This app needs a separate installation test."}{" "}
                  The package stays private.
                </p>
              )}
              {draft && (
                <>
                  <p className="plugin-result" role="status">
                    {draft.rehearsed
                      ? "Installed twice. The test client found the tool."
                      : draft.conformant
                        ? "Package checks passed. Installation is unverified."
                        : "The package needs attention."}
                  </p>
                  <p className="plugin-date">
                    Checked {new Date(draft.checked_at).toLocaleString()}
                  </p>
                  <dl>
                    <dt>Version</dt>
                    <dd>{draft.version}</dd>
                    <dt>Package ID</dt>
                    <dd>
                      <code>{draft.id}</code>
                    </dd>
                    <dt>Source</dt>
                    <dd>
                      {release ? (
                        <code>{draft.source_revision}</code>
                      ) : (
                        "Working copy · local test only"
                      )}
                    </dd>
                    <dt>SHA-256</dt>
                    <dd>
                      <code>{draft.digest.slice(7)}</code>
                    </dd>
                  </dl>
                  {download && !busy && !blocked && (
                    <a
                      className="b"
                      download={"plugin-" + draft.id + ".tar.gz"}
                      href={download}
                    >
                      <Download size={17} /> Download private package
                    </a>
                  )}
                  {draft.rehearsed && (
                    <details>
                      <summary>Try it in an assistant</summary>
                      <p>
                        Compare the downloaded archive’s SHA-256 with the value
                        above. Extract it in a new folder and follow the
                        included <code>INSTALL.md</code>. Ask a fresh session to
                        find the tool before using it.
                      </p>
                      <p>To find the original on the packaging computer, run</p>
                      <code>scenario-to-plugin package show {draft.id}</code>
                    </details>
                  )}
                </>
              )}
              {data.eligible && (
                <>
                  {draft && (
                    <div className="plugin-buttons">
                      {(!data.linked ||
                        !draft.reported ||
                        !draft.source_verified) &&
                        release &&
                        draft.rehearsed &&
                        configured && (
                          <button
                            type="button"
                            className="b pri"
                            disabled={busy || blocked}
                            onClick={() => operation.mutate("qualify")}
                          >
                            Verify evidence and link
                          </button>
                        )}
                      <button
                        type="button"
                        className="b"
                        disabled={busy || blocked}
                        onClick={() => operation.mutate("verify")}
                      >
                        Recheck package
                      </button>
                    </div>
                  )}
                  {!running && (
                    <form
                      onSubmit={(e) => {
                        e.preventDefault();
                        if (valid && !busy && !blocked)
                          operation.mutate("compose");
                      }}
                    >
                      <label htmlFor="plugin-revision">
                        {draft ? "New source commit" : "Source commit"}{" "}
                        <span>Optional for local checks</span>
                      </label>
                      <input
                        id="plugin-revision"
                        value={revision}
                        spellCheck={false}
                        placeholder="Full Git commit"
                        autoComplete="off"
                        onChange={(e) => setRevision(e.currentTarget.value)}
                        disabled={busy || blocked}
                        aria-invalid={!valid}
                        aria-describedby="plugin-hint"
                      />
                      {!busy && !blocked && !revision && (
                        <LatestCommit select={setRevision} />
                      )}
                      <p id="plugin-hint">
                        {valid
                          ? "We package files on this computer. For release, build from the exact commit you enter."
                          : "Use 40 or 64 lowercase hexadecimal characters, or clear this field for a local check."}
                      </p>
                      <button
                        type="submit"
                        className={"b" + (!draft || !release ? " pri" : "")}
                        disabled={busy || blocked || !valid}
                      >
                        {revision.trim()
                          ? "Make release package"
                          : "Make local package"}
                      </button>
                    </form>
                  )}
                </>
              )}
            </>
          )}
        </section>
        {data && (
          <PluginRelease
            profile={profile}
            data={data}
            shopLink={shopLink}
            blocked={blocked || !!running}
          />
        )}
      </div>
    </article>
  );
}
