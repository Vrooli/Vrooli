import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { SendOut } from "./SendOut";
import en from "../i18n/locales/en.json";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
const source = { ref: "library:photo", url: "/original", name: "River", width: 720, height: 480 };
const decision = { id: "test", verdict: "allow", origin: {} };
const save = () => screen.getByRole("button", { name: en.ui.saveToDownloads });

it("shows a cancellable wait during rendering, restoring the form without delivering a file", async () => {
  let stopped = false;
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    if (url.endsWith("/check")) return Promise.resolve(Response.json(decision));
    return new Promise<Response>((_, reject) => {
      init.signal?.addEventListener("abort", () => {
        stopped = true;
        reject(new DOMException("stopped", "AbortError"));
      });
    });
  });
  const link = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
  const close = vi.fn();
  const { click, workspace } = page(<SendOut source={source} close={close} />);
  await waitFor(() => expect(save()).toBeEnabled());
  await click(en.ui.saveToDownloads);
  expect(screen.getByRole("status")).toHaveTextContent(en.ui.preparingYourDownload);
  expect(screen.getByRole("button", { name: /Square post/ })).toBeDisabled();
  await click(en.ui.cancel);
  await waitFor(() => expect(save()).toBeEnabled());
  expect(stopped).toBe(true);
  expect(link).not.toHaveBeenCalled();
  expect(workspace.notify).not.toHaveBeenCalled();
  expect(close).not.toHaveBeenCalled();
});

it("recovers a failed permission lookup and asks only for the required confirmation", async () => {
  let retries = 0;
  const reason = { id: "source-sell-ask", level: 1, why: "Check the rights" };
  const approvals: string[][] = [];
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    if (url.endsWith("/rules")) {
      if (++retries === 1) return Promise.resolve(new Response("Unavailable", { status: 503 }));
      return Promise.resolve(
        Response.json({ rules: [{ id: reason.id, when: { "ok.terms": ["no"], "ok.invalid": ["no"] } }] }),
      );
    }
    if (typeof init.body !== "string") throw new Error("Expected a JSON body");
    const request = JSON.parse(init.body) as { ok: string[]; sell: boolean };
    approvals.push(request.ok);
    return Promise.resolve(
      Response.json(
        request.sell && !request.ok.includes("terms")
          ? { ...decision, verdict: "ask", because: [reason] }
          : decision,
      ),
    );
  });
  const { user, click } = page(<SendOut source={source} close={vi.fn()} />);
  await waitFor(() => expect(save()).toBeEnabled());
  await user.click(screen.getByRole("checkbox", { name: /I plan to sell/ }));
  expect(await screen.findByRole("alert")).toHaveTextContent(/unavailable/i);
  expect(save()).toBeDisabled();
  await click(en.ui.tryAgain);
  const terms = await screen.findByRole("checkbox", { name: /checked the terms/ });
  expect(screen.getAllByRole("checkbox")).toHaveLength(3);
  expect(save()).toBeDisabled();
  await user.click(terms);
  await waitFor(() => expect(save()).toBeEnabled());
  expect(approvals.at(-1)).toEqual(["terms"]);
  await user.click(screen.getByRole("checkbox", { name: /It will be public/ }));
  await waitFor(() => expect(approvals.at(-1)).toEqual([]));
  expect(save()).toBeDisabled();
});

it.each([
  ["Share", "PrivatePrompt873 a boat at dawn", "picture.jpg"],
  ["Copy", "CameraCanary317 school party.png", "picture.png"],
])("keeps private local titles out of the %s payload", async (method, name, filename) => {
  const sent: string[] = [];
  const files: File[] = [];
  class Item {
    constructor(readonly data: Record<string, Promise<File>>) {}
  }
  const share = vi.fn(({ files: delivered }: { files: File[] }) => {
    files.push(...delivered);
    return Promise.resolve();
  });
  const clipboard = {
    write: async (items: Item[]) => {
      for (const item of items) files.push(await item.data["image/png"]!);
    },
  };
  vi.stubGlobal("ClipboardItem", Item);
  vi.stubGlobal(
    "navigator",
    new Proxy(navigator, {
      get: (device, key) => {
        if (key === "canShare") return () => true;
        if (key === "share") return share;
        if (key === "clipboard") return clipboard;
        return Reflect.get(device, key, device) as unknown;
      },
    }),
  );
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    if (typeof init.body !== "string") throw new Error("Expected a JSON request");
    sent.push(init.body);
    if (url.endsWith("/check")) return Promise.resolve(Response.json(decision));
    const request = JSON.parse(init.body) as { format: string };
    return Promise.resolve(
      new Response("photo", {
        headers: { "X-Decision-ID": "verified", "Content-Type": "image/" + request.format },
      }),
    );
  });
  const close = vi.fn();
  const { click } = page(<SendOut source={{ ...source, name }} close={close} />);
  await waitFor(() => expect(save()).toBeEnabled());
  await click(method);
  await waitFor(() => expect(close).toHaveBeenCalledOnce());
  expect(files.map((file) => file.name)).toEqual([filename]);
  expect(sent.join(" ")).not.toContain(name.split(" ")[0]);
  if (method === "Share") expect(share).toHaveBeenCalledWith({ files });
});
