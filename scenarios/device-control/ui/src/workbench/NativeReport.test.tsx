import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { setLocale } from "@/i18n";
import ar from "./i18n/ar.json";
import en from "./i18n/en.json";
import ja from "./i18n/ja.json";
import { NativeSteps } from "./NativeReport";

afterEach(async () => {
  cleanup();
  await setLocale("en");
});

it.each(["en", "ja", "ar"] as const)("distinguishes a wrong value from a missing control in %s", async locale => {
  await setLocale(locale);
  const { deviceTextMismatch: mismatch, checkDeviceTarget: missing } = { en, ja, ar }[locale];
  const report = (failure: string) => (
    <NativeSteps running={false} summary={{
      steps: [{ id: "verify", kind: "semantic-assert", status: "failed", failure_class: failure }],
      evidence: [],
    }} />
  );
  const view = render(report("text-mismatch"));
  expect(screen.getByText(mismatch)).toBeVisible();
  expect(screen.queryByText(missing)).toBeNull();
  view.rerender(report("target"));
  expect(screen.getByText(missing)).toBeVisible();
  expect(screen.queryByText(mismatch)).toBeNull();
});
