import { requestPayload } from "../fetchFixture";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { Situations, Trial, Voices } from "./Tools";

const memo = "Memo";
const c = en.studioSettings;
const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const unavailable = () =>
  Response.json(
    { code: "unavailable", message: "Try again after reconnecting" },
    { status: 503 },
  );
const letter = {
  id: "letter",
  title: "Correction",
  description: "Dispute an invoice",
  instructions: "Identify the invoice.",
  skills: ["billing"],
  examples: ["State the discrepancy."],
  sources: ["Bill"],
};
beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it("keeps an original situation intact while copying, editing and retrying a failed save", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(
      Response.json([
        letter,
        { ...letter, id: "brief", title: memo, description: "Internal" },
      ]),
    )
    .mockResolvedValueOnce(unavailable())
    .mockResolvedValueOnce(Response.json({ ...letter, title: "Credit note" }))
    .mockResolvedValueOnce(Response.json([letter]));
  renderWithProviders(<Situations />);
  await screen.findByText(memo);
  type(c.findASituation, "INVOICE");
  expect(screen.queryByText(memo)).toBeNull();
  click(c.edit);
  expect(screen.getByLabelText(c.name)).toHaveValue("Correction");
  click(c.cancel);
  click(c.copy);
  expect(screen.getByLabelText(c.name)).toHaveValue("Correction copy");
  type(c.name, "Credit note");
  type(c.whenToUseThis, "Correct an invoice");
  type(c.writingInstructions, "Cite the affected lines.");
  type(c.examplesOnePerLine, "Consulting hours\nMaterials");
  type(c.sourceReferencesOnePerLine, "Invoice\nLedger");
  type(c.skillsSeparatedBySpaces, "billing writing");
  type(c.wordsPerMinute, "132");
  click(c.saveSituation);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Try again after reconnecting",
  );
  expect(screen.getByLabelText(c.name)).toHaveValue("Credit note");
  click(c.saveSituation);
  expect(await screen.findByRole("status")).toHaveTextContent("Credit note");
  const writes = fetcher.mock.calls.filter(
    ([, init]) => init?.method === "PUT",
  );
  expect(writes).toHaveLength(2);
  expect(writes[0]?.[1]?.body).toEqual(writes[1]?.[1]?.body);
  expect(requestPayload(writes[1]?.[1]?.body)).toEqual({
    title: "Credit note",
    description: "Correct an invoice",
    instructions: "Cite the affected lines.",
    examples: ["Consulting hours", "Materials"],
    sources: ["Invoice", "Ledger"],
    skills: ["billing", "writing"],
    wordsPerMinute: 132,
  });
  expect(screen.getByText(letter.title)).toBeVisible();
  click(c.newSituation);
  expect(screen.getByLabelText(c.writingInstructions)).toBeRequired();
  expect(screen.getByLabelText(c.sourceReferencesOnePerLine)).toHaveValue("");
  click(c.cancel);
  expect(fetcher).toHaveBeenCalledTimes(4);
});

it("offers a new situation even if the existing list cannot load", async () => {
  vi.spyOn(globalThis, "fetch").mockResolvedValue(unavailable());
  renderWithProviders(<Situations />);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Try again after reconnecting",
  );
  click(c.newSituation);
  expect(screen.getByLabelText(c.name)).toHaveValue("");
});

it("shows sentence rhythm, saves only the writer's new take, and repeats the same key after a lost reply", async () => {
  const sample = "The tide turned. We rowed.";
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(Response.json([{ key: "Empty" }, { key: "Harbor" }]))
    .mockResolvedValueOnce(Response.json({ exemplars: [] }))
    .mockResolvedValueOnce(Response.json({ exemplars: [sample] }))
    .mockResolvedValueOnce(unavailable())
    .mockResolvedValueOnce(Response.json({ pieces: [{ id: "new-take" }] }));
  renderWithProviders(<Trial />);
  await screen.findByRole("option", { name: "Harbor" });
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2));
  expect(
    screen.getByText(c.editReferences, { exact: false }).closest("a"),
  ).toHaveAttribute("href", "/settings/voices");
  type(c.reference, "Harbor");
  expect(await screen.findByText(sample)).toBeVisible();
  expect(screen.getByText(/3 \/ 2/)).toBeVisible();
  expect(screen.getByRole("button", { name: c.saveAsNewTake })).toBeDisabled();
  const take = "Water rose. ".repeat(15).trim();
  type(c.tryAnOpeningInThisRhythm, take);
  expect(screen.getByText(/2 …$/)).toBeVisible();
  click(c.saveAsNewTake);
  await screen.findByRole("alert");
  click(c.saveAsNewTake);
  expect(
    await screen.findByRole("link", { name: c.openSavedTake }),
  ).toHaveAttribute("href", "/pieces/new-take/write");
  const saves = fetcher.mock.calls.filter(
    ([, init]) => init?.method === "POST",
  );
  expect(saves).toHaveLength(2);
  const keys = saves.map(([, init]) =>
    new Headers(init?.headers).get("Idempotency-Key"),
  );
  expect(keys[0]).toBeTruthy();
  expect(keys[1]).toEqual(keys[0]);
  expect(requestPayload(saves[0]?.[1]?.body)).toMatchObject({
    pieces: [{ voice: "Harbor", text: take }],
  });
  expect(saves[0]?.[1]?.body).not.toContain(sample);
  type(c.tryAnOpeningInThisRhythm, "A second opening.");
  expect(screen.queryByRole("link", { name: c.openSavedTake })).toBeNull();
});

it("offers a trial without requiring a training set", async () => {
  vi.spyOn(globalThis, "fetch").mockResolvedValue(Response.json([]));
  renderWithProviders(<Voices />);
  expect(
    await screen.findByText(c.compareAVoice, { exact: false }),
  ).toHaveAttribute("href", "/settings/trial");
});
