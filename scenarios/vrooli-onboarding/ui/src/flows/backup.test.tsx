import { Code, ConnectError } from "@connectrpc/connect";
import { HeldCopyService, RecoveryState, type StartRecoveryRequest } from "@vrooli/proto-types/data-backup-manager/v1/heldcopy/heldcopy_pb";
import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, FakeLibrary, renderAt, screen, waitFor } from "../test-utils";

afterEach(() => { cleanup(); forgetKept(); });

const backup = { name: "archive", computer: "Loft", folder: "/media/archive" };
const note = { snapshotId: "note", owner: "Notes", name: "Notebook", kind: "sqlite", bytes: 133n };
const page = { snapshotId: "page", owner: "Sites", name: "Home page", kind: "files", bytes: 32n };
const partial = {
  backup, id: "first", folder: "/recovery/first", finished: true, attached: true,
  items: [
    { item: note, state: RecoveryState.RECOVERED, folder: "/recovery/first/01-notes" },
    { item: page, state: RecoveryState.FAILED, reason: "The drive disconnected." },
  ],
};

function open({ lookOnly = false, current = false, lost = false, locked = false } = {}) {
  const library = new FakeLibrary({ lookOnly });
  const previous = library.routes;
  const starts: StartRecoveryRequest[] = [];
  const paths: string[] = [];
  const checks: string[] = [];
  let receipt = current ? partial : undefined;
  library.routes = (router) => {
    previous(router);
    router.service(HeldCopyService, {
      getRecovery: ({ id }) => {
        checks.push(id);
        return { recovery: receipt };
      },
      describeCopy: ({ folder }) => { paths.push(folder); return { backup }; },
      listCopy: ({ folder }) => {
        paths.push(folder);
        if (locked) throw new ConnectError("Restore the backup key with your recovery sheet.", Code.FailedPrecondition);
        return { backup, planDigest: "plan", needsAttachment: true, unread: 1n, items: [note, page], outputRoot: "/recovery" };
      },
      startRecovery: (request) => {
        starts.push(request);
        if (lost && starts.length === 1) throw new ConnectError("unavailable", Code.Unavailable);
        receipt = { ...partial, id: "second", items: partial.items.filter(({ item }) => request.snapshotIds.includes(item.snapshotId)) };
        return { recovery: receipt };
      },
    });
  };
  const result = renderAt("/computers/bring", library);
  const preview = async () => {
    await result.user.type(await screen.findByLabelText("Backup folder on this computer"), backup.folder);
    await result.user.click(await button("See what’s saved"));
  };
  return { ...result, starts, paths, checks, preview };
}

it("opens a private preview on request and restores only the selection", async () => {
  const { user, starts, checks, paths, preview, container } = open();
  const show = await button(/From a backup/);
  expect(checks).toEqual([]);
  await user.click(show);
  await preview();
  expect(await screen.findByText(/One saved copy/)).toBeInTheDocument();
  expect(paths).toEqual([backup.folder, backup.folder]);
  expect(await screen.findByText(/connects the backup/)).toBeInTheDocument();
  expect(await button(/Recover 0 items/)).toBeDisabled();
  await user.click(await button(/Notebook/));
  expect(await button(/Notebook/)).toHaveAttribute("aria-pressed", "true");
  expect(starts).toEqual([]);
  await expectNoA11yViolations(container);
  await user.click(await button(/Recover one item/));
  expect(await screen.findByText("One item recovered.")).toBeInTheDocument();
  expect(starts).toHaveLength(1);
  expect(starts[0]).toMatchObject({ folder: backup.folder, planDigest: "plan", snapshotIds: ["note"], idempotencyKey: expect.any(String) });
  expect(await screen.findByText("01-notes")).toBeInTheDocument();
  expect(await button("Copy folder path")).toBeInTheDocument();
});

it("keeps both results after reloading and asks before another recovery", async () => {
  const { user, checks, starts, preview, container } = open({ current: true });
  await user.click(await button(/From a backup/));
  expect(await screen.findByText(/1 of 2 recovered/)).toBeInTheDocument();
  expect(await screen.findByText("The drive disconnected.")).toBeInTheDocument();
  expect(await screen.findByText("01-notes")).toBeInTheDocument();
  expect(checks).toEqual([""]);
  expect(starts).toEqual([]);
  await expectNoA11yViolations(container);
  await user.click(await button("Start another recovery"));
  await preview();
  await user.click(await button("Select all"));
  await user.click(await button(/Recover 2 items/));
  expect(await screen.findByText(/1 of 2 recovered/)).toBeInTheDocument();
  await waitFor(() => { expect(checks).toContain("second"); });
});

it("reuses the same confirmation after an unanswered request", async () => {
  const { user, starts, preview } = open({ lost: true });
  await user.click(await button(/From a backup/));
  await preview();
  await user.click(await button(/Notebook/));
  await user.click(await button(/Recover one item/));
  expect(await button("Check progress")).toBeInTheDocument();
  expect(await button(/Home page/)).toBeDisabled();
  await user.click(await button(/Recover one item/));
  expect(await screen.findByText("One item recovered.")).toBeInTheDocument();
  expect(starts).toHaveLength(2);
  expect(starts[0]).toEqual(starts[1]);
});

it("shows what the drive is when its key is missing without offering a restore", async () => {
  const { user, starts, preview } = open({ locked: true });
  await user.click(await button(/From a backup/));
  await preview();
  expect(await screen.findByText(/recovery sheet/)).toBeInTheDocument();
  expect(await screen.findByText("Loft")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /Recover one item/ })).not.toBeInTheDocument();
  expect(starts).toEqual([]);
});

it("does not ask the backup app for a receipt when the person may only look", async () => {
  const { user, checks } = open({ lookOnly: true });
  await user.click(await button(/From a backup/));
  expect(await screen.findByText(/Only the owner/)).toBeInTheDocument();
  expect(checks).toEqual([]);
});
