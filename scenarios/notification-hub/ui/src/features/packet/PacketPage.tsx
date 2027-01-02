import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { useButtonLabelFit } from "./buttonLabelCompatibility";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import type { Ask } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import { ChevronUp, FileQuestion } from "lucide-react";

import { conversationsClient } from "../../api/notifications";
import { resolveLinkedArtifact, type LinkedArtifact } from "../../api/attachments";
import { EmptyNotice, QueryError } from "../../components/QueryNotice";
import { SkeletonRows } from "../../components/SkeletonRows";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useClaimNavSection } from "../../layout/navSection";
import { useNow } from "../../hooks/useNow";
import { useTranslation } from "../../i18n";
import { SignInForm } from "../session/SessionGate";
import { useSession } from "../session/useSession";
import { ContextRequestSheet } from "./context/ContextRequestSheet";
import { ContextRequests } from "./context/ContextRequests";
import { ExplainerFrame } from "./explainer/ExplainerFrame";
import { ActionBar } from "./form/ActionBar";
import { PinnedBar } from "./form/PinnedBar";
import { SecondaryActions } from "./form/SecondaryActions";
import { AnswerPanel } from "./form/AnswerPanel";
import { blockerFor, withPrefill } from "./model/answer";
import { usePacketDraft } from "./usePacketDraft";
import { emptyDraft } from "./model/draft";
import { PacketBack } from "./PacketBack";
import { PacketCover } from "./PacketCover";
import { ObservedPacketBlock } from "./ObservedPacketBlock";
import { PacketNavigation, PacketNavigationButton, usePacketNavigation } from "./PacketNavigation";
import { Revisions } from "./Revisions";
import { RootDecisionRead } from "./RootDecisionRead";
import { RootPasswordAnswer } from "./RootPasswordAnswer";
import { OutcomeNotices } from "./status/OutcomeNotices";
import { PacketStatus } from "./status/PacketStatus";
import { StatusPacketBody } from "./status/StatusPacketBody";
import { useAnswerFlow } from "./useAnswerFlow";
import { usePacketOrigin } from "./usePacketOrigin";
import { AttachmentStrip } from "./viewer/AttachmentStrip";
import { explainerOf, type AttachmentTarget } from "./viewer/attachments";

// The shared file viewer brings PDF, 3D, syntax and document engines; they load when a file is first opened.
const AttachmentViewer = lazy(() => import("./viewer/AttachmentViewer").then((module) => ({ default: module.AttachmentViewer })));

/** Below the medium breakpoint: the phone layout, where several questions become a guided flow. */
const PHONE = "(max-width: 47.999rem)";

/**
 * One decision, built for a phone: a push opens this page, option selection
 * stays a draft, and the recipient deliberately submits the answer. iOS
 * home-screen apps show no notification action buttons, so this page is the
 * answer path there.
 */
