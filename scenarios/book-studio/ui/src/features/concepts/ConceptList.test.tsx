import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { editionId, makeConcept, makeCover, stubStudioApi } from "../../test-utils/studioFixtures";
import { ConceptList } from "./ConceptList";

afterEach(() => { vi.unstubAllGlobals(); });

const base = makeConcept("x").review;
const rain = makeConcept("rain-book", { thumbnail: makeCover(editionId("r"), "second") });
const puddle = makeConcept("puddle-book", {
  thumbnail: makeCover(editionId("p"), "gouache", { source: "preferred" }),
  review: { ...base, state: "awaiting", requested: true, priority: 120, reasons: ["Review requested"] },
});
const street = makeConcept("street-book", {
  review: { ...base, state: "attention", open_flags: 2, priority: 300, reasons: ["Flagged by feedback on Rain Book"] },
});
const shelved = makeConcept("shelved-book", { stage: "book" });
const legacy = makeConcept("legacy-book", { reviewable: false, has_proof: false, thumbnail: null, review: { ...base, state: "none" } });

it("shows each concept by the cover the server chose, so a preferred cover replaces the default", async () => {
  stubStudioApi({ concepts: [rain, puddle] });
  renderWithProviders(<ConceptList mode="concepts" />);
  const rows = await screen.findAllByTestId(selectors.concepts.row);
  const srcOf = (title: string) => rows.find((row) => within(row).queryByText(title))?.querySelector("img")?.getAttribute("src");
  expect(srcOf(rain.title)).toContain(`/proofs/${editionId("r")}/asset/covers/second-front.png`);
  expect(srcOf(puddle.title)).toContain(`/proofs/${editionId("p")}/asset/covers/gouache-front.png`);
});

it("groups concepts by where they stand and keeps earlier work folded away", async () => {
  stubStudioApi({ concepts: [rain, shelved, legacy] });
  renderWithProviders(<ConceptList mode="concepts" />);
  expect(await screen.findByRole("region", { name: "concepts.groupInProof" })).toHaveTextContent("Rain Book");
  expect(screen.getByRole("region", { name: "concepts.groupOnShelf" })).toHaveTextContent("Shelved Book");
  const earlier = screen.getByText(strings.concepts.groupEarlier).closest("details");
  expect(earlier).not.toHaveAttribute("open");
  expect(earlier).toHaveTextContent("Legacy Book");
});

it("lists only what is waiting in review mode, most urgent first, with the reason", async () => {
  stubStudioApi({ concepts: [rain, puddle, street, shelved] });
  renderWithProviders(<ConceptList mode="review" />);
  const rows = await screen.findAllByTestId(selectors.concepts.row);
  expect(rows.map((row) => row.getAttribute("href"))).toEqual(["/review/street-book", "/review/puddle-book"]);
  expect(rows[0]).toHaveTextContent("Flagged by feedback on Rain Book");
});

it("says so when the review queue is empty", async () => {
  stubStudioApi({ concepts: [rain] });
  renderWithProviders(<ConceptList mode="review" />);
  expect(await screen.findByText(strings.concepts.reviewEmptyTitle)).toBeInTheDocument();
});

it("filters by search and marks the selected concept", async () => {
  stubStudioApi({ concepts: [rain, puddle] });
  const user = userEvent.setup();
  renderWithProviders(<ConceptList mode="concepts" selectedKey="rain-book" />);
  expect(await screen.findByRole("link", { current: "page" })).toHaveTextContent("Rain Book");
  await user.type(screen.getByRole("searchbox"), puddle.key.slice(0, 6));
  expect(screen.queryByText(rain.title)).not.toBeInTheDocument();
  expect(screen.getByText(puddle.title)).toBeInTheDocument();
});

it("offers a retry when the list cannot load", async () => {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))));
  renderWithProviders(<ConceptList mode="concepts" />);
  expect(await screen.findByRole("alert")).toHaveTextContent("concepts.loadError");
  expect(screen.getByRole("button", { name: "studio.retry" })).toBeInTheDocument();
});
