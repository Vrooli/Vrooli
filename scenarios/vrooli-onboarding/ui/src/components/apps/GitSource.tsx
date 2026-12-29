import {
  ReferenceKind,
  type ExecuteGitSourceResponse,
  type GitSourceInspection,
} from "@vrooli/proto-types/vrooli-onboarding/v1/gitsource/gitsource_pb";
import { Shelf } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Input } from "@vrooli/react-component-library/Input/1";
import { type RefObject, useEffect, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useAppPages } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { reason } from "../../lib/refusal";
import { go } from "../../lib/router";
import { sentence, size } from "../../lib/words";
import { Back, Facts, Note, Title, Words } from "../pieces/words";
import { Chooser, Go, Option, Press, Segments } from "../pieces/controls";

type RepositoryChoice = "official" | "personal";
type ReferenceChoice = "default" | "branch" | "tag" | "commit";
type BuildTargetChoice = "package" | "desktop";

function isBuildTool(id: string): boolean {
  return id === "git" || id === "builder-toolchain" || id.startsWith("workspace-");
}

function referenceKindWord(kind: ReferenceKind): string {
  switch (kind) {
    case ReferenceKind.DEFAULT: return t("git.referenceDefault");
    case ReferenceKind.BRANCH: return t("git.referenceBranch");
    case ReferenceKind.TAG: return t("git.referenceTag");
    case ReferenceKind.COMMIT: return t("git.referenceCommit");
    default: return t("git.referenceUnknown");
  }
}

/** Say what the producer resolved, keeping the repository default distinct from a named branch. */
function referenceLabel(reference: GitSourceInspection["reference"]): string {
  if (!reference) return t("git.referenceUnknown");
  const name = reference.name.trim();
  if (reference.kind === ReferenceKind.DEFAULT) {
    return name ? t("git.referenceDefaultResolved", { name }) : referenceKindWord(reference.kind);
  }
  if (!name) return referenceKindWord(reference.kind);
  return t("git.referenceNamed", { kind: referenceKindWord(reference.kind), name });
}

function toolWord(id: string): string {
  if (id === "git") return t("git.tool.git");
  if (id.startsWith("workspace-")) return t("git.tool.workspaceSandbox");
  if (id === "builder-toolchain") return t("git.tool.builderToolchain");
  if (id === "release-signing") return t("git.tool.releaseSigning");
  if (id === "trust-anchor") return t("git.tool.trustAnchor");
  if (id === "native-startup-proof") return t("git.tool.nativeStartupProof");
  return id;
}

