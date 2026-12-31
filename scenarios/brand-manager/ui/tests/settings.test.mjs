import { expect, test, vi } from "vitest";
import { featureSource } from "../scripts/editor-module.mjs";
import { setImmediate as settle } from "node:timers/promises";
import { createContext, runInContext } from "node:vm";
import { createBrandRequest } from "../src/api/brandRequest";

function settings(api, flushWorkspace = vi.fn()) {
  document.body.innerHTML = "<main></main><dialog></dialog>";
  const find = (selector) => document.querySelector(selector);
  const context = createContext({
    api,
    services: { brandApiBase: "." },
    document,
    flushWorkspace,
    innerWidth: 900,
    A: {},
    V: {},
    R: {},
    QS: [],
    MUTE: {},
    matchMedia: () => ({ addEventListener() {} }),
    say: vi.fn(),
    tg: () => "",
    closeD: () => find("dialog").replaceChildren(),
    dlg(_, { body, after }) {
      find("dialog").innerHTML = body;
      after?.(find("dialog"));
    },
  });
  runInContext(
    featureSource([
      "shell/elements",
      "ideas/generation",
      "settings/settings",
      "settings/preferences",
      "settings/storage",
    ]),
    context,
  );
  const open = (section) => {
    context.R.sec = section;
    context.V.settings(find("main"));
  };
  return {
    open,
    find,
    prefs: runInContext("SV", context),
    actions: context.A,
    say: context.say,
  };
}

const empty = { path: "/copies", copies: [] };
const storage = { path: "/library", bytes: 512 };

test("failed backup reads clear loading text and a retry can show a pending move", async () => {
  const api = vi
    .fn()
    .mockResolvedValueOnce(storage)
    .mockRejectedValueOnce(Error("Disk <offline>"))
    .mockResolvedValueOnce({
      ...empty,
      pending: { id: "first", kind: "move", destination: "/new" },
    });
  const { open, find, actions } = settings(api);
  open("library");
  expect(find("#backupList").textContent).toMatch(/Reading/);
  await settle();
  expect(find("#backupList").textContent).toContain("Disk <offline>");
  expect(find("#backupPath").textContent).toMatch(/unavailable/);
  expect(find("#storagePath").textContent).toBe("/library");
  await actions[find("#backupList button").dataset.a]();
  expect(find("#pendingChange").textContent).toContain("Move scheduled");
  expect(find("#backupPath").textContent).toBe("/copies");
  expect(find("#backupList").textContent).toMatch(/No backups/);
});

test("one manual backup survives a redraw and a late initial list", async () => {
  const oldList = Promise.withResolvers(),
    saved = Promise.withResolvers();
  const api = vi.fn((path, options) => {
    if (path === "/intake/storage") return storage;
    return options?.method === "POST" ? saved.promise : oldList.promise;
  });
  const { open, actions, find } = settings(api);
  open("library");
  const first = actions.backupNow();
  open("library");
  expect(find('[data-a="backupNow"]').disabled).toBe(true);
  await actions.backupNow();
  saved.resolve({
    ...empty,
    copies: [{ name: "manual-copy.zip", date: "2026-12-01", bytes: 1024 }],
  });
  await first;
  oldList.resolve(empty);
  await settle();
  expect(api.mock.calls.filter(([, o]) => o?.method === "POST")).toHaveLength(
    1,
  );
  expect(find("#backupList").textContent).toContain("Manual");
  expect(find("#storageNotice").textContent).toContain("Backup saved");
  expect(find('[data-a="backupNow"]').disabled).toBe(false);
});

test("a failed workspace save stops the backup and preserves the reason after refresh", async () => {
  const api = vi.fn((path) => (path === "/intake/storage" ? storage : empty));
  const { open, actions, find } = settings(
    api,
    vi.fn().mockRejectedValue(Error("Version conflict")),
  );
  open("library");
  await actions.backupNow();
  expect(api.mock.calls.some(([, options]) => options?.method === "POST")).toBe(
    false,
  );
  expect(find("#storageNotice").textContent).toContain("Version conflict");
  expect(find('[data-a="backupNow"]').disabled).toBe(false);
});

