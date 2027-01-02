import { create, equals } from "@bufbuild/protobuf";
import { AnswerRequestSchema, type Ask } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import type { AnswerPayload } from "./answer";
import type { AskAttempt } from "./draftStore";

// Only send answer fields. The local subject and revision stay out of the body.
export function answerFields({ answer, note, responses, attachmentNotes, changes, images, attachments }: AnswerPayload) {
  const file = (item: AnswerPayload["images"][number]) => ({ ...item, sizeBytes: BigInt(item.sizeBytes) });
  return { answer, note, responses, attachmentNotes, changes, images: images.map(file),
    ...(attachments?.length ? { attachments: attachments.map(file) } : {}) };
}

/** Compare the complete decision the Hub stored, including sealed form values. */
export function matchesReceipt(current: Ask, attempt: AskAttempt): boolean {
  if (current.state !== "answered" || current.revisionCount !== attempt.revision) return false;
  try {
    return equals(AnswerRequestSchema,
      create(AnswerRequestSchema, answerFields(attempt)),
      create(AnswerRequestSchema, {
        answer: current.answer, note: current.note, responses: current.responses,
        attachmentNotes: current.attachmentNotes, changes: current.answerChanges ?? {},
        images: current.answerImages, attachments: current.answerAttachments,
      }));
  } catch {
    // A damaged stored attempt cannot provide evidence of a match.
    return false;
  }
}
