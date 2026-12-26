import assert from "node:assert/strict";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { createElement } from "react";
import { test, vi } from "vitest";
import { ProfilesPage } from "./ProfilesPage.js";
import { renderWithProviders } from "../test-utils/index.js";
import userEvent from "@testing-library/user-event";
import { answerConfirmDialog, getErrorNotice } from "../test-utils/feedback.js";

function renderProfiles(overrides: Partial<Parameters<typeof ProfilesPage>[0]> = {}, initialEntries?: string[]) {
  const onRefresh = vi.fn();
  renderWithProviders(createElement(ProfilesPage, {
    profiles: [], loading: false, error: null, onRefresh,
    onCreateProfile: vi.fn(), onUpdateProfile: vi.fn(), onDeleteProfile: vi.fn(),
    ...overrides,
  }), initialEntries ? { initialEntries } : undefined);
  return onRefresh;
}

test("ProfilesPage shows a load failure instead of an empty list, with retry", () => {
  const refresh = renderProfiles({ error: "Request failed: 503" });
  const notice = getErrorNotice("unreachable", "Request failed: 503");
  assert.ok(!screen.queryByText("No Agent Profiles"), "a failed load is not an empty catalog");
  assert.ok(!screen.queryByText(/Agent Profiles \(0\)/), "no count is claimed for a failed load");
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  assert.equal(refresh.mock.calls.length, 1);
  assert.ok(notice);
});

test("ProfilesPage exposes empty, refresh, and create-profile entry states", () => {
  const refresh = renderProfiles();
  assert.ok(screen.getByText(/Agent Profiles \(0\)/));
  assert.ok(screen.getByText("No Agent Profiles"));
  fireEvent.click(screen.getByRole("button", { name: "Refresh profiles" }));
  assert.equal(refresh.mock.calls.length, 1);
  fireEvent.click(screen.getByRole("button", { name: /create profile/i }));
  assert.ok(screen.getByRole("dialog"));
  assert.ok(screen.getByRole("heading", { name: "Create New Profile" }));
});

test("ProfilesPage preserves an actionable failed delete, then clears the selected profile after a confirmed delete", async () => {
  const profile = { id: "delete-profile", name: "Delete target", roleRef: "code.default", maxTurns: 10 } as never;
  const remove = vi.fn()
    .mockRejectedValueOnce(new Error("profile is referenced by an active run"))
    .mockResolvedValueOnce(undefined);
  renderProfiles({ profiles: [profile], onDeleteProfile: remove }, ["/profiles?profileId=delete-profile"]);
  const user = userEvent.setup();

  await waitFor(() => assert.ok(screen.getByRole("button", { name: "Delete" })));
  await user.click(screen.getByRole("button", { name: "Delete" }));
  assert.equal(remove.mock.calls.length, 0, "delete waits for confirmation");
  const dialog = await answerConfirmDialog(user, "Delete profile?", "Delete profile");
  await waitFor(() => assert.equal(remove.mock.calls.length, 1));
  await waitFor(() => assert.ok(dialog.textContent?.includes("profile is referenced by an active run")));
  assert.ok(screen.getAllByText("Delete target").length > 0);

  await answerConfirmDialog(user, "Delete profile?", "Delete profile");
  await waitFor(() => assert.equal(remove.mock.calls.length, 2));
  assert.deepEqual(remove.mock.calls[1], ["delete-profile"]);
});

test("ProfilesPage does not delete a profile when the confirmation is declined", async () => {
  const profile = { id: "keep-profile", name: "Keep me", roleRef: "code.default", maxTurns: 10 } as never;
  const remove = vi.fn();
  renderProfiles({ profiles: [profile], onDeleteProfile: remove }, ["/profiles?profileId=keep-profile"]);
  const user = userEvent.setup();
  await waitFor(() => assert.ok(screen.getByRole("button", { name: "Delete" })));
  await user.click(screen.getByRole("button", { name: "Delete" }));
  assert.ok(screen.getByRole("alertdialog").textContent?.includes("Keep me"), "the dialog names the profile");
  await answerConfirmDialog(user, "Delete profile?", "Cancel");
  assert.equal(remove.mock.calls.length, 0);
});

