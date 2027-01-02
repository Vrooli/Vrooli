import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { setLocale } from "../../i18n";
import { emptyReplies, makeRpc, renderWithShell, tx } from "../testing/rig";
import { Shell } from "./Shell";

const rpc = vi.hoisted(() => ({}));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

beforeEach(async () => {
  await setLocale("en");
  emptyReplies(Object.assign(rpc, makeRpc()));
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it.each([
  ["Windows NT 10.0; Win64; x64", "Ctrl+K", "ctrlKey"],
  ["X11; Linux x86_64", "Ctrl+K", "ctrlKey"],
  ["Macintosh; Intel Mac OS X 10_15_7", "⌘K", "metaKey"],
])("shows the working capture shortcut on %s", async (platform, hint, modifier) => {
  vi.spyOn(navigator, "userAgent", "get").mockReturnValue(`Mozilla/5.0 (${platform}) AppleWebKit/537.36`);
  renderWithShell(<Shell />);
  const capture = screen.getByRole("button", { name: tx(strings.observatory.topbar.captureLabel) });
  expect(capture).toHaveTextContent(hint);
  expect(capture).toHaveAttribute("aria-keyshortcuts", "Control+K Meta+K");
  const name = tx(strings.observatory.capture.inputLabel);
  fireEvent.keyDown(document, { key: "k" });
  expect(screen.queryByRole("textbox", { name })).not.toBeInTheDocument();
  fireEvent.keyDown(document, { key: "k", [modifier]: true });
  expect(await screen.findByRole("textbox", { name })).toHaveFocus();
});
