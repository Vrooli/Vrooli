import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { TestAppRouter } from "../app/routes";
import { selectors } from "../consts/selectors";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { makeBook, makeConcept, stubStudioApi } from "../test-utils/studioFixtures";

vi.mock("../features/review/ReviewWorkspace", () => ({ ReviewWorkspace: () => null }));
afterEach(() => { vi.unstubAllGlobals(); });

const base = makeConcept("x").review;
const waiting = makeConcept("waiting-book", { review: { ...base, state: "awaiting", requested: true, priority: 10 } });
const flagged = makeConcept("flagged-book", { review: { ...base, state: "attention", open_flags: 1, priority: 20 } });
const calm = makeConcept("calm-book");

function open(path: string) {
  return renderWithProviders(<TestAppRouter initialEntries={[path]} />, { withoutRouter: true });
}

it("puts the sections in the sidebar with live counts and switches between them", async () => {
  stubStudioApi({ concepts: [waiting, flagged, calm], books: [makeBook("done-book")] });
  const user = userEvent.setup();
  open("/concepts");
  const concepts = await screen.findByTestId(selectors.studio.sectionTab({ section: "concepts" }));
  await waitFor(() => { expect(concepts).toHaveTextContent("3"); });
  expect(concepts).toHaveAttribute("aria-current", "page");
  expect(screen.getByTestId(selectors.studio.sectionTab({ section: "review" }))).toHaveTextContent("2");
  await waitFor(() => { expect(screen.getByTestId(selectors.studio.sectionTab({ section: "bookshelf" }))).toHaveTextContent("1"); });

  await user.click(screen.getByTestId(selectors.studio.sectionTab({ section: "review" })));
  expect(await screen.findByTestId(selectors.pages.review)).toBeInTheDocument();
  await user.click(screen.getByTestId(selectors.studio.sectionTab({ section: "bookshelf" })));
  expect(await screen.findByTestId(selectors.pages.bookshelf)).toBeInTheDocument();
});

it("shows the list as the phone screen until a concept is chosen, then the concept", async () => {
  stubStudioApi({ concepts: [waiting] });
  const { unmount } = open("/review");
  expect((await screen.findByTestId(selectors.studio.sidebar)).parentElement).toHaveAttribute("data-phone-pane", "list");
  unmount();
  open("/review/waiting-book");
  expect((await screen.findByTestId(selectors.studio.sidebar)).parentElement).toHaveAttribute("data-phone-pane", "main");
});

it("opens the bookshelf itself on a phone, because the shelf is the list", async () => {
  stubStudioApi({ concepts: [], books: [] });
  open("/bookshelf");
  expect((await screen.findByTestId(selectors.studio.sidebar)).parentElement).toHaveAttribute("data-phone-pane", "main");
});

it("offers the same destinations in the phone tab bar, with the review count", async () => {
  stubStudioApi({ concepts: [waiting, flagged] });
  open("/concepts");
  const review = await screen.findByTestId(selectors.studio.phoneTab({ section: "review" }));
  await waitFor(() => { expect(review).toHaveTextContent("2"); });
  expect(screen.getByTestId(selectors.studio.phoneTab({ section: "bookshelf" }))).toBeInTheDocument();
  for (const section of ["library", "request"] as const) {
    expect(screen.getByTestId(selectors.studio.phoneTab({ section }))).toHaveAttribute("href", "/" + section);
  }
  expect(screen.getByTestId(selectors.studio.settingsLink)).toHaveAttribute("href", "/settings");
});

it("has no detectable accessibility violations on the concept wall", async () => {
  stubStudioApi({ concepts: [waiting, calm] });
  const { container } = open("/concepts");
  await screen.findByTestId(selectors.concepts.wall);
  await screen.findAllByTestId(selectors.concepts.row);
  await expectNoA11yViolations(container);
});
