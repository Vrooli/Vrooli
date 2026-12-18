import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { WorkPrerequisitesViewSchema } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { fetchWorkPrerequisites, setWorkPrerequisites, type SetWorkPrerequisitesInput } from "../api/work";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { WorkPrerequisites } from "./WorkPrerequisites";

vi.mock("../api/work", () => ({
  fetchWorkPrerequisites: vi.fn(),
  setWorkPrerequisites: vi.fn(),
  newWorkItemIdempotencyKey: () => "stable-write-receipt",
}));

const copy = strings.workPrerequisites;
const workItem = { id: "dependent", title: "Send the review" };
const prerequisite = { id: "prerequisite", title: "Read the draft" };
const workItems = [workItem, prerequisite];
const timezone = "America/New_York";
const getPrerequisites = vi.mocked(fetchWorkPrerequisites);
const savePrerequisites = vi.mocked(setWorkPrerequisites);
const empty = create(WorkPrerequisitesViewSchema, { workItemId: workItem.id, revision: 1n });

function renderEditor() {
  const onSaved = vi.fn();
  renderWithProviders(<WorkPrerequisites workItem={workItem} workItems={workItems} timezone={timezone} onSaved={onSaved} />);
  return { onSaved, user: userEvent.setup() };
}

async function openEditor(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByText(copy.title));
  return screen.findByRole("form");
}

async function choosePredecessor(form: HTMLElement, user: ReturnType<typeof userEvent.setup>) {
  await user.click(within(form).getByRole("button", { name: copy.addWork }));
  await user.click(within(form).getByRole("button", { name: copy.chooseWork }));
  expect(screen.queryByRole("option", { name: workItem.title })).not.toBeInTheDocument();
  await user.click(screen.getByRole("option", { name: prerequisite.title }));
}

function savedView(input: SetWorkPrerequisitesInput) {
  return create(WorkPrerequisitesViewSchema, {
    workItemId: workItem.id, revision: 2n,
    prerequisites: (input.prerequisites ?? []).map((dependency) => ({ dependency, state: "pending" })),
  });
}

