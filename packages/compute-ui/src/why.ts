import { ConnectError } from '@connectrpc/connect';
import type { StillCharging } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { FilesFact, Operation, Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { RefusalDetailSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Format } from './format.js';
import type { Words } from './words/index.js';

interface Said {
  code: string;
  /** What it names: a task, a place or a provider. */
  subject?: string | undefined;
  /** What another app or the provider said, in its own words. */
  detail?: string | undefined;
  /** The server's own sentence. */
  text: string;
}

/** A reason in the person's language. One without words here is shown as the server wrote it. */
function whyOf({ code, subject, detail, text }: Said, w: Words): string {
  const words = Object.hasOwn(w.why, code) ? w.why[code as keyof Words['why']] : undefined;
  if (words === undefined || (typeof words !== 'string' && !subject)) return text;
  return [typeof words === 'string' ? words : words(subject ?? ''), detail].filter(Boolean).join(' ');
}

/** Why a review can't be agreed to. */
export const reviewWhy = (review: Review, w: Words, provider = w.gate.provider): string =>
  whyOf({ code: review.gateCode, subject: review.gateSubject || provider, detail: review.gateDetail, text: review.gateReason }, w);

/** Why a change stopped, or is still being tried. */
export const operationWhy = (operation: Operation, w: Words, provider = w.gate.provider): string =>
  whyOf({ code: operation.reasonCode, subject: operation.reasonSubject || provider, detail: operation.reasonDetail, text: operation.reason }, w);

/** Why a rental that should be gone still costs money. */
export const stuckWhy = (stuck: StillCharging, w: Words, provider = w.gate.provider): string =>
  whyOf({ code: stuck.reasonCode, subject: provider, text: stuck.reason }, w);

/** What a receipt says about files that are missing or older, and what caused it. */
export function filesWhy(files: FilesFact, { f, w }: { f: Format; w: Words }): string {
  const cause = whyOf({ code: files.causeCode, subject: files.place, text: '' }, w);
  if (files.causeCode && !cause) return files.reason;
  return whyOf({ code: files.reasonCode, subject: files.madeAt ? f.when(files.madeAt) : files.place, detail: cause, text: files.reason }, w);
}

/** Why the server said no to a press. Nothing when it did not say so in a way that has words. */
export function refusalWhy(error: ConnectError, w: Words): string {
  const said = error.findDetails(RefusalDetailSchema)[0];
  return said ? whyOf({ ...said, subject: said.subject || w.gate.provider, text: '' }, w) : '';
}