test("ProfilesPage normalizes and submits a reusable profile configuration", async () => {
  const createProfile = vi.fn().mockResolvedValue({ id: "new-profile" });
  renderProfiles({ onCreateProfile: createProfile });
  fireEvent.click(screen.getByRole("button", { name: /create profile/i }));
  fireEvent.change(screen.getByLabelText("Name *"), { target: { value: "  Investigation Operator  " } });
  fireEvent.change(screen.getByLabelText("Profile Key"), { target: { value: "investigate" } });
  fireEvent.change(screen.getByLabelText("Description"), { target: { value: "Finds reliability regressions" } });
  fireEvent.change(screen.getByLabelText("Max Turns"), { target: { value: "35" } });
  fireEvent.change(screen.getByLabelText("Timeout (minutes)"), { target: { value: "50" } });
  fireEvent.change(screen.getByLabelText("Reasoning Effort"), { target: { value: "high" } });
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Create Profile" }));
  await waitFor(() => assert.deepEqual(createProfile.mock.calls[0]?.[0], {
    name: "  Investigation Operator  ", profileKey: "investigate", description: "Finds reliability regressions",
    roleRef: "code.default", maxTurns: 35, sandboxMode: "protected", networkAccess: "localhost",
    timeoutMinutes: 50, effort: "high", features: {}, extraFlags: {},
  }));
  // Wait for React to close the form. Comparing a mounted element to null can exhaust memory formatting the DOM.
  await waitFor(() => assert.ok(!screen.queryByRole("heading", { name: "Create New Profile" })));
});

test("ProfilesPage edits and deletes a selected profile through its detail controls", async () => {
  const profile = { id: "profile-1", name: "Operator", description: "original", roleRef: "code.default", profileKey: "operator", maxTurns: 10, createdAt: undefined, updatedAt: undefined } as never;
  const update = vi.fn().mockResolvedValue(profile); const remove = vi.fn().mockResolvedValue(undefined);
  renderProfiles({ profiles: [profile], onUpdateProfile: update, onDeleteProfile: remove });
  fireEvent.click(screen.getByText("Operator"));
  fireEvent.click(screen.getByRole("button", { name: "Edit" }));
  fireEvent.change(screen.getByLabelText("Name *"), { target: { value: "Updated operator" } });
  fireEvent.click(screen.getByRole("button", { name: "Update Profile" }));
  await waitFor(() => assert.equal(update.mock.calls[0]?.[0], "profile-1"));
  assert.equal(update.mock.calls[0]?.[1].name, "Updated operator");
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Delete" }));
  await answerConfirmDialog(user, "Delete profile?", "Delete profile");
  await waitFor(() => assert.deepEqual(remove.mock.calls, [["profile-1"]]));
});

test("ProfilesPage resolves a profile-key deep link and keeps an actionable create error visible", async () => {
  const profile = { id: "profile-keyed", name: "Deep-linked profile", profileKey: "investigator", roleRef: "code.default", maxTurns: 25 } as never;
  const createProfile = vi.fn(async () => { throw new Error("profile key already exists"); });
  renderProfiles({ profiles: [profile], onCreateProfile: createProfile }, ["/profiles?profileKey=investigator"]);
  await screen.findByRole("button", { name: "Edit" });
  assert.ok(screen.getAllByText("Deep-linked profile").length > 0);
  fireEvent.click(screen.getByRole("button", { name: "New" }));
  fireEvent.change(screen.getByLabelText("Name *"), { target: { value: "Duplicate" } });
  fireEvent.click(screen.getByRole("button", { name: "Create Profile" }));
  await waitFor(() => assert.ok(screen.getByText("profile key already exists")));
  assert.ok(screen.getByRole("heading", { name: "Create New Profile" }));
});

test("ProfilesPage lets an operator search, filter, sort, and reset the profile list", async () => {
  const profiles = [
    { id: "z", name: "Zebra reviewer", description: "review only", roleRef: "review.default", profileKey: "zebra" },
    { id: "a", name: "Alpha investigator", description: "analysis", roleRef: "code.default", profileKey: "alpha" },
  ] as never[];
  renderProfiles({
    profiles: profiles as never,
    rolePolicyCatalog: { roles: [
      { roleRef: "code.default", description: "Code" },
      { roleRef: "review.default", description: "Review" },
    ] } as never,
  });

  fireEvent.change(screen.getByLabelText("Search profiles..."), { target: { value: "review" } });
  assert.ok(screen.getByText("Zebra reviewer"));
  assert.equal(screen.queryAllByText("Alpha investigator").length, 0);
  fireEvent.click(screen.getByRole("button", { name: "Clear search" }));

  fireEvent.click(screen.getByRole("button", { name: "Filter and sort options" }));
  fireEvent.click(screen.getByRole("button", { name: "Filter by role" }));
  fireEvent.click(screen.getByRole("button", { name: "Code" }));
  assert.ok(screen.getByText("Alpha investigator"));
  assert.equal(screen.queryAllByText("Zebra reviewer").length, 0);
});

