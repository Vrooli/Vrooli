import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "./test-utils";
import { KeyLimitForm } from "./KeyLimitForm";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// [REQ:SEC-KEY-001]
it("preserves fractional cent costs and prevents accidental resets", async () => {
  const empty = {
    cost_micros: 0,
    limit_micros: 0,
    reserved_micros: 0,
    day: "2026-12-25",
  };
  const fetch = vi
    .fn<typeof globalThis.fetch>()
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(Response.json(empty))
    .mockResolvedValueOnce(
      Response.json({
        ...empty,
        cost_micros: 123,
        limit_micros: 1_230_000,
        reserved_micros: 123,
      }),
    )
    .mockResolvedValueOnce(Response.json(empty));
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(<KeyLimitForm itemId="a/b" />);
  fireEvent.click(screen.getByText("Daily key limit"));
  await screen.findByRole("alert");
  fireEvent.click(screen.getByText("Daily key limit"));
  await screen.findByText("No daily limit");
  const set = (label: RegExp, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  set(/Maximum/, "0.0000001");
  set(/Per day/, "1.23");
  fireEvent.click(screen.getByText("Save limit"));
  expect(screen.getByRole("alert").textContent).toContain("positive");
  expect(fetch).toHaveBeenCalledTimes(2);
  set(/Maximum/, "0.000123");
  fireEvent.click(screen.getByText("Save limit"));
  await screen.findByText("$0.000123 reserved of $1.23 today");
  expect(fetch.mock.calls[2]?.[0]).toContain("/a%2Fb/limit");
  expect(JSON.parse(String(fetch.mock.calls[2]?.[1]?.body))).toEqual({
    cost_micros: 123,
    limit_micros: 1230000,
  });
  fireEvent.click(screen.getByText("Remove limit"));
  await screen.findByText("No daily limit");
  expect(JSON.parse(String(fetch.mock.calls[3]?.[1]?.body))).toEqual({
    cost_micros: 0,
    limit_micros: 0,
  });
});
