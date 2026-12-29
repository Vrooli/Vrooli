/// <reference lib="es2022.intl" />

// Only whole words with a known regional spelling. Avoid ambiguous changes
// like check/cheque, meter/metre and practice/practise that need word sense.
const common = [
  ["color", "colour"], ["colors", "colours"], ["colored", "coloured"],
  ["favorite", "favourite"], ["favorites", "favourites"], ["flavor", "flavour"],
  ["behavior", "behaviour"], ["honor", "honour"], ["labor", "labour"],
  ["neighbor", "neighbour"], ["neighbors", "neighbours"], ["neighborhood", "neighbourhood"],
  ["center", "centre"], ["centers", "centres"], ["theater", "theatre"],
] as const;
const british = [
  ["organize", "organise"], ["organized", "organised"], ["organizing", "organising"],
  ["organization", "organisation"], ["recognize", "recognise"],
  ["analyze", "analyse"], ["customize", "customise"], ["customized", "customised"],
] as const;
const swiss = ["Straße", "Straßen", "Grüße", "Fuß", "Fußball", "groß", "große", "größer",
  "heiß", "heißt", "weiß", "außer", "schließen"];
const spellings = new Map<string, Map<string, string>>([
  ["en-GB", new Map([...common, ...british])],
  ["en-CA", new Map([...common, ...british.map(([us, uk]) => [uk, us] as const)])],
  ["en-US", new Map([...common, ...british].map(([us, uk]) => [uk, us]))],
  ["de-CH", new Map(swiss.map(word => [word, word.replace("ß", "ss")]))],
]);

function regionalSpelling(source: string, words: Map<string, string>, terms: readonly string[]) {
  // Preserve quotes, spelling examples, capitalized names, technical tokens,
  // and any words appearing in the writer's vocabulary or pronunciation pairs.
  if (/["“”‘«»「」『』]|(?:^|\s)'|\b(?:spell(?:ed|ing)?|literal(?:ly)?)\b/iu.test(source)) return source;
  const reserved = new Set(terms.join(" ").toLowerCase().match(/\p{L}+/gu));
  return source.replace(/(?<!\S)\p{L}+(?=[.,!?;:]?(?:\s|$))/gu, word =>
    reserved.has(word.toLowerCase()) ? word : words.get(word) ?? word);
}

const narrow = "\u202f";
const code = /[`{}<>=]|::|\w\([^()\n]*\)|\b(?:const|var|return|function)\s/;
// Keep URL tokens intact, including trailing punctuation that can be part
// of the path or query. Only space prose boundaries, never 12:30 or 1:1.
function frenchSpacing(source: string) {
  const parts = source.split(/(\b(?:\w+:\/\/|www\.|[\w.-]+\.[a-z]{2,}[/#?])\S*)/giu);
  if (parts.some((part, i) => i % 2 === 0 && code.test(part))) return null;
  return parts.map((part, i) => i % 2 ? part : part
    .replace(/«[ \u00a0\u202f]*(?=\S)/gu, "«" + narrow)
    .replace(/(?<=\S)[ \u00a0\u202f]*([:;?!]+|»)(?=[\s»”")]|$)/gu, narrow + "$1")
  ).join("");
}

const sentences = typeof Intl.Segmenter === "function" ? new Intl.Segmenter("zh", { granularity: "sentence" }) : null;
function cornerQuotes(sentence: string) {
  const han = sentence.match(/\p{Script=Han}/gu)?.length ?? 0;
  if (2 * han <= (sentence.match(/\p{L}/gu)?.length ?? 0)) return sentence;
  const closing: string[] = [];
  let valid = true;
  const result = sentence.replace(/[“”‘]|(?<!\p{Script=Latin})’|’(?!\p{Script=Latin})/gu, mark => {
    if (mark === "“" || mark === "‘") {
      closing.push(mark === "“" ? "”" : "’");
      return mark === "“" ? "「" : "『";
    }
    if (closing.pop() !== mark) valid = false;
    return mark === "”" ? "」" : "』";
  });
  return valid && !closing.length ? result : sentence;
}

/** A local, review-only proposal. No translation, transliteration or script conversion. */
export function localizedProse(source: string, locale: string, terms: readonly string[]): string | null {
  if (source.length > 4096) return null;
  if (locale === "fr") return frenchSpacing(source);
  if (code.test(source)) return null;
  const words = spellings.get(locale);
  if (words) return regionalSpelling(source, words, terms);
  if (locale === "zh-Hant" && sentences && /[“‘]/.test(source)) {
    return Array.from(sentences.segment(source), ({ segment }) => cornerQuotes(segment)).join("");
  }
  return null;
}
