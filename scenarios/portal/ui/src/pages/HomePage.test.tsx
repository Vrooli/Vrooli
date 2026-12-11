import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { ApplicationSchema, ListApplicationsResponseSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { listApplications, resolveApplication } from "../api/applications";
import { listChats } from "../api/chat";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { HomePage } from "./HomePage";
import { MemoryRouter } from "react-router-dom";
import { StudioSessionProvider } from "../features/surfaces/StudioSession";

vi.mock("../api/chat", async importOriginal => {
  const actual = await importOriginal<typeof import("../api/chat")>();
  return { ...actual, listChats: vi.fn() };
});
vi.mock("../api/applications", async importOriginal => {
  const actual = await importOriginal<typeof import("../api/applications")>();
  return { ...actual, listApplications: vi.fn(), resolveApplication: vi.fn() };
});

beforeEach(() => {
  vi.mocked(listChats).mockReset().mockResolvedValue({ chats: [], groups: [] } as never);
  vi.mocked(listApplications).mockReset();
  // Query mocks should fail as an error if a preview is requested without an
  // explicit fixture; returning undefined makes React Query report a broken
  // queryFn and hides the state this page is meant to render.
  vi.mocked(resolveApplication).mockReset().mockRejectedValue(new Error("Unexpected application resolution in HomePage test"));
});

it("shows Studio Home with current conversations and a live app catalog", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  vi.mocked(listChats).mockResolvedValue({ chats: [{ id: "chat-1", title: "Release notes" }], groups: [] } as never);
  vi.mocked(listApplications).mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes] }));
  vi.mocked(resolveApplication).mockResolvedValue({ application: notes, url: "/apps/notes/proxy/" });

  renderWithProviders(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><StudioSessionProvider><HomePage /></StudioSessionProvider></MemoryRouter>, { withoutRouter: true });
  await act(async () => { await Promise.resolve(); });
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(`${strings.studio.homeTitle}${strings.studio.homeTitleSecondLine}`);
  expect(await screen.findByRole("button", { name: /Release notes/ })).toBeInTheDocument();
  expect(await screen.findByTestId(selectors.studio.recentRowAction)).toHaveRole("button");
  const appShelf = await screen.findByTestId(selectors.studio.homeAppTilesList);
  expect(appShelf.querySelector("a[href='/apps/notes']")).toBeInTheDocument();
  const open = await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" }));
  fireEvent.click(open);
  await waitFor(() => expect(resolveApplication).toHaveBeenCalledWith("notes", expect.any(AbortSignal)));
});

it("keeps Home usable when optional conversation history is unavailable", async () => {
  vi.mocked(listChats).mockRejectedValue(new ConnectError("chat history unavailable", Code.Unavailable));
  vi.mocked(listApplications).mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [] }));
  renderWithProviders(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><StudioSessionProvider><HomePage /></StudioSessionProvider></MemoryRouter>, { withoutRouter: true });
  await act(async () => { await Promise.resolve(); });
  expect(await screen.findByText(strings.studio.historyUnavailable)).toBeInTheDocument();
  expect(screen.getByTestId(selectors.studio.homeStartChat)).toHaveRole("button");
  expect(screen.getByTestId(selectors.studio.homePrompt)).toHaveRole("button");
});