/** The app-facing Git flow: pin and inspect first, then build only what was read. */
export function GitSource() {
  const api = useApi();
  const { mayChange } = useChange();
  const field = useRef<HTMLInputElement>(null);
  const result = useRef<HTMLElement>(null);
  const [repositoryChoice, setRepositoryChoice] = useState<RepositoryChoice>("official");
  const [repository, setRepository] = useState("");
  const [reference, setReference] = useState<ReferenceChoice>("default");
  const [referenceValue, setReferenceValue] = useState("");
  const [scenario, setScenario] = useState("");
  const [version, setVersion] = useState("");
  const [buildTarget, setBuildTarget] = useState<BuildTargetChoice>("package");
  const [platform, setPlatform] = useState("linux");
  const [busy, setBusy] = useState<"" | "inspect" | "execute" | "bind" | "plan">("");
  const [failed, setFailed] = useState("");
  const [inspection, setInspection] = useState<{ handle: string; value: GitSourceInspection }>();
  const [built, setBuilt] = useState<ExecuteGitSourceResponse>();
  const { apps: availableApps } = useAppPages({ shelves: [Shelf.AVAILABLE] }, 100, repositoryChoice === "official");

  useEffect(() => {
    if (inspection || built) result.current?.focus();
  }, [inspection, built]);

  const mayRun = mayChange && busy === "";
  const fullCommit = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(referenceValue.trim());
  const canInspect = mayChange && busy === "" && scenario.trim() !== ""
    && (repositoryChoice === "official" || repository.trim() !== "")
    && (reference === "default" || (reference === "commit" ? fullCommit : referenceValue.trim() !== ""));
  const scenarioQuery = scenario.trim().toLowerCase();
  const suggestions = repositoryChoice !== "official" ? [] : availableApps
    .filter((app) => app.id !== "")
    .filter((app, index, all) => all.findIndex((one) => one.id === app.id) === index)
    .filter((app) => scenarioQuery === "" || `${app.id} ${app.name}`.toLowerCase().includes(scenarioQuery))
    .slice(0, 12);

  const inspect = async (): Promise<void> => {
    if (!canInspect) return;
    setBusy("inspect");
    setFailed("");
    setBuilt(undefined);
    try {
      const answer = await api.gitSource.inspect({
        repositoryKind: repositoryChoice,
        repository: repositoryChoice === "personal" ? repository.trim() : "",
        reference,
        value: reference === "default" ? "" : referenceValue.trim(),
        scenario: scenario.trim(),
        version: version.trim(),
        buildTarget,
        platform: buildTarget === "desktop" ? platform : "",
      });
      if (!answer.reviewHandle || !answer.inspection) throw new Error(t("git.failed"));
      setInspection({ handle: answer.reviewHandle, value: answer.inspection });
      // Keep the private repository locator out of the remaining view state.
      setRepository("");
      field.current?.blur();
    } catch (error) {
      setFailed(reason(error) || t("git.failed"));
    } finally {
      setBusy("");
    }
  };

  const execute = async (): Promise<void> => {
    if (!inspection || !mayRun) return;
    setBusy("execute");
    setFailed("");
    try {
      const answer = await api.gitSource.execute(inspection.handle);
      setBuilt(answer);
    } catch (error) {
      setFailed(reason(error) || t("git.failed"));
    } finally {
      setBusy("");
    }
  };

  const bind = async (entryFile: File, archiveFile: File, startupFile?: File): Promise<void> => {
    if (!inspection || !mayRun) return;
    setBusy("bind");
    setFailed("");
    try {
      const entry = await entryFile.text();
      const archive = await fileToBase64(archiveFile);
      const startup = startupFile ? await startupFile.text() : "";
      const answer = await api.gitSource.bind(inspection.handle, entry, archive, startup);
      setBuilt(answer);
    } catch (error) {
      setFailed(reason(error) || t("git.failed"));
    } finally {
      setBusy("");
    }
  };

  const review = async (): Promise<void> => {
    if (!built?.packageHandle || !mayRun) return;
    setBusy("plan");
    setFailed("");
    try {
      const answer = await api.gitSource.plan(built.packageHandle);
      if (!answer.planId) throw new Error(t("git.failed"));
      const done = t("done.added", { name: built.appName || built.appId || answer.appName || answer.appId });
      go(`/plan?review=${encodeURIComponent(answer.planId)}`, { data: { done } });
    } catch (error) {
      setFailed(reason(error) || t("git.failed"));
      setBusy("");
    }
  };

  const reset = (): void => {
    setInspection(undefined);
    setBuilt(undefined);
    setFailed("");
    setReference("default");
    setReferenceValue("");
    setRepository("");
    field.current?.focus();
  };

  if (built) return <BuiltSource result={built} desktop={Boolean(inspection?.value.requiresStartupProof)} failed={failed} busy={busy} mayRun={mayRun} onReview={() => { void review(); }} onBind={(entry, archive, startup) => { void bind(entry, archive, startup); }} onReset={reset} />;
  if (inspection) {
    return <InspectedSource inspection={inspection.value} failed={failed} busy={busy} mayRun={mayRun} onExecute={() => { void execute(); }} onReset={reset} resultRef={result} />;
  }

  return (
    <div className="git-source">
      <Back to="/apps/more">{t("nav.apps")}</Back>
      <Title sub={t("git.hint")}>{t("git.title")}</Title>
      <div className="field">
        <p className="field-label">{t("git.repository")}</p>
        <Segments
          label={t("git.repository")}
          value={repositoryChoice}
          options={[
            { id: "official", name: t("git.repositoryOfficialOption") },
            { id: "personal", name: t("git.repositoryPersonalOption") },
          ]}
          onChange={(choice) => { setRepositoryChoice(choice); setFailed(""); }}
        />
      </div>
      {repositoryChoice === "personal" ? (
        <div className="field">
          <label htmlFor="git-repository-url">{t("git.repositoryLabel")}</label>
          <Input ref={field} id="git-repository-url" type="text" autoComplete="off" spellCheck={false} value={repository} placeholder={t("git.repositoryPlaceholder")} onChange={(event) => { setRepository(event.target.value); setFailed(""); }} />
          <p className="fine">{t("git.repositoryNote")}</p>
        </div>
      ) : null}
      <div className="field">
        <p className="field-label">{t("git.referenceLabel")}</p>
        <Segments
          label={t("git.referenceLabel")}
          value={reference}
          options={[
            { id: "default", name: t("git.referenceDefaultOption") },
            { id: "branch", name: t("git.referenceBranchOption") },
            { id: "tag", name: t("git.referenceTagOption") },
            { id: "commit", name: t("git.referenceCommitOption") },
          ]}
          onChange={(choice) => { setReference(choice); setReferenceValue(""); setFailed(""); }}
        />
        <p className="fine">{t(`git.referenceHint.${reference}`)}</p>
      </div>
      {reference !== "default" ? (
        <div className="field">
          <label htmlFor="git-reference-value">{t(`git.reference${reference.charAt(0).toUpperCase()}${reference.slice(1)}Label`)}</label>
          <Input id="git-reference-value" type="text" autoComplete="off" spellCheck={false} value={referenceValue} placeholder={t(`git.reference${reference.charAt(0).toUpperCase()}${reference.slice(1)}Placeholder`)} onChange={(event) => { setReferenceValue(event.target.value); setFailed(""); }} />
          {reference === "commit" ? <p className="fine">{t("git.referenceCommitHint")}</p> : null}
        </div>
      ) : null}
      <div className="field">
        <div className="git-labelrow">
          <label htmlFor="git-app-id">{t("git.appId")}</label>
          {suggestions.length ? (
            <Chooser question={t("git.appIdSuggestions")} label={<span>{t("git.appIdChoose")}</span>}>
              {suggestions.map((app) => (
                <Option key={app.id} chosen={scenario.trim() === app.id} onChoose={() => { setScenario(app.id); setFailed(""); }}>
                  <Words name={app.name || app.id} note={app.id} />
                </Option>
              ))}
            </Chooser>
          ) : null}
        </div>
        <Input id="git-app-id" type="text" autoComplete="off" spellCheck={false} value={scenario} placeholder={t("git.appIdPlaceholder")} onChange={(event) => { setScenario(event.target.value); setFailed(""); }} />
        <p className="fine">{t(repositoryChoice === "official" ? "git.appIdHintOfficial" : "git.appIdHintPersonal")}</p>
      </div>
      <details className="more git-version-override">
        <summary>{t("git.versionOverride")}</summary>
        <p className="fine">{t("git.versionOverrideHint")}</p>
        <div className="field">
          <label htmlFor="git-version">{t("git.versionOverrideLabel")}</label>
          <Input id="git-version" type="text" autoComplete="off" spellCheck={false} value={version} placeholder={t("git.versionPlaceholder")} onChange={(event) => { setVersion(event.target.value); setFailed(""); }} />
        </div>
      </details>
      <div className="field git-inline">
        <p className="field-label">{t("git.targetLabel")}</p>
        <Segments
          label={t("git.targetLabel")}
          value={buildTarget}
          options={[
            { id: "package", name: t("git.targetPackage") },
            { id: "desktop", name: t("git.targetDesktop") },
          ]}
          onChange={(choice) => { setBuildTarget(choice); setFailed(""); }}
        />
      </div>
      {buildTarget === "desktop" ? (
        <div className="field git-inline">
          <p className="field-label">{t("git.platform")}</p>
          <Segments
            label={t("git.platform")}
            value={platform}
            options={[
              { id: "linux", name: t("git.platformLinux") },
              { id: "windows", name: t("git.platformWindows") },
              { id: "macos", name: t("git.platformMacos") },
            ]}
            onChange={(choice) => { setPlatform(choice); setFailed(""); }}
          />
        </div>
      ) : null}
      {failed ? <Note tone="bad" icon="mind">{sentence(failed)}</Note> : null}
      <div className="acts git-actions">
        <Press type="button" look="main" disabled={!canInspect} onClick={() => { void inspect(); }}>{t(busy === "inspect" ? "git.inspecting" : "git.inspect")}</Press>
        <Go to="/apps/more" className="textlink">{t("act.notNow")}</Go>
      </div>
    </div>
  );
}

