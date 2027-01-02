import { create } from "@bufbuild/protobuf";
import { Input } from "@vrooli/react-component-library/Input/1";
import {
  HostCatalogKind as Kind,
  HostCatalogOperation as Operation,
  HostCatalogState as State,
  type HostCatalogItem,
  type HostCatalogState,
  type HostRequirement,
  HostRequirementSchema,
  type ListHostCatalogResponse,
  type PortableMediaPlan,
  PortableMediaSource as MediaSource,
  type PortableMediaStatus,
} from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { useEffect, useId, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useHostCatalog } from "../../hooks/useHostCatalog";
import { useRefresh } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import {
  costText,
  hasOperation,
  itemLine,
  itemName,
  kindKey,
  kindLabel,
  matchesKind,
  matchesSearch,
  matchesStatus,
  type KindFilter,
  portableStatusLabel,
  privilegeLabel,
  riskLabel,
  sortItems,
  type SortKey,
  stateLabel,
  type StatusFilter,
} from "../../lib/hostCatalog";
import { reason } from "../../lib/refusal";
import { and, sentence, size } from "../../lib/words";
import { Act, Find, Press } from "../pieces/controls";
import { Back, type Fact, Facts, Loaded, Note, Title } from "../pieces/words";
import { AccountToolChooser, AccountToolReview } from "./AccountTool";
import { GuardSettings } from "./Guards";
import { selectors } from "../../consts/selectors";

function stateTone(state: HostCatalogState): "ok" | "warn" | "quiet" {
  if (state === State.READY) return "ok";
  if ([State.MISSING, State.CONTENT_MISMATCH, State.PERMISSION_DENIED, State.NOT_KNOWN].includes(state)) return "warn";
  return "quiet";
}

const asGuard = (item: HostCatalogItem): HostRequirement => create(HostRequirementSchema, {
  name: item.name,
  required: item.required,
  reason: item.reason,
  notes: item.notes,
  description: item.description,
  risk: item.risk,
  privilege: item.privilege,
  bundling: item.bundling,
  platforms: item.platforms,
  configSchema: item.configSchema,
  config: item.config,
  status: item.selected ? "opted_in" : "optional",
  detail: item.stateDetail,
  remediation: item.remediation,
  plainName: item.plainName,
  plainLine: item.plainLine,
});

interface Choice<T extends string> {
  id: T;
  name: string;
}

/** A labelled radio group laid out as readable cards, keyboard arrows included. */
function Choices<T extends string>({ label, value, options, onChange, disabled, wide }: {
  label: string;
  value: T;
  options: Choice<T>[];
  onChange: (id: T) => void;
  disabled?: boolean;
  /** Four across when there is room, two across on a phone. */
  wide?: boolean;
}) {
  const group = useId();
  return (
    <fieldset className={`adv-choices${wide ? " adv-choices-four" : ""}`} disabled={disabled}>
      <legend className="adv-legend">{label}</legend>
      {options.map((option) => (
        <label key={option.id}>
          <input type="radio" name={group} checked={option.id === value} onChange={() => { onChange(option.id); }} />
          <span>{option.name}</span>
        </label>
      ))}
    </fieldset>
  );
}

/** A path that wraps naturally between its own folder separators. */
function BreakablePath({ path }: { path: string }) {
  const parts = path.split(/([\\/])/).filter(Boolean);
  return (
    <code className="adv-path">
      {parts.map((part, index) => (
        <span key={`${index}-${part}`}>{part}{/[\\/]/.test(part) ? <wbr /> : null}</span>
      ))}
    </code>
  );
}

/** Optional tools, resources and safeguards, in one quiet place off the small setup. */
export function AdvancedSetup({ back = "/rules", first = false }: { back?: string; first?: boolean }) {
  const [review, setReview] = useState<ReviewStart>();
  const query = useHostCatalog();
  return (
    <>
      {(!review || !!query.error) && <Back to={back}>{t(back === "/welcome/ways" ? "title.ways" : "title.rules")}</Back>}
      <Loaded query={query}>{(catalog) =>
        <Catalog catalog={catalog} first={first} review={review} setReview={setReview} />
      }</Loaded>
    </>
  );
}

