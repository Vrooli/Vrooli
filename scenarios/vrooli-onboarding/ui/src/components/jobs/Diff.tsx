import { parseUnifiedPatch } from "@vrooli/react-component-library/DiffViewer/1";
import { useMemo } from "react";
import { t } from "../../i18n";
import { Dozen } from "../pieces/lists";

const SIGN = { added: "+", removed: "−", context: "" } as const;
/** More lines than this at once make a phone slow. */
const LINES = 200;

interface Row {
  key: string;
  kind: keyof typeof SIGN | "gap";
  text: string;
  line?: number;
}

/** The changed lines of one file. Its name stands above them, so what only a program reads is left out. */
export function Diff({ name, text }: { name: string; text: string }) {
  const rows = useMemo<Row[] | undefined>(() => {
    try {
      return parseUnifiedPatch(text).files.flatMap((file) => file.hunks.flatMap((hunk, at): Row[] => [
        ...(at ? [{ key: `gap ${at}`, kind: "gap" as const, text: "" }] : []),
        ...hunk.lines.map((line, i): Row => ({ key: `${at} ${i}`, kind: line.kind, text: line.text, line: line.kind === "removed" ? line.oldLine : line.newLine })),
      ]));
    } catch {
      return undefined;
    }
  }, [text]);
  if (!rows?.length) return <pre className="line" tabIndex={0}>{text}</pre>;
  return (
    <div className="diff" role="group" aria-label={name} tabIndex={0}>
      <Dozen name={`lines ${name}`} className="lines" step={LINES} items={rows} render={({ key, kind, text: words, line }) => (kind === "gap" ? <li key={key} data-kind="gap" aria-hidden="true">⋯</li> : (
        <li key={key} data-kind={kind}><span>{line}</span><i aria-hidden="true">{SIGN[kind]}</i>{kind === "context" ? null : <span className="unseen">{t(`job.${kind}`)} </span>}<code>{words}</code></li>
      ))} />
    </div>
  );
}
