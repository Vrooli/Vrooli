import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { MimePartSchema } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { MessageAttachments } from "./MessageAttachments";

const api = vi.hoisted(() => ({ getAttachment: vi.fn() }));
vi.mock("../api/messages", () => ({ messagesClient: api }));
beforeEach(async () => { await setLocale("en"); });
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); api.getAttachment.mockReset(); });

it("downloads the selected account's attachment with a safe suggested filename", async () => {
  api.getAttachment.mockResolvedValue({ filename: "../bad\\name.txt", content: new Uint8Array([1, 2]) });
  const createURL = vi.fn().mockReturnValue("blob:fixture");
  vi.stubGlobal("URL", { ...URL, createObjectURL: createURL, revokeObjectURL: vi.fn() });
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { expect(this.download).toBe("_bad_name.txt"); });
  const payload = create(MimePartSchema, { attachmentId: "part", filename: "original.txt" });
  renderWithProviders(<MessageAttachments account="account" message="message" payload={payload} />);
  await userEvent.click(screen.getByRole("button", { name: "Download: original.txt" }));
  expect(api.getAttachment).toHaveBeenCalledWith({ accountId: "account", messageId: "message", attachmentId: "part" }, expect.objectContaining({ signal: expect.any(AbortSignal) }));
  expect(createURL).toHaveBeenCalledOnce(); expect(click).toHaveBeenCalledOnce();
});

it("reports a failed download without creating a file", async () => {
  api.getAttachment.mockRejectedValue(new Error("unavailable"));
  const payload = create(MimePartSchema, { attachmentId: "part", filename: "report.txt" });
  renderWithProviders(<MessageAttachments account="account" message="message" payload={payload} />);
  await userEvent.click(screen.getByRole("button", { name: "Download: report.txt" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("The attachment could not be downloaded.");
});

it("requests an embedded attachment by captured MIME part", async () => {
  api.getAttachment.mockRejectedValue(new Error("unavailable"));
  const payload = create(MimePartSchema, { partId: "1", filename: "inline.txt", bodyBase64url: "aGVsbG8" });
  renderWithProviders(<MessageAttachments account="account" message="message" payload={payload} />);
  await userEvent.click(screen.getByRole("button", { name: "Download: inline.txt" }));
  expect(api.getAttachment).toHaveBeenCalledWith({ accountId: "account", messageId: "message", attachmentId: "inline:1" }, expect.anything());
  expect(await screen.findByRole("alert")).toBeInTheDocument();
});

it("cancels a pending download when the selected message changes", async () => {
  let finish!: (value: { filename: string; content: Uint8Array }) => void;
  api.getAttachment.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const createURL = vi.fn();
  vi.stubGlobal("URL", { ...URL, createObjectURL: createURL, revokeObjectURL: vi.fn() });
  const payload = create(MimePartSchema, { attachmentId: "part", filename: "original.txt" });
  const view = renderWithProviders(<MessageAttachments account="account" message="first" payload={payload} />);
  await userEvent.click(screen.getByRole("button", { name: "Download: original.txt" }));
  const signal = api.getAttachment.mock.calls[0]![1].signal as AbortSignal;
  view.rerender(<MessageAttachments account="account" message="second" payload={payload} />);
  expect(signal.aborted).toBe(true);
  finish({ filename: "original.txt", content: new Uint8Array([1]) });
  await vi.waitFor(() => expect(screen.getByRole("button", { name: "Download: original.txt" })).toBeEnabled());
  expect(createURL).not.toHaveBeenCalled();
});