type SourceMode = "pinned" | "local";
interface PortableReviewStart {
  kind: "install" | "remove";
  source: MediaSource;
  archivePath: string;
}
interface AccountReviewStart {
  kind: "account";
  name: string;
  label: string;
}
type ReviewStart = PortableReviewStart | AccountReviewStart;

function Catalog({ catalog, first, review, setReview }: {
  catalog: ListHostCatalogResponse;
  first: boolean;
  review: ReviewStart | undefined;
  setReview: (step?: ReviewStart) => void;
}) {
  const api = useApi();
  const refresh = useRefresh();
  const stepRef = useRef<HTMLDivElement>(null);
  const [find, setFind] = useState("");
  const [kind, setKind] = useState<KindFilter>("all");
  const [status, setStatus] = useState<StatusFilter>("all");
  const [sort, setSort] = useState<SortKey>("suggested");
  const [sourceMode, setSourceMode] = useState<SourceMode>("pinned");
  const [archivePath, setArchivePath] = useState("");
  const [current, setCurrent] = useState<PortableMediaStatus>();
  const [checkBusy, setCheckBusy] = useState(false);
  const [checkError, setCheckError] = useState("");
  const items = catalog.items;
  const filtered = sortItems(items.filter((item) => matchesKind(item, kind) && matchesStatus(item, status) && matchesSearch(item, find)), sort);
  const narrowed = find.trim() !== "" || kind !== "all" || status !== "all" || sort !== "suggested";
  const clear = (): void => {
    setFind("");
    setKind("all");
    setStatus("all");
    setSort("suggested");
  };
  const checkAgain = async (): Promise<void> => {
    if (checkBusy) return;
    setCheckBusy(true);
    setCheckError("");
    try {
      const answer = await api.hostCatalog.recheckPortableMedia();
      if (answer.current) setCurrent(answer.current);
      await refresh();
    } catch (caught) {
      setCheckError(reason(caught) || t("advanced.media.checkFailed"));
    } finally {
      setCheckBusy(false);
    }
  };
  const openInstall = (): void => {
    setReview({
      kind: "install",
      source: sourceMode === "pinned" ? MediaSource.PINNED : MediaSource.LOCAL_ARCHIVE,
      archivePath: sourceMode === "local" ? archivePath.trim() : "",
    });
  };
  const openRemoval = (): void => {
    setReview({ kind: "remove", source: MediaSource.UNSPECIFIED, archivePath: "" });
  };
  const openAccountTool = (item: HostCatalogItem): void => {
    setReview({ kind: "account", name: item.name.trim(), label: itemName(item) });
  };

  useEffect(() => {
    const heading = stepRef.current?.querySelector<HTMLElement>("h1");
    heading?.focus({ preventScroll: true });
    stepRef.current?.scrollIntoView({ block: "start" });
  }, [review]);

  return (
    <div className="advanced-setup" ref={stepRef}>
      {review?.kind === "account" ? (
        <AccountToolReview
          name={review.name}
          label={review.label}
          onBack={() => { setReview(undefined); }}
        />
      ) : review ? (
        <ReviewStep
          start={review}
          onBack={() => { setReview(undefined); }}
          onCurrent={(next) => { setCurrent(next); }}
          onApplied={() => {
            setSourceMode("pinned");
            setArchivePath("");
            setCheckError("");
          }}
        />
      ) : (
        <>
          <Title sub={t("advanced.hint")}>{t("advanced.title")}</Title>
          <p className="fine">{t(first ? "advanced.accessSetup" : "advanced.accessRules")}</p>
          {catalog.catalogNote.trim() ? <Note tone="bad" icon="mind">{t("advanced.catalogNote", { note: sentence(catalog.catalogNote.trim()) })}</Note> : null}
          <Find testId={selectors.advanced.find} label={t("advanced.find")} value={find} onChange={setFind} />
          <Choices
            wide
            label={t("advanced.typeLabel")}
            value={kind}
            onChange={setKind}
            options={[
              { id: "all", name: t("advanced.all") },
              { id: "tool", name: t("advanced.tools") },
              { id: "resource", name: t("advanced.parts") },
              { id: "safeguard", name: t("advanced.safeguards") },
            ]}
          />
          <div className="advanced-filters">
            <label>
              {t("advanced.show")}
              <select value={status} onChange={(event) => { setStatus(event.target.value as StatusFilter); }}>
                <option value="all">{t("advanced.showAll")}</option>
                <option value="ready">{t("advanced.showReady")}</option>
                <option value="attention">{t("advanced.showAttention")}</option>
                <option value="unavailable">{t("advanced.showUnavailable")}</option>
              </select>
            </label>
            <label>
              {t("advanced.sort")}
              <select value={sort} onChange={(event) => { setSort(event.target.value as SortKey); }}>
                <option value="suggested">{t("advanced.sortSuggested")}</option>
                <option value="name">{t("advanced.sortName")}</option>
                <option value="attention">{t("advanced.sortAttention")}</option>
              </select>
            </label>
          </div>
          {items.length ? <p className="fine adv-count">{t("advanced.count", { shown: filtered.length, total: items.length })}</p> : null}
          {items.length === 0 ? <p className="sub">{t("advanced.noItems")}</p> : null}
          {items.length > 0 && filtered.length === 0 ? (
            <>
              <p className="sub">{t("advanced.noMatches")}</p>
              {narrowed ? <div className="acts"><button type="button" className="textbutton" onClick={clear}>{t("advanced.clear")}</button></div> : null}
            </>
          ) : null}
          {filtered.length ? (
            <ul className="list advanced-list">
              {filtered.map((item) => (
                <CatalogRow
                  key={item.id}
                  item={item}
                  onAccountReview={() => { openAccountTool(item); }}
                  portable={{
                    sourceMode,
                    archivePath,
                    current,
                    checkBusy,
                    checkError,
                    onSource: setSourceMode,
                    onPath: setArchivePath,
                    onReview: openInstall,
                    onRemove: openRemoval,
                    onCheck: () => { void checkAgain(); },
                  }}
                />
              ))}
            </ul>
          ) : null}
          {narrowed && filtered.length > 0 ? <div className="acts"><button type="button" className="textbutton" onClick={clear}>{t("advanced.clear")}</button></div> : null}
        </>
      )}
    </div>
  );
}

