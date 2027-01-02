import { proofAssetUrl, type Mark, type ProofRecord } from "../../api/studio";
import { coverLabel, coverStyleName } from "../concepts/coverChoice";

/**
 * One thing the reader can show and feedback can point at: a cover direction
 * or a spread. Marks refer to leaves by what the ledger stores (cover slug or
 * spread number), so a saved mark finds its leaf again on any later visit.
 */
export interface Leaf {
  id: string;
  kind: "cover" | "spread";
  /** Proof-relative image path; mark fractions are fractions of this image. */
  asset: string;
  src: string;
  /** Cover style name without the word "cover", or the page numbers of a spread. */
  name: string;
  cover?: string;
  spread?: number;
  pages?: number[];
}

export function coverLeafId(slug: string): string { return `cover-${slug}`; }
export function spreadLeafId(spread: number): string { return `spread-${String(spread)}`; }

export function pagesLabel(pages: readonly number[], fallback: number): string {
  const [left, right] = pages;
  if (left === undefined) return String(fallback);
  return right === undefined ? String(left) : `${String(left)}–${String(right)}`;
}

/** Every cover direction in proof order, then every spread. */
export function buildLeaves(proof: ProofRecord): Leaf[] {
  const covers = proof.covers.flatMap((cover): Leaf[] => (cover.front_asset ? [{
    id: coverLeafId(cover.slug),
    kind: "cover",
    asset: cover.front_asset,
    src: proofAssetUrl(proof.proof_id, cover.front_asset),
    name: coverStyleName(coverLabel(cover)),
    cover: cover.slug,
  }] : []));
  const spreads = proof.spreads.map((spread): Leaf => ({
    id: spreadLeafId(spread.spread),
    kind: "spread",
    asset: spread.asset,
    src: proofAssetUrl(proof.proof_id, spread.asset),
    name: pagesLabel(spread.pages, spread.spread),
    spread: spread.spread,
    pages: spread.pages,
  }));
  return [...covers, ...spreads];
}

/** The mark that means "this whole leaf". Regions and pins extend it. */
export function leafMark(leaf: Leaf): Mark {
  if (leaf.kind === "cover") return { type: "cover", cover: leaf.cover, asset: leaf.asset };
  const page = leaf.pages?.[0];
  return { type: "spread", spread: leaf.spread, ...(page === undefined ? {} : { page }), asset: leaf.asset };
}

export function leafIdForMark(mark: Mark): string | null {
  if (mark.type === "cover" && mark.cover) return coverLeafId(mark.cover);
  if (mark.type === "spread" && mark.spread !== undefined) return spreadLeafId(mark.spread);
  return null;
}

export function leafForMark(leaves: readonly Leaf[], mark: Mark): Leaf | undefined {
  const id = leafIdForMark(mark);
  if (id) return leaves.find((leaf) => leaf.id === id);
  if (mark.type === "page" && mark.page !== undefined) return leaves.find((leaf) => leaf.pages?.includes(mark.page ?? -1));
  if (mark.asset) return leaves.find((leaf) => leaf.asset === mark.asset);
  return undefined;
}
