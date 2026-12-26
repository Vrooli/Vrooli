// Match only clear hesitation sounds. Words such as “like,” “well,” and
// “hum” can carry meaning, as can a sound the speaker explicitly quotes.
const hesitationWord = String.raw`(?:um+|uhm+|uh+|erm+)(?=$|[\s,.!?;:])`;
const quotedText = /"[^"\r\n]*"|“[^”\r\n]*”|‘[^’\r\n]*’|(?<!\p{L})'[^'\r\n]*'|`[^`\r\n]*`/u;
const hesitationRuns = new RegExp(
  `${quotedText.source}|` +
  String.raw`(^|[,.!?;:]?[ \t]+)${hesitationWord}(?:[,.!?;:]?[ \t]+${hesitationWord})*` +
  String.raw`([,.!?;:]*)[ \t]*(\p{L})?`,
  "gimu",
);

export function cleanDictationText(text: string, enabled: boolean, language: string): string {
  if (!enabled || !/^en(?:[-_]|$)/i.test(language)) return text;

  return text.replace(hesitationRuns, (match, prefix: string | undefined, suffix: string, nextLetter: string | undefined, offset: number) => {
    // Preserve quoted spans and ASCII micrometres such as “10 um”.
    if (prefix === undefined) return match;
    const previousCharacter = text[offset - 1] ?? "";
    if (!prefix.trim() && /\p{N}/u.test(previousCharacter)) return match;

    const previousMark = prefix.trim();
    const atLineStart = offset === 0 || /[\r\n]/.test(previousCharacter);
    const next = nextLetter ?? "";
    if (atLineStart) return prefix + next.toUpperCase();

    const sentenceEnd = /[.!?]/;
    const punctuation = previousMark && previousMark !== ","
      ? previousMark
      : sentenceEnd.test(suffix) ? suffix.replace(/^[,;:]+/, "") : "";
    const following = next || (text[offset + match.length] ?? "");
    const space = following && !/[\r\n]/.test(following) ? " " : "";
    return punctuation + space + (sentenceEnd.test(punctuation) ? next.toUpperCase() : next);
  });
}