interface PortableChooserProps {
  sourceMode: SourceMode;
  archivePath: string;
  current?: PortableMediaStatus;
  checkBusy: boolean;
  checkError: string;
  onSource: (mode: SourceMode) => void;
  onPath: (value: string) => void;
  onReview: () => void;
  onRemove: () => void;
  onCheck: () => void;
}

function CatalogRow({ item, portable, onAccountReview }: { item: HostCatalogItem; portable?: PortableChooserProps; onAccountReview: () => void }) {
  const headingId = useId();
  const isPortable = hasOperation(item, Operation.PORTABLE_MEDIA) || item.id === "portable_ffmpeg";
  const isAccount = hasOperation(item, Operation.ACCOUNT_TOOL);
  const settings = item.kind === Kind.SAFEGUARD && hasOperation(item, Operation.SAFEGUARD_CONFIG);
  const detail = [
    item.stateDetail.trim() ? sentence(item.stateDetail.trim()) : "",
    item.remediation.trim() ? t("advanced.next", { remedy: sentence(item.remediation.trim()) }) : "",
  ].filter(Boolean).join(" ");
  const showDetail = !isPortable || [State.CONTENT_MISMATCH, State.PERMISSION_DENIED, State.UNSUPPORTED, State.NOT_APPLICABLE, State.NOT_KNOWN].includes(item.state);
  return (
    <li className="advanced-item" data-kind={kindKey(item.kind)}>
      <article className="advanced-card" aria-labelledby={headingId}>
        <div className="adv-top">
          <span className="adv-kind">{kindLabel(item.kind)}</span>
          <span className="adv-state" data-tone={stateTone(item.state)}>{stateLabel(item.state)}</span>
          <span className="adv-tag">{t(item.required ? "advanced.required" : item.selected ? "advanced.chosen" : "advanced.optional")}</span>
        </div>
        <h2 id={headingId}>{itemName(item)}</h2>
        {itemLine(item) ? <p className="adv-line">{sentence(itemLine(item))}</p> : null}
        <dl className="adv-facts">
          <div><dt>{t("advanced.cost")}</dt><dd>{costText(item)}</dd></div>
          {riskLabel(item.risk) ? <div><dt>{t("advanced.riskLabel")}</dt><dd>{riskLabel(item.risk)}</dd></div> : null}
          {privilegeLabel(item.privilege) ? <div><dt>{t("advanced.privilegeLabel")}</dt><dd>{privilegeLabel(item.privilege)}</dd></div> : null}
        </dl>
        {showDetail && detail ? <p className="fine adv-state-line">{detail}</p> : null}
        {item.reason.trim() ? <p className="fine">{t("advanced.reason", { reason: sentence(item.reason.trim()) })}</p> : null}
        {item.operations.length === 0 && item.actionability.trim() ? <p className="fine adv-actionability">{sentence(item.actionability.trim())}</p> : null}
        {isPortable && portable ? <PortableChooser item={item} {...portable} /> : null}
        {isAccount ? <AccountToolChooser item={item} onReview={onAccountReview} /> : null}
        {settings ? (
          <details className="more adv-settings">
            <summary>{t("advanced.settings")}</summary>
            <p className="fine">{t("advanced.settingsNote")}</p>
            <GuardSettings guard={asGuard(item)} />
          </details>
        ) : null}
      </article>
    </li>
  );
}

