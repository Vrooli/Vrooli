import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import {
  editionId,
  makeConcept,
  makeConceptDetail,
  makeFinding,
  makeVersion,
  stubStudioApi,
  stubViewport,
  type StudioCall,
} from "../../test-utils/studioFixtures";
import { ConceptDetail } from "./ConceptDetail";

// Most of these are about the panel beside the book; the phone tests ask for the narrow layout themselves.
beforeEach(() => { stubViewport({ wide: true }); });
afterEach(() => { vi.unstubAllGlobals(); });

const edition = editionId("a");
const older = editionId("b");
const summary = makeConcept("rain-book", { featured_edition_id: edition, edition_ids: [edition, older], version_count: 2 });
const detail = makeConceptDetail(summary, {
  versions: [makeVersion(edition), makeVersion(older, { version: "0.1.0-generated-proof", is_featured: false, is_latest: false })],
});
const bodyOf = (calls: StudioCall[], path: string) => calls.find((call) => call.path === path)?.body;

it("shows the second cover as the default and saves a preferred cover in one press", async () => {
  const calls = stubStudioApi({
    concepts: [summary],
    details: { "rain-book": detail },
    onWrite: (call) => (call.path.endsWith("/preferred-cover")
      ? { ...detail, preferred_cover: { style_id: "third-style", cover_slug: "third", edition_id: edition, chosen_at: "2026-12-17T00:00:00Z" } }
      : {}),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="concepts" />);

  const covers = await screen.findAllByTestId(selectors.concepts.cover);
  expect(covers).toHaveLength(3);
  expect(covers.map((cover) => cover.getAttribute("data-representative"))).toEqual(["false", "true", "false"]);
  expect(covers.every((cover) => cover.getAttribute("data-preferred") === "false")).toBe(true);

  await user.click(within(covers[2] as HTMLElement).getByTestId(selectors.concepts.coverPrefer));
  expect(bodyOf(calls, "/concepts/rain-book/preferred-cover")).toEqual({ edition_id: edition, cover_slug: "third" });
  await waitFor(() => { expect(screen.getAllByTestId(selectors.concepts.cover)[2]).toHaveAttribute("data-preferred", "true"); });
  expect(screen.getAllByTestId(selectors.concepts.cover)[2]).toHaveAttribute("data-representative", "true");
});

it("reads the whole book in order: every cover direction from the represented one, then each spread", async () => {
  stubStudioApi({ concepts: [summary], details: { "rain-book": detail } });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="concepts" />);
  const reader = await screen.findByTestId(selectors.concepts.reader);
  const leaf = () => within(reader).getByRole("img", { name: /concepts\.readerLeafAlt/ });
  expect(leaf().getAttribute("src")).toContain("covers/second-front.png");
  await user.click(within(reader).getByRole("button", { name: "concepts.readerNext" }));
  expect(leaf().getAttribute("src")).toContain("covers/third-front.png");
  await user.click(within(reader).getByRole("button", { name: "concepts.readerNext" }));
  expect(leaf().getAttribute("src")).toContain("spreads/spread-01.png");
  expect(within(reader).getByRole("button", { name: "concepts.readerPrevious" })).toBeEnabled();
});

