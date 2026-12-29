import { Input } from "@vrooli/react-component-library/Input/1";
import type {
  FullSetupDependency,
  FullSetupOutcome,
  FullSetupPlan,
  FullSetupReadiness,
  FullSetupRemoval,
  GetFullSetupResponse,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { type RefObject, useEffect, useId, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useRefresh } from "../../hooks/useLibrary";
import { useFullSetup } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { reason } from "../../lib/refusal";
import { capital, sentence, size } from "../../lib/words";
import { Act, Go, Press, Segments } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title, Words } from "../pieces/words";

const EXACT_TAG = /^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$/;

const short = (digest: string): string => (digest.length > 12 ? `${digest.slice(0, 12)}…` : digest);

const stateKey = (state: string): string => (["absent", "partial", "damaged", "installed", "ready", "conflict", "managed-minimal", "unsupported"].includes(state) ? state : "absent");

const clean = (value: string): string => value.trim();

const toolName = (name: string): string => {
  const raw = clean(name);
  return raw ? capital(raw) : t("fullSetup.aTool");
};

const reasonOf = (parts: string[]): string => {
  const said = parts.map(clean).filter(Boolean).map(sentence).join(" ");
  return said || t("fullSetup.neededReason");
};

const dependencyProfile = (requiredBy: string): "development" | "production" | "other" => {
  const raw = clean(requiredBy).toLowerCase();
  if (raw.includes("development")) return "development";
  if (raw.includes("production")) return "production";
  return "other";
};

const dependencyDetail = (dependency: FullSetupDependency): string => {
  const use = t(`fullSetup.dependencyFor.${dependencyProfile(dependency.requiredBy)}`);
  if (dependency.present) return use;
  const raw = clean(dependency.detail).toLowerCase();
  const notFound = raw === "" || raw.includes("not found");
  return `${use} ${t(notFound ? "fullSetup.dependencyMissing" : "fullSetup.dependencyUnchecked")}`;
};

const missingTools = (missing: string[], dependencies: FullSetupDependency[]): string => {
  const names = missing.map((id) => {
    const found = dependencies.find((dependency) => dependency.name === id);
    return toolName(found?.name || id);
  });
  return names.length ? names.join(", ") : t("fullSetup.aTool");
};

const profileKey = (profile: string): string => (profile === "development" || profile === "production" ? profile : "other");

const profileName = (profile: string): string => (profileKey(profile) === "other" ? profile : t(`fullSetup.profile.${profileKey(profile)}`));

const HOST_OS = ["windows", "linux", "darwin"];
const HOST_ARCH = ["amd64", "x86_64", "arm64", "aarch64"];

const hostName = (os: string, arch: string): string => {
  const osKey = clean(os).toLowerCase();
  const archKey = clean(arch).toLowerCase();
  const system = HOST_OS.includes(osKey) ? t(`fullSetup.hostOs.${osKey}`) : capital(clean(os));
  const archWord = HOST_ARCH.includes(archKey) ? t(`fullSetup.hostArch.${archKey}`) : clean(arch);
  return [system, archWord ? `(${archWord})` : ""].join(" ").trim();
};

interface ReviewInput {
  sourceId: string;
  version: string;
  revision: string;
  publisher: string;
  profile: string;
  noResources: boolean;
  runSetup: boolean;
}

interface Asked extends ReviewInput {
  plan: FullSetupPlan;
}

type RetryAction = { kind: "review"; input: ReviewInput } | { kind: "verify" };

/** The optional full local or developer copy: measured, reviewed and confirmed for this account. */
export function FullSetup({ back = "/rules/ways" }: { back?: string }) {
  return (
    <>
      <Back to={back}>{t("title.ways")}</Back>
      <Loaded query={useFullSetup()}>{(status) => <Full status={status} />}</Loaded>
    </>
  );
}

