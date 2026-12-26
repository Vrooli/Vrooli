import { timestampDate } from "@bufbuild/protobuf/wkt";
import { PortfolioSyncState, type PortfolioSync } from "@vrooli/proto-types/personal-planner/v1/shared/portfolio_pb";

/**
 * How current Portfolio's rows are, as the server observed it. Only the two
 * states worth a quiet line come through; no Portfolio, or current rows, is
 * null. The server keeps this fresh itself, so there is nothing to retry.
 */
export type PortfolioNotice = { kind: "stale"; observedAt: Date | null } | { kind: "unavailable" };

export function portfolioNoticeOf(sync: PortfolioSync | undefined): PortfolioNotice | null {
  switch (sync?.state) {
    case PortfolioSyncState.STALE: return { kind: "stale", observedAt: sync.observedAt ? timestampDate(sync.observedAt) : null };
    case PortfolioSyncState.UNAVAILABLE: return { kind: "unavailable" };
    default: return null;
  }
}