it("sends a typed note with a verdict as one message and reports the books it flagged", async () => {
  const created = makeFinding("f".repeat(32), edition, { auto_flags_created: 2 });
  const calls = stubStudioApi({
    concepts: [summary],
    details: { "rain-book": detail },
    onWrite: (call) => (call.path === "/quality/findings" ? created : {}),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);

  const composer = await screen.findByTestId(selectors.feedback.composer);
  expect(within(composer).getByTestId(selectors.feedback.send)).toBeDisabled();
  await user.type(within(composer).getByTestId(selectors.feedback.text), "Title is too small.");
  await user.selectOptions(within(composer).getByTestId(selectors.feedback.verdict), "reject");
  expect(within(composer).getByTestId(selectors.feedback.status)).toHaveTextContent(strings.feedback.willSpread);
  await user.selectOptions(within(composer).getByTestId(selectors.feedback.verdict), "revise");
  expect(within(composer).getByTestId(selectors.feedback.status)).toHaveTextContent("Needs changes.");
  await user.click(within(composer).getByTestId(selectors.feedback.send));

  await waitFor(() => { expect(bodyOf(calls, "/quality/findings")).toBeDefined(); });
  expect(bodyOf(calls, "/quality/findings")).toEqual({ edition_id: edition, statement: "Title is too small.", decision: "revise" });
  await waitFor(() => { expect(within(composer).getByTestId(selectors.feedback.status)).toHaveTextContent(strings.feedback.sentWithFlags); });
  expect(within(composer).getByTestId(selectors.feedback.text)).toHaveValue("");
});

it("rests each rating slider on the earlier version's score, marks an AI's, and sends only what is moved", async () => {
  const scored = makeConceptDetail(summary, {
    versions: [
      makeVersion(edition),
      makeVersion(older, {
        version: "0.1.0-generated-proof", is_featured: false, is_latest: false,
        ratings: { overall: { value: 3, assessor: "operator" }, illustration: { value: 7, assessor: "ai" } },
      }),
    ],
  });
  const calls = stubStudioApi({
    concepts: [summary], details: { "rain-book": scored },
    onWrite: (call) => (call.path === "/quality/findings" ? makeFinding("c".repeat(32), edition, { statement: "", decision: null }) : {}),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);

  const composer = await screen.findByTestId(selectors.feedback.composer);
  await user.click(within(composer).getByTestId(selectors.feedback.ratingsToggle));
  const panel = within(composer).getByTestId(selectors.feedback.ratingsPanel);
  const slider = (aspect: string) => within(within(panel).getByTestId(selectors.feedback.ratingSlider({ aspect }))).getByRole("slider");
  expect(slider("overall")).toHaveValue("3");
  expect(slider("illustration")).toHaveValue("7");
  const mine = within(panel).getByTestId(selectors.feedback.ratingReference({ aspect: "overall" }));
  const critic = within(panel).getByTestId(selectors.feedback.ratingReference({ aspect: "illustration" }));
  expect(mine).toHaveTextContent(strings.feedback.ratingReference);
  expect(mine).not.toHaveTextContent(strings.feedback.assessedByAi);
  expect(critic).toHaveTextContent(strings.feedback.assessedByAi);
  expect(within(panel).queryByTestId(selectors.feedback.ratingReference({ aspect: "cover" }))).not.toBeInTheDocument();

  fireEvent.change(slider("illustration"), { target: { value: "5" } });
  await user.click(within(composer).getByTestId(selectors.feedback.send));
  await waitFor(() => { expect(bodyOf(calls, "/quality/findings")).toBeDefined(); });
  expect(bodyOf(calls, "/quality/findings")).toEqual({ edition_id: edition, ratings: { illustration: 5 } });
});

it("sends a verdict or a rating with no words at all", async () => {
  const calls = stubStudioApi({
    concepts: [summary], details: { "rain-book": detail },
    onWrite: (call) => (call.path === "/quality/findings" ? makeFinding("c".repeat(32), edition, { statement: "", decision: null }) : {}),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);

  const composer = await screen.findByTestId(selectors.feedback.composer);
  await user.click(within(composer).getByTestId(selectors.feedback.ratingsToggle));
  const panel = within(composer).getByTestId(selectors.feedback.ratingsPanel);
  const slider = (aspect: string) => within(within(panel).getByTestId(selectors.feedback.ratingSlider({ aspect }))).getByRole("slider");
  fireEvent.change(slider("overall"), { target: { value: "8" } });
  fireEvent.change(slider("illustration"), { target: { value: "3" } });
  expect(within(composer).getByTestId(selectors.feedback.ratingsToggle)).toHaveTextContent(strings.feedback.ratingsCount);
  await user.click(within(composer).getByTestId(selectors.feedback.send));

  await waitFor(() => { expect(bodyOf(calls, "/quality/findings")).toBeDefined(); });
  expect(bodyOf(calls, "/quality/findings")).toEqual({ edition_id: edition, ratings: { overall: 8, illustration: 3 } });
});

it("attaches the page on screen as context, and a cover's own mark control turns the reader to it", async () => {
  const calls = stubStudioApi({
    concepts: [summary], details: { "rain-book": detail },
    onWrite: (call) => (call.path === "/quality/findings" ? makeFinding("b".repeat(32), edition) : {}),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);

  const covers = await screen.findAllByTestId(selectors.concepts.cover);
  await user.click(within(covers[0] as HTMLElement).getByTestId(selectors.concepts.coverMark));
  const reader = screen.getByTestId(selectors.concepts.reader);
  await waitFor(() => { expect(within(reader).getByRole("img", { name: /concepts\.readerLeafAlt/ }).getAttribute("src")).toContain("covers/first-front.png"); });
  expect(within(reader).getByTestId(selectors.feedback.markToggle)).toHaveAttribute("aria-pressed", "true");

  await user.click(within(reader).getByTestId(selectors.feedback.attachLeaf));
  const composer = screen.getByTestId(selectors.feedback.composer);
  expect(within(composer).getAllByTestId(selectors.feedback.trayMark)).toHaveLength(1);
  await user.click(within(composer).getByTestId(selectors.feedback.send));

  await waitFor(() => { expect(bodyOf(calls, "/quality/findings")).toBeDefined(); });
  expect(bodyOf(calls, "/quality/findings")).toEqual({
    edition_id: edition,
    marks: [{ type: "cover", cover: "first", asset: "covers/first-front.png" }],
  });
  await waitFor(() => { expect(within(composer).queryByTestId(selectors.feedback.tray)).not.toBeInTheDocument(); });
});

it("uploads an attached file and names it in the message", async () => {
  const stored = { id: "a".repeat(32), edition_id: edition, name: "reference.png", media_type: "image/png", size: 4 };
  const calls = stubStudioApi({
    concepts: [summary], details: { "rain-book": detail },
    onWrite: (call) => (call.path === "/quality/attachments" ? stored : call.path === "/quality/findings" ? makeFinding("9".repeat(32), edition) : {}),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);

  const composer = await screen.findByTestId(selectors.feedback.composer);
  await user.upload(within(composer).getByTestId(selectors.feedback.filePicker), new File(["data"], "reference.png", { type: "image/png" }));
  await waitFor(() => { expect(within(composer).getByTestId(selectors.feedback.send)).toBeEnabled(); });
  await user.click(within(composer).getByTestId(selectors.feedback.send));

  await waitFor(() => { expect(bodyOf(calls, "/quality/findings")).toBeDefined(); });
  expect(bodyOf(calls, "/quality/findings")).toEqual({ edition_id: edition, attachments: [stored.id] });
});

it("keeps the message and shows the server's reason when a send is refused", async () => {
  stubStudioApi({
    concepts: [summary], details: { "rain-book": detail },
    onWrite: () => new Response("Could not create finding: statement is too long", { status: 422, headers: { "Content-Type": "text/plain; charset=utf-8" } }),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);
  const composer = await screen.findByTestId(selectors.feedback.composer);
  await user.type(within(composer).getByTestId(selectors.feedback.text), "Too much.");
  await user.click(within(composer).getByTestId(selectors.feedback.send));
  await waitFor(() => { expect(within(composer).getByTestId(selectors.feedback.status)).toHaveTextContent("statement is too long"); });
  expect(within(composer).getByTestId(selectors.feedback.status)).toHaveTextContent(strings.feedback.sendError);
  expect(within(composer).getByTestId(selectors.feedback.text)).toHaveValue("Too much.");
});

it("keeps an unsent message when the view is left and opened again", async () => {
  stubStudioApi({ concepts: [summary], details: { "rain-book": detail } });
  const user = userEvent.setup();
  const first = renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);
  await user.type(await screen.findByTestId(selectors.feedback.text), "Half a thought");
  first.unmount();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);
  expect(await screen.findByTestId(selectors.feedback.text)).toHaveValue("Half a thought");
});

it("shows each message with its verdict, ratings and marks, and lets its status change", async () => {
  const finding = makeFinding("e".repeat(32), edition, {
    facets: ["illustration", "cover"],
    ratings: { overall: 4, illustration: 3 },
    marks: [{ id: "m1", type: "spread", spread: 2, page: 7, asset: "spreads/spread-02.png", region: { x: 0.1, y: 0.2, width: 0.3, height: 0.2 }, crop_attachment_id: "c".repeat(32) }],
  });
  const calls = stubStudioApi({
    concepts: [summary], details: { "rain-book": detail }, findings: [finding],
    onWrite: () => ({ ...finding, status: "fixed" }),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="concepts" />);
  const entry = await screen.findByTestId(selectors.feedback.finding);
  expect(entry).toHaveTextContent("Text sits outside the picture.");
  expect(entry).toHaveTextContent("Revise");
  expect(entry).toHaveTextContent("feedback.filedUnder");
  expect(within(screen.getByTestId(selectors.feedback.facets)).getAllByRole("listitem")).toHaveLength(3);

  // The picture of the marked spot is the way back to the page it was made on.
  await user.click(within(entry).getByRole("button", { name: /feedback\.markBoxOn/ }));
  const reader = screen.getByTestId(selectors.concepts.reader);
  await waitFor(() => { expect(within(reader).getByRole("img", { name: /concepts\.readerLeafAlt/ }).getAttribute("src")).toContain("spreads/spread-02.png"); });

  await user.selectOptions(within(entry).getByRole("combobox"), "fixed");
  await waitFor(() => { expect(bodyOf(calls, `/quality/findings/${finding.id}`)).toEqual({ status: "fixed" }); });
});

it("offers the same panel from a docked bar on a phone", async () => {
  stubViewport({ wide: false });
  stubStudioApi({ concepts: [summary], details: { "rain-book": detail }, findings: [makeFinding("e".repeat(32), edition)] });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="review" />);

  const dock = await screen.findByTestId(selectors.feedback.dock);
  expect(screen.queryByTestId(selectors.feedback.composer)).not.toBeInTheDocument();
  await user.click(within(dock).getByTestId(selectors.feedback.dockOpen));
  expect(await screen.findByTestId(selectors.feedback.composer)).toBeInTheDocument();
  expect(screen.getByTestId(selectors.feedback.finding)).toBeInTheDocument();

  // Marking happens on the page, so the sheet steps aside for it.
  await user.click(screen.getByTestId(selectors.feedback.composerMark));
  await waitFor(() => { expect(screen.queryByTestId(selectors.feedback.composer)).not.toBeInTheDocument(); });
  expect(within(dock).getByTestId(selectors.feedback.dockMark)).toHaveAttribute("aria-pressed", "true");
});

it("marks a concept complete at the exact version on screen, after confirming", async () => {
  const calls = stubStudioApi({
    concepts: [summary], details: { "rain-book": detail },
    onWrite: () => ({ ...detail, stage: "book" }),
  });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="concepts" />);
  await user.click(await screen.findByTestId(selectors.concepts.completeButton));
  expect(calls).toHaveLength(0);
  await user.click(await screen.findByTestId(selectors.concepts.completeConfirm));
  await waitFor(() => { expect(bodyOf(calls, "/concepts/rain-book/complete")).toEqual({ edition_id: edition }); });
  expect(await screen.findByRole("link", { name: "concepts.openOnShelf" })).toHaveAttribute("href", "/bookshelf/rain-book");
});

it("opens an earlier version and offers the way back to the current one", async () => {
  stubStudioApi({ concepts: [summary], details: { "rain-book": detail } });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="concepts" />);
  const versions = await screen.findByTestId(selectors.concepts.versions);
  const chips = within(versions).getAllByRole("button");
  expect(chips[0]).toHaveAttribute("aria-current", "true");
  await user.click(chips[1] as HTMLElement);
  expect(await screen.findByText(strings.concepts.olderVersion)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "concepts.showCurrent" }));
  await waitFor(() => { expect(screen.queryByText(strings.concepts.olderVersion)).not.toBeInTheDocument(); });
});

