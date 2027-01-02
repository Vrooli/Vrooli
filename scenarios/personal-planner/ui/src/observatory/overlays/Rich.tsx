import { Fragment } from "react";
import { useTranslation } from "../../i18n";

/** Stands in for a value while the sentence is split, so values are never parsed as markup. */
const slot = (i: number) => `\uE000${i}\uE000`;
const SLOT = /\uE000(\d+)\uE000/;
const BOLD = /(<b>[\s\S]*?<\/b>)/;
type Lookup = (key: string, options: Record<string, string>) => string;

/**
 * A translated sentence that bolds parts of itself with `<b>…</b>`. Values
 * (often user-typed titles) are inserted as text after the sentence is split,
 * so a title containing "<b>" stays literal.
 */
export function Rich({ k, values = {} }: { k: string; values?: Record<string, string | number> }) {
  // Keys come from the typed registry at every call site; this only needs a plain lookup.
  const t = useTranslation().t as Lookup;
  const names = Object.keys(values);
  const sentence = t(k, Object.fromEntries(names.map((name, i) => [name, slot(i)])));
  const fill = (text: string) => text.split(SLOT).map((piece, j) => (j % 2 ? String(values[names[Number(piece)] ?? ""] ?? "") : piece));
  return (
    <>
      {sentence.split(BOLD).map((part, i) => (part.startsWith("<b>") && part.endsWith("</b>")
        ? <b key={i}>{fill(part.slice(3, -4))}</b>
        : <Fragment key={i}>{fill(part)}</Fragment>))}
    </>
  );
}
