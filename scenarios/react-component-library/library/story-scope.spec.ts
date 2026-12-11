import { describe, expect, it } from "vitest";

import cases from "./authored-version-cases.json";
import {
  isAuthoredVersion,
  isDeclared,
  staleDeclarations,
  versionLocation,
  type ReleasePointers,
} from "./story-scope";

describe("isAuthoredVersion", () => {
  // The same table api/internal/gates/version_helpers_test.go runs against the
  // gates' isAuthoredVersion.
  for (const entry of cases.cases) {
    if ((entry as { tsApplies?: boolean }).tsApplies === false) continue;
    it(entry.name, () => {
      const path = `./${entry.path}`;
      const location = versionLocation(path);
      const manifests: Record<string, ReleasePointers> =
        entry.manifest && typeof entry.manifest === "object" && location
          ? { [location.manifest]: entry.manifest as ReleasePointers }
          : {};
      expect(isAuthoredVersion(path, manifests)).toBe(entry.authored);
    });
  }
});

describe("story declarations", () => {
  const declarations = {
    "components/Card/versions/1.3.1": {
      reason:
        "A reason long enough to explain why this story is declared at all.",
      stories: ["default", "overflow"],
    },
  };
  const contracts = {
    "./components/Card/versions/1.3.1/story.json": {
      stories: [{ id: "default" }, { id: "overflow" }],
    },
  };

  it("finds a declared story by contract path and id", () => {
    expect(
      isDeclared(
        declarations,
        "./components/Card/versions/1.3.1/story.json",
        "overflow",
      ),
    ).toBe(true);
    expect(
      isDeclared(
        declarations,
        "./components/Card/versions/1.3.1/story.json",
        "compact",
      ),
    ).toBe(false);
    expect(
      isDeclared(
        declarations,
        "./components/Card/versions/1.3.0/story.json",
        "default",
      ),
    ).toBe(false);
  });

  it("reports nothing for a current declaration", () => {
    expect(staleDeclarations(declarations, contracts)).toEqual([]);
  });

  it("reports an entry whose version is no longer authored, a vanished story and a missing reason", () => {
    expect(staleDeclarations(declarations, {})).toEqual([
      "components/Card/versions/1.3.1: no longer an authored version, delete the entry",
    ]);
    expect(
      staleDeclarations(declarations, {
        "./components/Card/versions/1.3.1/story.json": {
          stories: [{ id: "default" }],
        },
      }),
    ).toEqual(["components/Card/versions/1.3.1: has no story overflow"]);
    expect(
      staleDeclarations(
        {
          "components/Card/versions/1.3.1": {
            reason: "short",
            stories: ["default"],
          },
        },
        contracts,
      ),
    ).toEqual(["components/Card/versions/1.3.1: needs a reason"]);
  });
});
