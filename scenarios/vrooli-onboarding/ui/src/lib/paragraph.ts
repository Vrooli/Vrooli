import { isAddress } from "./router";
import { create } from "@bufbuild/protobuf";
import { type Piece, PieceSchema, type Rule } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";

/** It is changed here, or in the app that keeps it. Anything else is only told. */
export const canChange = (rule: Rule): boolean => rule.choices.length > 0 || isAddress(rule.href);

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
