import { expect, it } from "vitest";
import { supportsProtocol } from "../../../../../device-control/extension-client/bridge";

it("treats legacy copies as protocol 1 and rejects unknown protocol families", () => {
  expect(supportsProtocol(undefined)).toBe(true);
  expect(supportsProtocol([])).toBe(true);
  expect(supportsProtocol(["1"])).toBe(true);
  expect(supportsProtocol(["2"])).toBe(false);
});
