import { create } from "@bufbuild/protobuf";
import { type Piece, PieceSchema, type Rule } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import type { ReactNode } from "react";
import { t } from "../../i18n";
import { capital } from "../../lib/words";
import { type Choice, Slot } from "./controls";

/** Text with marked parts, as it stands inside a title or a paragraph. */
export function Pieces({ pieces, rules, children }: { pieces: Piece[]; rules: Rule[]; children: (rule: Rule) => ReactNode }) {
  const byId = new Map(rules.map((rule) => [rule.id, rule]));
  // The full stop or comma after a marked part never starts a line of its own.
  const stopAt = (at: number): string => { const next = pieces[at]?.piece; return next?.case === "text" ? /^[.,;:!?]+/.exec(next.value)?.[0] ?? "" : ""; };
  return (
    <>
      {pieces.map(({ piece }, at) => {
        if (piece.case === "text") return <span key={at}>{pieces[at - 1]?.piece.case === "ruleId" ? piece.value.slice(stopAt(at).length) : piece.value}</span>;
        const rule = piece.case ? byId.get(piece.value) : undefined;
        return <span key={at} className="keep">{rule ? children(rule) : null}{stopAt(at + 1)}</span>;
      })}
    </>
  );
}

export const isAddress = (href: string): boolean => /^(https?:\/\/|\/)/.test(href);
/** It is changed here, or in the app that keeps it. Anything else is only told. */
export const canChange = (rule: Rule): boolean => rule.choices.length > 0 || isAddress(rule.href);

/** An answer in plain words. Unlike a marked part, it may go on in the next line. */
export const Told = ({ children }: { children: ReactNode }) => <span className="told">{children}</span>;

/** A rule as it stands in a sentence or at the end of a row. */
export function Marked(props: Parameters<typeof Answer>[0]) {
  const { rule: { question, label, choices, href }, row } = props;
  if (choices.length) return <Answer {...props} />;
  if (isAddress(href)) return <a className={row ? "slot row-slot" : "slot"} href={href} target="_blank" rel="noreferrer" title={question}><span>{label}</span><span className="unseen"> {t("rules.elsewhere")}</span></a>;
  return <Told>{label}</Told>;
}

/** Whole sentences, each with the marked parts in it. */
export function sentencesOf(pieces: Piece[]): Piece[][] {
  const all: Piece[][] = [[]];
  for (const one of pieces) {
    if (one.piece.case !== "text") {
      all.at(-1)?.push(one);
      continue;
    }
    for (const [at, value] of one.piece.value.split(/(?<=[.!?]) +/).entries()) {
      if (at) all.push([]);
      if (value) all.at(-1)?.push(create(PieceSchema, { piece: { case: "text", value } }));
    }
  }
  return all.filter((some) => some.length);
}

/** One marked part with its answers. Where the answer goes is for the screen to say. */
export function Answer({ rule, ways, value = rule.value, row, disabled, onChoose }: { rule: Rule; /** For an answer that cannot be chosen yet: where a person mends that. */ ways?: Record<string, Choice["way"]>; /** Chosen here, and not said to anybody yet. */ value?: string; row?: boolean; disabled?: boolean; onChoose: (value: string) => void }) {
  return (
    <Slot
      row={row}
      question={rule.question}
      value={value}
      shown={value === rule.value ? rule.label : rule.choices.find((one) => one.value === value)?.label}
      disabled={disabled}
      options={rule.choices.map((choice) => ({ id: choice.value, name: capital(choice.label), hint: choice.detail, off: !choice.available, way: choice.available ? undefined : ways?.[choice.value] }))}
      onChoose={(chosen) => { if (chosen !== value) onChoose(chosen); }}
    />
  );
}
