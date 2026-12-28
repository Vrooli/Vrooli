import { useState } from "react";
import { automaticStop, stopDetail } from "./trial";
import { listProfileReleases } from "../lib/api";
import { cleanup, act, screen, fireEvent } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { it, expect, vi, afterEach } from "vitest";
import type { DeploymentProfile } from "../api/profiles";
import { TrialControls } from "./TrialControls";
import { Versions } from "./Versions";
import { request, type Shop } from "./shops";
vi.mock("./shops", () => ({
  request: vi.fn(),
  status: () => ({ label: "Ready" }),
}));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
const draft = {
  base: "a".repeat(40),
  head: "b".repeat(40),
  lines: [{ text: "Export reports.", commit: "c".repeat(40) }],
};
function TrialEditor(
  props: Omit<Parameters<typeof TrialControls>[0], "preview" | "review">,
) {
  const [preview, review] = useState(false);
  return <TrialControls {...props} preview={preview} review={review} />;
}
function show(eligible = true) {
  renderWithProviders(
    <TrialEditor
      shop={
        {
          id: "website",
          actions: ["open"],
          version: "2",
          approval_id: "review",
          digest: "file",
          state: "ready",
        } as Shop
      }
      profile={{ id: "dev", scenario: "editor" } as DeploymentProfile}
      trial={{
        state: "none",
        candidate: {
          version: "2",
          eligible,
          reason: eligible ? "" : "Choose a newer version.",
        },
        revision: 2,
        version: "",
        artifact_id: 0,
        admitted: 0,
        opened: 0,
        failed: 0,
        reason: "",
      }}
    />,
  );
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Suggest notes from changes"));
  return screen.getByLabelText("Release notes") as HTMLTextAreaElement;
}
it("shows editable notes tied to this exact review and file", async () => {
  vi.mocked(request).mockResolvedValue(draft);
  const field = show();
  await screen.findByText("cccccccccc");
  expect(request).toHaveBeenCalledWith("shops/website/notes", {
    app: "editor",
    profile: "dev",
    approval_id: "review",
    digest: "file",
  });
  expect(field.value).toBe("Export reports.");
  fireEvent.change(field, { target: { value: "Share a report." } });
  expect(field.value).toBe("Share a report.");
});
it("preserves typing during the lookup", async () => {
  vi.mocked(request).mockResolvedValue(draft);
  const field = show();
  fireEvent.change(field, { target: { value: "Keep me" } });
  await screen.findByText("cccccccccc");
  expect(field.value).toBe("Keep me");
});
it("keeps manual notes available without history", async () => {
  vi.mocked(request).mockRejectedValue(new Error("No previous version."));
  const field = show();
  await screen.findByText(/No previous version/);
  fireEvent.change(field, { target: { value: "Welcome." } });
  expect(field.value).toBe("Welcome.");
});

