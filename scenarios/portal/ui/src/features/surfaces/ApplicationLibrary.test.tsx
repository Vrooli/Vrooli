import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { ApplicationSchema, ListApplicationsResponseSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import { InvalidApplicationTargetError, listApplications, resolveApplication, startApplication } from "../../api/applications";
import { ApplicationLibrary } from "./ApplicationLibrary";

vi.mock("../../api/applications", async importOriginal => {
  const actual = await importOriginal<typeof import("../../api/applications")>();
  return { ...actual, listApplications: vi.fn(), resolveApplication: vi.fn(), startApplication: vi.fn() };
});
const pinsAPI = vi.hoisted(() => ({ list: vi.fn(), set: vi.fn() }));
vi.mock("../../api/applicationPins", () => ({ listApplicationPins: pinsAPI.list, setApplicationPin: pinsAPI.set }));
vi.mock("../chat/ChatAccount", () => ({ useChatAccess: () => ({ actor: "operator", signal: new AbortController().signal, account: { token: "operator-token", expires: 4_102_444_800_000 } }) }));

beforeEach(() => {
  vi.mocked(listApplications).mockReset();
  vi.mocked(resolveApplication).mockReset();
  vi.mocked(startApplication).mockReset();
  pinsAPI.list.mockReset().mockResolvedValue([]);
  pinsAPI.set.mockReset().mockResolvedValue([]);
});

it("starts a stopped catalog app once, verifies inventory, and opens it in the conversation", async () => {
  const stopped = create(ApplicationSchema, { scenario: "music-box", label: "Music Box", runtimeState: "stopped" });
  const running = create(ApplicationSchema, { scenario: "music-box", label: "Music Box", runtimeState: "running" });
  const target = { application: running, url: "http://localhost:4301/" };
  vi.mocked(listApplications)
    .mockResolvedValueOnce(create(ListApplicationsResponseSchema, { applications: [stopped] }))
    .mockResolvedValueOnce(create(ListApplicationsResponseSchema, { applications: [running] }));
  vi.mocked(startApplication).mockResolvedValue({ application: running, outcome: "completed" });
  vi.mocked(resolveApplication).mockResolvedValue(target);
  const onOpenInChat = vi.fn();

  renderWithProviders(<ApplicationLibrary onOpenInChat={onOpenInChat} />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.startButton({ scenario: "music-box" })));

  await waitFor(() => expect(onOpenInChat).toHaveBeenCalledWith(target));
  expect(startApplication).toHaveBeenCalledTimes(1);
  expect(startApplication).toHaveBeenCalledWith("music-box", expect.objectContaining({ account: expect.objectContaining({ token: "operator-token" }) }));
  expect(listApplications).toHaveBeenCalledTimes(2);
  expect(resolveApplication).toHaveBeenCalledWith("music-box", expect.any(AbortSignal), "direct");
});

it("reconciles a lost start reply through inventory without replaying lifecycle action", async () => {
  const stopped = create(ApplicationSchema, { scenario: "music-box", label: "Music Box", runtimeState: "stopped" });
  const running = create(ApplicationSchema, { scenario: "music-box", label: "Music Box", runtimeState: "running" });
  const target = { application: running, url: "http://localhost:4301/" };
  vi.mocked(listApplications)
    .mockResolvedValueOnce(create(ListApplicationsResponseSchema, { applications: [stopped] }))
    .mockResolvedValueOnce(create(ListApplicationsResponseSchema, { applications: [running] }));
  vi.mocked(startApplication).mockRejectedValueOnce(new Error("reply lost after dispatch"));
  vi.mocked(resolveApplication).mockResolvedValue(target);
  const onOpenInChat = vi.fn();

  renderWithProviders(<ApplicationLibrary targetMode="gateway" onOpenInChat={onOpenInChat} />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.startButton({ scenario: "music-box" })));

  await waitFor(() => expect(onOpenInChat).toHaveBeenCalledWith(target));
  expect(startApplication).toHaveBeenCalledTimes(1);
  expect(listApplications).toHaveBeenCalledTimes(2);
});

