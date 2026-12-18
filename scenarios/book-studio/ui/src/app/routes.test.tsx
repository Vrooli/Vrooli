/**
 * Routing smoke — for each canonical path the matching page selector is in the
 * document. Page-internal behaviour is exercised in per-feature tests; this
 * file's job is to assert the router config. Add one case per route you add.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";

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
