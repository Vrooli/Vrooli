import { Evidence } from "./Evidence";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "react-router-dom";
import { ArrowLeft, Image, Play } from "lucide-react";
import { request } from "@/api/client";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { Badge } from "./common";

import { type Comparison, type Report, matchingChecks, path, queryKey, useVerifications } from "./checks";

function viewportLabel(viewport: string) {
  return viewport === "desktop" || viewport === "mobile" ? viewport : "unknown";
}

function checkLabel(name: string) {
  switch (name) {
    case "page": return "checkPage";
    case "console": return "consoleLogs";
    case "network": return "networkEvents";
    case "accessibility": return "checkAccessibility";
    case "layout": return "checkLayout";
    case "expect_text": return "checkText";
    case "interaction": return "checkButton";
    default: return "checks";
  }
}

function unavailableHint(reason?: string) {
  switch (reason) {
    case "worker_assets_unavailable": return "checkAssets";
    case "worker_unavailable": case "browser_unavailable": return "checkSandbox";
    case "interaction_blocked": return "checkButtonScope";
    case "target_not_public": case "request_blocked": case "redirect_blocked": return "checkTargetScope";
    case "website_unreachable": case "navigation_unavailable": return "checkAddress";
    case "request_limit": case "resource_too_large": case "transfer_limit": return "checkResources";
    case "execution_timeout": return "checkPageTimeout";
    default: return "checkInterrupted";
  }
}

export function NewCheck({ close }: { close: () => void }) {
  const { t } = useTranslation("workbench");
  const cache = useQueryClient(), navigate = useNavigate();
  const [url, choose] = useState("fixture://healthy");
  const [profile, set] = useState("standard");
  const [click, test] = useState(true);
  const [key, reset] = useState(() => crypto.randomUUID());
  const run = useMutation({
    mutationFn: () => request<Report>(path, {
      method: "POST", headers: { "Idempotency-Key": key },
      body: JSON.stringify({ url, profile, expect_text: "Ready", interaction: click ? { click: "Show details", expect_text: "Details" } : undefined }),
    }),
    onSuccess: report => { void cache.invalidateQueries({queryKey}); navigate("/runs?verification=" + encodeURIComponent(report.id)); },
  });
  return <Sheet title={t("useSample")} close={close}>
    <fieldset className="stack" disabled={run.isPending} onChange={() => reset(crypto.randomUUID())}>
      <p className="muted">{t("checkScope")}</p>
      <label className="field">{t("target")}<select value={url} onChange={e => choose(e.target.value)}>
        <option value="fixture://healthy">{t("healthyPage")}</option><option value="fixture://broken">{t("brokenPage")}</option>
      </select></label>
      <label className="field">{t("checkProfile")}<select value={profile} onChange={e => set(e.target.value)}>
        <option value="quick">{t("quick")}</option><option value="standard">{t("standardCheck")}</option>
      </select></label>
      <label className="row"><input type="checkbox" checked={click} onChange={e => test(e.target.checked)} />{t("checkInteraction")}</label>
      <Failure error={run.error} />
      <button className="primary" onClick={() => run.mutate()}><Play size={17} />{t("runCheck")}</button>
      {run.isPending && <Loading />}
    </fieldset>
  </Sheet>;
}

function CompareRuns({ current }: { current: Report }) {
  const { t, i18n } = useTranslation("workbench");
  const [previous, choose] = useState("");
  const history = useVerifications();
  const choices = matchingChecks(current, history.data ?? []);
  const match = choices.find(item => item.id === previous);
  const diff = useQuery({
    queryKey: [...queryKey, current.id, "compare", previous], retry: false, enabled: !!match,
    queryFn: async ({signal}) => {
      const result = await request<Comparison>(
        path + "/" + encodeURIComponent(current.id) + "/compare/" + encodeURIComponent(previous), {signal},
      );
      if (result.previous_id !== previous || result.current_id !== current.id) throw new Error(t("invalidEvidence"));
      return result;
    },
  });
  if (history.error) return <Failure heading={t("compare")} error={history.error} retry={() => void history.refetch()} />;
  if (!choices.length) return null;
  return <details className="wb-details">
    <summary>{t("compare")}</summary>
    <div className="stack">
      <label className="field">{t("compareWith")}
        <select value={previous} onChange={e => choose(e.target.value)}>
          <option value="">—</option>
          {choices.map(item => <option key={item.id} value={item.id} title={item.id}>
            {t(item.status === "passed" ? "passed" : "failed")} · {new Date(item.started_at).toLocaleString(i18n.language, {dateStyle:"short", timeStyle:"medium", hourCycle:"h23"})}
          </option>)}
        </select>
      </label>
      <small>{t("matchingChecks")}</small>
      <Failure error={diff.error} retry={() => void diff.refetch()} />
      {diff.isLoading && <Loading />}
      {match && diff.data && <>
        <div className="row wrap">
          {(["regressions","fixes","unchanged"] as const).map(key =>
            <strong className="pill" key={key}>{t(key)} · {diff.data[key]}</strong>)}
        </div>
        {diff.data.changes.map(({before, after, action}, i) => <div className="item stack tight" key={i}>
          <strong>{t(viewportLabel(after.viewport))} · {t(checkLabel(after.name))}</strong>
          <span className="row wrap">{t("before")} <Badge status={before.status} /><span dir="auto">{before.detail}</span></span>
          <span className="row wrap">{t("after")} <Badge status={after.status} /><span dir="auto">{after.detail}</span></span>
          <p dir="auto">{action}</p>
        </div>)}
        <strong>{t("screensChanged")} · {diff.data.evidence.filter(e => e.changed).length}</strong>
        {diff.data.evidence.filter(e => e.changed).map(({before, after}, i) =>
          <div className="item row wrap" key={i}>
            <strong className="grow">{t(viewportLabel(after.viewport))}</strong>
            {Date.parse(match.evidence_expires_at) > Date.now() && before.path === path + "/" + previous + "/evidence/" + before.viewport &&
              <Evidence title={t("before")} label={t("before")} src={before.path} digest={before.sha256} />}
            {Date.parse(current.evidence_expires_at) > Date.now() && after.path === path + "/" + current.id + "/evidence/" + after.viewport &&
              <Evidence title={t("after")} label={t("after")} src={after.path} digest={after.sha256} />}
          </div>)}
        <Link className="button" to={"/runs?verification=" + encodeURIComponent(previous)}>{t("previousReport")}</Link>
      </>}
    </div>
  </details>;
}

