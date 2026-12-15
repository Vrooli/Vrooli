import { FindingStatus } from "@vrooli/proto-types/web-search/v1/findings/findings_pb";
import type { StatusTone } from "@vrooli/react-component-library/StatusBadge/1";

import { strings } from "../../consts/strings";

export const FINDING_STATUS_LABEL = {
  [FindingStatus.ACTIVE]: strings.findings.statusActive,
  [FindingStatus.DISPUTED]: strings.findings.statusDisputed,
  [FindingStatus.SUPERSEDED]: strings.findings.statusSuperseded,
  [FindingStatus.UNSPECIFIED]: strings.findings.statusUnspecified,
} as const;

type FindingStatusLabel = (typeof FINDING_STATUS_LABEL)[keyof typeof FINDING_STATUS_LABEL];

export function findingStatusProps(status: FindingStatus, translate: (key: FindingStatusLabel) => string) {
  const tone: StatusTone = status === FindingStatus.DISPUTED ? "warning" : "neutral";
  return {
    tone,
    className:
      status === FindingStatus.SUPERSEDED || status === FindingStatus.UNSPECIFIED
        ? "!bg-transparent"
        : undefined,
    "data-status": FindingStatus[status],
    children: translate(FINDING_STATUS_LABEL[status]),
  };
}
