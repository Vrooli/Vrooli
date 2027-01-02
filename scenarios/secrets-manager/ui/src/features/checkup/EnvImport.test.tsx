import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { EnvImport } from "./EnvImport";
const submit = vi.hoisted(() => vi.fn());
vi.mock("../../lib/passwordManagerApi", () => ({ importEnv: submit }));
afterEach(cleanup);
// [REQ:SEC-IMPORT-001]
it("previews names, requires a second action to commit, and discards stale previews", async () => {
  const preview = { items: [{ name: "MAIL_KEY" }], committed: false };
  submit
    .mockResolvedValueOnce(preview)
    .mockResolvedValueOnce(preview)
    .mockRejectedValueOnce(new Error("Service unavailable"))
    .mockResolvedValueOnce({ ...preview, committed: true });
  const changed = vi.fn();
  renderWithProviders(<EnvImport onChanged={changed} />);
  const picker = screen.getByLabelText("Choose a local file");
  const choose = (source: string) =>
    fireEvent.change(picker, { target: { files: [{ text: async () => source }] } });
  choose("MAIL_KEY=example");
  fireEvent.click(screen.getByText("Preview names"));
  expect(await screen.findByText("MAIL_KEY")).toBeVisible();
  expect(submit).toHaveBeenLastCalledWith("MAIL_KEY=example", undefined);
  expect(screen.queryByText(/example/)).toBeNull();
  choose("MAIL_KEY=second");
  expect(screen.queryByText("Keep these keys")).toBeNull();
  fireEvent.click(screen.getByText("Preview names"));
  fireEvent.click(await screen.findByText("Keep these keys"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Service unavailable");
  expect(changed).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Keep these keys"));
  expect(await screen.findByRole("status")).toHaveTextContent("1 key kept");
  expect(submit).toHaveBeenLastCalledWith("MAIL_KEY=second", "");
  expect(changed).toHaveBeenCalledOnce();
});
