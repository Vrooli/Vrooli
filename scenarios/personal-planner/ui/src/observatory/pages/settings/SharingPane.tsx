import { useState, type FormEvent } from "react";
import { useHref, useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { formatDate } from "../../../i18n/format";
import { useWorkspaceSession } from "../../../features/access/workspaceSession";
import { Projection } from "../../../features/sharing/Projection";
import { DEFAULT_SHARE_FIELDS, PUBLIC_TEXT_FIELDS, SHARE_FIELDS, isStalePreview, useCreateShare, useIssuedShares, usePreviewShare, useRevokeShare, useShareables, type IssuedShare, type PublicTextField, type ShareField, type ShareInput } from "../../data/sharing";
import { reasonOf } from "../../data/rpcErrors";
import { addDays, isoOf } from "../../model/time";
import { useToast } from "../../state/toast";
import { LoadError, PageLoading } from "../../ui/states";
import type { PaneProps } from "./SettingsPage";

const copy = strings.observatory.settings.sharing;
const share = strings.pages.sharing;
/** Field labels keyed by the data layer's field names. */
const FIELD_LABEL = {
  result: share.result, promisedBoundary: share.promisedBoundary, status: share.status, updatedAt: share.updatedAt, forecast: share.forecast,
  criteria: share.criteria, reason: share.reason, note: share.note, history: share.history,
} as const satisfies Record<ShareField, string>;
const DEFAULT_EXPIRY_DAYS = 7;
const CODE_PATTERN = "[0-9a-fA-F]{64}";
/** The recipient code is 64 hex characters; the row shows its ends. */
const shortCode = (code: string) => (code.length > 12 ? `${code.slice(0, 4)}…${code.slice(-4)}`.toUpperCase() : code.toUpperCase());

async function copyText(value: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(value);
    return true;
  } catch {
    return false;
  }
}

export function SharingPane({ open }: PaneProps) {
  const { t } = useTranslation();
  const toast = useToast();
  const session = useWorkspaceSession();
  const issued = useIssuedShares();
  const active = issued.data?.filter((s) => s.state === "active").length ?? 0;
  return (
    <>
      <div className="set-row">
        <div className="lab">{t(copy.share)}<small>{active ? t(copy.shareActive, { count: active }) : t(copy.shareHint)}</small></div>
        <button type="button" className="btn sm" onClick={() => open("share")}>{t(copy.shareButton)}</button>
      </div>
      <div className="set-row">
        <div className="lab">{t(copy.sharedWithYou)}<small>{t(copy.sharedHint)}</small></div>
        <button type="button" className="btn sm" onClick={() => open("shared")}>{t(copy.view)}</button>
      </div>
      {session ? (
        <div className="set-row">
          <div className="lab">{t(copy.recipient)}<small>{t(copy.recipientHint)}</small></div>
          <span className="field" title={session.workspace}>{shortCode(session.workspace)}</span>
          <button type="button" className="btn sm" onClick={() => void copyText(session.workspace).then((ok) => toast(t(ok ? copy.copied : copy.copyFailed)))}>{t(copy.copy)}</button>
        </div>
      ) : null}
    </>
  );
}