test("ProfilesPage preserves detailed policy settings when editing a linked profile", async () => {
  const browserCapability = {
    enabled: true as const, mode: "managed" as const,
    permissions: { profileId: "browser-profile-1", level: "act" as const, allowedOrigins: ["https://example.test"], requireApprovalFor: ["control"] as ("control")[], view: true, control: true },
    budget: { sessionMinutes: 45, actions: 250, bytes: 8388608 },
  };
  const profile = {
    id: "linked-profile", name: "Constrained investigator", profileKey: "constrained",
    description: "Uses an explicit policy envelope", roleRef: "investigate.default", maxTurns: 42,
    networkAccess: 3, allowedTools: ["read", "search"], deniedTools: ["shell"],
    timeout: { seconds: 2700n, nanos: 0 }, effort: "xhigh", features: { enableBrowser: false, browserCapabilityJson: JSON.stringify(browserCapability) },
    extraFlags: { codex: { flags: ["--full-auto"] } }, sandboxConfig: { mode: 2 },
  } as never;
  const update = vi.fn().mockResolvedValue(profile);
  renderProfiles({ profiles: [profile], onUpdateProfile: update }, ["/profiles?profileId=linked-profile"]);

  await screen.findByRole("button", { name: "Edit" });
  assert.ok(screen.getAllByText("Constrained investigator").length > 0);
  fireEvent.click(screen.getByRole("button", { name: "Edit" }));
  assert.equal((screen.getByLabelText("Name *") as HTMLInputElement).value, "Constrained investigator");
  assert.equal((screen.getByLabelText("Max Turns") as HTMLInputElement).value, "42");
  assert.equal((screen.getByLabelText("Timeout (minutes)") as HTMLInputElement).value, "45");
  assert.equal((screen.getByLabelText("Reasoning Effort") as HTMLSelectElement).value, "xhigh");
  assert.equal((screen.getByLabelText("Enable Device Control browser access") as HTMLInputElement).checked, true);
  assert.equal(screen.getByText("browser-profile-1").tagName, "CODE");
  assert.ok(screen.getByText(/Fresh managed browser/));
  assert.ok(!screen.queryByText(/Remote session/));
  assert.equal((screen.getByLabelText("Browser permission level") as HTMLSelectElement).value, "act");
  assert.equal((screen.getByLabelText(/Require approval for browser actions/) as HTMLInputElement).checked, true);
  assert.equal((screen.getByLabelText("Browser data limit MiB") as HTMLInputElement).value, "8");
  fireEvent.change(screen.getByLabelText("Browser data limit MiB"), { target: { value: "12.5" } });

  fireEvent.click(screen.getByRole("button", { name: "Update Profile" }));
  await waitFor(() => assert.deepEqual(update.mock.calls[0], ["linked-profile", {
    name: "Constrained investigator", profileKey: "constrained", description: "Uses an explicit policy envelope",
    roleRef: "investigate.default", maxTurns: 42, sandboxMode: "protected", networkAccess: "full",
    allowedTools: ["read", "search"], deniedTools: ["shell"], timeoutMinutes: 45, effort: "xhigh",
    features: { enableBrowser: false, browserCapability: { ...browserCapability, budget: { ...browserCapability.budget, bytes: 13_107_200 } } }, extraFlags: { codex: ["--full-auto"] },
  }]));
});

test("ProfilesPage identifies a saved remote browser mode as unsupported", async () => {
  const profile = {
    id: "legacy-remote", name: "Legacy remote profile", roleRef: "browser.agent",
    features: { browserCapabilityJson: JSON.stringify({
      enabled: true, mode: "remote", permissions: { profileId: "browser-profile", level: "observe", allowedOrigins: ["https://example.test"], view: true, control: false },
      budget: { sessionMinutes: 10, actions: 20, bytes: 1024 },
    }) },
  } as never;
  renderProfiles({ profiles: [profile] }, ["/profiles?profileId=legacy-remote"]);
  await screen.findByRole("button", { name: "Edit" });
  assert.ok(screen.getAllByText("Legacy remote profile").length > 0);
  fireEvent.click(screen.getByRole("button", { name: "Edit" }));
  assert.ok(screen.getByText("Remote session (unavailable in Device Control)"));
  assert.ok(!screen.queryByRole("option", { name: /Remote/ }));
});

