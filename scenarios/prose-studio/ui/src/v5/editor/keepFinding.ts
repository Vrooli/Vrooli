import type { Piece } from "../desk";
import { desk } from "../desk";
import { decision } from "./comparison";
import { fetchPiece, piecePath, unique } from "./data";
import type { Finding } from "./findings";
import type { Workspace } from "./useDraft";

// A linked note belongs to both pieces. Saving its resolution separately
// means an interrupted request can leave a real open note. Reuse it on retry.
export async function keepFinding(
  current: Piece,
  f: Finding,
  reason: string,
  commit: Workspace["commit"],
  stale: string,
) {
  const peer = f.comparison?.peer;
  let peerGeneration: number | undefined;
  if (peer) {
    const fresh = await fetchPiece(peer.id);
    if (
      fresh.cut ||
      fresh.projectId !== current.projectId ||
      fresh.text !== peer.text
    )
      throw Error(stale);
    peerGeneration = fresh.generation;
  }
  const base = piecePath(current.id) + "/notes";
  let note = f.comparison && decision(current, f.comparison);
  let next = current;
  if (!note) {
    next = await desk<Piece>(
      base,
      "POST",
      {
        text: f.comparison?.note ?? f.label + " · " + f.detail,
        quote: unique(current.text, f.quote) ? f.quote : "",
        peerId: peer?.id,
        peerGeneration,
      },
      current.generation,
      crypto.randomUUID(),
    );
    commit(next);
    if (peerGeneration !== undefined) peerGeneration++;
    note = next.notes.find(
      (n) => !current.notes.some((old) => old.id === n.id),
    );
  }
  if (!note) throw Error(stale);
  commit(
    await desk<Piece>(
      base + "/" + encodeURIComponent(note.id),
      "PATCH",
      { resolved: true, reason: reason.trim(), peerGeneration },
      next.generation,
      crypto.randomUUID(),
    ),
  );
}