function Full({ status }: { status: GetFullSetupResponse }) {
  const api = useApi();
  const { mayChange } = useChange();
  const refresh = useRefresh();
  const fieldId = useId();
  const [sourceId, setSourceId] = useState("");
  const [profile, setProfile] = useState("");
  const [customTag, setCustomTag] = useState("");
  const [customOpen, setCustomOpen] = useState(false);
  const [runSetup, setRunSetup] = useState(true);
  const [noResources, setNoResources] = useState(false);
  const [asked, setAsked] = useState<Asked>();
  const [outcome, setOutcome] = useState<FullSetupOutcome>();
  const [checked, setChecked] = useState("");
  const [failed, setFailed] = useState("");
  const [retry, setRetry] = useState<RetryAction>();
  const [busy, setBusy] = useState(false);
  const planRef = useRef<HTMLElement>(null);
  const outcomeRef = useRef<HTMLElement>(null);

  const state = status.readiness?.state || "absent";
  const key = stateKey(state);
  const readiness = status.readiness;
  const fallbackSource = status.defaultSourceId || status.sources[0]?.id || "";
  const chosenSource = sourceId || fallbackSource;
  const chosenProfile = profile || (status.profiles.includes("production") ? "production" : status.profiles[0] || "");
  const chosenSourceInfo = status.sources.find((one) => one.id === chosenSource);
  const recommended = status.suggestedVersion.trim();
  const customValid = EXACT_TAG.test(customTag.trim());
  const version = customOpen ? (customValid ? customTag.trim() : "") : recommended;
  const shownKey = status.supported ? key : "unsupported";
  const canInstall = status.supported && ["absent", "partial", "damaged"].includes(key);
  const lookOnly = !mayChange;
  const profileHint = profileKey(chosenProfile) === "other" ? "" : t(`fullSetup.profileHint.${profileKey(chosenProfile)}`);

  const clearReview = (): void => {
    setAsked(undefined);
    setFailed("");
    setRetry(undefined);
    setChecked("");
  };

  const inputOf = (): ReviewInput => ({
    sourceId: chosenSource,
    version: version.trim(),
    revision: "",
    publisher: "",
    profile: chosenProfile,
    noResources,
    runSetup,
  });

  const review = async (input: ReviewInput): Promise<void> => {
    if (!input.version || !input.profile || !input.sourceId || busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setAsked(undefined);
    setOutcome(undefined);
    setChecked("");
    try {
      const answer = await api.setup.reviewFullSetup(input);
      if (!answer.plan) throw new Error(t("fullSetup.failed"));
      setAsked({ ...input, plan: answer.plan });
    } catch (error) {
      setFailed(reason(error) || t("fullSetup.failed"));
      setRetry({ kind: "review", input });
    } finally {
      setBusy(false);
    }
  };

  const confirm = async (): Promise<void> => {
    if (!asked || busy) return;
    const snapshot = asked;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setChecked("");
    try {
      const answer = await api.setup.confirmFullSetup({
        sourceId: snapshot.sourceId,
        version: snapshot.version,
        revision: snapshot.revision,
        publisher: snapshot.publisher,
        profile: snapshot.profile,
        noResources: snapshot.noResources,
        runSetup: snapshot.runSetup,
        reviewSha256: snapshot.plan.reviewSha256,
      });
      setAsked(undefined);
      if (answer.outcome) setOutcome(answer.outcome);
      setCustomTag("");
      setCustomOpen(false);
      await refresh();
    } catch (error) {
      setAsked(undefined);
      setFailed(reason(error) || t("fullSetup.changed"));
      setRetry({ kind: "review", input: snapshot });
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const verify = async (): Promise<void> => {
    if (busy) return;
    setBusy(true);
    setFailed("");
    setRetry(undefined);
    setChecked("");
    try {
      const answer = await api.setup.verifyFullSetup();
      if (!answer.readiness) throw new Error(t("fullSetup.failed"));
      setChecked(answer.readiness.message ? sentence(answer.readiness.message) : t("fullSetup.checked"));
      await refresh();
    } catch (error) {
      setFailed(reason(error) || t("fullSetup.failed"));
      setRetry({ kind: "verify" });
    } finally {
      setBusy(false);
    }
  };

  const retryNow = (): void => {
    const action = retry;
    if (!action || busy) return;
    setRetry(undefined);
    if (action.kind === "review") { void review(action.input); return; }
    void verify();
  };

  const openCustom = (): void => {
    setCustomTag(recommended);
    setCustomOpen(true);
    clearReview();
  };

  const closeCustom = (): void => {
    setCustomOpen(false);
    setCustomTag("");
    clearReview();
  };

  const outcomeReady = Boolean(outcome?.verification?.ready);

  useEffect(() => {
    if (asked) planRef.current?.scrollIntoView({ block: "nearest" });
  }, [asked]);

  useEffect(() => {
    if (outcome) outcomeRef.current?.scrollIntoView({ block: "nearest" });
  }, [outcome]);

  return (
    <div className="full-setup">
      <Title sub={t("fullSetup.hint")}>{t(shownKey === "absent" ? "fullSetup.title" : `fullSetup.state.${shownKey}`)}</Title>
      {status.targetOs ? <p className="fine host">{t("fullSetup.host", { host: hostName(status.targetOs, status.targetArch) })}</p> : null}
      {!status.supported ? (
        <Note tone="bad" icon="mind">
          {sentence(t("fullSetup.state.unsupported"))}
          {clean(status.detail) && status.detail !== t("fullSetup.state.unsupported") ? ` ${sentence(status.detail)}` : ""}
        </Note>
      ) : !outcome ? (
        <p className="fine">{t(`fullSetup.stateHint.${key}`)}</p>
      ) : null}
      {checked ? <Note>{checked}</Note> : null}
      {failed ? <Note tone="bad" icon="mind">{failed}</Note> : null}
      {retry ? (
        <div className="acts full-setup-retry">
          <Press type="button" look="plain" small disabled={busy || !mayChange} onClick={retryNow}>{t("fullSetup.tryAgain")}</Press>
        </div>
      ) : null}

      {outcome ? <Outcome outcome={outcome} ready={outcomeReady} innerRef={outcomeRef} /> : null}

      {readiness && status.supported ? <Readiness readiness={readiness} /> : null}

      {readiness && status.supported && readiness.blockers.length ? (
        <section aria-label={t("fullSetup.blockers")}>
          <h2>{t("fullSetup.blockers")}</h2>
          <ul className="list tight">
            {readiness.blockers.map((blocker) => <li key={`${blocker.code}-${blocker.detail}`}><Note tone="bad" icon="mind">{sentence(blocker.detail)}</Note></li>)}
          </ul>
        </section>
      ) : null}

      {status.supported ? (
        <section aria-label={t("fullSetup.choices")}>
          {canInstall ? (
            <>
            {status.profiles.length ? (
              <div className="field">
                <p className="field-label">{t("fullSetup.profileLabel")}</p>
                <Segments
                  label={t("fullSetup.profileLabel")}
                  value={chosenProfile}
                  options={status.profiles.map((id) => ({ id, name: profileName(id) }))}
                  onChange={(id) => { setProfile(id); clearReview(); setOutcome(undefined); }}
                />
                {profileHint ? <p className="fine">{profileHint}</p> : null}
              </div>
            ) : null}

            {status.sources.length ? (
              <div className="field">
                <p className="field-label">{t("fullSetup.source")}</p>
                {status.sources.length > 1 ? (
                  <Segments
                    label={t("fullSetup.source")}
                    value={chosenSource}
                    options={status.sources.map((source) => ({ id: source.id, name: source.name || source.id }))}
                    onChange={(id) => { setSourceId(id); clearReview(); setOutcome(undefined); }}
                  />
                ) : (
                  <p className="managed-source">{chosenSourceInfo?.name || chosenSource}</p>
                )}
                {chosenSourceInfo?.detail ? <p className="fine">{sentence(chosenSourceInfo.detail)}</p> : null}
              </div>
            ) : null}

              <form
                className="field"
                onSubmit={(event) => {
                  event.preventDefault();
                  if (!version) return;
                  void review(inputOf());
                }}
              >
                <div className="field">
                  {recommended && !customOpen ? (
                    <>
                      <p className="field-label">{t("fullSetup.recommendedRelease")}</p>
                      <p className="managed-release-value"><code>{recommended}</code></p>
                      <p className="fine">{t("fullSetup.recommendedFrom")}</p>
                    </>
                  ) : customOpen ? (
                    <>
                      <label htmlFor={fieldId}>{t("fullSetup.releaseTag")}</label>
                      <Input
                        id={fieldId}
                        type="text"
                        autoComplete="off"
                        spellCheck={false}
                        value={customTag}
                        placeholder={t("managed.tagPlaceholder")}
                        onChange={(event) => { setCustomTag(event.target.value); clearReview(); setOutcome(undefined); }}
                      />
                      <p className="fine">{t("managed.tagHint")}</p>
                    </>
                  ) : (
                    <p className="fine">{t("fullSetup.noRecommended")}</p>
                  )}
                </div>
                <details className="more">
                  <summary>{t("fullSetup.moreChoices")}</summary>
                  <label className="check-row">
                    <input type="checkbox" checked={runSetup} onChange={(event) => { setRunSetup(event.target.checked); clearReview(); setOutcome(undefined); }} />
                    <span>{t("fullSetup.runSetup")}</span>
                  </label>
                  <p className="fine">{t("fullSetup.runSetupHint")}</p>
                  <label className="check-row">
                    <input type="checkbox" checked={noResources} onChange={(event) => { setNoResources(event.target.checked); clearReview(); setOutcome(undefined); }} />
                    <span>{t("fullSetup.skipExtras")}</span>
                  </label>
                  <p className="fine">{t("fullSetup.skipExtrasHint")}</p>
                </details>
                <div className="acts">
                  <Press type="submit" look="main" disabled={lookOnly || busy || !version || !chosenProfile || !chosenSource}>
                    {t("fullSetup.reviewInstall")}
                  </Press>
                  {recommended && !customOpen ? (
                    <Press type="button" look="quiet" small disabled={busy} onClick={openCustom}>{t("managed.useCustomTag")}</Press>
                  ) : null}
                  {customOpen && recommended ? (
                    <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.useRecommended", { version: recommended })}</Press>
                  ) : null}
                  {customOpen && !recommended ? (
                    <Press type="button" look="quiet" small disabled={busy} onClick={closeCustom}>{t("managed.cancel")}</Press>
                  ) : null}
                  {!recommended && !customOpen ? (
                    <Press type="button" look="plain" disabled={busy} onClick={openCustom}>{t("managed.enterTag")}</Press>
                  ) : null}
                </div>
              </form>
            </>
          ) : null}

          <div className="acts">
            <Press type="button" look="plain" disabled={busy} onClick={() => { void verify(); }}>{t("fullSetup.checkAgain")}</Press>
          </div>
        </section>
      ) : null}

      {asked ? (
        <section ref={planRef} aria-label={t("fullSetup.plan")}>
          <h2>{t("fullSetup.plan")}</h2>
          <Planned asked={asked} sourceName={status.sources.find((one) => one.id === asked.sourceId)?.name || asked.sourceId} />
          <div className="acts">
            <Act look="main" disabled={busy || !mayChange || asked.plan.blockers.length > 0 || !asked.plan.supported || asked.plan.state === "blocked"} onPress={() => { void confirm(); }}>
              {t(asked.plan.state === "repairing" ? "fullSetup.confirmRepair" : asked.plan.state === "recovering" ? "fullSetup.confirmRecover" : "fullSetup.confirmInstall")}
            </Act>
            <Press type="button" look="quiet" small disabled={busy} onClick={() => { setAsked(undefined); }}>{t("managed.cancel")}</Press>
          </div>
        </section>
      ) : null}
    </div>
  );
}

function Readiness({ readiness }: { readiness: FullSetupReadiness }) {
  const missing = readiness.missingDependencies;
  return (
    <section aria-label={t("fullSetup.now")}>
      {missing.length ? (
        <Note tone="bad" icon="mind">{t("fullSetup.missingTools", { tools: missingTools(missing, readiness.dependencies) })}</Note>
      ) : null}
      {readiness.version || readiness.profile ? (
        <Facts
          facts={[
            readiness.version && [t("managed.version"), readiness.version],
            readiness.profile && [t("fullSetup.profileLabel"), profileName(readiness.profile)],
          ]}
        />
      ) : null}
      {readiness.binaryPath || readiness.sourceRoot ? (
        <details className="more">
          <summary>{t("fullSetup.installPaths")}</summary>
          <Facts
            facts={[
              readiness.binaryPath && [t("managed.where"), readiness.binaryPath],
              readiness.sourceRoot && [t("fullSetup.sourceWhere"), readiness.sourceRoot],
            ]}
          />
        </details>
      ) : null}
      {readiness.dependencies.length ? (
        <details className="more" open={!readiness.ready}>
          <summary>{t("fullSetup.needs")}</summary>
          <DependencyList dependencies={readiness.dependencies} />
        </details>
      ) : null}
      {readiness.checks.length ? (
        <details className="more" open={!readiness.ready}>
          <summary>{t("fullSetup.checks")}</summary>
          <ul className="list tight">
            {readiness.checks.map((check) => (
              <li key={check.id}>
                <Words name={check.label.trim() || check.id} note={check.detail.trim() || t("fullSetup.checkDetailUnknown")} />
                <span className="side">{t(check.ok ? "fullSetup.works" : "fullSetup.notRight")}</span>
              </li>
            ))}
          </ul>
        </details>
      ) : null}
      {["installed", "ready"].includes(readiness.state) ? <RemovalEntry removal={readiness.removal} /> : null}
    </section>
  );
}

function DependencyList({ dependencies }: { dependencies: FullSetupDependency[] }) {
  return (
    <>
      <ul className="list tight">
        {dependencies.map((dependency) => (
          <li key={`${dependency.name}-${dependency.requiredBy}`}>
            <Words name={toolName(dependency.name)} note={dependencyDetail(dependency)} />
            <span className="side">{t(dependency.present ? "fullSetup.found" : "fullSetup.missing")}</span>
          </li>
        ))}
      </ul>
      <details className="more dependency-proof">
        <summary>{t("fullSetup.dependencyProof")}</summary>
        {dependencies.map((dependency) => (
          <p className="fine" key={`${dependency.name}-${dependency.requiredBy}-proof`}>
            <b>{`${toolName(dependency.name)} ·`}</b>{" "}
            <code>{clean(dependency.requiredBy) || t("fullSetup.dependencyRequiredBy")}</code>{" · "}
            <code>{clean(dependency.detail) || t("fullSetup.checkDetailUnknown")}</code>
          </p>
        ))}
      </details>
    </>
  );
}

function RemovalEntry({ removal }: { removal?: FullSetupRemoval }) {
  const missing = removal?.missingOwnership.filter((item) => clean(item) !== "") ?? [];
  return (
    <div className="acts">
      <p className="fine">{t("fullSetup.removalNote")}</p>
      {removal && !removal.compatible && clean(removal.detail) ? <p className="fine">{sentence(removal.detail)}</p> : null}
      {missing.length ? <p className="fine">{t("fullSetup.missingOwnerList", { items: missing.join(", ") })}</p> : null}
      <Go to="/rules/leaving" className="textbutton">{t("fullSetup.removalEntry")}</Go>
    </div>
  );
}

function Outcome({ outcome, ready, innerRef }: { outcome: FullSetupOutcome; ready: boolean; innerRef: RefObject<HTMLElement> }) {
  const verification = outcome.verification;
  return (
    <section ref={innerRef} aria-label={t("fullSetup.result")}>
      <h2>{t("fullSetup.result")}</h2>
      <Note tone={outcome.complete && ready ? undefined : "bad"} icon={outcome.complete && ready ? "tick" : "mind"}>
        {clean(outcome.message) ? sentence(outcome.message) : t(outcome.complete && ready ? "fullSetup.done" : "fullSetup.notReady")}
      </Note>
      {!outcome.complete ? <p className="fine">{t("fullSetup.partialResult")}</p> : null}
      {outcome.setupRan ? <p className="fine">{t("fullSetup.setupRan", { code: outcome.setupExitCode })}</p> : null}
      {verification?.missingDependencies.length ? (
        <p className="fine">{t("fullSetup.stillMissing", { tools: missingTools(verification.missingDependencies, verification.dependencies) })}</p>
      ) : null}
      {outcome.complete ? <RemovalEntry removal={verification?.removal} /> : null}
    </section>
  );
}

function Planned({ asked, sourceName }: { asked: Asked; sourceName: string }) {
  const { plan } = asked;
  const release = plan.release;
  const footprint = plan.footprint;
  const acquisition = plan.acquisition;
  const hasSizes = Boolean(acquisition && (acquisition.downloadBytes || acquisition.localBytes || acquisition.reuseBytes || acquisition.totalBytes)) ||
    Boolean(footprint && (footprint.sourceArchiveBytes || footprint.sourceExpandedBytes || footprint.installedBytes || footprint.reserveBytes || footprint.volumes.length));
  const unknowns = footprint?.unknowns ?? [];
  const dependencies = plan.dependencies;
  const boundaries = plan.approvalBoundaries;
  const removal = plan.removal;
  type PlanCost = { label: string; value: string; detail?: string };
  const costItems: Array<PlanCost | undefined> = [
    acquisition && acquisition.downloadBytes > 0n ? { label: t("managed.download"), value: size(acquisition.downloadBytes) } : undefined,
    acquisition && acquisition.localBytes > 0n ? { label: t("managed.local"), value: size(acquisition.localBytes) } : undefined,
    acquisition && acquisition.reuseBytes > 0n ? { label: t("managed.reuse"), value: size(acquisition.reuseBytes) } : undefined,
    footprint && footprint.installedBytes > 0n ? { label: t("managed.retained"), value: size(footprint.installedBytes) } : undefined,
    ...(footprint?.volumes ?? []).map((volume): PlanCost => ({
      label: t("managed.volume", { uses: volume.uses.join(", "), drive: volume.drive }),
      value: size(volume.peakBytes + volume.reserveBytes),
      detail: t("fullSetup.volumeKeep", { reserve: size(volume.reserveBytes), free: size(volume.freeBytes) }),
    })),
  ];
  const costs = costItems.filter((cost): cost is PlanCost => Boolean(cost));
  return (
    <>
      <Facts
        facts={[
          release?.version && [t("managed.version"), release.version],
          sourceName && [t("fullSetup.source"), sourceName],
          plan.profile && [t("fullSetup.profileLabel"), profileName(plan.profile)],
          plan.state === "repairing" && [t("fullSetup.repairPlan"), t("managed.yes")],
          plan.state === "recovering" && [t("fullSetup.recoverPlan"), t("managed.yes")],
        ]}
      />
      {costs.length ? (
        <ul className="plan-costs" aria-label={t("fullSetup.costs")}>
          {costs.map((cost) => (
            <li key={cost.label}>
              <b>{cost.label}</b>
              <strong>{cost.value}</strong>
              {cost.detail ? <span>{cost.detail}</span> : null}
            </li>
          ))}
        </ul>
      ) : null}
      {!hasSizes && !unknowns.length ? <p className="fine">{t("fullSetup.unknownSizes")}</p> : null}
      {plan.blockers.length ? (
        <div role="alert">
          {plan.blockers.map((blocker) => (
            <Note key={`${blocker.code}-${blocker.detail}`} tone="bad" icon="mind">
              {sentence(clean(blocker.detail) || clean(blocker.code) || t("fullSetup.blockedReason"))}
            </Note>
          ))}
        </div>
      ) : null}
      <details className="more full-details">
        <summary>{t("fullSetup.details")}</summary>
        <Facts
          facts={[
            release?.revision && [t("managed.build"), short(release.revision)],
            acquisition && acquisition.totalBytes > 0n && [t("fullSetup.totalFiles"), size(acquisition.totalBytes)],
            footprint && footprint.sourceArchiveBytes > 0n && [t("fullSetup.sourceArchive"), size(footprint.sourceArchiveBytes)],
            footprint && footprint.sourceExpandedBytes > 0n && [t("fullSetup.sourceExpanded"), size(footprint.sourceExpandedBytes)],
            footprint && footprint.reserveBytes > 0n && [t("fullSetup.reserve"), size(footprint.reserveBytes)],
            [t("managed.reviewDigest"), <code key="digest">{plan.reviewSha256}</code>],
          ]}
        />
      </details>
      {dependencies.length ? (
        <details className="more" open>
          <summary>{t("fullSetup.needs")}</summary>
          <DependencyList dependencies={dependencies} />
        </details>
      ) : null}
      {unknowns.length ? (
        <details className="more" open>
          <summary>{t("fullSetup.unknown")}</summary>
          <ul className="list tight">
            {unknowns.map((unknown) => (
              <li key={`${unknown.item}-${unknown.why}`}>
                <Words name={clean(unknown.item) || t("fullSetup.unknownItem")} note={clean(unknown.why) || t("fullSetup.unknownWhy")} />
              </li>
            ))}
          </ul>
        </details>
      ) : null}
      {boundaries.length ? (
        <details className="more" open>
          <summary>{t("fullSetup.notIncluded")}</summary>
          <ul className="list tight">
            {boundaries.map((boundary) => {
              const detail = clean(boundary.detail) || t("fullSetup.aBoundary");
              const scope = clean(boundary.scope) || clean(boundary.code);
              return (
                <li key={`${boundary.code}-${detail}`}>
                  <Words name={sentence(detail)} note={scope || undefined} />
                  <span className="side">{t(boundary.included ? "fullSetup.included" : boundary.requiresSeparateApproval ? "fullSetup.separate" : "fullSetup.noted")}</span>
                </li>
              );
            })}
          </ul>
        </details>
      ) : null}
      {removal ? (
        <details className="more">
          <summary>{t("fullSetup.later")}</summary>
          <p className="fine">{reasonOf([removal.detail])}</p>
          {clean(removal.owner) ? <p className="fine">{t("fullSetup.removalOwner", { owner: sentence(removal.owner) })}</p> : null}
          {removal.separateApproval ? <p className="fine">{t("fullSetup.removalSeparate")}</p> : null}
          {removal.keepsAppData ? <p className="fine">{t("fullSetup.removalKeeps")}</p> : null}
          {!removal.compatible && removal.missingOwnership.length ? <p className="fine">{t("fullSetup.missingOwnerList", { items: removal.missingOwnership.join(", ") })}</p> : null}
        </details>
      ) : null}
      <p className="fine">{t(plan.state === "repairing" ? "fullSetup.noteRepair" : plan.state === "recovering" ? "fullSetup.noteRecover" : "fullSetup.noteInstall")}</p>
    </>
  );
}