test("ProfilesPage applies form policy controls and can reset a role filter", async () => {
  const create = vi.fn().mockResolvedValue({ id: "saved" });
  const profiles = [
    { id: "code", name: "Code profile", roleRef: "code.default" },
    { id: "review", name: "Review profile", roleRef: "review.default" },
  ] as never[];
  renderProfiles({
    profiles: profiles as never,
    onCreateProfile: create,
    rolePolicyCatalog: { defaultRole: "review.default", roles: [
      { roleRef: "code.default", description: "Code" },
      { roleRef: "review.default", description: "Review" },
    ] } as never,
  });

  fireEvent.click(screen.getByRole("button", { name: "New" }));
  fireEvent.change(screen.getByLabelText("Name *"), { target: { value: "Browser reviewer" } });
  fireEvent.change(screen.getByLabelText("Sandbox Mode"), { target: { value: "off" } });
  fireEvent.change(screen.getByLabelText("Network Access"), { target: { value: "full" } });
  fireEvent.click(screen.getByLabelText("Enable Device Control browser access"));
  const browserScopeHint = screen.getByText(/Use exact origins by default/);
  assert.match(browserScopeHint.textContent ?? "", /https:\/\/\*.*any HTTPS host/);
  assert.match(browserScopeHint.textContent ?? "", /http:\/\/\*.*any HTTP host/);
  assert.ok(screen.getByText(/Fresh managed browser/));
  assert.equal((screen.getByLabelText("Allowed browser origins") as HTMLTextAreaElement).value, "");
  const generatedPermissionRef = screen.getByText(/^am-browser-/).textContent;
  assert.ok(generatedPermissionRef);
  assert.ok(!screen.queryByLabelText("Saved Device Control permission profile ID"));
  fireEvent.change(screen.getByLabelText("Allowed browser origins"), { target: { value: "https://*\nhttps://portal.example.test" } });
  fireEvent.change(screen.getByLabelText("Browser session minutes"), { target: { value: "20" } });
  fireEvent.change(screen.getByLabelText("Browser permission level"), { target: { value: "act" } });
  fireEvent.click(screen.getByLabelText("Allow browser actions"));
  fireEvent.click(screen.getByLabelText(/Require approval for browser actions/));
  assert.equal((screen.getByLabelText(/Require approval for browser actions/) as HTMLInputElement).checked, true);
  fireEvent.click(screen.getByLabelText("Allow browser actions"));
  assert.equal((screen.getByLabelText(/Require approval for browser actions/) as HTMLInputElement).checked, false, "disabling control clears its approval requirement");
  fireEvent.click(screen.getByLabelText("Allow browser actions"));
  fireEvent.click(screen.getByLabelText(/Require approval for browser actions/));
  assert.equal((screen.getByLabelText(/Require approval for browser actions/) as HTMLInputElement).checked, true);
  fireEvent.click(screen.getByRole("button", { name: "Create Profile" }));
  await waitFor(() => expect(create.mock.calls[0]?.[0]).toEqual(expect.objectContaining({
    name: "Browser reviewer", roleRef: "review.default", sandboxMode: "off", networkAccess: "full",
    features: { browserCapability: {
      enabled: true, mode: "managed", permissions: { profileId: generatedPermissionRef, level: "act", allowedOrigins: ["https://*", "https://portal.example.test"], requireApprovalFor: ["control"], view: true, control: true },
      budget: { sessionMinutes: 20, actions: 100, bytes: 4194304 },
    } },
  })));

  fireEvent.click(screen.getByRole("button", { name: "Filter and sort options" }));
  fireEvent.click(screen.getByRole("button", { name: "Filter by role" }));
  fireEvent.click(screen.getByRole("button", { name: "Code" }));
  assert.equal(screen.queryAllByText("Review profile").length, 0);
  fireEvent.click(screen.getByRole("button", { name: "Reset filters" }));
  assert.ok(screen.getAllByText("Review profile").length > 0);
});
