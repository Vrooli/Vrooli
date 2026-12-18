import { describe, expect, it } from "vitest";
import { getDefaultVoiceTransport } from "@vrooli/audio-capture-browser";
import { registerScenarioVoiceTransport } from "./index";

describe("scenario voice bootstrap", () => {
  it("registers the WebSocket adapter without opening a capture stream", () => {
    registerScenarioVoiceTransport();
    const transport = getDefaultVoiceTransport();
    expect(transport).not.toBeNull();
    expect(transport?.retainedRoutePolicy).toBe("exact-model");
    expect(typeof transport?.openStream).toBe("function");
  });
});