/** Choose promises, the fields they reveal and who sees them; preview exactly what they will see; then share. */
export function ShareFlow() {
  const { t } = useTranslation();
  const toast = useToast();
  const shareables = useShareables();
  const preview = usePreviewShare();
  const create = useCreateShare();
  const [recipientCode, setRecipientCode] = useState("");
  const [expires, setExpires] = useState(() => addDays(isoOf(new Date()), DEFAULT_EXPIRY_DAYS));
  const [fields, setFields] = useState<readonly ShareField[]>(DEFAULT_SHARE_FIELDS);
  const [selected, setSelected] = useState<ReadonlyMap<string, Partial<Record<PublicTextField, string>>>>(new Map());

  const input = (): ShareInput => ({
    recipientCode, fields,
    expiresAt: new Date(`${expires}T23:59:00`),
    records: [...selected].map(([commitmentId, text]) => ({ commitmentId, text })),
  });
  const reset = () => { preview.reset(); create.reset(); };
  const toggleRecord = (id: string, on: boolean) => {
    const next = new Map(selected);
    if (on) next.set(id, {}); else next.delete(id);
    setSelected(next);
    reset();
  };
  const submit = (e: FormEvent) => { e.preventDefault(); create.reset(); preview.mutate(input()); };
  const publish = () => {
    if (!preview.data) return;
    create.mutate({ input: input(), digest: preview.data.digest }, {
      onSuccess: () => { toast(t(copy.created)); setSelected(new Map()); setRecipientCode(""); preview.reset(); },
      onError: (error) => toast(isStalePreview(error) ? t(share.previewChanged) : t(copy.failed, { message: reasonOf(error) })),
    });
  };

  if (shareables.isPending) return <PageLoading />;
  if (shareables.isError) return <LoadError error={shareables.error} onRetry={() => void shareables.refetch()} />;

  return (
    <>
      {shareables.data.length === 0 ? <p className="muted">{t(share.noCommitments)}</p> : (
        <form onSubmit={submit}>
          <label className="field-row"><span>{t(share.recipientCode)}</span>
            <input className="field" required autoComplete="off" spellCheck={false} pattern={CODE_PATTERN} value={recipientCode}
              onChange={(e) => { setRecipientCode(e.target.value.trim()); reset(); }} />
          </label>
          <label className="field-row"><span>{t(copy.until)}</span>
            <input className="field" type="date" required min={isoOf(new Date())} value={expires} onChange={(e) => { setExpires(e.target.value); reset(); }} />
          </label>
          <div className="label" style={{ marginTop: 16 }}>{t(share.records)}</div>
          {shareables.data.map((c) => (
            <div key={c.id} className="set-row" style={{ display: "block" }}>
              <label className="row"><input type="checkbox" checked={selected.has(c.id)} onChange={(e) => toggleRecord(c.id, e.target.checked)} />{c.title}</label>
              {selected.has(c.id) ? PUBLIC_TEXT_FIELDS.filter((f) => fields.includes(f)).map((f) => (
                <label key={f} className="field-row"><span>{t(share.publicField, { field: t(FIELD_LABEL[f]) })}</span>
                  <input className="field" required maxLength={500} value={selected.get(c.id)?.[f] ?? ""}
                    onChange={(e) => { setSelected(new Map(selected).set(c.id, { ...selected.get(c.id), [f]: e.target.value })); reset(); }} />
                </label>
              )) : null}
            </div>
          ))}
          <div className="label" style={{ marginTop: 16 }}>{t(share.fieldMask)}</div>
          <p className="muted" style={{ fontSize: 13, margin: "4px 0 8px" }}>{t(share.fieldHint)}</p>
          <div className="row" style={{ flexWrap: "wrap", gap: "6px 14px" }}>
            {SHARE_FIELDS.map((f) => (
              <label key={f} className="row" style={{ gap: 6, fontSize: 13.5 }}>
                <input type="checkbox" checked={fields.includes(f)} onChange={(e) => { setFields(e.target.checked ? [...fields, f] : fields.filter((x) => x !== f)); reset(); }} />
                {t(FIELD_LABEL[f])}
              </label>
            ))}
          </div>
          <div className="row" style={{ marginTop: 16 }}>
            <button type="submit" className="btn" disabled={!selected.size || !fields.length || preview.isPending}>{t(share.preview)}</button>
            {preview.data ? <button type="button" className="btn primary" disabled={create.isPending} onClick={publish}>{t(share.create)}</button> : null}
          </div>
          {preview.isError ? <p role="alert" className="muted">{t(share.previewFailed)}</p> : null}
          {preview.data ? <div style={{ marginTop: 14 }}><Projection projection={preview.data.projection} /></div> : null}
        </form>
      )}
      <Issued />
    </>
  );
}

function Issued() {
  const { t } = useTranslation();
  const issued = useIssuedShares();
  if (issued.isPending) return null;
  if (issued.isError) return <p role="alert" className="muted">{t(share.listFailed)}</p>;
  return (
    <>
      <div className="label" style={{ marginTop: 22 }}>{t(share.issued)}</div>
      {issued.data.length ? issued.data.map((s) => <IssuedRow key={s.id} share={s} />) : <p className="muted" style={{ fontSize: 13.5 }}>{t(share.noShares)}</p>}
    </>
  );
}

function IssuedRow({ share: s }: { share: IssuedShare }) {
  const { t } = useTranslation();
  const toast = useToast();
  const revoke = useRevokeShare();
  const [confirm, setConfirm] = useState(false);
  const href = useHref({ pathname: "/shared", hash: `#${s.link}` });
  const state = { active: share.active, revoked: share.revoked, expired: share.expired }[s.state];
  return (
    <div className="set-row">
      <div className="lab">
        {s.titles.map((title) => title || t(share.commitment)).join(", ")}
        <small>{t(state)} · {t(share.expiryValue, { time: formatDate(s.expiresAt, { dateStyle: "medium", timeStyle: "short" }) })}</small>
      </div>
      {s.state === "active" ? (
        <>
          <button type="button" className="btn sm ghost" onClick={() => void copyText(new URL(href, window.location.origin).href).then((ok) => toast(t(ok ? copy.linkCopied : copy.copyFailed)))}>{t(copy.copyLink)}</button>
          <button type="button" className="btn sm" disabled={revoke.isPending}
            onClick={() => (confirm ? revoke.mutate(s.id, { onSuccess: () => toast(t(copy.revoked)), onError: () => toast(t(share.revokeFailed)) }) : setConfirm(true))}>
            {t(confirm ? share.confirm : share.revoke)}
          </button>
        </>
      ) : null}
    </div>
  );
}

/** A share arrives as a link; paste it to open the read-only view. */
export function SharedWithYouFlow() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [link, setLink] = useState("");
  const hash = link.includes("#") ? link.slice(link.indexOf("#")) : "";
  const valid = /^#[0-9a-fA-F]{64}\.[A-Za-z0-9_-]+$/.test(hash);
  return (
    <form onSubmit={(e) => { e.preventDefault(); if (valid) void navigate({ pathname: "/shared", hash }); }}>
      <p className="muted" style={{ fontSize: 13.5 }}>{t(copy.sharedIntro)}</p>
      <label className="field-row"><span>{t(copy.link)}</span>
        <input className="field" required autoComplete="off" spellCheck={false} placeholder={t(copy.linkPlaceholder)} value={link} onChange={(e) => setLink(e.target.value.trim())} />
      </label>
      <button type="submit" className="btn primary" style={{ marginTop: 14 }} disabled={!valid}>{t(copy.open)}</button>
    </form>
  );
}