vi.mock("../lib/api", () => ({ listProfileReleases: vi.fn() }));
it("requires compatibility before starting a limited release and submits the exact trial revision", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(draft)
    .mockResolvedValue({ state: "waiting", message: "Queued" });
  const field = show();
  await screen.findByText("cccccccccc");
  fireEvent.change(field, { target: { value: "" } });
  fireEvent.click(screen.getByText("Use these lines"));
  fireEvent.click(screen.getByText("Everyone"));
  expect(
    screen.getByText("Hold to send to everyone").closest("button"),
  ).toBeEnabled();
  fireEvent.click(screen.getByText("10 installations"));
  const hold = () =>
    screen.getByRole("button", { name: "Hold to send to the first 10" });
  expect(hold()).toBeDisabled();
  fireEvent.click(screen.getByRole("checkbox"));
  vi.useFakeTimers();
  try {
    fireEvent.keyDown(hold(), { key: "Enter" });
    act(() => vi.advanceTimersByTime(1000));
  } finally {
    vi.useRealTimers();
  }
  await screen.findByText("Queued");
  expect(request).toHaveBeenCalledWith(
    "shops/website/open",
    expect.objectContaining({
      predecessor: 2,
      compatibility: "compatible",
      audience: "first_ten",
      note: "Export reports.",
    }),
  );
});
it("links recorded versions to their dossier and shows a failed trial separately", async () => {
  const profile = { id: "dev", scenario: "editor" } as DeploymentProfile;
  const row = {
    app: "editor",
    name: "Editor",
    shops: [
      {
        id: "website",
        name: "Site",
        state: "ready",
        version: "2",
        actions: ["open"],
      } as Shop,
    ],
  };
  const visit = vi.fn(),
    choose = vi.fn();
  vi.mocked(listProfileReleases).mockResolvedValue({
    releases: [
      {
        id: "a/b",
        release_version: "1",
        status: "published",
        created_at: "2026-01-01",
      },
    ],
  } as Awaited<ReturnType<typeof listProfileReleases>>);
  vi.mocked(request).mockResolvedValue({
    state: "stopped",
    version: "2",
    reason: "Launch failure",
    stop_cause: "launch_failed",
    stable_version: "1.9",
    failed: 1,
    admitted: 2,
    opened: 1,
  });
  renderWithProviders(
    <Versions
      profile={profile}
      row={row}
      rows={[row]}
      choose={choose}
      visit={visit}
    />,
  );
  expect(screen.getByRole("link",{name:"Readiness checks"})).toHaveAttribute("href","/?page=checks&app=editor&profile=dev");
  expect(await screen.findByRole("link", {name: /published/})).toHaveAttribute(
    "href",
    "/releases/a%2Fb",
  );
  await screen.findByText("Launch failure");
  expect(screen.getByText("The stable version is 1.9.")).toBeVisible();
  expect(
    screen.getByText("1 of 2 installations failed to open."),
  ).toBeVisible();
  expect(screen.getByText("Check the repair")).toBeVisible();
  fireEvent.click(screen.getByText("Site"));
  fireEvent.click(screen.getByText("Editor"));
  expect(visit).toHaveBeenCalledWith("website");
  expect(choose).toHaveBeenCalledWith("editor");
});
it.each(["testing", "ready"] as const)(
  "halts the existing %s artifact even with a newer shop version",
  async (state) => {
    vi.mocked(request).mockRejectedValue(new Error("Trial changed"));
    renderWithProviders(
      <TrialEditor
        shop={
          {
            id: "website",
            actions: ["open"],
            state: "ready",
            version: "3",
            digest: "new",
            approval_id: "review",
          } as Shop
        }
        profile={{ id: "p", scenario: "editor" } as DeploymentProfile}
        trial={{
          state,
          version: "2",
          artifact_id: 88,
          admitted: 2,
          failed: 0,
          opened: state === "ready" ? 2 : 1,
          reason: "",
          revision: 4,
        }}
      />,
    );
    expect(screen.queryByLabelText("Release notes")).toBeNull();
    expect(
      screen.getByText(state === "ready" ? "Ready" : "1 pending"),
    ).toBeVisible();
    expect(screen.getByText("On hold")).toBeVisible();
    vi.useFakeTimers();
    try {
      fireEvent.keyDown(
        screen.getByRole("button", { name: "Hold to stop the trial" }),
        { key: "Enter" },
      );
      act(() => vi.advanceTimersByTime(1000));
    } finally {
      vi.useRealTimers();
    }
    expect(await screen.findByRole("alert")).toHaveTextContent("Trial changed");
    expect(request).toHaveBeenCalledWith(
      "shops/website/halt",
      expect.objectContaining({
        version: "2",
        trial_artifact: 88,
        predecessor: 4,
        note: "Stop the trial of 2",
      }),
    );
  },
);
it("does not present a disconnected update route as an empty release history", async () => {
  vi.mocked(listProfileReleases).mockRejectedValue(
    new Error("History offline"),
  );
  vi.mocked(request).mockResolvedValue({ state: "unconnected" });
  const row = {
    app: "editor",
    name: "Editor",
    shops: [
      { id: "linux", state: "open", actions: ["check"], name: "Linux" } as Shop,
    ],
  };
  renderWithProviders(
    <Versions
      profile={{ id: "p", scenario: "editor" } as DeploymentProfile}
      row={row}
      rows={[row]}
      visit={vi.fn()}
      choose={vi.fn()}
    />,
  );
  await screen.findByText("History offline");
  await screen.findByText(/Connect your website/);
  expect(screen.queryByText("No recorded releases.")).toBeNull();
  expect(screen.getByText("Available now")).toBeVisible();
});

