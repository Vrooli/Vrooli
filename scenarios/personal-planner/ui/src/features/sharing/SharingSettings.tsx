import { useState, type ReactNode } from "react";
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useHref } from "react-router-dom";
import {
  SharedField, ShareDraftSchema, ShareSelectionSchema, type ShareDraft, type ShareGrant,
} from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";

import { fetchCommitments } from "../../api/commitments";
import { createShare, listShares, previewShare, revokeShare } from "../../api/sharing";
import { useTranslation } from "../../i18n";
import { useWorkspaceSession } from "../access/workspaceSession";
import { Projection } from "./Projection";
import { copy, fields, fieldLabels, localTimestamp } from "./shareLabels";
import "./sharing.css";

const defaultFields = [SharedField.RESULT, SharedField.PROMISED_BOUNDARY, SharedField.STATUS, SharedField.UPDATED_AT];
const textFields = [
  { field: SharedField.RESULT, key: "publicResult" },
  { field: SharedField.COMPLETION_CRITERIA, key: "publicCompletionCriteria" },
  { field: SharedField.REASON, key: "publicReason" },
  { field: SharedField.NOTE, key: "publicNote" },
] as const;
type TextValues = Partial<Record<(typeof textFields)[number]["key"], string>>;

export function SharingSettings({ className, label }: { className?: string; label?: ReactNode }) {
  const { t } = useTranslation();
  const session = useWorkspaceSession();
  const [expanded, setExpanded] = useState(false);

  if (!session) return null;
  return <SettingsList.Group className={className} label={label ?? t(copy.title)}>
    <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.recipientCode)} hint={t(copy.recipientHint)}>
      <CopyValue label={t(copy.recipientCode)} value={session.workspace} />
    </SettingsList.Row>
    <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.manage)} hint={t(copy.manageHint)}>
      <Button type="button" variant="secondary" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
        {t(expanded ? copy.closeShares : copy.openShares)}
      </Button>
      {expanded && <ManageShares />}
    </SettingsList.Row>
  </SettingsList.Group>;
}

function ManageShares() {
  const { t } = useTranslation();
  const cache = useQueryClient();
  const commitments = useQuery({ queryKey: ["shareable-commitments"], queryFn: fetchCommitments });
  const grants = useQuery({ queryKey: ["owner-share-grants"], queryFn: listShares });
  const [recipientCode, setRecipientCode] = useState("");
  const [expires, setExpires] = useState(defaultExpiry);
  const [selected, setSelected] = useState(() => new Map<string, TextValues>());
  const [mask, setMask] = useState<SharedField[]>(defaultFields);
  const [created, setCreated] = useState<string>();
  const preview = useMutation({ mutationFn: previewShare });
  const grant = useMutation({
    mutationFn: ({ draft, digest }: { draft: ShareDraft; digest: string }) => createShare(draft, digest),
    onSuccess: ({ grant: result }) => {
      setCreated(result?.grantId);
      setSelected(new Map());
      setRecipientCode("");
      preview.reset();
      void cache.invalidateQueries({ queryKey: ["owner-share-grants"] });
    },
  });

  function draft() {
    return create(ShareDraftSchema, {
      recipientCode,
      expiresAtUnixSeconds: BigInt(Math.floor(new Date(expires).getTime() / 1000)),
      fields: mask,
      records: Array.from(selected, ([commitmentId, text]) => create(ShareSelectionSchema, { commitmentId, ...text })),
    });
  }

  function resetReview() {
    setCreated(undefined);
    preview.reset();
    grant.reset();
  }

  const waiting = preview.isPending || grant.isPending;
  return <div className="sharing-manage">
    {commitments.isError && <p role="alert">{t(copy.commitmentsFailed)}</p>}
    {commitments.isPending && <p role="status">{t(copy.loadingCommitments)}</p>}
    {commitments.data?.length === 0 && <p>{t(copy.noCommitments)}</p>}
    {commitments.data && commitments.data.length > 0 && (
      <form onChange={resetReview} onSubmit={(event) => {
        event.preventDefault();
        setCreated(undefined);
        grant.reset();
        preview.mutate(draft());
      }}>
        <fieldset disabled={waiting}>
          <legend>{t(copy.newShare)}</legend>
          <FormField label={t(copy.recipientCode)} control={<Input
            required autoComplete="off" spellCheck={false} pattern="[0-9a-fA-F]{64}" value={recipientCode}
            onChange={(event) => setRecipientCode(event.target.value.trim())}
          />} />
          <FormField label={t(copy.expiresAt)} control={<Input required type="datetime-local" value={expires} onChange={(event) => setExpires(event.target.value)} />} />
          <fieldset>
            <legend>{t(copy.records)}</legend>
            {commitments.data.map((commitment) => <div key={commitment.id} className="sharing-selection">
              <label className="sharing-checkbox"><input
                type="checkbox" checked={selected.has(commitment.id)} onChange={(event) => {
                  const next = new Map(selected);
                  if (event.target.checked) next.set(commitment.id, {});
                  else next.delete(commitment.id);
                  setSelected(next);
                }}
              /> {commitment.result}</label>
              {selected.has(commitment.id) && textFields.filter(({ field }) => mask.includes(field)).map(({ field, key }) => (
                <FormField key={key} label={t(copy.publicField, { field: t(fieldLabels[field]) })} control={<Input
                  required maxLength={500} value={selected.get(commitment.id)?.[key] ?? ""}
                  onChange={(event) => setSelected(new Map(selected).set(commitment.id, {
                    ...selected.get(commitment.id), [key]: event.target.value,
                  }))}
                />} />
              ))}
            </div>)}
          </fieldset>
          <fieldset>
            <legend>{t(copy.fieldMask)}</legend>
            <p>{t(copy.fieldHint)}</p>
            <div className="sharing-mask">
              {fields.map((field) => <label key={field} className="sharing-checkbox">
                <input type="checkbox" checked={mask.includes(field)} onChange={(event) => {
                  setMask(event.target.checked ? [...mask, field] : mask.filter((item) => item !== field));
                }} /> {t(fieldLabels[field])}
              </label>)}
            </div>
          </fieldset>
          <Button type="submit" variant="secondary" disabled={!selected.size || !mask.length || !Number.isFinite(new Date(expires).getTime())}>
            {t(copy.preview)}
          </Button>
        </fieldset>
        {waiting && <p role="status">{t(copy.working)}</p>}
        {preview.isError && <p role="alert">{t(copy.previewFailed)}</p>}
        {grant.isError && <p role="alert">{t(ConnectError.from(grant.error).code === Code.FailedPrecondition ? copy.previewChanged : copy.createFailed)}</p>}
        {preview.data?.projection && <>
          <h3>{t(copy.preview)}</h3>
          <Projection projection={preview.data.projection} />
          <Button type="button" disabled={waiting} onClick={() => {
            grant.mutate({ draft: draft(), digest: preview.data.previewDigest });
          }}>{t(copy.create)}</Button>
        </>}
        {created && <p role="status">{t(copy.created)}</p>}
      </form>
    )}
    <section aria-labelledby="sharing-issued-heading">
      <h3 id="sharing-issued-heading">{t(copy.issued)}</h3>
      {grants.isError && <p role="alert">{t(copy.listFailed)}</p>}
      {grants.isPending && <p role="status">{t(copy.loadingShares)}</p>}
      {grants.data?.length === 0 && <p>{t(copy.noShares)}</p>}
      <div className="sharing-projection">{grants.data?.map((item) => <IssuedGrant key={item.grantId} grant={item} />)}</div>
    </section>
  </div>;
}

