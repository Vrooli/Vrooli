import en from "../i18n/locales/en.json";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { useImports } from "./useImports";
import { BringIn, PairUpload } from "./BringIn";
import { exportFile } from "./export";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  sessionStorage.clear();
  cleanup();
});

const folder = {
  id: "folder",
  library_id: "lib",
  label: "Takeout",
  created_at: "",
  updated_at: "",
  settings: {
    recursive: true,
    max_depth: 0,
    preserve_hierarchy: true,
    suggest_categories_on_import: false,
    metadata_policy: "basic",
  },
};
function Import({ files }: { files: File[] }) {
  const { progress, submit } = useImports(() => Promise.resolve("lib"), vi.fn(), "lib");
  return (
    <>
      <button onClick={() => void submit(files, "takeout")}>Pick</button>
      {progress}
    </>
  );
}
function archiveFile(name: string, type = "image/jpeg") {
  return Object.assign(new File(["test"], name, { type }), { webkitRelativePath: "Takeout/River/" + name });
}
it("allows a partial import to retry only missed files with their original date and album", async () => {
  const files = [
    archiveFile("first.jpg"),
    archiveFile("second.jpg"),
    Object.assign(archiveFile("second.jpg.json", "application/json"), {
      text: () => Promise.resolve('{"photoTakenTime":{"timestamp":"40"}}'),
    }),
  ];
  const attempts: FormData[] = [];
  vi.stubGlobal("fetch", (input: string, init: RequestInit) => {
    if (input.includes("/folders?")) return Promise.resolve(Response.json({ folders: [folder] }));
    attempts.push(init.body as FormData);
    const second = (init.body as FormData).get("relative_path") === "Takeout/River/second.jpg";
    if (second && attempts.length <= 2)
      return Promise.resolve(new Response("Try that photo again", { status: 500 }));
    return Promise.resolve(Response.json({ duplicate: false }));
  });
  const { click } = page(<Import files={files} />);
  await click("Pick");
  await click("1 to look at");
  expect(screen.getByRole("dialog")).toHaveTextContent("second.jpg");
  await click("Retry missed files");
  await vi.waitFor(() => expect(attempts).toHaveLength(3));
  expect(attempts[2]?.get("relative_path")).toBe("Takeout/River/second.jpg");
  expect(attempts[2]?.get("album")).toBe("River");
  expect(attempts[2]?.get("capture_time_utc")).toBe("1970-01-01T00:00:40.000Z");
});
it("reports a partial one-use phone transfer, clears the token and avoids owner requests", async () => {
  const send = vi.fn(() =>
    Promise.resolve(Response.json({ imported: 1, skipped: 1, failed: 1, missed: ["torn.jpg"] })),
  );
  vi.stubGlobal("fetch", send);
  page(<PairUpload hash="#pair=lib&token=temporary" />);
  fireEvent.change(screen.getByLabelText(en.ui.chooseFiles), {
    target: { files: ["a", "copy", "torn"].map((n) => archiveFile(n + ".jpg")) },
  });
  expect(await screen.findByText(/torn.jpg/)).toBeVisible();
  expect(screen.getByRole("main")).toHaveTextContent("1 already here");
  expect(screen.getByRole("main")).toHaveTextContent("1 missed");
  expect(screen.queryByLabelText(en.ui.chooseFiles)).toBeNull();
  expect(send).toHaveBeenCalledTimes(1);
});
it.each([
  ["image/jpeg", null, "payload"],
  ["image/png", "decision", "wrong file"],
  ["image/jpeg", "decision", ""],
])("withholds an export with an incomplete or mismatched receipt (%s / %s / %s)", async (type, id, body) => {
  vi.stubGlobal("fetch", () =>
    Promise.resolve(
      new Response(body, { headers: { "Content-Type": type, ...(id ? { "X-Decision-ID": id } : {}) } }),
    ),
  );
  await expect(exportFile({ ref: "library:a", format: "jpeg" })).rejects.toThrow();
});

it("requires a new code after a spent phone grant and never requests the owner's library", async () => {
  const send = vi.fn(() => Promise.resolve(new Response("denied", { status: 403 })));
  vi.stubGlobal("fetch", send);
  page(<PairUpload hash="#pair=lib&token=temporary" />);
  fireEvent.change(screen.getByLabelText(en.ui.chooseFiles), { target: { files: [archiveFile("one.jpg")] } });
  expect(await screen.findByRole("alert")).toHaveTextContent(/new pairing code/);
  expect(screen.queryByLabelText(en.ui.chooseFiles)).toBeNull();
  expect(send).toHaveBeenCalledTimes(1);
});

