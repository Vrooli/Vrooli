import { type Key, KeyState } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import { t } from "../i18n";
import { capital, counted, few, momentOf, sentence } from "./words";

export const keyId = ({ logicalId, field }: Pick<Key, "logicalId" | "field">): string => `${logicalId}#${field}`;
/** The address of one key: its name, then its field. It names the key and never holds it. Other apps link to it. */
export const pathOfKey = ({ logicalId, field }: Key): string => `/keys/${[...logicalId.split("/"), field].map(encodeURIComponent).join("/")}`;

/** Some app cannot do its work without it. */
export const isNeeded = (key: Key): boolean => key.wantedBy.some((link) => link.required);
export const isMissing = (key: Key): boolean => key.state === KeyState.MISSING;
export const isRefused = (key: Key): boolean => key.state === KeyState.REFUSED;
export const isStored = (key: Key): boolean => key.state === KeyState.STORED;
/** A person has to do something, or an app cannot work. */
export const wantsYou = (key: Key): boolean => isRefused(key) || (isMissing(key) && isNeeded(key));

/** Whose key this is, by how it starts. The longest beginning wins, because some begin alike. Worked out here, so nothing is sent. */
export function whoseKey(value: string, keys: Key[]): Key | undefined {
  let best: Key | undefined;
  let length = 0;
  for (const key of keys) {
    for (const start of key.startsWith) {
      if (start.length > length && value.startsWith(start)) [best, length] = [key, start.length];
    }
  }
  return best;
}

/** What a key is known to be. "Works" is said only after somebody tried it. */
export function keyWord(key: Key): string {
  switch (key.state) {
    case KeyState.STORED: return t(key.checkedAt ? "keys.works" : "keys.saved");
    case KeyState.MISSING: return t("keys.add");
    case KeyState.REFUSED: return t("keys.renew");
    default: return t("state.unknown");
  }
}

/** How the last try went, and when. It says nothing about now. */
export const lastTry = (key: Key): string =>
  !key.checkedAt ? t("keys.notTried") : t(isRefused(key) ? "keys.refusedAt" : "keys.workedAt", { moment: momentOf(key.checkedAt, new Date(), true) });

/** "This is an OpenRouter key. Pan wants it for bigger voices." */
export function whatItIs(key: Key): string {
  const { name, line, wantedBy } = key;
  const what = t(/^[aeiou]/i.test(name) ? "keys.isAn" : "keys.isA", { name });
  const names = few(wantedBy.map((link) => link.name), 2);
  if (!names) return [what, sentence(line)].filter(Boolean).join(" ");
  // A whole sentence stays as its owner wrote it.
  const short = line !== "" && !/[.!?]$/.test(line);
  return [what, short ? t("keys.wantsFor", { count: wantedBy.length, names, what: line.charAt(0).toLowerCase() + line.slice(1) }) : t("keys.wants", { count: wantedBy.length, names }), short ? "" : line].filter(Boolean).join(" ");
}

export const forWhom = (key: Key): string => few(key.wantedBy.map((link) => link.name), 2);
export const keyNote = (key: Key): string => [sentence(key.line), forWhom(key)].filter(Boolean).join(" ");

/** "3 are here. One is missing. One is optional." Only what is true of these keys. */
export function keysInWords(keys: Key[]): string {
  if (!keys.length) return t("keys.none");
  const count = (word: string, some: Key[]): string => (some.length ? t(`keys.${word}`, { count: some.length, n: capital(counted(some.length)) }) : "");
  return [
    count("here", keys.filter(isStored)),
    count("missing", keys.filter((key) => isMissing(key) && isNeeded(key))),
    count("refused", keys.filter(isRefused)),
    count("optional", keys.filter((key) => isMissing(key) && !isNeeded(key))),
  ].filter(Boolean).join(" ");
}
