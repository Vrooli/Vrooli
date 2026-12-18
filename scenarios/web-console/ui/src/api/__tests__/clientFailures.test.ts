import { create } from "@bufbuild/protobuf";
import { ClientFailureReportSchema } from "@vrooli/proto-types/web-console/v1/errors/errors_pb";
import { afterEach, expect, it, vi } from "vitest";
import { beaconClientFailure, postClientFailure } from "../clientFailures";

afterEach(() => { vi.unstubAllGlobals(); });

it("sends the same bounded diagnostic fields without invoking the owner client", async () => {
  const report = create(ClientFailureReportSchema, {
    eventId: "evt-1", operation: "integrations.provider.check", code: "unavailable",
    category: "dependency", retry: false,
  });
  const send = vi.fn<typeof fetch>().mockResolvedValue(new Response(null, { status: 204 }));
  const sendBeacon = vi.fn().mockReturnValue(true);
  vi.stubGlobal("fetch", send);
  vi.stubGlobal("navigator", { sendBeacon });
  const signal = new AbortController().signal;
  const payload = JSON.stringify({
    event_id: "evt-1", operation: "integrations.provider.check", code: "unavailable",
    category: "dependency", retry: false,
  });
  await postClientFailure(report, signal);
  expect(send).toHaveBeenCalledWith("/api/v1/client-failures", {
    method: "POST", headers: { "Content-Type": "application/json" }, credentials: "same-origin",
    mode: "same-origin", redirect: "error", keepalive: true, signal, body: payload,
  });
  expect(beaconClientFailure(report)).toBe(true);
  expect(sendBeacon).toHaveBeenCalledWith("/api/v1/client-failures", expect.any(Blob));
  const body = sendBeacon.mock.calls[0]?.[1] as Blob;
  expect(body.type).toBe("application/json");
  const encoded = await new Promise<string | ArrayBuffer | null>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => { resolve(reader.result); };
    reader.onerror = () => { reject(new Error("Could not read beacon")); };
    reader.readAsText(body);
  });
  expect(encoded).toBe(payload);
});
