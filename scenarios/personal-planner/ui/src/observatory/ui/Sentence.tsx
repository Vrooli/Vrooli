import { Fragment, type ReactNode } from "react";
import { useTranslation } from "../../i18n";

/** Stands in for a node while the sentence is translated, so word order stays the locale's. */
const slot = (i: number) => `${i}`;
const SLOT = /(\d+)/;
type Lookup = (key: string, options: Record<string, string>) => string;

/**
 * A translated sentence with styled parts: each `{{name}}` is replaced by the
 * node given for it (a coloured span, a bold date). Plain values go in as
 * text, never markup. Use `Rich` when bold is all the sentence needs.
 */
export function Sentence({ k, parts }: { k: string; parts: Record<string, ReactNode> }) {
  // Keys come from the typed registry at every call site; this only needs a plain lookup.
  const t = useTranslation().t as Lookup;
  const names = Object.keys(parts);
  const text = t(k, Object.fromEntries(names.map((name, i) => [name, slot(i)])));
  return <>{text.split(SLOT).map((piece, j) => <Fragment key={j}>{j % 2 ? parts[names[Number(piece)] ?? ""] : piece}</Fragment>)}</>;
}
