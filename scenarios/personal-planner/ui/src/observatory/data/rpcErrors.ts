import { Code, ConnectError } from "@connectrpc/connect";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";

/** Someone else saved first; read the current copy before writing again. */
export function isConflict(error: unknown): boolean {
  const code = ConnectError.from(error).code;
  return code === Code.Aborted || code === Code.FailedPrecondition;
}

/** The server does not offer this call yet; callers fall back quietly. */
export const isUnimplemented = (error: unknown) => ConnectError.from(error).code === Code.Unimplemented;

const copy = strings.observatory.errors;
type Wording = (typeof copy)[keyof typeof copy];

/**
 * What the owner reads for each Connect code. `server: true` marks the codes
 * Planner's domains answer with owner-facing wording (validation, refused
 * transitions, duplicates, stale revisions); their message is shown when it
 * reads as a plain sentence, and `local` is shown otherwise. Every other code
 * (internal, unknown, unavailable, network) shows only `local`: the server's
 * text there can carry storage, provider or stack detail.
 * See docs/internal/ERROR-HANDLING.md.
 */
const BY_CODE: Readonly<Partial<Record<Code, { server: boolean; local: Wording }>>> = {
  [Code.InvalidArgument]: { server: true, local: copy.invalid },
  [Code.FailedPrecondition]: { server: true, local: copy.precondition },
  [Code.AlreadyExists]: { server: true, local: copy.duplicate },
  [Code.Aborted]: { server: true, local: copy.conflict },
  [Code.NotFound]: { server: false, local: copy.notFound },
  [Code.Unauthenticated]: { server: false, local: copy.signedOut },
  [Code.PermissionDenied]: { server: false, local: copy.notAllowed },
  [Code.ResourceExhausted]: { server: false, local: copy.busy },
  [Code.Unavailable]: { server: false, local: copy.unreachable },
  [Code.DeadlineExceeded]: { server: false, local: copy.unreachable },
  [Code.Canceled]: { server: false, local: copy.unreachable },
  [Code.Unimplemented]: { server: false, local: copy.unsupported },
};
const OTHERWISE = { server: false, local: copy.generic } as const;

/** Longest server message shown as-is; longer text is a dump, not a sentence. */
const MAX_SENTENCE = 200;
/**
 * A server message is shown only as one plain sentence: no quoted identifiers
 * (ids, keys, provider identities), no `field:` prefix, no structured or
 * multi-line text.
 */
const NOT_A_SENTENCE = [/["`“”]/, /^[\w.[\]]+:\s/, /[{}<>]/, /[\r\n]/] as const;

export function isOwnerSentence(message: string): boolean {
  const text = message.trim();
  return text.length > 0 && text.length <= MAX_SENTENCE && !NOT_A_SENTENCE.some((rule) => rule.test(text));
}

/**
 * Why a call failed, in words the owner can act on, for "Not saved: …" toasts.
 * Network failures and non-Connect errors arrive as Unknown and get the generic line.
 */
export function reasonOf(error: unknown): string {
  const { code, rawMessage } = ConnectError.from(error);
  const rule = BY_CODE[code] ?? OTHERWISE;
  return rule.server && isOwnerSentence(rawMessage) ? rawMessage.trim() : i18n.t(rule.local);
}
