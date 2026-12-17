import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, it } from "vitest";

import { makeApiError, DeviceControlApiError } from "../api/client";
import { i18n } from "../i18n";
import { errorMessage } from "./errorMessage";

describe("errorMessage", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
  });

  it("maps Connect errors to Connect code i18n keys", () => {
    const err = new ConnectError("title is required", Code.InvalidArgument);

    expect(errorMessage(err, i18n.t)).toBe("Invalid input: title is required");
  });

  it("maps REST ApiError codes through the same error catalog", () => {
    const err = makeApiError("invalid_request", "title is required", 400);

    expect(errorMessage(err, i18n.t)).toContain("Invalid input:");
  });

  it("shows recovery guidance without exposing the remote driver message", () => {
    const privateMessage = "https://fixture.test/sign-in?code=private";
    expect(errorMessage(new DeviceControlApiError("control_busy", privateMessage, 409), i18n.t)).toContain("Activity");
    expect(errorMessage(new DeviceControlApiError("input_uncertain", privateMessage, 422), i18n.t)).toContain("uncertain");
    expect(errorMessage(new DeviceControlApiError("unmapped", privateMessage, 500), i18n.t)).not.toContain("private");
  });

  it("falls back to ordinary error messages", () => {
    expect(errorMessage(new Error("boom"), i18n.t)).toBe("boom");
  });

  it("maps unknown API codes and primitive failures to stable text", () => {
    expect(errorMessage(makeApiError("future_code", "server detail", 500), i18n.t)).toBe("An unknown error occurred.");
    expect(errorMessage("offline", i18n.t)).toBe("offline");
  });
});