export function PacketPage({ embedded }: { embedded?: { origin: string; revision: number } } = {}) {
  const { askId = "" } = useParams();
  const session = useSession();
  const subject = session.data?.subject ?? "";
  const { t } = useTranslation();
  const [rootNotice, setRootNotice] = useState<{ id: string; kind: "recorded" | "changed" | "uncertain" } | null>(null);
  const [rootRead, setRootRead] = useState<{ id: string; ask: Ask } | null>(null);
  const [expiredAttemptSubject, setExpiredAttemptSubject] = useState("");
  useEffect(() => {
    const onExpired = () => {
      if (subject) setExpiredAttemptSubject(subject);
    };
    window.addEventListener("notification-hub:session-expired", onExpired);
    return () => window.removeEventListener("notification-hub:session-expired", onExpired);
  }, [subject]);
  const ask = useQuery({
    queryKey: ["ask", askId, subject],
    enabled: !session.isPending,
    queryFn: async () => (await conversationsClient.getAsk({ askId })).ask,
    retry: (count, error) => !(error instanceof ConnectError && (error.code === Code.NotFound || error.code === Code.Unauthenticated)) && count < 2,
  });

  // The outer host only receives lifecycle signals. The sealed document,
  // draft, credentials, and submission stay inside the ordinary Hub flow.
  const ready = !!embedded && session.data?.signedIn && ask.data?.id === askId &&
    ask.data.revisionCount === embedded.revision && !!(ask.data.templateName || explainerOf(ask.data.attachments) || ask.data.questions.length);
  const pending = session.isPending || ask.isPending;
  useEffect(() => {
    if (!embedded || pending) return;
    window.parent.postMessage({
      type: ready ? "hub.packet.ready" : "hub.packet.unavailable",
      askId, revision: embedded.revision,
    }, embedded.origin);
  }, [embedded, pending, ready, askId]);
  if (embedded && !ready) return null;

  if (rootNotice?.id === askId && rootNotice.kind === "recorded") return <p role="status">{t(strings.packet.rootPassword.recorded)}</p>;
  if (session.isPending || ask.isPending) return <SkeletonRows rows={3} />;
  if (ask.error instanceof ConnectError && ask.error.code === Code.Unauthenticated && rootRead?.id !== askId) return <div className="flex flex-col gap-4">{rootNotice?.id === askId && <p role="alert">{t(rootNotice.kind === "changed" ? strings.packet.rootPassword.changed : strings.packet.rootPassword.uncertain)}</p>}<SignInForm /><RootDecisionRead key={askId} askId={askId} onRead={(value) => { setRootNotice(null); setRootRead({ id: askId, ask: value }); }} /></div>;
  if (rootRead?.id === askId && !ask.data) return <PacketBody key={`${askId}\u0000root-read`} ask={rootRead.ask} subject="" attemptSubject="" signedIn={false} rootRead onRootRecorded={() => { setRootRead(null); setRootNotice({ id: askId, kind: "recorded" }); }} onRootChanged={() => { setRootRead(null); setRootNotice({ id: askId, kind: "changed" }); }} onRootUncertain={() => { setRootRead(null); setRootNotice({ id: askId, kind: "uncertain" }); }} />;
  if (!ask.data) return <PacketUnavailable error={ask.error} retrying={ask.isFetching} onRetry={() => void ask.refetch()} />;
  if (ask.data.kind === "status") return <StatusPacketBody embedded={!!embedded} key={`${askId}\u0000${subject}`} ask={ask.data} subject={subject} signedIn={session.isSuccess && session.data.signedIn} />;
  return (
    <PacketBody
      key={`${askId}\u0000${subject}`}
      ask={ask.data}
      subject={subject}
      embedded={!!embedded}
      attemptSubject={subject || expiredAttemptSubject}
      signedIn={session.isSuccess && session.data.signedIn}
    />
  );
}

/**
 * A decision that could not be shown. Only a refusal from the Hub means it is
 * gone; any other failure may pass, so it can be retried.
 */
function PacketUnavailable({ error, retrying, onRetry }: { error: unknown; retrying: boolean; onRetry: () => void }) {
  const { t } = useTranslation();
  const origin = usePacketOrigin();
  useClaimNavSection(origin.section);
  const gone = error instanceof ConnectError && error.code === Code.NotFound;
  return (
    <section aria-label={t(gone ? strings.packet.status.notFound : strings.packet.status.loadFailed)} className="mx-auto flex w-full max-w-3xl flex-col gap-4">
      <PacketBack returnTo={origin.returnTo} />
      {gone ? (
        <EmptyNotice icon={<FileQuestion size={28} />} title={t(strings.packet.status.notFound)} />
      ) : (
        <QueryError
          error={error}
          title={t(strings.packet.status.loadFailed)}
          detail={t(strings.packet.status.loadFailedDetail)}
          onRetry={onRetry}
          retrying={retrying}
          retryTestId={selectors.packet.loadRetry}
        />
      )}
    </section>
  );
}

interface PacketBodyProps {
  embedded?: boolean;
  ask: Ask;
  subject: string;
  attemptSubject: string;
  signedIn: boolean;
  rootRead?: boolean;
  onRootRecorded?: () => void;
  onRootChanged?: () => void;
  onRootUncertain?: () => void;
}

