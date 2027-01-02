import { useState } from "react";
import type {
  Draft,
  GetReleaseReadinessResponse,
  ReleaseTargetChoice,
} from "@vrooli/proto-types/content-desk/v1/artifacts/artifacts_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";

import { artifactsClient } from "../api/artifacts";
import { reviewClient } from "../api/review";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { ExactMedia } from "./StudioReturns";

const labels = strings.pages.placement;

export function ReleasePanel({ draft, changed }: { draft: Draft; changed(): void }) {
  const { t } = useTranslation();
  const [state, setState] = useState<GetReleaseReadinessResponse>();
  const [targets, setTargets] = useState<ReleaseTargetChoice[]>([]);
  const [choice, setChoice] = useState("");
  const [start, setStart] = useState("");
  const [end, setEnd] = useState("");
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [expanded, setExpanded] = useState(false);
  const [editing, setEditing] = useState(false);
  const [message, setMessage] = useState("");
  const preview = state?.preview;
  const target = choice === "" ? undefined : targets[Number(choice)];
  const intent =
    target && start && end
      ? {
          identityId: target.identityId,
          lane: target.lane,
          destination: target.destination,
          route: target.route,
          visibility: "public",
          scheduledAt: start + ":00Z",
          expiresAt: end + ":00Z",
          timeZone: "UTC",
          firstComment: comment,
          title: draft.creative?.title,
          destinationUrl: draft.creative?.destinationUrl,
          disclosure: draft.creative?.disclosure,
          brandVersion: draft.creative?.brandVersion,
          editorialPackageId: preview?.editorialPackageId,
        }
      : undefined;
  const retry =
    state?.execution === "unconfirmed" &&
    !!state.handoffKey &&
    state.receiptRevisionId === preview?.draftRevisionId &&
    state.receiptPackageDigest === preview?.packageDigest;
  const canSubmit = !!preview?.decisionId && (state?.decision === "ready_for_handoff" || retry);
  const canApprove =
    !editing && state?.decision === "needs_decision" && !!intent && !!preview?.editorialPackageId;
  const canPrepare = !busy && target?.eligibility === "eligible" && !!intent && end > start;
  const canChoose =
    state?.workScope === "production" && state.execution === "not_requested" && !preview?.decisionId;
  const matchesDraft = (check: GetReleaseReadinessResponse) => {
    if (
      !check.preview ||
      check.preview.draftId !== draft.id ||
      check.preview.body !== draft.body ||
      !check.preview.draftRevisionId ||
      check.preview.title !== (draft.creative?.title || "") ||
      check.preview.campaignId !== (draft.campaignId || "")
    ) {
      throw new Error(t(strings.pages.content.staleRevision));
    }
    return check;
  };

  async function act(action: "open" | "preview" | "approve" | "submit") {
    if (busy) return;
    setBusy(true);
    setError("");
    setMessage("");
    try {
      if (action === "open") {
        setState(undefined);
        setTargets([]);
        setChoice("");
        const fresh = matchesDraft(await artifactsClient.getReleaseReadiness({ draftId: draft.id }));
        setState(fresh);
        setEditing(true);
        if (
          fresh.workScope === "production" &&
          !fresh.preview?.decisionId &&
          fresh.execution === "not_requested"
        ) {
          const routes = await artifactsClient.listReleaseTargets({ draftId: draft.id });
          setTargets(routes.targets);
          if (!routes.targets.length) setError(t(labels.unavailable));
        }
      } else if (action === "preview" && canPrepare && intent && preview) {
        const snapshot =
          preview.editorialPackageId ||
          (
            await reviewClient.createEditorialPackage({
              draftId: draft.id,
              expectedRevisionId: preview.draftRevisionId,
              expectedBody: preview.body,
              idempotencyKey: "placement-wording:" + preview.draftRevisionId,
            })
          ).editorialPackage?.id;
        if (!snapshot) throw new Error(t(strings.pages.content.staleRevision));
        const fresh = matchesDraft(
          await artifactsClient.getReleaseReadiness({
            draftId: draft.id,
            intent: { ...intent, editorialPackageId: snapshot },
          }),
        );
        if (
          fresh.preview?.draftRevisionId !== preview.draftRevisionId ||
          fresh.preview?.editorialPackageId !== snapshot
        )
          throw new Error(t(strings.pages.content.staleRevision));
        setState(fresh);
        setEditing(false);
        setExpanded(false);
      } else if (action === "approve" && canApprove && preview && intent) {
        const result = await artifactsClient.approveDraft({
          id: draft.id,
          expectedRevisionId: preview.draftRevisionId,
          expectedBody: preview.body,
          expectedPackageDigest: preview.packageDigest,
          intent,
        });
        if (!result.decisionId || result.packageDigest !== preview.packageDigest)
          throw new Error(t(labels.reconcile));
        const fresh = matchesDraft(await artifactsClient.getReleaseReadiness({ draftId: draft.id }));
        if (
          fresh.preview?.decisionId !== result.decisionId ||
          fresh.preview?.packageDigest !== result.packageDigest
        )
          throw new Error(t(labels.reconcile));
        setState(fresh);
        changed();
      } else if (action === "submit" && canSubmit && preview && state) {
        const result = await artifactsClient.submitReleaseDraft({
          id: draft.id,
          draftRevisionId: preview.draftRevisionId,
          decisionId: preview.decisionId,
          packageDigest: preview.packageDigest,
          idempotencyKey: state.handoffKey || "handoff:" + preview.decisionId,
        });
        setMessage(t(labels.receipt, { id: result.releaseId }));
        setState(matchesDraft(await artifactsClient.getReleaseReadiness({ draftId: draft.id })));
      }
    } catch (caught) {
      if (action !== "open") setState(undefined);
      setError(caught instanceof Error ? caught.message : t(labels.reconcile));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section
      aria-label={t(labels.title)}
      className="space-y-3 rounded-control border border-app-border p-4 text-sm [overflow-wrap:anywhere]"
    >
      <h3 className="font-semibold">{t(labels.title)}</h3>
      <Button size="sm" variant="secondary" disabled={busy} onClick={() => void act("open")}>
        {t(state ? strings.pages.studio.refresh : labels.inspect)}
      </Button>
      {error ? <p role="alert">{error}</p> : null}
      {message ? <p role="status">{message}</p> : null}
      {state && preview ? (
        <>
          <p>
            {t(strings.pages.studio.authority, {
              approval: state.approval,
              execution: state.execution.replace(/_/g, " "),
            })}
          </p>
          {canChoose && targets.length ? (
            <fieldset disabled={busy} onChange={() => setEditing(true)} className="space-y-2">
              <label className="grid gap-1">
                {t(labels.account)}
                <select
                  className="min-w-0 max-w-full rounded-control border border-app-border bg-app-background p-2"
                  value={choice}
                  onChange={(event) => setChoice(event.target.value)}
                >
                  <option value="">{t(labels.choose)}</option>
                  {targets.map((item, index) => (
                    <option disabled={item.eligibility !== "eligible"} key={index} value={index}>
                      {item.label} · {item.destination} · {item.lane} · {item.route} {item.reason}
                    </option>
                  ))}
                </select>
              </label>
              <div className="grid gap-2 sm:grid-cols-2">
                <label className="grid min-w-0 gap-1">
                  {t(labels.start)}
                  <Input
                    type="datetime-local"
                    value={start}
                    onChange={(event) => setStart(event.target.value)}
                  />
                </label>
                <label className="grid min-w-0 gap-1">
                  {t(labels.end)}
                  <Input type="datetime-local" value={end} onChange={(event) => setEnd(event.target.value)} />
                </label>
              </div>
              <label className="grid gap-1">
                {t(labels.comment)}
                <Input value={comment} onChange={(event) => setComment(event.target.value)} />
              </label>
              <Button
                size="sm"
                variant="secondary"
                disabled={!canPrepare}
                onClick={() => void act("preview")}
              >
                {t(labels.preview)}
              </Button>
            </fieldset>
          ) : null}
          {(!canChoose || !editing) && preview.identityId ? (
            <article className="mx-auto max-w-sm space-y-3 rounded-control border border-app-border bg-app-background p-3">
              <h4 className="font-semibold">
                {preview.platformId} · {preview.destination} · {preview.visibility}
              </h4>
              <p>
                {preview.identityId} · {preview.lane} · {preview.route}
              </p>
              <p>
                {preview.scheduledAt} → {preview.expiresAt} · {preview.timeZone}
              </p>
              {preview.title ? <p className="font-semibold">{preview.title}</p> : null}
              <p className={expanded ? "whitespace-pre-wrap" : "line-clamp-5 whitespace-pre-wrap"}>
                {preview.body}
              </p>
              <Button
                size="sm"
                variant="secondary"
                aria-expanded={expanded}
                onClick={() => setExpanded((value) => !value)}
              >
                {t(expanded ? labels.collapse : labels.expand)}
              </Button>
              {preview.attachments.map((item) => (
                <ExactMedia key={item.id} item={item} companions={preview.attachments} />
              ))}
              {preview.firstComment ? (
                <p className="whitespace-pre-wrap">
                  {t(labels.comment)} · {preview.firstComment}
                </p>
              ) : null}
              {preview.destinationUrl ? <p>{preview.destinationUrl}</p> : null}
              {preview.disclosure ? <p>{preview.disclosure}</p> : null}
              <p className="text-xs">
                {preview.draftRevisionId} · {preview.packageDigest}
              </p>
              {canApprove ? (
                <Button disabled={busy || !expanded} onClick={() => void act("approve")}>
                  {t(labels.approve)}
                </Button>
              ) : null}
              {canSubmit ? (
                <Button disabled={busy || !expanded} onClick={() => void act("submit")}>
                  {t(retry ? labels.retry : labels.submit)}
                </Button>
              ) : null}
            </article>
          ) : null}
          {state.reasons.length ? (
            <ul className="list-disc space-y-1 ps-4">
              {state.reasons.map((reason, index) => (
                <li key={index}>{reason.action}</li>
              ))}
            </ul>
          ) : null}
        </>
      ) : null}
    </section>
  );
}
