import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import { words } from "./data";

export function sentences(text: string) {
  return [
    ...text.matchAll(
      /(?:[^.!?。！？؟\n]|(?<=\p{Nd})\.(?=\p{Nd}))+[.!?。！？؟]*/gu,
    ),
  ].flatMap((m) => {
    const value = m[0].trim();
    return value
      ? [
          {
            text: value,
            start: m.index + m[0].indexOf(value),
            words: words(value),
          },
        ]
      : [];
  });
}

export function reading(text: string) {
  const lines = sentences(text);
  const tokens = text.match(/[a-z]+/gi) ?? [];
  const syllables = tokens.reduce(
    (sum, token) =>
      sum +
      Math.max(
        1,
        token
          .toLowerCase()
          .replace(/(?:[^laeiouy]es|[^aeiouy]e)$/, "")
          .match(/[aeiouy]+/g)?.length ?? 0,
      ),
    0,
  );
  const grade =
    lines.length && tokens.length >= 10
      ? Math.max(
          0,
          (0.39 * tokens.length) / lines.length +
            (11.8 * syllables) / tokens.length -
            15.59,
        ).toFixed(1)
      : "—";
  const seconds = Math.ceil((words(text) * 60) / 215);
  return {
    lines,
    grade,
    seconds,
  };
}
export function readingTime(seconds: number, t: TFunction) {
  return seconds < 60
    ? t(strings.studioEditor.seconds, { seconds })
    : t(strings.studioEditor.minutes, {
        minutes: Math.floor(seconds / 60),
        seconds: seconds % 60,
      });
}