it("opens only running applications through the same-origin gateway", async () => {
  const running = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running", description: "A notes app" });
  const stopped = create(ApplicationSchema, { scenario: "music-box", label: "Music Box", runtimeState: "stopped" });
  const portal = create(ApplicationSchema, { scenario: "portal", label: "Portal", runtimeState: "running" });
  vi.mocked(listApplications).mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [running, stopped, portal] }));
  vi.mocked(resolveApplication).mockResolvedValue({ application: running, url: "/apps/notes/proxy/" });
  const onOpenInChat = vi.fn();

  renderWithProviders(<ApplicationLibrary targetMode="gateway" onOpenInChat={onOpenInChat} />);
  const notesButton = await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" }));
  const stoppedButton = screen.getByTestId(selectors.appLibrary.openButton({ scenario: "music-box" }));
  expect(notesButton).toBeEnabled();
  expect(stoppedButton).toBeDisabled();
  expect(screen.queryByText(portal.label)).not.toBeInTheDocument();

  fireEvent.click(notesButton);
  await waitFor(() => expect(onOpenInChat).toHaveBeenCalled());
  expect(resolveApplication).toHaveBeenCalledWith("notes", expect.any(AbortSignal), "gateway");
  expect(onOpenInChat).toHaveBeenCalledWith({ application: running, url: "/apps/notes/proxy/" });
});

it("names each open action after its application for assistive technology", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  vi.mocked(listApplications).mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  await setLocale("en");

  renderWithProviders(<ApplicationLibrary onOpenInChat={vi.fn()} />);

  expect(await screen.findByRole("button", { name: "Open Notes in conversation" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Open Calendar in conversation" })).toBeInTheDocument();
});

it("localizes gallery preview and pin actions with each application name", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  vi.mocked(listApplications).mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes] }));
  vi.mocked(resolveApplication).mockResolvedValue({ application: notes, url: "http://localhost:4301/" });
  await setLocale("en");

  renderWithProviders(<ApplicationLibrary layout="gallery" onOpenInChat={vi.fn()} />);

  expect(await screen.findByRole("button", { name: "Showing Notes preview" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Pin Notes" })).toBeInTheDocument();
});

it("cancels a stale invocation when discovery search changes and keeps the new selection", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  const catalog = create(ListApplicationsResponseSchema, { applications: [notes, calendar] });
  const resolved = { application: notes, url: "/apps/notes/proxy/" };
  let settleResolution: (value: typeof resolved) => void = () => {};
  const delayedResolution = new Promise<typeof resolved>(resolve => { settleResolution = resolve; });
  let resolutionSignal: AbortSignal | undefined;
  vi.mocked(listApplications).mockResolvedValue(catalog);
  vi.mocked(resolveApplication).mockImplementation((_scenario, signal) => {
    resolutionSignal = signal;
    return delayedResolution;
  });
  const onOpenInChat = vi.fn();

  renderWithProviders(<ApplicationLibrary onOpenInChat={onOpenInChat} />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(resolveApplication).toHaveBeenCalled());

  const search = screen.getByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "calendar" } });
  expect(resolutionSignal?.aborted).toBe(true);

  await act(async () => { settleResolution(resolved); await delayedResolution; });

  expect(onOpenInChat).not.toHaveBeenCalled();
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(screen.getByText(calendar.label)).toBeInTheDocument();
  expect(screen.queryByText(notes.label)).not.toBeInTheDocument();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it("keeps an invalid gateway target out of Chat", async () => {
  const requested = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  vi.mocked(listApplications).mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [requested] }));
  vi.mocked(resolveApplication).mockRejectedValue(new InvalidApplicationTargetError("notes"));
  const onOpenInChat = vi.fn();

  renderWithProviders(<ApplicationLibrary onOpenInChat={onOpenInChat} />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));

  expect(await screen.findByRole("alert")).toHaveTextContent(strings.appLibrary.resolveFailed);
  expect(onOpenInChat).not.toHaveBeenCalled();
});

it("shows the catalog failure and recovers on refresh without losing search state", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  const catalog = create(ListApplicationsResponseSchema, { applications: [notes, calendar] });
  vi.mocked(listApplications)
    .mockResolvedValueOnce(catalog)
    .mockRejectedValueOnce(new ConnectError("catalog temporarily unavailable", Code.Unavailable))
    .mockResolvedValueOnce(catalog);

  renderWithProviders(<ApplicationLibrary onOpenInChat={vi.fn()} />);
  const search = await screen.findByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "notes" } });
  expect(screen.getByText(notes.label)).toBeInTheDocument();
  expect(screen.queryByText(calendar.label)).not.toBeInTheDocument();

  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.refresh }));
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.errors.unavailable);
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("notes");
  expect(screen.getByText(notes.label)).toBeInTheDocument();

  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.retry }));
  await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("notes");
  expect(listApplications).toHaveBeenCalledTimes(3);
});
