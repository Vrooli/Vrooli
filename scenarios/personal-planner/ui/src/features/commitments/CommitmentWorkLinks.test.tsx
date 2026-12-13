import { create } from "@bufbuild/protobuf";
import { CommitmentSchema, type CommitmentWorkLinks } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { WorkItemSchema, WorkPrerequisitesViewSchema } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { screen, waitFor, within } from "@testing-library/react";
import { Code, ConnectError } from "@connectrpc/connect";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { i18n, setLocale } from "../../i18n";
import { strings } from "../../consts/strings";

const mocks = vi.hoisted(() => ({ links: vi.fn(), replace: vi.fn(), work: vi.fn(), prerequisites: vi.fn() }));
vi.mock("../../api/commitments", async (importOriginal) => ({ ...await importOriginal<typeof import("../../api/commitments")>(), fetchCommitmentWorkLinks: mocks.links, replaceCommitmentWorkLinks: mocks.replace }));
vi.mock("../../api/work", async (importOriginal) => ({ ...await importOriginal<typeof import("../../api/work")>(), fetchWorkItemsForLinking: mocks.work, fetchWorkPrerequisites: mocks.prerequisites }));

import { CommitmentCard } from "./CommitmentsView";

const commitment = create(CommitmentSchema, { id: "c-1", result: "Send report", promisedBoundary: "2026-11-01", state: "active", revision: 1n });
const workItem = create(WorkItemSchema, { id: "w-1", title: "Draft report", description: "Write and review the report", remainingMinutes: 75 });
const emptyPrerequisites = create(WorkPrerequisitesViewSchema, { workItemId: "w-1", revision: 1n });
const linkState = (workItemIds: string[], revision = 3n): CommitmentWorkLinks => ({ $typeName: "vrooli.personal_planner.v1.commitments.CommitmentWorkLinks", commitmentId: "c-1", workItemIds, revision });

afterEach(() => vi.clearAllMocks());

describe("commitment work links", () => {
  it("shows Work-owned details and saves a revision-checked link selection", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    mocks.links.mockResolvedValue(linkState(["w-1"]));
    mocks.work.mockResolvedValue([workItem]);
    mocks.prerequisites.mockResolvedValue(emptyPrerequisites);
    mocks.replace.mockResolvedValue(linkState(["w-1"], 4n));
    renderWithProviders(<CommitmentCard commitment={commitment} />);
    const editor = await screen.findByRole("region", { name: i18n.t(strings.commitmentEditor.workLinks) });
    expect(within(editor).getByText(workItem.description)).toBeInTheDocument();
    expect(within(editor).getByText(i18n.t(strings.commitmentEditor.workEffort, { minutes: 75 }))).toBeInTheDocument();
    expect(await within(editor).findByText(i18n.t(strings.commitmentEditor.noPrerequisites))).toBeInTheDocument();
    await user.click(within(editor).getByRole("checkbox", { name: "Draft report" }));
    await user.click(within(editor).getByRole("button", { name: i18n.t(strings.commitmentEditor.saveWorkLinks) }));
    await waitFor(() => expect(mocks.replace).toHaveBeenCalledWith({ commitmentId: "c-1", workItemIds: [], expectedRevision: 3n }));
    expect(await within(editor).findByText(i18n.t(strings.commitmentEditor.linksSaved))).toBeInTheDocument();
  });

  it("reloads links after a stale revision response", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    mocks.links.mockResolvedValueOnce(linkState(["w-1"])).mockResolvedValueOnce(linkState([] , 5n));
    mocks.work.mockResolvedValue([workItem]);
    mocks.replace.mockRejectedValue(new ConnectError("stale", Code.Aborted));
    renderWithProviders(<CommitmentCard commitment={commitment} />);
    const editor = await screen.findByRole("region", { name: i18n.t(strings.commitmentEditor.workLinks) });
    await user.click(within(editor).getByRole("checkbox", { name: "Draft report" }));
    await user.click(within(editor).getByRole("button", { name: i18n.t(strings.commitmentEditor.saveWorkLinks) }));
    expect(await within(editor).findByText(/These links changed elsewhere/)).toBeInTheDocument();
    await waitFor(() => expect(mocks.links).toHaveBeenCalledTimes(2));
  });

  it("labels zero effort as unknown and keeps unlinked Work details out of the summary", async () => {
    await setLocale("en");
    mocks.links.mockResolvedValue(linkState(["w-1"]));
    mocks.work.mockResolvedValue([create(WorkItemSchema, { ...workItem, remainingMinutes: 0 })]);
    mocks.prerequisites.mockResolvedValue(emptyPrerequisites);
    renderWithProviders(<CommitmentCard commitment={commitment} />);
    const editor = await screen.findByRole("region", { name: i18n.t(strings.commitmentEditor.workLinks) });
    expect(await within(editor).findByText(i18n.t(strings.commitmentEditor.workEffortUnknown))).toBeInTheDocument();
    expect(within(editor).queryByText(i18n.t(strings.commitmentEditor.noWorkLinks))).not.toBeInTheDocument();
  });

  it("preserves a missing linked Work ID until the user explicitly removes it", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    mocks.links.mockResolvedValue(linkState(["deleted-work-42"]));
    mocks.work.mockResolvedValue([]);
    mocks.replace.mockResolvedValue(linkState([], 4n));
    renderWithProviders(<CommitmentCard commitment={commitment} />);
    const editor = await screen.findByRole("region", { name: i18n.t(strings.commitmentEditor.workLinks) });
    const missingLink = within(editor).getByRole("checkbox", { name: i18n.t(strings.commitmentEditor.unavailableLinkedWork, { id: "deleted-work-42" }) });
    expect(missingLink).toBeChecked();
    await user.click(missingLink);
    await user.click(within(editor).getByRole("button", { name: i18n.t(strings.commitmentEditor.saveWorkLinks) }));
    await waitFor(() => expect(mocks.replace).toHaveBeenCalledWith({ commitmentId: "c-1", workItemIds: [], expectedRevision: 3n }));
  });
});
