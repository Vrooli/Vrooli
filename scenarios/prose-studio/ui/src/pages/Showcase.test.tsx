import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import { studioApi } from "../api/studio";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { Showcase } from "./Showcase";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it("reads the selected version on demand and rates only that version", async () => {
  await setLocale("en");
  const title = "Client email";
  const example = {
    run: "run-1", version: 2, score: 0, note: "", status: "done",
    created: "2026-01-01T00:00:00Z",
  };
  vi.spyOn(studioApi, "showcase").mockResolvedValue([
    { title, situation: "email", rated: 0, examples: [example] },
  ]);
  const sample = vi.spyOn(studioApi, "sample").mockResolvedValue({
    text: "Letter", generated: true,
  });
  const rate = vi.spyOn(studioApi, "rate").mockResolvedValue(example);
  renderWithProviders(<Showcase back={vi.fn()} />);
  fireEvent.click(await screen.findByText(title, { exact: false }));
  expect(sample).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText(en.showcase.read));
  fireEvent.change(await screen.findByLabelText(en.showcase.score), { target: { value: "4" } });
  expect(sample).toHaveBeenCalledWith("run-1", 2);
  fireEvent.click(screen.getByText(en.showcase.save));
  await waitFor(() => expect(rate).toHaveBeenCalledWith({
    run: "run-1", version: 2, score: 4, note: "",
  }));
});