function answerDraft(ask: Ask) {
  const draft = emptyDraft();
  const answerChanges = Object.fromEntries(Object.entries(ask.answerChanges ?? {}).map(([key, value]) => [key, { label: key, value }]));
  return {
    ...draft,
    answer: ask.answer,
    note: ask.note,
    responses: Object.fromEntries(ask.responses.map((response) => [response.questionId, {
      selected: response.selected,
      text: response.text,
      sections: Object.fromEntries(response.sections.map((section) => [section.sectionKey, { verdict: section.verdict, note: section.note }])),
    }])),
    attachmentNotes: ask.attachmentNotes.map((item) => ({ attachment: item.attachment, path: item.path, note: item.note })),
    answerChanges,
    answerImages: ask.answerImages.map((image) => ({ name: image.name, sha256: image.sha256, mediaType: image.mediaType, sizeBytes: Number(image.sizeBytes) })),
    answerAttachments: ask.answerAttachments.map((file) => ({ name: file.name, sha256: file.sha256, mediaType: file.mediaType, sizeBytes: Number(file.sizeBytes) })),
  };
}

function PacketBody({ ask, embedded, subject, attemptSubject, signedIn, rootRead = false, onRootRecorded, onRootChanged, onRootUncertain }: PacketBodyProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const { returnTo, section } = usePacketOrigin(ask);
  const navigation = usePacketNavigation(ask.id, returnTo, !embedded);
  useClaimNavSection(section);
  const phone = useMediaQuery(PHONE);
  // Keep the same answer drawer mounted when the keyboard reduces frame height.
  const shortFrame = useMediaQuery("(max-height: 24rem)");
  const now = useNow();
  const [draft, updateDraft] = usePacketDraft(subject, ask.id);
  const flow = useAnswerFlow({ ask, subject, attemptSubject, draft });
  const [viewing, setViewing] = useState<AttachmentTarget | null>(null);
  const [linkedArtifact, setLinkedArtifact] = useState<LinkedArtifact>();
  const [linkedArtifactError, setLinkedArtifactError] = useState(false);
  const [resolvingArtifact, setResolvingArtifact] = useState(false);
  const [failedArtifactPath, setFailedArtifactPath] = useState("");
  const [askingContext, setAskingContext] = useState(false);
  const [revisionsOpen, setRevisionsOpen] = useState(false);
  const [answering, setAnswering] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [prefilled, setPrefilled] = useState(false);
  const [passwordAnswer, setPasswordAnswer] = useState(false);
  const isRootDecision = ask.source === "root-rebaseline" && ask.sourceEventType === "root.rebaseline.decision_requested.v1";
  const isProtectedDecision = isRootDecision || Boolean(ask.providerDecisionContext) || ask.answeredByIdentitySource === "password";

  const open = ask.state === "pending" || ask.state === "escalated" || flow.revising;
  // The Hub says whether it takes an answer now: open, defaulted, or expired while the requester still accepts one.
  const canAnswer = ask.answerable || (ask.state === "answered" && !isProtectedDecision);
  const explainer = explainerOf(ask.attachments);
  const hasPacket = ask.attachments.length > 0 || ask.questions.length > 0 || Boolean(ask.templateName);
  // A sent answer is shown as one stacked, read-only form, never as steps.
  const [paged] = useState(false);
  const artifactRequest = useRef(0);
  const openAttachment = useCallback((target: AttachmentTarget) => {
    artifactRequest.current++;
    setResolvingArtifact(false);
    setLinkedArtifact(undefined);
    setLinkedArtifactError(false);
    setViewing(target);
  }, []);
  const openLinkedArtifact = useCallback((path: string) => {
    const request = ++artifactRequest.current;
    setFailedArtifactPath(path);
    setResolvingArtifact(true);
    setLinkedArtifactError(false);
    void resolveLinkedArtifact(ask.id, path).then((artifact) => {
      if (request !== artifactRequest.current) return;
      setLinkedArtifact(artifact);
      setViewing({ name: "linked-artifact", path: artifact.name });
    }).catch(() => { if (request === artifactRequest.current) setLinkedArtifactError(true); })
      .finally(() => { if (request === artifactRequest.current) setResolvingArtifact(false); });
  }, [ask.id]);
  const links = useMemo(
    () => ({ attachments: ask.attachments, onOpenAttachment: openAttachment, onOpenLinkedArtifact: openLinkedArtifact }),
    [ask.attachments, openAttachment, openLinkedArtifact],
  );

  const onExplainerPrefill = useCallback(
    (target: string, value: unknown) => {
      updateDraft((current) => {
        const next = withPrefill(ask, current, target, value);
        if (next !== current) setPrefilled(true);
        return next;
      });
    },
    [ask, updateDraft],
  );
  const onExplainerOpen = useCallback((name: string, path: string) => openAttachment({ name, path }), [openAttachment]);

  const notedAttachments = useMemo(() => new Set(draft.attachmentNotes.map((item) => item.attachment)), [draft.attachmentNotes]);
  const refreshAsk = () => queryClient.invalidateQueries({ queryKey: ["ask", ask.id, subject] });

  // The cover and the form are two screens only for a guided flow on a phone.
  const showCover = !paged || !answering || !canAnswer || !signedIn;
  const showForm = canAnswer && signedIn && (ask.state !== "answered" || flow.revising) && (!paged || answering);
  const form = (
    <AnswerPanel
      ask={ask}
      draft={draft}
      onDraftChange={updateDraft}
      locked={flow.busy || flow.settling}
      frozen={flow.settling}
      paged={paged}
      open={open}
      dismissing={flow.dismissing}
      onSubmit={() => {
        setDrawerOpen(false);
        flow.submit();
      }}
      onDismiss={flow.dismiss}
      onRequestContext={() => setAskingContext(true)}
      onOpenAttachment={openAttachment}
      onBackToCover={() => setAnswering(false)}
    />
  );
  const checkStatus = (
    <Button className="w-full" size="lg" type="button" variant="outline" disabled={flow.checking} onClick={flow.checkStatus}>
      {flow.checking ? t(strings.packet.outcome.checking) : t(strings.packet.outcome.checkStatus)}
    </Button>
  );
  const settled = flow.outcome === "recorded" || flow.outcome === "dismissed";
  const hasAnswerColumn = (canAnswer && (!signedIn || showForm)) || (flow.settling && !settled && (canAnswer || flow.readError));
  const splitPacket = hasPacket && showCover && hasAnswerColumn;
  const packetWidth = splitPacket || explainer || ask.templateName ? "max-w-6xl" : "max-w-3xl";
  const showPhoneAnswerBar = phone && showForm && !passwordAnswer && !flow.settling;
  // Reserve a separate row for embedded answers. On short frames the bar
  // stays in document flow so the keyboard cannot squeeze out the question.
  const dockAnswer = embedded && showPhoneAnswerBar && !shortFrame;
  // Once the original deadline has passed, surface the remaining response window before the explainer.
  const showResponseWindow = open && Boolean(ask.defaultAnswer) &&
    Date.parse(ask.deadline) <= now && Date.parse(ask.defaultEligibleAt) > now;
  const status = <PacketStatus ask={ask} now={now} links={links} />;
  const prefillNotice = prefilled && (
    <p role="status" className="rounded-panel border border-app-primary/60 bg-app-primary/10 p-3 text-sm">
      {t(strings.packet.explainer.prefilled)}
    </p>
  );

  return (
    <section aria-labelledby="ask-heading" className={`mx-auto flex w-full flex-col md:gap-5 ${dockAnswer ? "h-full" : "min-h-full gap-3"} ${packetWidth} ${showPhoneAnswerBar && !embedded ? "pb-[calc(6rem+env(safe-area-inset-bottom))]" : ""}`}>
      <div className={`flex flex-1 flex-col gap-4 ${splitPacket ? "md:gap-6 lg:grid lg:flex-none lg:grid-cols-[minmax(0,1fr)_20rem] lg:items-start lg:gap-6" : "md:gap-5"} ${dockAnswer ? "-mx-[var(--page-gutter)] min-h-0 overflow-y-auto px-[var(--page-gutter)]" : ""}`}>
        {showCover ? (
          <div className="flex min-w-0 flex-col gap-4 md:gap-5">
            <PacketCover
              embeddedDocument={Boolean(embedded && (explainer || ask.templateName))}
              ask={ask}
              back={!embedded && <PacketBack returnTo={returnTo} askId={ask.id} compact />}
              navigation={!embedded && <PacketNavigation navigation={navigation} />}
              links={links}
              onOpenAttachment={openAttachment}
              outcome={!open || showResponseWindow ? status : undefined}
              afterQuestion={
                <>
                  {(explainer || ask.templateName) && <ExplainerFrame askId={ask.id} subject={subject} kind={ask.kind} recurrence={ask.recurrence} templateName={ask.templateName} templateData={ask.templateData} answerChanges={draft.answerChanges} explainer={explainer} attachments={ask.attachments} onOpen={onExplainerOpen} onOpenAsk={embedded ? undefined : (id) => navigate(`/asks/${encodeURIComponent(id)}`)} onPrefill={onExplainerPrefill} onAnswerChange={(change) => updateDraft((current) => {
                    const { [change.key]: _removed, ...remaining } = current.answerChanges;
                    const answerChanges = change.operation === "remove"
                      ? remaining
                      : { ...remaining, [change.key]: { label: change.label, value: change.value } };
                    return { ...current, answerChanges };
                  })} />}
                  <ContextRequests
                    ask={ask}
                    links={links}
                    onSeeChanges={() => {
                      setRevisionsOpen(true);
                      document.getElementById("packet-revisions")?.scrollIntoView({ behavior: "smooth", block: "start" });
                    }}
                  />
                </>
              }
            />
            <ObservedPacketBlock askId={ask.id} attachments={ask.attachments} />
            <AttachmentStrip askId={ask.id} attachments={ask.attachments} notedAttachments={notedAttachments} onOpen={openAttachment} />
            <Revisions ask={ask} links={links} open={revisionsOpen} onToggle={setRevisionsOpen} />
            {open && !showResponseWindow && status}
            {resolvingArtifact && <p role="status" className="text-sm text-app-muted-foreground">{t(strings.packet.text.fileLinksLoading)}</p>}
            {linkedArtifactError && (
              <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-app-muted-foreground">
                <p>{t(strings.packet.text.fileLinksUnavailable)}</p>
                <Button data-testid={selectors.asks.retryFileLinks} className="min-h-11" type="button" variant="outline" disabled={resolvingArtifact} onClick={() => failedArtifactPath && openLinkedArtifact(failedArtifactPath)}>{t(strings.packet.text.retryFileLinks)}</Button>
              </div>
            )}
            <OutcomeNotices
              ask={ask}
              outcome={flow.outcome}
              recordedLabel={flow.recordedLabel}
              attemptedAnswer={flow.attempt?.answer ?? ""}
              sending={flow.sending}
              checking={flow.sent && flow.checking}
              readError={flow.readError}
              returnTo={returnTo}
            />
            {ask.state === "answered" && signedIn && !isProtectedDecision && !flow.revising && (
              <div className="flex flex-col items-start gap-2">
                <p className="text-sm text-app-muted-foreground">{t(strings.packet.status.changeAnswerDetail)}</p>
                <Button type="button" variant="outline" onClick={() => {
                  updateDraft(answerDraft(ask));
                  flow.beginRevision();
                }}>{t(strings.packet.status.changeAnswer)}</Button>
              </div>
            )}
          </div>
        ) : null}
        {hasAnswerColumn && (
          // Below the wide layout the column dissolves into the page, so the pinned
          // bar inside it sticks within the whole page; beside the cover it is a
          // panel that stays in view and scrolls on its own.
          <div className="contents lg:flex lg:max-h-[calc(100dvh-2rem)] lg:min-w-0 lg:flex-col lg:gap-4 lg:overflow-y-auto lg:sticky lg:top-4">
            {!signedIn && (
              <div className="flex flex-col gap-3">
                <SignInForm />
                {flow.attempt && flow.outcome !== "recorded" && checkStatus}
              </div>
            )}
            {showForm && !passwordAnswer && prefillNotice}
            {showForm && !passwordAnswer && !phone && form}
            {showForm && flow.revising && (
              <Button type="button" variant="outline" onClick={flow.cancelRevision}>{t(strings.packet.status.cancelAnswerChange)}</Button>
            )}
            {(showForm || rootRead) && isRootDecision && !flow.settling && !passwordAnswer && (
              <Button type="button" variant="outline" onClick={() => setPasswordAnswer(true)}>{t(strings.packet.rootPassword.openForm)}</Button>
            )}
            {(showForm || rootRead) && isRootDecision && passwordAnswer && (
              <RootPasswordAnswer ask={ask} email="" onCancel={() => setPasswordAnswer(false)} onRecorded={() => { if (rootRead) onRootRecorded?.(); else { void refreshAsk(); void queryClient.invalidateQueries({ queryKey: ["asks"] }); } }} onChanged={() => { if (rootRead) onRootChanged?.(); else void refreshAsk(); }} onUncertain={rootRead ? onRootUncertain : undefined} />
            )}
            {signedIn && flow.settling && !settled && (
              <PinnedBar>{checkStatus}</PinnedBar>
            )}
          </div>
        )}
      </div>
      {showPhoneAnswerBar && (
        <>
          <div className={`flex shrink-0 items-center gap-2 border-app-border ${embedded ? "border-t pt-2" : "rounded-panel border bg-app-surface p-3 fixed inset-x-3 bottom-[max(0.75rem,env(safe-area-inset-bottom))] z-20 shadow-lg"}`}>
            {!embedded && <PacketNavigationButton navigation={navigation} direction="previous" />}
            <AnswerActions
              label={ask.options.find((option) => option.key === draft.answer)?.label || (draft.answer === "other" ? t(strings.packet.form.otherOption) : t(strings.packet.form.choose))}
              expanded={drawerOpen} onReview={() => setDrawerOpen(true)}
              blocked={flow.busy || blockerFor(ask, draft) !== null} onSend={flow.submit}
            />
            {!embedded && <PacketNavigationButton navigation={navigation} direction="next" />}
          </div>
          <FullPageDrawer open={drawerOpen} onOpenChange={setDrawerOpen} title={t(strings.packet.form.stepDecision)} closeLabel={t(strings.packet.form.closeChoices)} contentPadding="comfortable">
            {form}
          </FullPageDrawer>
        </>
      )}
      {canAnswer && signedIn && paged && !answering && (
        <>
          {open && <SecondaryActions canRequestContext={ask.canRequestContext} onRequestContext={() => setAskingContext(true)} onDismiss={flow.dismiss} dismissing={flow.dismissing} disabled={flow.busy} />}
          <ActionBar
            primary={{ label: t(strings.packet.cover.answerQuestions, { count: ask.questions.length }), onClick: () => setAnswering(true), testId: selectors.packet.startAnswer }}
            disabled={flow.busy}
          />
        </>
      )}
      {viewing && (
        <Suspense fallback={null}>
          <div data-testid={selectors.packet.viewer} className="contents">
            <AttachmentViewer
              askId={ask.id}
              attachments={ask.attachments}
              linkedArtifact={linkedArtifact}
              target={viewing}
              onClose={() => { artifactRequest.current++; setResolvingArtifact(false); setViewing(null); setLinkedArtifact(undefined); }}
              draft={draft}
              onDraftChange={updateDraft}
              canNote={canAnswer && signedIn && !flow.settling}
            />
          </div>
        </Suspense>
      )}
      {askingContext && (
        <ContextRequestSheet
          askId={ask.id}
          onClose={() => setAskingContext(false)}
          onRefused={() => {
            // The sender stopped accepting questions (a revision can flip it): read the ask again, which drops the button.
            setAskingContext(false);
            void refreshAsk();
          }}
          onSent={() => {
            setAskingContext(false);
            void refreshAsk();
            void queryClient.invalidateQueries({ queryKey: ["asks"] });
          }}
        />
      )}
    </section>
  );
}

