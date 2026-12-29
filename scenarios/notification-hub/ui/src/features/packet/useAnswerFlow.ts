import { answerFields, matchesReceipt } from "./model/receipt";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import type { Ask } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";

import { conversationsClient } from "../../api/notifications";
import { REASON_ASK_CHANGED, answerRevision, hasHubReason } from "./hubError";
import { blockerFor, buildAnswer, type AnswerPayload } from "./model/answer";
import type { PacketDraft } from "./model/draft";
import { clearAskAttempt, clearAskDraft, readAskAttempt, writeAskAttempt } from "./model/draftStore";

export type Outcome = "uncertain" | "open" | "defaulted" | "recorded" | "dismissed" | "conflict" | "differentDetails" | "changed";

const isAskChanged = (error: unknown): boolean => hasHubReason(error, REASON_ASK_CHANGED);

/**
 * Sending the operator's answer, and never losing it. The payload is frozen
 * into an attempt before it leaves, so after any uncertain response the page
 * only reads the decision back from the server; it never sends the answer a
 * second time. Everything shown as the result comes from that readback.
 */
export function useAnswerFlow({ ask, subject, attemptSubject, draft }: { ask: Ask; subject: string; attemptSubject: string; draft: PacketDraft }) {
  const queryClient = useQueryClient();
  const [attempt, setAttempt] = useState(() => readAskAttempt(attemptSubject, ask.id));
  const [revising, setRevising] = useState(false);
  const [dismissAttempt, setDismissAttempt] = useState(false);
  const [outcome, setOutcome] = useState<Outcome | null>(() => (attempt ? "uncertain" : null));
  const [recordedLabel, setRecordedLabel] = useState("");
  const [readError, setReadError] = useState(false);

  const rejectedRevision = useRef<number | null>(null);
  const readback = useMutation({
    retry: false,
    mutationFn: () => conversationsClient.getAsk({ askId: ask.id }),
    onSuccess: async (response) => {
      const current = response.ask;
      if (!current || current.id !== ask.id || current.revisionCount < ask.revisionCount ||
          (rejectedRevision.current !== null && current.revisionCount <= rejectedRevision.current)) {
        setReadError(true);
        return;
      }
      rejectedRevision.current = null;
      setReadError(false);
      queryClient.setQueryData(["ask", ask.id, subject], current);
      if (current.answerable && attempt?.revision !== undefined && current.revisionCount > attempt.revision) {
        // Only a fresh read of the new version can unlock the preserved draft.
        clearAskAttempt(subject, ask.id);
        setAttempt(null);
        setOutcome("changed");
      } else if (attempt && matchesReceipt(current, attempt)) {
        setOutcome("recorded");
        setRevising(false);
        setRecordedLabel(current.answerLabel || current.answer);
        clearAskDraft(subject, ask.id);
      } else if (current.state === "pending" || current.state === "escalated" || (current.state === "expired" && current.answerable)) {
        // Nothing was recorded yet and the decision still takes the answer.
        setOutcome("open");
      } else if (current.state === "defaulted") {
        setOutcome("defaulted");
      } else if (current.state === "dismissed") {
        setOutcome("dismissed");
        setDismissAttempt(false);
        clearAskDraft(subject, ask.id);
      } else if (current.state === "answered" || current.state === "expired" || current.state === "withdrawn") {
        setOutcome(current.state === "answered" && attempt?.answer === current.answer ? "differentDetails" : "conflict");
        setRecordedLabel(current.answerLabel || current.answer || current.state);
      }
      await queryClient.invalidateQueries({ queryKey: ["asks"] });
    },
    onError: (error) => {
      setReadError(true);
      if (error instanceof ConnectError && error.code === Code.Unauthenticated) setOutcome("uncertain");
    },
  });
  // A losing tab can reload after another reviewer finished. Confirm its
  // restored attempt through a fresh owner read, never a cached queue row.
  const restored = useRef(Boolean(attempt));
  const check = readback.mutate;
  useEffect(() => {
    if (!restored.current || !subject || subject !== attemptSubject) return;
    restored.current = false;
    if (attempt && (!ask.answerable || (attempt.revision !== undefined && ask.revisionCount > attempt.revision))) check();
  }, [ask.answerable, ask.revisionCount, attempt, attemptSubject, check, subject]);

  const answer = useMutation({
    retry: false,
    mutationFn: (payload: AnswerPayload) => {
      return conversationsClient.answer({ askId: ask.id, ...answerFields(payload) }, {
        headers: {
          ...answerRevision(ask.revisionCount).headers,
          ...(revising && ask.answeredAt ? { "Hub-Answer-Replacement": ask.answeredAt } : {}),
        },
      });
    },
    // A successful mutation response is not the displayed terminal state.
    // Confirm the saved answer from the recipient-scoped read path first.
    onSuccess: () => readback.mutate(),
    onError: (error) => {
      if (isAskChanged(error)) {
        rejectedRevision.current = attempt?.revision ?? ask.revisionCount;
        readback.mutate();
        return;
      }
      setOutcome("uncertain");
      // Another tab may already have resolved or withdrawn this request.
      // Read the winner once. Never retry the write.
      if (error instanceof ConnectError && error.code === Code.FailedPrecondition) readback.mutate();
    },
  });
  const dismissMutation = useMutation({
    retry: false,
    mutationFn: (note: string) => conversationsClient.dismiss({ askId: ask.id, note }),
    onSuccess: () => readback.mutate(),
    onError: () => setOutcome("uncertain"),
  });
  const busy = answer.isPending || dismissMutation.isPending;

  const submitWith = (next: PacketDraft) => {
    if (!subject || attempt || busy || blockerFor(ask, next)) return;
    setOutcome(null);
    const payload = buildAnswer(ask, next);
    const saved = { ...payload, subject, revision: ask.revisionCount };
    setAttempt(saved);
    writeAskAttempt(subject, ask.id, saved);
    answer.mutate(payload);
  };

  return {
    attempt,
    outcome,
    recordedLabel,
    readError,
    /** An answer was sent or a dismissal attempted: the answer is frozen and only readback is offered. */
    settling: Boolean(attempt) || dismissAttempt,
    sending: answer.isPending,
    sent: answer.isSuccess,
    revising,
    dismissing: dismissMutation.isPending,
    checking: readback.isPending,
    busy,
    submit: () => submitWith(draft),
    /** Send a draft another screen has already formed (focus review's "accept"). */
    submitDraft: (next: PacketDraft) => submitWith(next),
    beginRevision: () => {
      if (busy) return;
      setAttempt(null);
      clearAskAttempt(subject, ask.id);
      setRevising(true);
      setOutcome(null);
    },
    cancelRevision: () => {
      setRevising(false);
      setOutcome(null);
    },
    dismiss: () => {
      if (busy) return;
      setDismissAttempt(true);
      dismissMutation.mutate(draft.note.trim());
    },
    checkStatus: () => {
      setReadError(false);
      readback.mutate();
    },
  };
}