it("keeps manual stops distinct even when a failure arrives later", () => {
  const trial = {
    state: "stopped",
    stop_cause: "owner",
    reason: "Stopped by the release owner.",
    admitted: 2,
    failed: 1,
    opened: 1,
    artifact_id: 3,
    revision: 4,
    version: "2",
  } as const;
  expect(automaticStop(trial)).toBe(false);
  expect(stopDetail(trial)).toBe(trial.reason);
  expect(automaticStop({ ...trial, stop_cause: undefined })).toBe(false);
  expect(stopDetail({ ...trial, stop_cause: "launch_timeout" })).toContain(
    "didn’t confirm startup",
  );
});

it("shows the stable channel during an active trial with no local release history", async () => {
  vi.mocked(listProfileReleases).mockResolvedValue({ releases: [] } as Awaited<
    ReturnType<typeof listProfileReleases>
  >);
  vi.mocked(request).mockResolvedValue({
    state: "testing",
    version: "2",
    stable_version: "1.5",
    admitted: 8,
    opened: 6,
    failed: 0,
    revision: 7,
    artifact_id: 55,
  });
  const row = {
    app: "editor",
    name: "Editor",
    shops: [
      {
        id: "linux",
        state: "open",
        name: "Linux",
        version: "1.5",
        actions: ["check"],
      } as Shop,
    ],
  };
  renderWithProviders(
    <Versions
      profile={{ id: "p", scenario: "editor" } as DeploymentProfile}
      row={row}
      rows={[row]}
      visit={vi.fn()}
      choose={vi.fn()}
    />,
  );
  await screen.findByText("Current stable version");
  expect(screen.getByText("1.5 available now")).toBeVisible();
  expect(screen.getByText("2 pending")).toBeVisible();
  expect(screen.queryByText("No recorded releases.")).toBeNull();
  expect(screen.queryByText("Hold to send to everyone")).toBeNull();
});
it("keeps a blocked limited release separate from a public decision", async () => {
  vi.mocked(request).mockResolvedValue(draft);
  show(false);
  await screen.findByText("Choose a newer version.");
  await screen.findByText("cccccccccc");
  expect(screen.queryByRole("checkbox")).toBeNull();
  expect(
    screen.getByRole("button", { name: "Hold to send to the first 10" }),
  ).toBeDisabled();
  expect(screen.getByText("10 installations")).toHaveAttribute(
    "aria-pressed",
    "true",
  );
});
it("previews edited wording and the exact file without sending", async () => {
  vi.mocked(request).mockResolvedValue(draft);
  const field = show();
  await screen.findByText("cccccccccc");
  fireEvent.change(field, {
    target: { value: "Move an item.\nKeep your edits." },
  });
  fireEvent.click(screen.getByText("Preview update"));
  expect(screen.getByText("Keep your edits.")).toBeVisible();
  expect(screen.getByText("file")).toBeInTheDocument();
  fireEvent.click(screen.getByText("Edit notes"));
  expect(screen.getByLabelText("Release notes")).toHaveValue(
    "Move an item.\nKeep your edits.",
  );
  expect(request).toHaveBeenCalledTimes(1);
});
