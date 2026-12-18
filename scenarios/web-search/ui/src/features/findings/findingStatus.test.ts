import { describe, expect, it } from "vitest";

import { FindingStatus } from "@vrooli/proto-types/web-search/v1/findings/findings_pb";
import { strings } from "../../consts/strings";
import { findingStatusProps } from "./findingStatus";

describe("finding status presentation", () => {
  it("keeps labels and tones aligned with the lifecycle state", () => {
    const translate = (key: string) => `translated:${key}`;
    expect(findingStatusProps(FindingStatus.ACTIVE, translate)).toMatchObject({
      children: `translated:${strings.findings.statusActive}`,
      tone: "neutral",
      "data-status": "ACTIVE",
    });
    expect(findingStatusProps(FindingStatus.DISPUTED, translate)).toMatchObject({
      children: `translated:${strings.findings.statusDisputed}`,
      tone: "warning",
      "data-status": "DISPUTED",
    });
    expect(findingStatusProps(FindingStatus.SUPERSEDED, translate)).toMatchObject({
      children: `translated:${strings.findings.statusSuperseded}`,
      tone: "neutral",
      className: "!bg-transparent",
      "data-status": "SUPERSEDED",
    });
    expect(findingStatusProps(FindingStatus.UNSPECIFIED, translate)).toMatchObject({
      children: `translated:${strings.findings.statusUnspecified}`,
      tone: "neutral",
      className: "!bg-transparent",
      "data-status": "UNSPECIFIED",
    });
  });
});