function IssuedGrant({ grant }: { grant: ShareGrant }) {
  const { t } = useTranslation();
  const cache = useQueryClient();
  const url = useHref({ pathname: "/shared", hash: `#${grant.ownerCode}.${grant.grantId}` });
  const [confirm, setConfirm] = useState(false);
  const revoke = useMutation({
    mutationFn: () => revokeShare(grant.grantId),
    onSuccess: () => {
      setConfirm(false);
      void cache.invalidateQueries({ queryKey: ["owner-share-grants"] });
    },
  });
  if (!grant.draft) return null;
  const ended = grant.revokedAtUnixSeconds !== undefined || Number(grant.draft.expiresAtUnixSeconds) * 1000 <= Date.now();
  return <article className="sharing-commitment">
    <h4>{grant.draft.records.map((record) => record.publicResult || t(copy.commitment)).join(", ")}</h4>
    <p>{t(grant.revokedAtUnixSeconds !== undefined ? copy.revoked : ended ? copy.expired : copy.active)}</p>
    <p>{t(copy.expiryValue, { time: localTimestamp(grant.draft.expiresAtUnixSeconds) })}</p>
    {!ended && <>
      <CopyValue label={t(copy.shareLink)} value={new URL(url, window.location.origin).href} />
      {confirm && <p>{t(copy.confirmRevoke)}</p>}
      <div className="integration-actions">
        <Button type="button" variant="secondary" disabled={revoke.isPending} onClick={() => confirm ? revoke.mutate() : setConfirm(true)}>
          {t(confirm ? copy.confirm : copy.revoke)}
        </Button>
        {confirm && <Button type="button" variant="ghost" disabled={revoke.isPending} onClick={() => setConfirm(false)}>{t(copy.cancel)}</Button>}
      </div>
      {revoke.isError && <p role="alert">{t(copy.revokeFailed)}</p>}
    </>}
  </article>;
}

function CopyValue({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation();
  const [result, setResult] = useState<"copied" | "manual">();
  async function copyToClipboard() {
    try {
      await navigator.clipboard.writeText(value);
      setResult("copied");
    } catch {
      setResult("manual");
    }
  }
  return <div className="sharing-copy">
    <Input aria-label={label} readOnly value={value} onFocus={(event) => event.target.select()} />
    <Button type="button" variant="secondary" onClick={() => void copyToClipboard()}>{t(copy.copy)}</Button>
    {result && <p role="status">{t(result === "copied" ? copy.copied : copy.manualCopy)}</p>}
  </div>;
}

function defaultExpiry() {
  const date = new Date();
  date.setDate(date.getDate() + 7);
  date.setHours(23, 59, 0, 0);
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60_000);
  return local.toISOString().slice(0, 16);
}
