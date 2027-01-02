import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  ExposureSchema,
  LeaseStatus,
} from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import { ListRoutesResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import { library, remaining } from "./library";

describe("[REQ:DASH-003] Remote address inventory", () => {
  const route = (subdomain: string) => ({
    scenario: "notes",
    subdomain,
    publicUrl: "https://" + subdomain + ".example.invalid",
  });
  const manifest = create(ListRoutesResponseSchema, {
    routes: [route("private"), route("archive")],
    availableApps: [
      { scenario: "notes", name: "Notes" },
      { scenario: "reader", name: "Reader" },
    ],
  });
  it("keeps a closing grant on its own hostname and out of the picker", () => {
    const exposure = create(ExposureSchema, {
      ...route("archive"),
      lease: { id: "a", status: LeaseStatus.CLOSING, scenario: "notes" },
    });
    const { registered, choices } = library(manifest, [exposure]);
    expect(registered[0]?.route.subdomain).toBe("archive");
    expect(registered[0]?.active).toBe(true);
    expect(registered[1]?.lease).toBeUndefined();
    expect(registered[1]?.active).toBe(false);
    expect(choices.map((a) => a.id)).toEqual(["reader"]);
  });
  it("does not present an elapsed lease as confirmed off", () => {
    const { registered } = library(manifest, [
      create(ExposureSchema, {
        ...route("private"),
        lease: { status: LeaseStatus.ACTIVE, expiresAt: { seconds: 100n } },
      }),
    ]);
    const [active, idle] = registered;
    if (!active || !idle) throw new Error("Missing addresses");
    expect(active.active).toBe(true);
    expect(remaining(active, 99000)).not.toEqual(remaining(active, 101000));
    expect(remaining(active, 101000)).not.toEqual(remaining(idle));
  });
});
