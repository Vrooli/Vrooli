import type { AccountToolPlan, HostCatalogItem } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { useEffect, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { useChange } from "../../hooks/useChange";
import { useRefresh } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { accountReasonLabel, itemName } from "../../lib/hostCatalog";
import { reason } from "../../lib/refusal";
import { sentence, size } from "../../lib/words";
import { Act, Press } from "../pieces/controls";
import { type Fact, Facts, Note, Title } from "../pieces/words";

/** One clear review action for a tool the catalog explicitly marks as an account tool. */
export function AccountToolChooser({ item, onReview }: { item: HostCatalogItem; onReview: () => void }) {
  const { mayChange } = useChange();
  const name = itemName(item);
  return (
    <div className="adv-media adv-account">
      <div className="acts adv-media-actions">
        <Press type="button" look="plain" small disabled={!mayChange || item.name.trim() === ""} onClick={onReview}>
          {t("advanced.account.review", { name })}
        </Press>
      </div>
    </div>
  );
}

type Busy = "" | "plan" | "apply";

/** Review and separately confirm one optional tool for the person's own account. */
export function AccountToolReview({ name, label, onBack }: { name: string; label: string; onBack: () => void }) {
  const api = useApi();
  const refresh = useRefresh();
  const { mayChange } = useChange();
  const [plan, setPlan] = useState<AccountToolPlan>();
  const [approved, setApproved] = useState(false);
  const [busy, setBusy] = useState<Busy>("plan");
  const [attempt, setAttempt] = useState(0);
  const [error, setError] = useState("");
  const [recovery, setRecovery] = useState("");
  const [current, setCurrent] = useState<AccountToolPlan>();
  const applying = useRef(false);
  const asking = useRef(0);

  useEffect(() => {
    let live = true;
    const ticket = ++asking.current;
    setBusy("plan");
    setPlan(undefined);
    setApproved(false);
    setError("");
    setRecovery("");
    setCurrent(undefined);
    void api.hostCatalog.planAccountTool(name).then((answer) => {
      if (!live || asking.current !== ticket) return;
      const next = answer.plan;
      if (!next || !["install", "keep", "blocked"].includes(next.action)) throw new Error(t("advanced.account.reviewFailed"));
      setPlan(next);
    }).catch((caught: unknown) => {
      if (!live || asking.current !== ticket) return;
      setPlan(undefined);
      setError(reason(caught) || t("advanced.account.reviewFailed"));
      setRecovery(t("advanced.account.recovery"));
    }).finally(() => {
      if (live && asking.current === ticket) setBusy("");
    });
    return () => { live = false; };
  }, [api, attempt, name]);

  const recheck = (): void => {
    if (busy === "apply" || busy === "plan") return;
    setAttempt((value) => value + 1);
  };

  const confirm = async (): Promise<void> => {
    if (!plan || plan.action !== "install" || !approved || !mayChange || busy !== "" || applying.current) return;
    applying.current = true;
    setBusy("apply");
    setError("");
    setRecovery("");
    try {
      const answer = await api.hostCatalog.applyAccountTool({ name, reviewSha256: plan.reviewSha256, approve: true });
      const readback = answer.current;
      setPlan(undefined);
      setApproved(false);
      if (!readback || readback.action !== "keep") {
        setCurrent(undefined);
        setError(t("advanced.account.failed"));
        setRecovery(t("advanced.account.recovery"));
      } else {
        setCurrent(readback);
      }
      await refresh().catch(() => undefined);
    } catch (caught) {
      setPlan(undefined);
      setApproved(false);
      setCurrent(undefined);
      setError(reason(caught) || t("advanced.account.failed"));
      setRecovery(t("advanced.account.recovery"));
      await refresh().catch(() => undefined);
    } finally {
      applying.current = false;
      setBusy("");
    }
  };

  const title = t("advanced.account.title", { name: label });
  const hint = t("advanced.account.hint");
  const blocked = plan?.action === "blocked";
  const keep = plan?.action === "keep";
  const actionable = plan?.action === "install";
  const version = plan?.version.trim() ?? "";
  const readbackVersion = current?.version.trim() ?? "";
  const details: Fact[] = plan ? [
    plan.sha256.trim() ? [t("advanced.account.fileCode"), <code key="file">{plan.sha256.trim()}</code>] : undefined,
    plan.reviewSha256.trim() ? [t("advanced.account.reviewCode"), <code key="review">{plan.reviewSha256.trim()}</code>] : undefined,
  ] : [];

  return (
    <section className="adv-review" aria-label={title}>
      <div className="adv-review-top">
        <button type="button" className="back adv-review-back" disabled={busy === "apply"} onClick={onBack}>‹ {t("advanced.review.back")}</button>
        <Press type="button" look="quiet" small disabled={busy !== ""} onClick={recheck}>
          {t(busy === "plan" ? "advanced.account.checking" : "advanced.account.check")}
        </Press>
      </div>
      <Title sub={hint}>{title}</Title>
      {error ? <Note tone="bad" icon="mind">{sentence(error)} {recovery}</Note> : null}
      {current ? (
        <div role="status">
          <Note>
            {readbackVersion
              ? t("advanced.account.done", { name: label, version: readbackVersion })
              : t("advanced.account.doneNoVersion", { name: label })}
          </Note>
        </div>
      ) : null}
      {busy === "plan" && !plan ? <p className="sub" role="status">{t("advanced.account.reviewing")}</p> : null}
      {plan ? (
        <>
          {blocked ? (
            <Note tone="bad" icon="mind">
              {t("advanced.account.blocked", { name: label })}
              {plan.reason.trim() ? ` ${accountReasonLabel(plan.reason)}` : ""}
            </Note>
          ) : null}
          {keep ? (
            <div role="status">
              <Note>
                {version
                  ? t("advanced.account.keep", { name: label, version })
                  : t("advanced.account.keepNoVersion", { name: label })}
              </Note>
            </div>
          ) : null}
          {actionable ? (
            <>
              <dl className="adv-review-lines">
                <div><dt>{t("advanced.account.versionLabel")}</dt><dd>{version || t("advanced.account.versionUnknown")}</dd></div>
                <div>
                  <dt>{t("advanced.account.downloadLabel")}</dt>
                  <dd>{plan.downloadBytes > 0n ? t("advanced.account.download", { size: size(plan.downloadBytes) }) : t("advanced.account.downloadNone")}</dd>
                </div>
                <div><dt>{t("advanced.account.storageLabel")}</dt><dd>{t("advanced.account.storage", { size: size(plan.installedBytes) })}</dd></div>
                <div><dt>{t("advanced.account.spaceLabel")}</dt><dd>{t("advanced.account.space", { size: size(plan.requiredBytes) })}</dd></div>
                <div><dt>{t("advanced.account.scopeLabel")}</dt><dd>{t("advanced.account.scope")}</dd></div>
              </dl>
              <label className="check-row adv-approve">
                <input
                  type="checkbox"
                  checked={approved}
                  disabled={busy !== "" || !mayChange}
                  onChange={(event) => { setApproved(event.target.checked); }}
                />
                <span>{t("advanced.account.approve", { name: label })}</span>
              </label>
              <div className="acts adv-plan-actions">
                <Press type="button" look="main" disabled={!approved || !mayChange || busy !== ""} onClick={() => { void confirm(); }}>
                  {t(busy === "apply" ? "advanced.account.adding" : "advanced.account.confirm", { name: label })}
                </Press>
                <Act type="button" look="quiet" small disabled={busy === "apply"} onPress={onBack}>{t("advanced.account.cancel")}</Act>
              </div>
            </>
          ) : null}
          {details.length ? (
            <details className="more">
              <summary>{t("advanced.account.details")}</summary>
              <Facts facts={details} />
            </details>
          ) : null}
          {!actionable ? (
            <div className="acts adv-plan-actions">
              <Press type="button" look="plain" small disabled={busy !== "" || !mayChange} onClick={recheck}>{t("advanced.account.reviewAgain")}</Press>
              <Act type="button" look="quiet" small disabled={busy === "apply"} onPress={onBack}>{t("advanced.review.back")}</Act>
            </div>
          ) : null}
        </>
      ) : null}
      {!plan && !current && busy === "" ? (
        <div className="acts adv-plan-actions">
          <Press type="button" look="main" disabled={!mayChange} onClick={recheck}>{t("advanced.account.reviewAgain")}</Press>
          <Act type="button" look="quiet" small onPress={onBack}>{t("advanced.review.back")}</Act>
        </div>
      ) : null}
      {current ? (
        <div className="acts adv-plan-actions">
          <Press type="button" look="main" onClick={onBack}>{t("advanced.review.done")}</Press>
        </div>
      ) : null}
    </section>
  );
}