it("falls back to the edition's files when a version has no rendered proof", async () => {
  const legacy = makeConcept("old-book", { featured_edition_id: edition, has_proof: false, thumbnail: null });
  stubStudioApi({ concepts: [legacy], details: { "old-book": makeConceptDetail(legacy, { versions: [makeVersion(edition, { has_proof: false, thumbnail: null })] }) } });
  renderWithProviders(<ConceptDetail conceptKey="old-book" origin="concepts" />);
  const reader = await screen.findByTestId(selectors.concepts.reader);
  expect(reader).toHaveTextContent("concepts.readerFilesOnly");
  expect(within(reader).getByRole("link", { name: "concepts.openWholeBook" }).getAttribute("href")).toContain(`/editions/${edition}/proof/whole-book`);
  expect(screen.queryByTestId(selectors.concepts.covers)).not.toBeInTheDocument();
  expect(screen.getByTestId(selectors.feedback.composer)).toBeInTheDocument();
});

it("never prints a missing value as text", async () => {
  stubStudioApi({ concepts: [summary], details: { "rain-book": detail }, findings: [makeFinding("d".repeat(32), edition, { rating: null, decision: null })] });
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="concepts" />);
  const view = await screen.findByTestId(selectors.concepts.detail);
  await screen.findByTestId(selectors.feedback.finding);
  expect(view.textContent).not.toMatch(/undefined|NaN|\bnull\b/);
});