it("cancels the browser request in progress and resumes only unconfirmed files", async () => {
  const files = Array.from({ length: 6 }, (_, i) => archiveFile(String(i) + ".png"));
  let interrupted = false;
  const attempts: string[] = [];
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    if (url.includes("/folders?")) return Promise.resolve(Response.json({ folders: [folder] }));
    const name = (init.body as FormData).get("relative_path");
    if (typeof name !== "string") throw new Error("missing file");
    attempts.push(name);
    if (attempts.length === 1 || interrupted) return Promise.resolve(Response.json({ duplicate: false }));
    return new Promise<Response>((_resolve, reject) => {
      init.signal?.addEventListener("abort", () => {
        interrupted = true;
        reject(new DOMException("stopped", "AbortError"));
      });
    });
  });
  const { click } = page(<Import files={files} />);
  await click("Pick");
  await vi.waitFor(() => expect(attempts).toHaveLength(4));
  await click("Stop importing");
  await click("5 to look at");
  await click("Resume import");
  await vi.waitFor(() => expect(attempts).toHaveLength(9));
  expect(new Set(attempts).size).toBe(6);
  expect(attempts.filter((name) => name === attempts[0])).toHaveLength(1);
});

it("pauses a large import after a connection failure instead of issuing every request", async () => {
  const files = Array.from({ length: 60 }, (_, i) => archiveFile(String(i) + ".jpg"));
  let sent = 0;
  vi.stubGlobal("fetch", (url: string) => {
    if (url.includes("/folders?")) return Promise.resolve(Response.json({ folders: [folder] }));
    sent++;
    return Promise.reject(new TypeError("Failed to fetch"));
  });
  const { click } = page(<Import files={files} />);
  await click("Pick");
  await click("60 to look at");
  expect(sent).toBe(3);
  expect(screen.getByRole("dialog")).toHaveTextContent(/connection/);
});

it.each(["Try again", "Continue with current settings"])(
  "pauses a partial detection setup and retains the selection for %s",
  async (action) => {
    let faces = 0,
      pets = 0;
    vi.stubGlobal("fetch", (url: string) => {
      if (url.endsWith("/face-policy")) {
        faces++;
        return Promise.resolve(Response.json({ face_detection_enabled: true, revision: 1 }));
      }
      if (url.endsWith("/pet-policy") && ++pets === 1)
        return Promise.resolve(new Response("Unavailable", { status: 503 }));
      return Promise.resolve(Response.json({ pet_detection_enabled: true, revision: 1, pending_job_count: 0 }));
    });
    const imports = {
      ensure: () => Promise.resolve("lib"),
      submit: vi.fn(),
      start: vi.fn(),
      progress: false as const,
      busy: false,
    };
    const close = vi.fn();
    const { click } = page(<BringIn imports={imports} first close={close} />);
    const files = [archiveFile("print.jpg")];
    fireEvent.change(screen.getByLabelText(en.ui.chooseFiles), { target: { files } });
    await click(/^Yes$/);
    await screen.findByRole("heading", { name: /Review detection settings/ });
    expect(screen.getByRole("main")).toHaveTextContent(/No photos have been sent/);
    expect(imports.submit).not.toHaveBeenCalled();
    expect(close).not.toHaveBeenCalled();
    await click(action);
    await vi.waitFor(() => expect(imports.submit).toHaveBeenCalledWith(files, "folder"));
    expect(faces).toBe(1);
    expect(pets).toBe(action === "Try again" ? 2 : 1);
    expect(close).toHaveBeenCalledOnce();
  },
);

it("withholds success when a phone reports incomplete failed filenames", async () => {
  vi.stubGlobal("fetch", () =>
    Promise.resolve(Response.json({ imported: 0, failed: 1, missed: [{ name: "hidden.jpg" }] })),
  );
  page(<PairUpload hash="#pair=lib&token=temporary" />);
  fireEvent.change(screen.getByLabelText(en.ui.chooseFiles), { target: { files: [archiveFile("hidden.jpg")] } });
  expect(await screen.findByRole("alert")).toHaveTextContent(/could not confirm/);
  expect(screen.queryByText(/You can close this tab/)).toBeNull();
});
