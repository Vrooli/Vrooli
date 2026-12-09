import { expect, it } from "vitest";
import { TargetRequestError } from "./workspaceTargetAPI";

it("warns that an uncertain device input may have been applied", () => {
  expect(new TargetRequestError(422, "device").message).toBe("Input may have been applied. Check the device before repeating it.");
});
