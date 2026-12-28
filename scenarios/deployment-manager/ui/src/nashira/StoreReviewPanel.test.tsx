import { afterEach, expect, it, vi } from "vitest";
import { cleanup, screen, fireEvent, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { StoreReviewPanel } from "./StoreReviewPanel";
import { request, type Shop } from "./shops";
import {
  needsFollowUp,
  reviewSignal,
  type StoreUpdate,
  type StoreReview,
} from "./storeReview";
import { summarize } from "./storefront";

vi.mock("./shops", async (original) => ({
  ...(await original<typeof import("./shops")>()),
  request: vi.fn(),
}));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
const scope = { app: "clock", profile: "release", shop: "ios" };
const entry: StoreUpdate = {
  version: "2.1",
  digest: "d".repeat(64),
  recorded_at: "2026-01-02T14:00:00Z",
  reference: "review-42",
  stage: "in_review",
  revision: 2,
};
const review = {
  latest: entry,
  dashboard: "App Store Connect",
  url: "https://appstoreconnect.apple.com/apps",
};
const shop: Shop = {
  id: "ios",
  name: "App Store",
  state: "none",
  profile: "release",
  store_review: review,
  accepts: ["ios"],
  building: "flat",
  reviewer: "Apple",
  papers: [],
  checked_on: "",
  fee: "",
  stop: "",
  back: "",
  review_time: "",
  small_start: "",
  parts: [],
  actions: [],
};
function show(data: StoreReview = review, store = "ios") {
  const onPackage = vi.fn(),
    onCheck = vi.fn();
  renderWithProviders(
    <StoreReviewPanel
      scope={{ ...scope, shop: store }}
      review={data}
      onPackage={onPackage}
      onCheck={onCheck}
    />,
  );
  return { onPackage, onCheck };
}

it("records a return from review against the exact submission with an optimistic concurrency check", async () => {
  vi.mocked(request).mockResolvedValueOnce({
    ...entry,
    revision: 3,
    stage: "changes_requested",
    reason: "access",
  });
  show();
  expect(screen.getByRole("link")).toHaveAttribute("href", review.url);
  fireEvent.click(screen.getByText("Update status"));
  expect(screen.getByLabelText("Build version")).toHaveAttribute("readonly");
  expect(screen.getByLabelText("Build SHA-256")).toHaveValue(entry.digest);
  fireEvent.change(screen.getByLabelText("Store status"), {
    target: { value: "changes_requested" },
  });
  fireEvent.change(screen.getByLabelText("What needs work"), {
    target: { value: "access" },
  });
  fireEvent.change(screen.getByLabelText(/Follow up/), {
    target: { value: "2027-01-14" },
  });
  fireEvent.click(screen.getByText("Save update"));
  await screen.findByText(/Update saved/);
  expect(request).toHaveBeenCalledTimes(1);
  expect(request).toHaveBeenCalledWith("shops/submissions", {
    ...scope,
    expected_revision: 2,
    version: entry.version,
    digest: entry.digest,
    stage: "changes_requested",
    reason: "access",
    reference: entry.reference,
    follow_up: "2027-01-14",
  });
  expect(screen.getByRole("heading")).toHaveFocus();
});

it("starts another file without carrying over approval or store references", () => {
  show({ ...review, latest: { ...entry, stage: "approved" } });
  fireEvent.click(screen.getByText("Track another build"));
  expect(screen.getByLabelText("Build version")).toHaveValue("");
  expect(screen.getByLabelText("Build SHA-256")).toHaveValue("");
  expect(screen.getByLabelText("Store status")).toHaveValue("preparing");
  expect(screen.getByLabelText(/Store reference/)).toHaveValue("");
  fireEvent.click(screen.getByText("Cancel"));
  expect(request).not.toHaveBeenCalled();
});

it("keeps a conflict visible, preserves the form and does not retry", async () => {
  vi.mocked(request).mockRejectedValueOnce(
    new Error("A newer store update is available."),
  );
  show();
  fireEvent.click(screen.getByText("Update status"));
  fireEvent.click(screen.getByText("Save update"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "A newer store update",
  );
  expect(screen.getByLabelText(/Store reference/)).toHaveValue(entry.reference);
  fireEvent.click(screen.getByText("Reload status"));
  expect(request).toHaveBeenCalledTimes(1);
  expect(screen.queryByText(/Update saved/)).toBeNull();
});
it("loads history only when requested and exposes exact file identity", async () => {
  vi.mocked(request).mockResolvedValueOnce([entry]);
  show();
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText(/Store history/));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "shops/submissions?app=clock&profile=release&shop=ios",
    ),
  );
  expect(await screen.findByText(new RegExp(entry.digest))).toBeVisible();
});
it("requires a Windows package and links to its import", () => {
  const { onPackage } = show(
    {
      dashboard: "Partner Center",
      url: "https://partner.microsoft.com/dashboard",
    },
    "win",
  );
  fireEvent.click(screen.getByText(/Import Windows/));
  expect(onPackage).toHaveBeenCalledOnce();
  expect(screen.queryByText("Record store status")).toBeNull();
  expect(request).not.toHaveBeenCalled();
});
it("does not treat unreadable history as a first submission", () => {
  show({ ...review, latest: undefined, unavailable: true });
  expect(screen.getByText(/Couldn’t read the store history/)).toBeVisible();
  expect(screen.queryByText("Record store status")).toBeNull();
});
it("keeps a manual release outside the open count and flags failed reports", () => {
  const released = {
    ...shop,
    store_review: {
      ...review,
      latest: { ...entry, stage: "released" as const },
      checks: { pending: 1, installs: 1, updates: 1, failures: 1, reports: 2 },
    },
  };
  const result = summarize(released, [
    { name: "Clock", app: "clock", shops: [released] },
  ]);
  expect(result.open).toBe(false);
  expect(result.label).toBe("Release reported");
  expect(result.tone).toBe("bad");
  expect(reviewSignal(released)?.action).toBe(true);
  expect(reviewSignal({ ...released, state: "listed" })).toBeUndefined();
});
it("surfaces a due date from local midnight and flags a decision even without a reminder", () => {
  expect(needsFollowUp("2027-01-02", new Date(2027, 0, 1, 23, 59))).toBe(false);
  expect(needsFollowUp("2027-01-02", new Date(2027, 0, 2))).toBe(true);
  expect(reviewSignal(shop)?.action).toBe(false);
  expect(
    reviewSignal({
      ...shop,
      store_review: { ...review, latest: { ...entry, stage: "approved" } },
    })?.action,
  ).toBe(true);
});

it("reloads an earlier build into a separate update without losing the current revision", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce([
      entry,
      { ...entry, version: "1.0", digest: "c".repeat(64), revision: 1 },
    ])
    .mockResolvedValueOnce({ revision: 3 });
  show();
  fireEvent.click(screen.getByText(/Store history/));
  fireEvent.click(await screen.findByText("Update this build"));
  expect(screen.getByLabelText("Build SHA-256")).toHaveValue("c".repeat(64));
  expect(screen.getByText(/previous report/)).toBeVisible();
  fireEvent.click(screen.getByText("Save update"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "shops/submissions",
      expect.objectContaining({
        expected_revision: 2,
        version: "1.0",
        digest: "c".repeat(64),
      }),
    ),
  );
});