function InspectedSource({ inspection, failed, busy, mayRun, onExecute, onReset, resultRef }: {
  inspection: GitSourceInspection;
  failed: string;
  busy: string;
  mayRun: boolean;
  onExecute: () => void;
  onReset: () => void;
  resultRef: RefObject<HTMLElement>;
}) {
  const missingTools = inspection.requirements.filter((requirement) => isBuildTool(requirement.id) && !requirement.satisfied);
  const commit = inspection.reference?.commit ?? "";
  return (
    <section ref={resultRef} tabIndex={-1} aria-label={t("git.inspection")}>
      <Title sub={t("git.inspectionHint")}>{t("git.inspection")}</Title>
      <Facts facts={[
        [t("git.revision"), referenceLabel(inspection.reference)],
        [t("git.commit"), <code key="commit">{commit}</code>],
        [t("git.trust"), inspection.trust],
        [t("git.isolation"), inspection.isolation],
        [t("git.plan"), [inspection.buildTarget, inspection.platform, inspection.os, inspection.arch].filter(Boolean).join(" · ")],
        inspection.packaging && [t("git.packaging"), inspection.packaging],
        inspection.signing && [t("git.signing"), inspection.signing],
        [t("git.sourceTree"), inspection.scenarioTreeSha256],
        [t("git.sourceFiles"), String(inspection.fileCount)],
        [t("git.resolvedVersion"), inspection.scenarioVersion],
      ]} />
      <h2>{t("git.setup")}</h2>
      <ul className="facts">
        {inspection.requirements.map((requirement) => (
          <li key={requirement.id}>
            <b>{toolWord(requirement.id)}</b>
            <span>{requirement.satisfied ? t("git.ready") : t("git.notReady")}{requirement.detail ? ` · ${requirement.detail}` : ""}</span>
          </li>
        ))}
      </ul>
      {missingTools.length ? <Note tone="bad" icon="mind">{t("git.missingTools", { tools: missingTools.map((one) => toolWord(one.id)).join(", ") })}</Note> : null}
      {inspection.requiresStartupProof ? <Note icon="mind">{t("git.desktopNote")}</Note> : null}
      {failed ? <Note tone="bad" icon="mind">{sentence(failed)}</Note> : null}
      <div className="acts">
        <Press type="button" look="main" disabled={!mayRun || missingTools.length > 0} onClick={onExecute}>{t(busy === "execute" ? "git.building" : "git.build")}</Press>
        <Press type="button" look="quiet" onClick={onReset}>{t("git.another")}</Press>
      </div>
    </section>
  );
}

