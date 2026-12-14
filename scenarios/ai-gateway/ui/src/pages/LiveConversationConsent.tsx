import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { issueLiveConsent, listLiveConsent, LiveConsentSessionRequired, revokeLiveConsent, type LiveConsentGrant } from "../api/liveConsent";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatDate, formatNumber } from "../i18n/format";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";


const copy = strings.pages.settings.liveConsent;
const durations = [1, 7, 30];
const actionClass = "min-h-10 rounded-control border border-app-border px-3 text-sm font-medium disabled:opacity-50";
const fieldClass = "min-h-10 rounded-control border border-app-border bg-app-surface px-3 text-sm";
type Availability = "loading" | "signed-out" | "ready" | "error";

export function LiveConversationConsent() {
  const { t } = useTranslation();
  const [availability, setAvailability] = useState<Availability>("loading");
  const [grants, setGrants] = useState<LiveConsentGrant[]>([]);
  const [days, setDays] = useState(1);
  const [approved, setApproved] = useState(false);
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState<{ id: string; value: string } | null>(null);
  const [visible, setVisible] = useState(false);
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState("");
  const reader = useRef<AbortController | null>(null);
  const mounted = useRef(false);
  const visibilityEpoch = useRef(0);

  const clearReceipt = useCallback(() => {
    visibilityEpoch.current++;
    setReceipt(null);
    setVisible(false);
  }, []);

  const refresh = useCallback(() => {
    reader.current?.abort();
    const controller = new AbortController();
    reader.current = controller;
    setAvailability("loading");
    setApproved(false);
    void listLiveConsent(controller.signal).then((items) => {
      if (controller.signal.aborted) return;
      setGrants(items);
      setAvailability("ready");
    }).catch((error: unknown) => {
      if (controller.signal.aborted) return;
      clearReceipt();
      setGrants([]);
      setAvailability(error instanceof LiveConsentSessionRequired ? "signed-out" : "error");
    });
  }, [clearReceipt]);

  useEffect(() => {
    mounted.current = true;
    refresh();
    function onVisibility() {
      if (document.visibilityState === "hidden") clearReceipt();
      else refresh();
    }
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("pagehide", clearReceipt);
    return () => {
      mounted.current = false;
      reader.current?.abort();
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("pagehide", clearReceipt);
    };
  }, [clearReceipt, refresh]);

  async function grant(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!approved || availability !== "ready" || busy) return;
    clearReceipt();
    const epoch = visibilityEpoch.current;
    setBusy(true);
    setApproved(false);
    setNotice("");
    setProblem("");
    try {
      const issued = await issueLiveConsent(days);
      if (!mounted.current) return;
      if (visibilityEpoch.current === epoch && document.visibilityState !== "hidden") {
        setGrants((items) => [issued.grant, ...items.filter((item) => item.id !== issued.grant.id)]);
        setReceipt({ id: issued.grant.id, value: issued.receipt });
        setNotice(t(copy.issued));
      } else {
        refresh();
        setNotice(t(copy.receiptHidden));
      }
    } catch (error: unknown) {
      if (!mounted.current) return;
      if (error instanceof LiveConsentSessionRequired) refresh();
      else setProblem(t(copy.issueError));
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  async function revoke(id: string) {
    if (availability !== "ready" || busy) return;
    const epoch = visibilityEpoch.current;
    setBusy(true);
    setNotice("");
    setProblem("");
    try {
      await revokeLiveConsent(id);
      if (!mounted.current) return;
      if (visibilityEpoch.current === epoch) {
        if (receipt?.id === id) clearReceipt();
        setGrants((items) => items.map((item) => item.id === id ? { ...item, revoked: true } : item));
      } else refresh();
      setNotice(t(copy.revoked));
    } catch (error: unknown) {
      if (!mounted.current) return;
      if (error instanceof LiveConsentSessionRequired) refresh();
      else setProblem(t(copy.revokeError));
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  async function copyReceipt() {
    if (!receipt) return;
    setProblem("");
    try {
      await navigator.clipboard.writeText(receipt.value);
      setNotice(t(copy.copied));
    } catch {
      setVisible(true);
      setProblem(t(copy.copyError));
    }
  }

  return (
    <section id="live-conversation-consent" className="rounded-panel border border-app-border bg-app-surface p-4" aria-labelledby="live-consent-heading">
      <h3 id="live-consent-heading" className="font-semibold">{t(copy.heading)}</h3>
      <p className="mt-1 max-w-3xl text-sm text-app-muted-foreground">{t(copy.description)}</p>
      {availability !== "ready" ? (
        <div className="mt-3 flex flex-wrap items-center gap-3 text-sm">
          <p role="status">{t(availability === "loading" ? copy.loading : availability === "signed-out" ? copy.signIn : copy.readError)}</p>
          {availability !== "loading" && <RclButton type="button" className={actionClass} onClick={refresh}>{t(copy.refresh)}</RclButton>}
        </div>
      ) : (
        <>
          <form className="mt-4 grid gap-3" onSubmit={(event) => void grant(event)}>
            <label htmlFor="live-consent-duration" className="flex flex-wrap items-center gap-2 text-sm">
              {t(copy.duration)}
              <RclSelect options={[...durations.map((duration) => ({ value: String(duration), label: String(t(duration === 1 ? copy.oneDay : copy.days, { duration: formatNumber(duration) })) }))]} id="live-consent-duration" className={fieldClass} value={days} disabled={busy}
                onValueChange={(selectedValue) => { setDays(Number(selectedValue)); setApproved(false); }}></RclSelect>
            </label>
            <RclCheckbox className="flex items-start gap-2 text-sm" label={<>{t(copy.approval)}</>} checked={approved} disabled={busy} onChange={(event) => setApproved(event.target.checked)} />
            <RclButton type="submit" className={`${actionClass} justify-self-start bg-app-primary text-app-primary-foreground`} disabled={busy || !approved}>
              {t(copy.issue)}
            </RclButton>
          </form>
          {receipt && (
            <div className="mt-4 grid gap-2 rounded-control border border-app-border p-3 text-sm">
              <label htmlFor="live-consent-receipt">{t(copy.receipt)}</label>
              <RclInput id="live-consent-receipt" aria-label={t(copy.receipt)} className={fieldClass} type={visible ? "text" : "password"}
                value={receipt.value} readOnly autoComplete="off" spellCheck={false} />
              <p className="text-app-muted-foreground">{t(copy.receiptHint)}</p>
              <div className="flex flex-wrap gap-2">
                <RclButton type="button" className={actionClass} onClick={() => void copyReceipt()}>{t(copy.copy)}</RclButton>
                <RclButton type="button" className={actionClass} onClick={() => setVisible(!visible)}>{t(visible ? copy.hide : copy.show)}</RclButton>
                <RclButton type="button" className={actionClass} onClick={clearReceipt}>{t(copy.close)}</RclButton>
              </div>
            </div>
          )}
          <h4 className="mt-5 text-sm font-semibold">{t(copy.grants)}</h4>
          {grants.length === 0 ? <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.empty)}</p> : (
            <ul className="mt-2 grid gap-2 text-sm">
              {grants.map(({ id, expiresAt, revoked }) => {
                const expired = Date.parse(expiresAt) <= Date.now();
                const date = formatDate(new Date(expiresAt), { dateStyle: "medium", timeStyle: "medium" });
                return (
                  <li key={id} className="flex flex-wrap items-center justify-between gap-2 rounded-control border border-app-border p-2">
                    <span>{t(revoked ? copy.revoked : expired ? copy.expired : copy.active)} · {t(copy.expiry)} <time dateTime={expiresAt}>{date}</time></span>
                    {!expired && !revoked && <RclButton type="button" className={actionClass} disabled={busy}
                      aria-label={t(copy.revokeGrant, { date })} onClick={() => void revoke(id)}>{t(copy.revoke)}</RclButton>}
                  </li>
                );
              })}
            </ul>
          )}
        </>
      )}
      {notice && <p role="status" className="mt-3 text-sm">{notice}</p>}
      {problem && <p role="alert" className="mt-3 text-sm text-app-danger">{problem}</p>}
    </section>
  );
}
