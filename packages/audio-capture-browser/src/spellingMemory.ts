import { applyDictationEdit, suggestDictationEdit, type DictationEdit } from "./dictationFormatting";

/** Session-only experimental prompt hints. A scope is supplied by the caller,
 * never inferred from audio. These hints cannot authorize a text substitution. */
export interface SpellingScope {
  profile: string;
  project: string;
}
export interface SpellingCorrection extends SpellingScope {
  turn: string;
  source: "explicit-spelling" | "rewrite" | "context";
  permitted: boolean;
  sensitive: boolean;
  before: string;
  after: string;
}

const name = /^\p{L}[\p{L}\p{M}]{1,39}$/u;
const key = (word: string) => word.normalize().toLowerCase();

interface Approval { from: string; to: string }

// Permission on an event covers only that turn. Close the entire session
// on permission withdrawal. Turn IDs must be opaque and unique per session.
function approvalSession({ profile, project }: SpellingScope,
                         validate: (from: string, to: string) => Approval | "withdraw" | null) {
  const matches = (scope: SpellingScope) => !!profile.trim() && !!project.trim() &&
    scope.profile === profile && scope.project === project;
  // Retain only the ID of a retired turn so retries cannot recreate its vote.
  const turns = new Map<string, Approval | null>();
  let closed = false;
  function close() {
    closed = true;
    turns.clear();
  }
  function retire(matchesApproval: (approval: Approval) => boolean) {
    for (const [id, approval] of turns) {
      if (approval && matchesApproval(approval)) turns.set(id, null);
    }
  }
  const controls = {
    record(event: SpellingCorrection): boolean {
      if (closed || !matches(event) || event.source !== "explicit-spelling" ||
          event.permitted !== true || event.sensitive !== false || !event.turn.trim() ||
          turns.has(event.turn)) return false;
      const approval = validate(event.before, event.after);
      if (!approval) return false;
      // Never silently ignore a possible conflict while serving older votes.
      if (turns.size >= 256) {
        close();
        return false;
      }
      if (approval === "withdraw") {
        retire(previous => previous.from === event.before);
        turns.set(event.turn, null);
        return false;
      }
      turns.set(event.turn, approval);
      return true;
    },
    undo(scope: SpellingScope, turn: string) {
      if (!matches(scope) || !turns.get(turn)) return false;
      turns.set(turn, null);
      return true;
    },
    forget(scope: SpellingScope, spelling: string) {
      if (!matches(scope)) return;
      const word = key(spelling);
      retire(event => key(event.from) === word || key(event.to) === word);
    },
    close,
  };
  function approvals(scope: SpellingScope) {
    const groups = new Map<string, Map<string, number>>();
    if (closed || !matches(scope)) return groups;
    for (const approval of turns.values()) {
      if (!approval) continue;
      const { from, to } = approval;
      const counts = groups.get(from) ?? new Map<string, number>();
      counts.set(to, (counts.get(to) ?? 0) + 1);
      groups.set(from, counts);
    }
    return groups;
  }
  return { controls, approvals };
}

function agreed(counts: Map<string, number> | undefined): string | undefined {
  if (counts?.size !== 1) return;
  for (const [to, count] of counts) if (count >= 2) return to;
}

export function createSpellingMemory(scope: SpellingScope) {
  const { controls, approvals } = approvalSession(scope, (before, after) => {
    const from = before.normalize();
    const to = after.normalize();
    if (!name.test(from) || !name.test(to) || from === to) return null;
    return { from: key(from), to };
  });
  return {
    ...controls,
    terms(scope: SpellingScope): string[] {
      const groups = approvals(scope);
      const eligible = new Set<string>();
      for (const counts of groups.values()) {
        const to = agreed(counts);
        if (to) eligible.add(to);
      }
      return [...eligible].filter(to => {
        const competing = groups.get(key(to));
        return (!competing || (competing.size === 1 && competing.has(to))) &&
          ![...eligible].some(other => other !== to && key(other) === key(to));
      }).slice(0, 12);
    },
  };
}

const draftPhrase = /^(?:[a-z]{2,40} ){1,4}[a-z]{2,40}[.!?]$/i;
const letters = (text: string) => text.toLowerCase().replace(/ /g, "");

export function canRememberSpelling(from: string, to: string) {
  return draftPhrase.test(from) && draftPhrase.test(to) && letters(from) === letters(to);
}

const properName = /^\p{Lu}[\p{Ll}\p{M}]{1,39}$/u;

export function canRememberName(from: string, to: string) {
  return properName.test(from) && properName.test(to);
}

/** Session-only review. A confirmed name can recur in a new sentence.
 * Spacing and capitalization still require the exact same draft. */
export function createDraftSpellingMemory(scope: SpellingScope) {
  const { controls, approvals } = approvalSession(scope, (from, to) => {
    if (canRememberName(from, to)) return { from, to };
    if (!draftPhrase.test(from)) return null;
    // A different request invalidates prior evidence for this exact draft.
    // Never retain or propose the replacement as a spelling correction.
    if (!canRememberSpelling(from, to)) return "withdraw";
    return { from, to };
  });

  function reviewTerms(scope: SpellingScope, text: string, terms: readonly string[]) {
    const groups = approvals(scope);
    if (!groups.size || suggestDictationEdit(text, terms)) return null;
    const to = agreed(groups.get(text));
    if (to && draftPhrase.test(text)) {
      return to === text ? null : [...terms, text.slice(0, -1) + " → " + to.slice(0, -1)];
    }
    // Reuse the dictionary's literal, overlap and context checks. A
    // correction involving another disputed spelling cannot form a chain.
    const aliases: string[] = [];
    for (const [heard, votes] of groups) {
      const spelling = agreed(votes);
      if (spelling && canRememberName(heard, spelling) && !groups.has(spelling)) {
        aliases.push(heard + " → " + spelling);
      }
    }
    return aliases.length ? [...terms, ...aliases] : null;
  }
  return {
    ...controls,
    preview(scope: SpellingScope, text: string, terms: readonly string[]) {
      const current = reviewTerms(scope, text, terms);
      return current ? suggestDictationEdit(text, current) : null;
    },
    approve(scope: SpellingScope, text: string, edit: DictationEdit, terms: readonly string[]) {
      const current = reviewTerms(scope, text, terms);
      return current && edit.rule === "dictionary" ? applyDictationEdit(text, edit, current) : null;
    },
  };
}