describe("WorkPrerequisites", () => {
  beforeEach(() => {
    getPrerequisites.mockReset();
    savePrerequisites.mockReset();
    getPrerequisites.mockResolvedValue(empty);
    savePrerequisites.mockImplementation((input) => Promise.resolve(savedView(input)));
  });

  it("loads only when opened and saves an explicit predecessor with lag at the read revision", async () => {
    const { onSaved, user } = renderEditor();
    expect(getPrerequisites).not.toHaveBeenCalled();
    const form = await openEditor(user);
    await choosePredecessor(form, user);
    fireEvent.change(within(form).getByRole("spinbutton", { name: copy.lag }), { target: { value: "15" } });
    expect(savePrerequisites).not.toHaveBeenCalled();
    await user.click(within(form).getByRole("button", { name: copy.save }));
    expect(await within(form).findByText(copy.saved)).toBeVisible();
    expect(savePrerequisites).toHaveBeenCalledExactlyOnceWith({
      workItemId: workItem.id, expectedRevision: 1n, idempotencyKey: "stable-write-receipt",
      prerequisites: [{ lagMinutes: 15, prerequisite: { case: "workItemId", value: prerequisite.id } }],
    });
    expect(onSaved).toHaveBeenCalledOnce();
  });

  it("adds an unknown wait while retaining the exact absolute bounds of an existing wait", async () => {
    getPrerequisites.mockResolvedValueOnce(create(WorkPrerequisitesViewSchema, {
      workItemId: workItem.id, revision: 2n, prerequisites: [{
        dependency: { lagMinutes: 7, prerequisite: { case: "passiveWait", value: {
          label: "Existing range", releaseEarliest: "2026-12-04T14:00:03Z", releaseLatest: "2026-12-04T16:00:07Z",
        } } }, state: "known", releasedAt: "2026-12-04T16:07:07Z",
      }],
    }));
    const { user } = renderEditor();
    const form = await openEditor(user);
    await user.click(within(form).getByRole("button", { name: copy.addWait }));
    const wait = within(form).getAllByRole("group", { name: copy.wait }).at(-1);
    if (!wait) throw new Error("Expected a passive wait row");
    await user.type(within(wait).getByRole("textbox", { name: copy.waitLabel }), "Supplier approval");
    await user.click(within(form).getByRole("button", { name: copy.save }));
    expect(await within(form).findByText(copy.saved)).toBeVisible();
    expect(savePrerequisites).toHaveBeenCalledExactlyOnceWith({
      workItemId: workItem.id, expectedRevision: 2n, idempotencyKey: "stable-write-receipt",
      prerequisites: [
        { lagMinutes: 7, prerequisite: { case: "passiveWait", value: {
          label: "Existing range", releaseEarliest: "2026-12-04T14:00:03Z", releaseLatest: "2026-12-04T16:00:07Z",
        } } },
        { lagMinutes: 0, prerequisite: { case: "passiveWait", value: {
          label: "Supplier approval", releaseEarliest: "", releaseLatest: "",
        } } },
      ],
    });
  });

  it("keeps an editable draft after a cycle and reloads on a stale write", async () => {
    savePrerequisites.mockRejectedValueOnce(new ConnectError("these prerequisites would create a dependency cycle", Code.InvalidArgument));
    savePrerequisites.mockRejectedValueOnce(new ConnectError("revision changed", Code.Aborted));
    const { user } = renderEditor();
    const form = await openEditor(user);
    await choosePredecessor(form, user);
    await user.click(within(form).getByRole("button", { name: copy.save }));
    expect(await within(form).findByText(copy.cycle)).toBeVisible();
    expect(within(form).getByRole("button", { name: copy.remove })).toBeEnabled();
    await user.click(within(form).getByRole("button", { name: copy.save }));
    expect(await within(form).findByText(copy.stale)).toBeVisible();
    expect(within(form).getByRole("button", { name: copy.save })).toBeDisabled();
    await user.click(within(form).getByRole("button", { name: copy.reload }));
    expect(await within(form).findByText(copy.empty)).toBeVisible();
    expect(getPrerequisites).toHaveBeenCalledTimes(2);
  });

  it("rejects an ambiguous release time and allows clearing the last prerequisite", async () => {
    getPrerequisites.mockResolvedValueOnce(create(WorkPrerequisitesViewSchema, {
      workItemId: workItem.id, revision: 3n, prerequisites: [{
        dependency: { prerequisite: { case: "passiveWait", value: { label: "Lab report" } } },
        state: "unknown",
      }],
    }));
    const { user } = renderEditor();
    const form = await openEditor(user);
    fireEvent.change(within(form).getByLabelText(copy.release), { target: { value: "2026-11-01T01:30" } });
    await user.click(within(form).getByRole("button", { name: copy.save }));
    expect(await within(form).findByText(copy.invalidTime)).toBeVisible();
    expect(savePrerequisites).not.toHaveBeenCalled();

    await user.click(within(form).getByRole("button", { name: copy.remove }));
    await user.click(within(form).getByRole("button", { name: copy.save }));
    expect(await within(form).findByText(copy.saved)).toBeVisible();
    expect(savePrerequisites).toHaveBeenCalledExactlyOnceWith({
      workItemId: workItem.id, expectedRevision: 3n, idempotencyKey: "stable-write-receipt", prerequisites: [],
    });
  });

  it("replays the exact payload after an unconfirmed save", async () => {
    savePrerequisites.mockRejectedValueOnce(new ConnectError("connection lost", Code.Unavailable));
    const { user } = renderEditor();
    const form = await openEditor(user);
    await choosePredecessor(form, user);
    await user.click(within(form).getByRole("button", { name: copy.save }));
    expect(await within(form).findByText(copy.uncertain)).toBeVisible();
    expect(within(form).getByRole("spinbutton", { name: copy.lag })).toBeDisabled();
    await user.click(within(form).getByRole("button", { name: copy.retry }));
    expect(await within(form).findByText(copy.saved)).toBeVisible();
    expect(savePrerequisites.mock.calls[1]).toEqual(savePrerequisites.mock.calls[0]);
  });
});