test("ZIP restore sends the original file only after confirmation and preserves a failed response", async () => {
  const send = vi.fn(async (path, options) => {
    if (options.method === "POST")
      return Response.json({ error: "Invalid library index" }, { status: 422 });
    return Response.json(path.endsWith("/intake/storage") ? storage : empty);
  });
  const { open, actions, find } = settings(
    createBrandRequest("/mounted/", send),
  );
  open("library");
  actions.chooseBackup();
  const file = new File(["data"], "brand.zip");
  Object.defineProperty(find("#importZip"), "files", { value: [file] });
  actions.reviewZip();
  expect(send.mock.calls.some(([, options]) => options.method === "POST")).toBe(
    false,
  );
  await find("#restoreConfirmed").onclick();
  const [path, options] = send.mock.calls.find(
    ([, options]) => options.method === "POST",
  );
  expect(path).toBe("/mounted/api/v1/intake/storage");
  expect(options.body).toBe(file);
  expect(options.headers.get("X-Confirm-Restore")).toBe("true");
  expect(options.headers.get("Content-Type")).toBe("application/zip");
  expect(find("#storageNotice").textContent).toContain("Invalid library index");
});

test("a stale review list cannot reopen a resolved request or submit a second decision", async () => {
  const first = Promise.withResolvers(),
    decision = Promise.withResolvers();
  const item = {
    id: "abc",
    action: "Approve",
    subject: "Acme",
    run: "a",
    deadline: "2026-01-01",
  };
  const api = vi
    .fn()
    .mockReturnValueOnce(first.promise)
    .mockResolvedValueOnce([item])
    .mockReturnValueOnce(decision.promise)
    .mockResolvedValueOnce([]);
  const { open, actions, find } = settings(api);
  open("agents");
  await actions.agentRefresh();
  expect(find("#agentRequests").textContent).toContain("Acme");
  const pending = actions.agentDecline("abc");
  await actions.agentAllow("abc");
  expect(find("#agentRequests").textContent).toMatch(/Recording/);
  decision.resolve({ decision: "deny" });
  await pending;
  first.resolve([item]);
  await settle();
  expect(api.mock.calls.map(([path]) => path)).toEqual([
    "/agent-requests",
    "/agent-requests",
    "/agent-requests/abc/deny",
    "/agent-requests",
  ]);
  expect(find("#agentRequests").textContent).toMatch(/No requests/);
});

test("expired requests lose their decision buttons and offer a refresh", async () => {
  const api = vi
    .fn()
    .mockResolvedValueOnce([
      { id: "x", run: "a", action: "Review", deadline: "2026-12-01" },
    ])
    .mockRejectedValueOnce(
      Object.assign(Error("Request expired"), { status: 404 }),
    );
  const { open, actions, find } = settings(api);
  open("agents");
  await settle();
  await actions.agentAllow("x");
  expect(find("#agentRequests button")).toBeNull();
  expect(find("#agentRequests").textContent).toMatch(/expired.*Refresh/);
});

test("the latest report distinguishes unavailable apps from checked apps", async () => {
  const { open, find } = settings(() => ({
    at: "2026-12-01",
    reasons: ["Nightly"],
    results: { acme: {} },
    blockers: 0,
    unavailable: { studio: "Unreadable" },
  }));
  open("checks");
  await settle();
  expect(find("#check-history").textContent).toMatch(
    /1 app checked · 1 app unavailable/,
  );
});

test("an unrecognized write response prompts reconciliation without claiming success", async () => {
  const api = vi.fn((path, options) => {
    if (options?.method === "POST") return {};
    return path === "/intake/storage" ? storage : empty;
  });
  const { open, actions, find, say } = settings(api);
  open("library");
  await actions.backupNow();
  expect(say).not.toHaveBeenCalledWith("Backup saved.");
  expect(find("#storageNotice").textContent).toMatch(/Could not confirm/);
  expect(find("#backupList").textContent).toMatch(/No backups/);
});

