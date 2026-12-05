import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { ViewerProjectionSchema } from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { viewShare } from "../../api/sharing";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { SharedViewerPage } from "./SharedViewerPage";

vi.mock("../../api/sharing", () => ({ viewShare: vi.fn() }));

const copy = strings.pages.sharing;
const publicCriteria = "Acceptance checklist complete";
const publicReason = "Available time changed";
const publicNote = "Please bring the checklist";
const promisedDate = "2030-05-12";
const forecastDate = "2030-05-10";
const ownerCode = "a".repeat(64);
const grantId = "74a58f28-c1ff-46f1-9536-c251467f70b3";
const route = `/shared#${ownerCode}.${grantId}`;
const projection = create(ViewerProjectionSchema, {
  commitments: [{
    result: "Deliver the prototype",
    promisedBoundary: { value: promisedDate, timezone: "UTC" },
    forecastDate,
  }],
});

beforeEach(async () => {
  vi.resetAllMocks();
  await setLocale("en");
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("SharedViewerPage", () => {
  it("renders only the recipient's projection without owner navigation or sign-in", async () => {
    vi.mocked(viewShare).mockResolvedValue(projection);
    renderWithProviders(<SharedViewerPage />, { route });

    const record = within(await screen.findByRole("article"));
    expect(record.getByRole("heading", { name: "Deliver the prototype" })).toBeVisible();
    expect(record.getAllByRole("term").map((field) => field.textContent)).toEqual([i18n.t(copy.promisedBoundary), i18n.t(copy.forecast)]);
    expect(record.getAllByRole("definition").map((field) => field.textContent)).toEqual([`${promisedDate} · UTC`, forecastDate]);
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(viewShare).toHaveBeenCalledWith(ownerCode, grantId, expect.any(AbortSignal));
  });

  it("shows explicitly granted fields and distinguishes unknown values from omitted fields", async () => {
    vi.mocked(viewShare).mockResolvedValue(create(ViewerProjectionSchema, {
      commitments: [
        {
          status: "active",
          updatedAtUnixSeconds: 1900000000n,
          forecastDate: "",
          completionCriteria: publicCriteria,
          reason: publicReason,
          note: publicNote,
          history: { revisions: [{ promisedBoundary: { value: "2030-04-10", timezone: "UTC" }, recordedAtUnixSeconds: 1900000001n }] },
        },
        { result: "Second commitment", history: {} },
      ],
    }));
    renderWithProviders(<SharedViewerPage />, { route });

    const [firstArticle] = await screen.findAllByRole("article");
    if (!firstArticle) throw new Error("Expected the first shared commitment");
    const first = within(firstArticle);
    expect(first.getByRole("heading", { name: i18n.t(copy.commitment) })).toBeVisible();
    expect(first.getByText(i18n.t(copy.active), { exact: true })).toBeVisible();
    expect(first.getByText(i18n.t(copy.updatedAt))).toBeVisible();
    expect(first.getByText(i18n.t(copy.forecastUnavailable))).toBeVisible();
    expect(first.getByText(publicCriteria)).toBeVisible();
    expect(first.getByText(publicReason)).toBeVisible();
    expect(first.getByText(publicNote)).toBeVisible();
    expect(first.getByRole("listitem")).toHaveTextContent("2030-04-10");
    expect(first.queryByText(i18n.t(copy.promisedBoundary))).not.toBeInTheDocument();
    const secondArticle = screen.getByRole("heading", { name: "Second commitment" }).closest("article");
    if (!secondArticle) throw new Error("Expected the second shared commitment");
    const second = within(secondArticle);
    expect(second.getByText(i18n.t(copy.noHistory))).toBeVisible();
    expect(second.queryByText(i18n.t(copy.forecast))).not.toBeInTheDocument();
  });

  it.each(["/shared", `/shared#${ownerCode}`, `${route}.extra`])("rejects an incomplete or malformed share locator at %s", (invalidRoute) => {
    renderWithProviders(<SharedViewerPage />, { route: invalidRoute });

    expect(screen.getByRole("alert")).toHaveTextContent("This share is unavailable");
    expect(viewShare).not.toHaveBeenCalled();
  });

  it("clears previously displayed contents after a transient failure and reloads on retry", async () => {
    const user = userEvent.setup();
    vi.mocked(viewShare)
      .mockResolvedValueOnce(projection)
      .mockRejectedValueOnce(new ConnectError("offline", Code.Unavailable))
      .mockResolvedValueOnce(projection);
    renderWithProviders(<SharedViewerPage />, { route });

    expect(await screen.findByRole("heading", { name: "Deliver the prototype" })).toBeVisible();
    fireEvent(window, new Event("focus"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Shared commitments couldn’t be loaded");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(copy.retry) }));
    expect(await screen.findByRole("heading", { name: "Deliver the prototype" })).toBeVisible();
    expect(viewShare).toHaveBeenCalledTimes(3);
  });

  it("hides shared content while the page is hidden and stops fetching after revocation", async () => {
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
    vi.mocked(viewShare)
      .mockResolvedValueOnce(projection)
      .mockRejectedValueOnce(new ConnectError("unavailable", Code.NotFound));
    renderWithProviders(<SharedViewerPage />, { route });
    expect(await screen.findByRole("article")).toBeVisible();

    visibility.mockReturnValue("hidden");
    fireEvent(document, new Event("visibilitychange"));
    expect(screen.getByRole("status")).toHaveTextContent("Checking access");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    fireEvent(window, new Event("focus"));
    expect(viewShare).toHaveBeenCalledTimes(1);

    visibility.mockReturnValue("visible");
    fireEvent(document, new Event("visibilitychange"));
    expect(await screen.findByRole("alert")).toHaveTextContent("This share is unavailable");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: i18n.t(copy.retry) })).not.toBeInTheDocument();

    fireEvent(window, new Event("focus"));
    await waitFor(() => expect(viewShare).toHaveBeenCalledTimes(2));
  });

  it("treats an empty projection as unavailable", async () => {
    vi.mocked(viewShare).mockResolvedValue(create(ViewerProjectionSchema));
    renderWithProviders(<SharedViewerPage />, { route });

    expect(await screen.findByRole("alert")).toHaveTextContent("This share is unavailable");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });
});