export function Verification({ id, back }: { id: string; back: string }) {
  const { t, i18n } = useTranslation("workbench");
  const report = useQuery({
    queryKey: [...queryKey, id], retry: false,
    queryFn: ({signal}) => request<Report>(path + "/" + encodeURIComponent(id), {signal}),
    refetchInterval: q => q.state.data?.status === "running" ? 2000 : false,
  });
  const r = report.data;
  const checks = r?.checks ?? [];
  const sample = r?.url === "fixture://healthy" ? "healthyPage" : r?.url === "fixture://broken" ? "brokenPage" : undefined;
  const expired = !!r && Date.parse(r.evidence_expires_at) <= Date.now();
  return <div className="stack">
    <div><Link className="button ghost" to={back}><ArrowLeft size={16} />{t("allRuns")}</Link></div>
    <Failure error={report.error} retry={() => void report.refetch()} />
    {report.isLoading && <Loading />}
    {r && <>
      <h1 dir="auto">{sample ? t(sample) : r.url}</h1>
      <div className="wb-split">
        <section className="panel stack">
          <div className="stack tight">
            <h2 aria-live="polite">{checks.length ? t("checksPassed", { passed: checks.filter(c => c.status === "passed").length, total: checks.length })
              : t(r.status === "running" ? "running" : "checkIncomplete")}</h2>
            {r.status === "unavailable" && <p className="wb-hint">{t(unavailableHint(r.reason))}</p>}
            {r.status === "failed" && <p>{t(sample === "brokenPage" ? "checkBrokenSample" : "checkDefect")}</p>}
          </div>
          {!!r.evidence?.length && <div className="stack tight">
            {!expired && <div className="row wrap">
              {r.evidence.map(ev => ev.path === path + "/" + id + "/evidence/" + ev.viewport &&
                <Evidence key={ev.path} src={ev.path} title={t(viewportLabel(ev.viewport))} digest={ev.sha256}
                  label={<><Image size={16} aria-hidden /><span className="sr-only">{t("viewEvidence")} · </span>
                    {t(viewportLabel(ev.viewport))} <small dir="ltr">{ev.width} × {ev.height}</small></>} />)}
            </div>}
            <small>{expired ? t("evidenceExpired") : t("evidenceExpires") + " · " + new Date(r.evidence_expires_at).toLocaleString(i18n.language)}</small>
          </div>}
          {!!checks.length && <CompareRuns key={id} current={r} />}
          {!!checks.length && <div>
            {checks.map((check, i) => <div key={i} className="item row">
              <div className="grow"><strong>{t(checkLabel(check.name))} · {t(viewportLabel(check.viewport))}</strong><p dir="auto">{check.detail}</p></div>
              <Badge status={check.status} />
            </div>)}
          </div>}
        </section>
        <aside className="wb-hero stack"><span className="eyebrow">{t("verification")}</span>
          <h2><Badge status={r.status} /></h2>
          {sample && <p dir="ltr">{r.url}</p>}
          {r.browser && <p dir="auto">{r.browser}</p>}
          <p>{t(r.profile === "quick" ? "quick" : "standardCheck")}</p>
          {r.status !== "running" && <p>{t("ms", {value: r.duration_ms})} · {t("requests")} · {r.requests}</p>}
          <p>{new Date(r.started_at).toLocaleString(i18n.language)}</p>
        </aside>
      </div>
    </>}
  </div>;
}
