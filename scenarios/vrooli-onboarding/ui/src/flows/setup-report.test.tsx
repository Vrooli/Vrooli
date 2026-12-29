import { create } from "@bufbuild/protobuf";
import { Availability, EligibilitySchema, GetChangeResponseSchema, GetOverviewResponseSchema, PlanChangeResponseSchema, SiteStatusSchema, StepState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { setupReport, type SetupIssue } from "../lib/setupReport";
import { button, cleanup, expectNoA11yViolations, FakeLibrary, renderAt, screen } from "../test-utils";

const secret = "no-export-42";
const info = { platform: "win32", arch: "x64", version: "0.1.2-overnight.20261229.1" };
const local = () => create(GetOverviewResponseSchema, {
  revision: "0123456789abcdef", computer: { canChange: true, target: "local", id: secret, name: secret, os: secret },
  rooms: [{ name: secret, id: secret, line: secret }], attention: [{ detail: secret }],
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("uses fixed fields and bounded recovery facts, never paths, account names, error text or request content", () => {
  const cases: [SetupIssue, string][] = [
    [{ stage: "catalog", site: create(SiteStatusSchema, { desktop: true, viewOnly: true, refusedReason: secret }) }, "NO_VERIFIED_BUILD"],
    [{ stage: "requirements", eligibility: create(EligibilitySchema, { reason: secret, state: Availability.UNVERIFIED }) }, "UNVERIFIED"],
    [{ stage: "review", plan: create(PlanChangeResponseSchema, { desktop: true, blockers: [secret], planId: secret, planDigest: secret, page: secret,
      blockedSpace: [{ id: secret, uses: [secret], peakBytes: 3n, freeBytes: 9n, reserveBytes: 7n }] }) }, "STORAGE"],
    [{ stage: "install", run: create(GetChangeResponseSchema, { desktop: true, changeId: secret, steps: [{ state: StepState.DONE }, { state: StepState.FAILED, nextAction: secret, error: secret }] }) }, "PARTLY_DONE"],
  ];
  for (const [issue, code] of cases) {
    const text = setupReport(issue, info, local());
    if (!text) throw new Error("missing report");
    expect(text).not.toContain(secret);
    expect(JSON.parse(text)).toMatchObject({ code, stage: issue.stage, schema: 1, target: info, revision: "0123456789abcdef" });
    expect(new TextEncoder().encode(text).length).toBeLessThanOrEqual(2048);
    expect(setupReport(issue, { ...info, version: "1.0.0-" + secret }, local())).toBeUndefined();
    const trial = { ...info, version: "0.0.1-wintrial.20261229.32" };
    expect(JSON.parse(setupReport(issue, trial, local()) ?? "null")).toMatchObject({ code, target: trial });
    for (const version of ["0.0.1-wintrial.12", trial.version + "+" + secret]) {
      expect(setupReport(issue, { ...info, version }, local())).toBeUndefined();
    }
    const remote = local();
    remote.revision = secret;
    expect(setupReport(issue, info, remote)).toBeUndefined();
    expect(setupReport(issue, info, create(GetOverviewResponseSchema, { revision: "2", computer: { target: secret, canChange: true } }))).toBeUndefined();
  }
});

function renderReport(options: { lookOnly?: boolean; viaTunnel?: boolean } = {}) {
  const library = new FakeLibrary({ apps: 0, name: secret, ...options });
  const getInfo = vi.fn(async () => info);
  const save = vi.fn(async (_content: string, _file: string) => ({ saved: true, filePath: secret }));
  vi.stubGlobal("desktop", { getInfo, save });
  vi.spyOn(library, "site").mockReturnValue({ desktop: true, included: true, fresh: true, viewOnly: true });
  return { ...renderAt("/apps/more", library), save, getInfo };
}

it("previews the exact local file and checks access again before saving", async () => {
  const { user, save, getInfo, container } = renderReport();
  const summary = await screen.findByText("Review troubleshooting details");
  expect(getInfo).not.toHaveBeenCalled();
  await user.click(summary);
  const preview = await screen.findByLabelText("Report preview");
  expect(preview.textContent).not.toContain(secret);
  expect(save).not.toHaveBeenCalled();
  await expectNoA11yViolations(container);
  await user.click(await button("Save a local report"));
  expect(await screen.findByText("Report saved on this computer.")).toBeVisible();
  expect(save).toHaveBeenCalledWith(preview.textContent, "Vrooli-setup.txt");
  expect(getInfo).toHaveBeenCalledTimes(2);
  await user.click(summary);
  expect(screen.queryByLabelText("Report preview")).toBeNull();
});

it("discards a stale preview and never opens a save dialog for it", async () => {
  const { user, library, save } = renderReport();
  await user.click(await screen.findByText("Review troubleshooting details"));
  await screen.findByLabelText("Report preview");
  library.touch();
  await user.click(await button("Save a local report"));
  expect(await screen.findByText(/computer or your access changed/)).toBeVisible();
  expect(save).not.toHaveBeenCalled();
  expect(screen.queryByLabelText("Report preview")).toBeNull();
});

it.each([{ viaTunnel: true }, { lookOnly: true }])("does not collect a report for a remote or read-only visitor", async (options) => {
  const { getInfo } = renderReport(options);
  await screen.findByText("Included apps.");
  expect(screen.queryByText("Review troubleshooting details")).toBeNull();
  expect(getInfo).not.toHaveBeenCalled();
});

it("distinguishes cancelled dialogs and failures without showing a file path", async () => {
  const { user, save } = renderReport();
  save.mockResolvedValueOnce({ saved: false, filePath: "/private/report" }).mockRejectedValueOnce(new Error("/private/report"));
  await user.click(await screen.findByText("Review troubleshooting details"));
  await user.click(await button("Save a local report"));
  expect(await screen.findByText("No file saved.")).toBeVisible();
  await user.click(await button("Save a local report"));
  expect(await screen.findByText(/^Could not confirm the save/)).toBeVisible();
  expect(document.body.textContent).not.toContain("/private/report");
});

it("does not save after a local permission is withdrawn", async () => {
  const { user, library, save } = renderReport();
  await user.click(await screen.findByText("Review troubleshooting details"));
  await screen.findByLabelText("Report preview");
  library.options.lookOnly = true;
  await user.click(await button("Save a local report"));
  expect(await screen.findByText(/computer or your access changed/)).toBeVisible();
  expect(save).not.toHaveBeenCalled();
});