test("a successful cancellation clears stale controls even when its follow-up read fails", async () => {
  const api = vi
    .fn()
    .mockResolvedValueOnce(storage)
    .mockResolvedValueOnce({
      ...empty,
      pending: { id: "first", kind: "move", destination: "/new" },
    })
    .mockResolvedValueOnce({ cancelled: true })
    .mockRejectedValueOnce(Error("Network error"));
  const { open, find, actions } = settings(api);
  open("library");
  await settle();
  expect(find('[data-a="cancelChange:first"]')).not.toBeNull();
  await actions.cancelChange("first");
  expect(
    api.mock.calls.find(([, options]) => options?.method === "DELETE")[1]
      .headers["If-Match"],
  ).toBe('"first"');
  expect(find("#storageNotice").textContent).toContain("cancelled");
  expect(find('[data-a="cancelChange:first"]')).toBeNull();
  expect(find("#backupList").textContent).toContain("Network error");
});

test("agent permissions distinguish missing defaults from denied unknown values on both screens", () => {
  const { open, find, prefs } = settings(() => []);
  open("agents");
  expect(find('[data-sv="a_pay"]').value).toBe("ask");
  expect(find('[data-sv="a_ok"]').value).toBe("yes");
  prefs.a_ok = "unsupported";
  prefs.a_pay = null;
  open("agents");
  expect(find('[data-sv="a_pay"]').value).toBe("no");
  expect(find('[data-sv="a_ok"]').value).toBe("no");
  open("approve");
  expect(find('[data-sv="a_ok"]').value).toBe("no");
  expect(find('[data-sv="a_ok"]').getAttribute("aria-label")).toBe(
    "Who can approve",
  );
});

test("incomplete requests cannot be allowed without identifying the action and run", async () => {
  const { open, find } = settings(() => [{ id: "abc" }]);
  open("agents");
  await settle();
  expect(find("#agentRequests").textContent).toContain("incomplete");
  expect(find('[data-a^="agentAllow:"]')).toBeNull();
});

test("an invalid move retains the folder for correction without retrying the write", async () => {
  const api = vi.fn((path, options) => {
    if (options?.method === "POST") throw Error("Choose another folder");
    return path === "/intake/storage" ? storage : empty;
  });
  const { open, actions, find } = settings(api);
  open("library");
  actions.moveLibrary();
  find("#movePath").value = '/my-"brands"';
  await actions.scheduleMove();
  expect(find("#storageNotice").textContent).toContain("Choose another folder");
  actions.moveLibrary();
  expect(find("#movePath").value).toBe('/my-"brands"');
  expect(
    api.mock.calls.filter(([, options]) => options?.method === "POST"),
  ).toHaveLength(1);
});

test("an incomplete spending record offers a retry without showing a fabricated balance", async () => {
  const api = vi
    .fn()
    .mockResolvedValueOnce({ month: "2026-01" })
    .mockResolvedValueOnce({
      month: "2026-01",
      spentMicros: 1500000,
      committedCents: 25,
    });
  const { open, actions, find } = settings(api);
  open("making");
  await settle();
  expect(find("#drawing-balance").textContent).toContain("incomplete");
  await actions[find("#drawing-balance button").dataset.a]();
  expect(find("#drawing-balance").textContent).toMatch(
    /\$1.50 recorded.*\$0.25 reserved/,
  );
});

test("unreadable pending changes leave recovery copies visible and block competing moves", async () => {
  const api = vi
    .fn()
    .mockResolvedValueOnce(storage)
    .mockResolvedValueOnce({
      ...empty,
      copies: [{ name: "manual-archive.zip", date: "2026-12-01", bytes: 1024 }],
      pendingError: "Cannot read the pending change.",
    })
    .mockResolvedValueOnce(empty);
  const { open, actions, find } = settings(api);
  open("library");
  await settle();
  expect(find("#pendingChange").textContent).toContain("Cannot read");
  expect(find("#backupList").textContent).toContain("Manual");
  expect(find('[data-a="moveLibrary"]').disabled).toBe(true);
  expect(find('[data-a="restoreCopy:manual-archive.zip"]').disabled).toBe(true);
  expect(find('[data-a="backupNow"]').disabled).toBe(false);
  await actions.readBackups();
  expect(find('[data-a="moveLibrary"]').disabled).toBe(false);
});
