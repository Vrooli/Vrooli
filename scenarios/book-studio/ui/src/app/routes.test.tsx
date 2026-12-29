/**
 * Routing smoke — for each canonical path the matching page selector is in the
 * document. Page-internal behaviour is exercised in per-feature tests; this
 * file's job is to assert the router config. Add one case per route you add.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, within } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { makeBook, makeConcept, stubStudioApi } from "../test-utils/studioFixtures";
import { selectors } from "../consts/selectors";
import { TestAppRouter } from "./routes";

// The settings route mounts the library notification card, which loads its
// catalogue after render; shell and routing assertions do not depend on it.
vi.mock("@vrooli/react-component-library/AppNotificationSettings/1", () => ({ AppNotificationSettings: () => null }));
vi.mock("../features/review/ReviewWorkspace", () => ({ ReviewWorkspace: () => null }));

const waiting = makeConcept("waiting-book", { review: { ...makeConcept("x").review, state: "awaiting", requested: true, priority: 10 } });
const shelved = makeConcept("shelved-book", { stage: "book" });

function open(path: string) {
  renderWithProviders(<TestAppRouter initialEntries={[path]} />, { withoutRouter: true });
}

describe("AppRouter", () => {
  beforeEach(() => { stubStudioApi({ concepts: [waiting, shelved], books: [makeBook("shelved-book")] }); });
  afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

  it("opens requests in the main pane on phones", async () => {
    open("/request");
    const request = await screen.findByTestId(selectors.studio.sectionTab({ section: "request" }));
    expect(request).toHaveAttribute("aria-current", "page");
    expect(request.closest("[data-phone-pane]")).toHaveAttribute("data-phone-pane", "main");
  });

  it("keeps examples in the library with their original review detail", async () => {
    const example = makeConcept("try-me", { stage: "showcase" });
    const other = makeConcept("field-notes", { stage: "showcase", book_type: "journal" });
    stubStudioApi({ concepts: [waiting, example, other] });
    open("/library");
    expect((await screen.findAllByText(example.title))[0]?.closest("a")).toHaveAttribute("href", "/library/try-me");
    const wall = within(screen.getByTestId(selectors.concepts.wall));
    const group = await wall.findByRole("heading", { name: /Picture book/ });
    expect(group.parentElement).toHaveTextContent(example.title);
    expect(group.parentElement).not.toHaveTextContent(other.title);
    expect(wall.getByRole("heading", { name: /Journal/ }).parentElement).toHaveTextContent(other.title);
    expect(screen.queryByText(waiting.title)).toBeNull();
  });

  it("keeps the cover controls but hides completion on library detail", async () => {
    const example = makeConcept("try-me", { stage: "showcase" });
    stubStudioApi({ concepts: [example] });
    open("/library/try-me");
    expect(await screen.findByRole("heading", { name: example.title })).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.concepts.completeButton)).toBeNull();
  });

  it("opens the review queue from / when a concept is waiting", async () => {
    open("/");
    expect(await screen.findByTestId(selectors.pages.review)).toBeInTheDocument();
  });

  it("opens concepts from / when nothing is waiting", async () => {
    stubStudioApi({ concepts: [shelved] });
    open("/");
    expect(await screen.findByTestId(selectors.pages.concepts)).toBeInTheDocument();
  });

  it("renders the concept wall at /concepts and a concept at /concepts/:key", async () => {
    open("/concepts");
    expect(screen.getByTestId(selectors.pages.concepts)).toBeInTheDocument();
    expect(await screen.findByTestId(selectors.concepts.wall)).toBeInTheDocument();
    cleanup();
    open("/concepts/waiting-book");
    expect(await screen.findByTestId(selectors.concepts.detail)).toBeInTheDocument();
  });

  it("opens the same concept view from the review queue", async () => {
    open("/review/waiting-book");
    expect(screen.getByTestId(selectors.pages.review)).toBeInTheDocument();
    expect(await screen.findByTestId(selectors.concepts.detail)).toBeInTheDocument();
  });

  it("renders the cross-book ledger at /review/ledger", async () => {
    open("/review/ledger");
    expect(await screen.findByTestId(selectors.ledger.surface)).toBeInTheDocument();
  });

  it("renders the shelf at /bookshelf and a book at /bookshelf/:key", async () => {
    open("/bookshelf");
    expect(await screen.findByTestId(selectors.shelf.surface)).toBeInTheDocument();
    cleanup();
    open("/bookshelf/shelved-book");
    expect(await screen.findByTestId(selectors.book.detail)).toBeInTheDocument();
  });

  it("keeps old proof links working by redirecting /proofs to concepts", () => {
    open("/proofs");
    expect(screen.getByTestId(selectors.pages.concepts)).toBeInTheDocument();
  });

  it("renders the revision bench at /revisions", () => {
    open("/revisions");
    expect(screen.getByTestId(selectors.pages.revisions)).toBeInTheDocument();
  });

  // EXAMPLE-DOMAIN:notes START
  it("renders the notes page at /notes", () => {
    open("/notes");
    expect(screen.getByTestId(selectors.pages.notes)).toBeInTheDocument();
  });
  // EXAMPLE-DOMAIN:notes END

  it("renders the settings page at /settings", () => {
    open("/settings");
    expect(screen.getByTestId(selectors.pages.settings)).toBeInTheDocument();
  });
});