function PortableChooser({ item, sourceMode, archivePath, current, checkBusy, checkError, onSource, onPath, onReview, onRemove, onCheck }: PortableChooserProps & { item: HostCatalogItem }) {
  const { mayChange } = useChange();
  const fieldId = useId();
  const chosenPath = archivePath.trim();
  const ready = current ? current.status === "ready" : item.state === State.READY;
  const canReview = mayChange && !checkBusy && (sourceMode === "pinned" || chosenPath !== "");
  return (
    <div className="adv-media">
      {checkError ? <Note tone="bad" icon="mind">{sentence(checkError)}</Note> : null}
      {current ? (
        <p className="fine adv-media-status" role="status">
          <b>{portableStatusLabel(current.status)}</b>
          {current.detail.trim() ? ` ${sentence(current.detail.trim())}` : ""}
          {current.remediation.trim() ? ` ${sentence(current.remediation.trim())}` : ""}
        </p>
      ) : null}
      <Choices
        label={t("advanced.media.source")}
        value={sourceMode}
        onChange={onSource}
        disabled={checkBusy}
        options={[
          { id: "pinned", name: t("advanced.media.sourcePinned") },
          { id: "local", name: t("advanced.media.sourceLocal") },
        ]}
      />
      <p className="fine">{t(sourceMode === "pinned" ? "advanced.media.sourcePinnedNote" : "advanced.media.sourceLocalNote")}</p>
      {sourceMode === "local" ? (
        <div className="field adv-archive">
          <label htmlFor={fieldId}>{t("advanced.media.archivePath")}</label>
          <Input
            id={fieldId}
            type="text"
            autoComplete="off"
            spellCheck={false}
            value={archivePath}
            disabled={checkBusy}
            onChange={(event) => { onPath(event.target.value); }}
          />
          <p className="fine">{t("advanced.media.archivePathHint")}</p>
        </div>
      ) : null}
      <div className="acts adv-media-actions">
        <Press type="button" look="plain" small disabled={!canReview} onClick={onReview}>{t("advanced.media.review")}</Press>
        <Press type="button" look="quiet" small disabled={checkBusy} onClick={onCheck}>
          {t(checkBusy ? "advanced.media.checking" : "advanced.media.check")}
        </Press>
      </div>
      {ready ? (
        <div className="acts adv-remove-actions">
          <Press type="button" look="plain" small disabled={checkBusy || !mayChange} onClick={onRemove}>
            {t("advanced.removal.review")}
          </Press>
        </div>
      ) : null}
    </div>
  );
}

const planCost = (plan: PortableMediaPlan): string => {
  if (!plan.costKnown) return t("advanced.costUnknown");
  const parts: string[] = [];
  if (plan.downloadBytes > 0n) parts.push(t("advanced.costDownload", { size: size(plan.downloadBytes) }));
  if (plan.installBytes > 0n) parts.push(t("advanced.costInstall", { size: size(plan.installBytes) }));
  return parts.join(" · ") || t("advanced.costUnknown");
};

