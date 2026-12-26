import { Permission } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import { readWayBack } from "@vrooli/api-base/client/way-back";
import { describe, expect, it } from "vitest";

import { keyPage, returned } from "./keyPage";

const at = (url: string, base = "/", here = { pathname: "/get-more", search: "?open=g16" }) => keyPage(url, { providerId: "harbor", level: Permission.RENT, base, here });

describe("the page that takes a key", () => {
  it("leads back to what the person was doing, with the account they were at", () => {
    const { href, leaves } = at("/embedded/onboarding/keys/harbor");
    expect(leaves).toBe(true);
    const way = readWayBack(new URL(href, "http://here").search);
    expect(way?.from).toBe("compute-manager");
    const back = way?.path ?? "";
    expect(returned(`${new URL(back, "http://here").search}&key=works`)).toEqual({ providerId: "harbor", option: "back-rent", search: "?open=g16" });
  });

  it("is found from inside another app too", () => {
    const { href } = at("/embedded/onboarding/keys/harbor", "/apps/compute", { pathname: "/apps/compute/accounts", search: "" });
    expect(href).toMatch(/^\/apps\/compute\/embedded\/onboarding\/keys\/harbor\?from=compute-manager&back=%2Faccounts%3F/);
  });

  it.each(["https://onboarding.example/keys", "//elsewhere.example/keys", "/\\elsewhere.example"])("opens %s beside this one, untouched", (url) => {
    expect(at(url)).toEqual({ href: url, leaves: false });
  });

  it("shows the account as it was to someone who turned back", () => {
    expect(returned("?account=harbor&allow=rent")).toEqual({ providerId: "harbor", option: "", search: "" });
    expect(returned("?open=g16")).toBeUndefined();
  });
});