it("compares bound covers within one interior and opens the chosen PDF independently of preference", async () => {
  const pdf = { has_proof: false, pdf_only: true, cover_group: "spring" };
  const pair = { ...detail, versions: [
    makeVersion(edition, { ...pdf, cover_slug: "perch" }),
    makeVersion(older, { ...pdf, cover_slug: "close", is_featured: false }),
    makeVersion(editionId("d"), { ...pdf, cover_slug: "close", cover_group: "winter", is_featured: false }),
  ] };
  const calls = stubStudioApi({ concepts: [summary], details: { "rain-book": pair }, onWrite: () => pair });
  const user = userEvent.setup();
  renderWithProviders(<ConceptDetail conceptKey="rain-book" origin="concepts" />);
  const covers = await screen.findAllByTestId(selectors.concepts.cover);
  expect(covers).toHaveLength(2);
  const sibling = within(covers[1] as HTMLElement);
  expect(covers[1]?.querySelector("img")?.src).toContain(older);
  await user.click(sibling.getByTestId(selectors.concepts.coverPrefer));
  expect(bodyOf(calls, "/concepts/rain-book/preferred-cover")).toEqual({ edition_id: older, cover_slug: "close" });
  await user.click(sibling.getByRole("button", { name: /close/i }));
  await waitFor(() => expect(screen.getByRole("link", { name: strings.concepts.openWholeBook }).getAttribute("href")).toContain(older));
});