function ReviewStep({ start, onBack, onCurrent, onApplied }: {
  start: PortableReviewStart;
  onBack: () => void;
  onCurrent: (current: PortableMediaStatus) => void;
  onApplied: () => void;
}) {
  const api = useApi();
  const refresh = useRefresh();
  const { mayChange } = useChange();
  const remove = start.kind === "remove";
  const [plan, setPlan] = useState<PortableMediaPlan>();
  const [approved, setApproved] = useState(false);
  const [busy, setBusy] = useState<"plan" | "apply" | "check" | "">("plan");
  const [attempt, setAttempt] = useState(0);
  const [error, setError] = useState("");
  const [recovery, setRecovery] = useState("");
  const [outcome, setOutcome] = useState("");
  const [current, setCurrent] = useState<PortableMediaStatus>();

  useEffect(() => {
    let live = true;
    setBusy("plan");
    setPlan(undefined);
    setApproved(false);
    setError("");
    setRecovery("");
    setOutcome("");
    setCurrent(undefined);
    const ask = remove
      ? api.hostCatalog.planPortableMediaRemoval()
      : api.hostCatalog.planPortableMedia(start.source, start.archivePath);
    void ask.then((answer) => {
      if (!live) return;
      const action = answer.plan?.action ?? "";
      const allowed = remove ? action === "remove" || action === "blocked" : action === "install" || action === "keep" || action === "blocked";
      if (!answer.plan || !allowed) throw new Error(t(remove ? "advanced.removal.failed" : "advanced.media.reviewFailed"));
      setPlan(answer.plan);
    }).catch((caught: unknown) => {
      if (!live) return;
      setPlan(undefined);
      setError(reason(caught) || t(remove ? "advanced.removal.failed" : "advanced.media.reviewFailed"));
      setRecovery(remove ? t("advanced.removal.reviewAgainOnly") : t("advanced.media.reviewFailedRecovery"));
    }).finally(() => {
      if (live) setBusy("");
    });
    return () => { live = false; };
  }, [api, attempt, remove, start.archivePath, start.source]);

  const applyError = (caught: unknown): void => {
    const why = reason(caught) || t(remove ? "advanced.removal.failed" : "advanced.media.installFailed");
    setError(why);
    setRecovery(remove
      ? (/nothing was removed/i.test(why) ? t("advanced.removal.reviewAgainOnly") : t("advanced.removal.nothingRemovedReview"))
      : t("advanced.media.installFailed"));
  };

  const confirm = async (): Promise<void> => {
    if (!plan || !approved || !mayChange || busy !== "") return;
    const wanted = plan.action;
    if ((remove && wanted !== "remove") || (!remove && wanted !== "install")) return;
    setBusy("apply");
    setError("");
    setRecovery("");
    try {
      const answer = remove
        ? await api.hostCatalog.applyPortableMediaRemoval(plan.reviewSha256, true)
        : await api.hostCatalog.applyPortableMedia({
          source: start.source,
          archivePath: start.archivePath,
          reviewSha256: plan.reviewSha256,
          approve: true,
        });
      setPlan(undefined);
      setApproved(false);
      setOutcome(t(remove ? "advanced.removal.done" : answer.status === "already_installed" ? "advanced.media.alreadyInstalled" : "advanced.media.installed"));
      if (answer.current) {
        setCurrent(answer.current);
        onCurrent(answer.current);
      }
      if (!remove) onApplied();
      await refresh();
    } catch (caught) {
      setPlan(undefined);
      setApproved(false);
      applyError(caught);
      await refresh();
    } finally {
      setBusy("");
    }
  };

  const recheck = async (): Promise<void> => {
    if (busy !== "") return;
    setBusy("check");
    setError("");
    setRecovery("");
    try {
      const answer = await api.hostCatalog.recheckPortableMedia();
      if (answer.current) {
        setCurrent(answer.current);
        onCurrent(answer.current);
      }
      await refresh();
    } catch (caught) {
      setError(reason(caught) || t("advanced.media.checkFailed"));
      setRecovery(t("advanced.review.checkFailedRecovery"));
    } finally {
      setBusy("");
    }
  };

  const title = t(remove ? "advanced.review.removeTitle" : "advanced.review.installTitle");
  const hint = t(remove ? "advanced.review.removeHint" : "advanced.review.installHint");
  const blocked = plan?.action === "blocked";
  const keep = !remove && plan?.action === "keep";
  const actionable = Boolean(plan) && (remove ? plan?.action === "remove" : plan?.action === "install");
  const version = plan?.version.trim() ?? "";
  const from = plan
    ? plan.source === MediaSource.LOCAL_ARCHIVE
      ? (version ? t("advanced.media.fromLocal", { version }) : t("advanced.media.sourceLocal"))
      : (version ? t("advanced.media.fromDownload", { version }) : t("advanced.media.sourcePinned"))
    : "";
  const trust = plan ? t(plan.source === MediaSource.LOCAL_ARCHIVE ? "advanced.review.trustLocal" : "advanced.review.trustDownload") : "";
  const effects = plan ? [
    riskLabel(plan.risk),
    privilegeLabel(plan.privilege),
    t(plan.systemChanges ? "advanced.media.systemChanged" : "advanced.media.systemUnchanged"),
    t(plan.pathChanges ? "advanced.media.pathChanged" : "advanced.media.pathUnchanged"),
    t(plan.networkRequired ? "advanced.media.networkNeeded" : "advanced.media.networkNotNeeded"),
  ].filter(Boolean).map(sentence).join(" ") : "";
  const removalEffect = plan ? [
    riskLabel(plan.risk),
    privilegeLabel(plan.privilege),
    t("advanced.review.removeSafety"),
  ].filter(Boolean).map(sentence).join(" ") : "";
  const files = and(plan?.files.length ? plan.files : ["ffmpeg.exe", "ffprobe.exe"]);
  const details: Fact[] = plan ? [
    plan.summary.trim() ? [t("advanced.media.summary"), sentence(plan.summary.trim())] : undefined,
    remove
      ? (plan.sourceNote.trim() ? [t("advanced.removal.note"), sentence(plan.sourceNote.trim())] : undefined)
      : (plan.files.length ? [t("advanced.media.files"), plan.files.join(", ")] : undefined),
    plan.license.trim() ? [t("advanced.media.license"), plan.license] : undefined,
    remove
      ? [t("advanced.removal.reviewCode"), <code key="code">{plan.reviewSha256}</code>]
      : [t("advanced.media.decisionCode"), <code key="code">{plan.reviewSha256}</code>],
    !remove && plan.archiveSha256.trim() ? [t("advanced.media.archiveDigest"), <code key="digest">{plan.archiveSha256}</code>] : undefined,
  ] : [];

  return (
    <section className="adv-review" aria-label={title}>
      <div className="adv-review-top">
        <button type="button" className="back adv-review-back" disabled={busy === "apply"} onClick={onBack}>‹ {t("advanced.review.back")}</button>
        <Press type="button" look="quiet" small disabled={busy !== ""} onClick={() => { void recheck(); }}>
          {t(busy === "check" ? "advanced.media.checking" : "advanced.media.check")}
        </Press>
      </div>
      <Title sub={hint}>{title}</Title>
      {error ? <Note tone="bad" icon="mind">{sentence(error)} {recovery}</Note> : null}
      {outcome ? <div role="status"><Note>{outcome}</Note></div> : null}
      {current && !outcome ? (
        <p className="fine adv-media-status" role="status">
          <b>{portableStatusLabel(current.status)}</b>
          {current.detail.trim() ? ` ${sentence(current.detail.trim())}` : ""}
          {current.remediation.trim() ? ` ${sentence(current.remediation.trim())}` : ""}
        </p>
      ) : null}
      {busy === "plan" && !plan ? <p className="sub" role="status">{t("advanced.review.reviewing")}</p> : null}
      {plan ? (
        <>
          {blocked ? (
            <Note tone="bad" icon="mind">
              {t(remove ? "advanced.removal.unavailable" : "advanced.media.blocked")}
              {remove
                ? (plan.blockedReason.trim() ? ` ${sentence(plan.blockedReason.trim())}` : "")
                : (plan.blockedReason.trim() ? ` ${t("advanced.media.blockedReason", { reason: sentence(plan.blockedReason.trim()) })}` : "")}
            </Note>
          ) : null}
          {keep ? <Note>{t("advanced.media.keepNote")}</Note> : null}
          {actionable && remove ? (
            <>
              <dl className="adv-review-lines">
                <div><dt>{t("advanced.review.removesLabel")}</dt><dd>{t("advanced.review.removesValue", { files })}</dd></div>
                <div><dt>{t("advanced.review.whereRemoveLabel")}</dt><dd><BreakablePath path={plan.installDir.trim() || t("advanced.media.whereUnknown")} /></dd></div>
                <div><dt>{t("advanced.review.effectLabel")}</dt><dd>{removalEffect}</dd></div>
              </dl>
              <label className="check-row adv-approve">
                <input type="checkbox" checked={approved} disabled={busy !== "" || !mayChange} onChange={(event) => { setApproved(event.target.checked); }} />
                <span>{t("advanced.removal.approve")}</span>
              </label>
              <div className="acts adv-plan-actions">
                <Press type="button" look="main" disabled={!approved || !mayChange || busy !== ""} onClick={() => { void confirm(); }}>
                  {t(busy === "apply" ? "advanced.removal.removing" : "advanced.removal.confirm")}
                </Press>
                <Act type="button" look="quiet" small disabled={busy === "apply"} onPress={onBack}>{t("advanced.removal.cancel")}</Act>
              </div>
            </>
          ) : null}
          {actionable && !remove ? (
            <>
              <dl className="adv-review-lines">
                <div><dt>{t("advanced.review.costLabel")}</dt><dd>{planCost(plan)}</dd></div>
                <div><dt>{t("advanced.review.fromLabel")}</dt><dd>{sentence(from)} {trust}</dd></div>
                <div><dt>{t("advanced.review.whereLabel")}</dt><dd><BreakablePath path={plan.installDir.trim() || t("advanced.media.whereUnknown")} /></dd></div>
                <div><dt>{t("advanced.review.safetyLabel")}</dt><dd>{effects}</dd></div>
              </dl>
              <label className="check-row adv-approve">
                <input type="checkbox" checked={approved} disabled={busy !== "" || !mayChange} onChange={(event) => { setApproved(event.target.checked); }} />
                <span>{t("advanced.media.approve")}</span>
              </label>
              <div className="acts adv-plan-actions">
                <Press type="button" look="main" disabled={!approved || !mayChange || busy !== ""} onClick={() => { void confirm(); }}>
                  {t(busy === "apply" ? "advanced.media.installing" : "advanced.media.install")}
                </Press>
                <Act type="button" look="quiet" small disabled={busy === "apply"} onPress={onBack}>{t("advanced.media.cancel")}</Act>
              </div>
            </>
          ) : null}
          {details.length ? (
            <details className="more">
              <summary>{t("advanced.media.facts")}</summary>
              <Facts facts={details} />
            </details>
          ) : null}
          {!actionable ? (
            <div className="acts adv-plan-actions">
              {blocked ? (
                <Press type="button" look="plain" small disabled={busy !== "" || !mayChange} onClick={() => { setAttempt((value) => value + 1); }}>{t("advanced.review.reviewAgain")}</Press>
              ) : null}
              <Act type="button" look="quiet" small disabled={busy === "apply"} onPress={onBack}>{t("advanced.review.back")}</Act>
            </div>
          ) : null}
        </>
      ) : null}
      {!plan && busy !== "plan" ? (
        <div className="acts adv-plan-actions">
          <Press type="button" look="main" disabled={busy !== "" || !mayChange} onClick={() => { setAttempt((value) => value + 1); }}>{t("advanced.review.reviewAgain")}</Press>
          <Act type="button" look="quiet" small disabled={busy === "apply"} onPress={onBack}>{t("advanced.review.back")}</Act>
        </div>
      ) : null}
      {outcome ? (
        <div className="acts adv-plan-actions">
          <Press type="button" look="main" onClick={onBack}>{t("advanced.review.done")}</Press>
        </div>
      ) : null}
    </section>
  );
}