async function fileToBase64(file: File): Promise<string> {
  const bytes = new Uint8Array(await file.arrayBuffer());
  let binary = "";
  const chunk = 0x8000;
  for (let offset = 0; offset < bytes.length; offset += chunk) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + chunk));
  }
  return btoa(binary);
}

function BuiltSource({ result, desktop, failed, busy, mayRun, onReview, onBind, onReset }: {
  result: ExecuteGitSourceResponse;
  desktop: boolean;
  failed: string;
  busy: string;
  mayRun: boolean;
  onReview: () => void;
  onBind: (entry: File, archive: File, startup?: File) => void;
  onReset: () => void;
}) {
  const verified = result.status === "artifact_verified" && Boolean(result.packageHandle);
  const [entryFile, setEntryFile] = useState<File>();
  const [archiveFile, setArchiveFile] = useState<File>();
  const [startupFile, setStartupFile] = useState<File>();
  return (
    <section tabIndex={-1} aria-label={t("git.outcome")}>
      <Title sub={result.guidance}>{t("git.outcome")}</Title>
      <Facts facts={[
        [t("git.status"), result.status],
        [t("git.app"), result.appName || result.appId],
        [t("git.resolvedVersion"), result.version],
        [t("git.commit"), <code key="commit">{result.reference?.commit ?? ""}</code>],
        [t("git.isolation"), result.isolation],
        result.trust && [t("git.trust"), result.trust],
        result.artifact?.sizeBytes ? [t("git.packageSize"), size(result.artifact.sizeBytes)] : false,
        result.artifact?.entryName && [t("git.entry"), result.artifact.entryName],
        result.artifact?.signed !== undefined && [t("git.signed"), result.artifact.signed ? t("git.yes") : t("git.no")],
        desktop && result.artifact && [t("git.startupProof"), result.artifact.startupProof ? t("git.yes") : t("git.no")],
      ]} />
      {result.outstanding.length ? <Note icon="mind">{t("git.outstanding", { items: result.outstanding.join(", ") })}</Note> : null}
      {!verified ? <Note tone="bad" icon="mind">{t("git.notInstallable")}</Note> : null}
      {failed ? <Note tone="bad" icon="mind">{sentence(failed)}</Note> : null}
      <div className="acts">
        {verified ? <Press type="button" look="main" disabled={!mayRun} onClick={onReview}>{t(busy === "plan" ? "git.planning" : "git.review")}</Press> : null}
        <Press type="button" look="quiet" onClick={onReset}>{t("git.another")}</Press>
      </div>
      {!verified ? (
        <details className="more">
          <summary>{t("git.bindTitle")}</summary>
          <p className="fine">{t(desktop ? "git.bindHintDesktop" : "git.bindHint")}</p>
          <div className="field">
            <label>{t("git.bindEntry")}<input type="file" accept=".json,application/json" onChange={(event) => { setEntryFile(event.target.files?.[0]); }} /></label>
          </div>
          <div className="field">
            <label>{t("git.bindArchive")}<input type="file" accept=".gz,application/gzip,application/x-gzip" onChange={(event) => { setArchiveFile(event.target.files?.[0]); }} /></label>
          </div>
          {desktop ? (
            <div className="field">
              <label>{t("git.bindStartup")}<input type="file" accept=".json,application/json" onChange={(event) => { setStartupFile(event.target.files?.[0]); }} /></label>
              <p className="fine">{t("git.bindStartupHint")}</p>
            </div>
          ) : null}
          <div className="acts">
            <Press type="button" look="plain" disabled={!mayRun || !entryFile || !archiveFile || (desktop && !startupFile)} onClick={() => { if (entryFile && archiveFile && (!desktop || startupFile)) onBind(entryFile, archiveFile, startupFile); }}>{t(busy === "bind" ? "git.binding" : "git.bind")}</Press>
          </div>
        </details>
      ) : null}
    </section>
  );
}