// Never offer a one-tap submission when the visible answer omits its ending.
// Recheck at activation as a resize or font swap can precede observer delivery.
function AnswerActions({ label, expanded, onReview, blocked, onSend }: {
  label: string; expanded: boolean; onReview: () => void; blocked: boolean; onSend: () => void;
}) {
  const { t } = useTranslation();
  const { ref, clipped, isClipped } = useButtonLabelFit(label);
  const review = clipped && !blocked;
  return <>
    <Button ref={ref} type="button" variant="secondary" size="lg" className="min-w-0 flex-1"
      aria-haspopup="dialog" aria-expanded={expanded} icon={<ChevronUp size={16} />} onClick={onReview}>
      <bdi>{label}</bdi>
    </Button>
    <Button type="button" size="lg" variant="primary" disabled={blocked}
      aria-haspopup={review ? "dialog" : undefined}
      onClick={() => review || isClipped() ? onReview() : onSend()}>
      {/* Reserve both translated widths so a label change cannot reverse the fit decision. */}
      <span className="grid">
        <span className="col-start-1 row-start-1 aria-hidden:invisible" aria-hidden={review}>{t(strings.packet.statusBar.send)}</span>
        <span className="col-start-1 row-start-1 aria-hidden:invisible" aria-hidden={!review}>{t(strings.packet.statusBar.review)}</span>
      </span>
    </Button>
  </>;
}
