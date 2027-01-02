import { it, expect } from "vitest";
import { DEFAULT_MANIFEST } from "../types/deployment";
import { checkWebsiteManifest, websiteSetup } from "./websiteSetup";
it("imports the selected landing page destination without credentials or an execution instruction", () => {
  const url =
    "#wizard?scenario=landing-page-business-suite&domain=staging.shop.example&environment=staging&execute=true&host=other.example";
  expect(websiteSetup(url)).toEqual({
    scenario_id: "landing-page-business-suite",
    domain: "staging.shop.example",
    environment: "staging",
  });
  for (const bad of [
    "staging@shop.example",
    "shop.example",
    "staging.shop.example:22",
    "staging.shop.example/path",
  ]) {
    expect(
      websiteSetup(url.replace("staging.shop.example", bad)),
    ).toBeUndefined();
  }
  expect(
    websiteSetup(url.replace("landing-page-business-suite", "web-console")),
  ).toBeUndefined();
});

it("stops a preview draft that lost its domain, environment or app", () => {
  const setup = websiteSetup(
    "#wizard?scenario=landing-page-business-suite&domain=staging.site.example&environment=staging",
  );
  const manifest = {
    ...DEFAULT_MANIFEST,
    scenario: { id: "landing-page-business-suite" },
    environment: "staging",
    edge: { ...DEFAULT_MANIFEST.edge, domain: "staging.site.example" },
  };
  expect(() => checkWebsiteManifest(setup, manifest)).not.toThrow();
  for (const changed of [
    { environment: "production" },
    { scenario: { id: "web-console" } },
    { edge: DEFAULT_MANIFEST.edge },
  ]) {
    expect(() =>
      checkWebsiteManifest(setup, { ...manifest, ...changed }),
    ).toThrow(/selected website/);
  }
});
