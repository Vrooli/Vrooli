import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { makeBook, makeConcept, stubStudioApi } from "../../test-utils/studioFixtures";
import { Bookshelf } from "./Bookshelf";

beforeEach(() => { window.localStorage.clear(); });
afterEach(() => { vi.unstubAllGlobals(); });

const published = makeBook("alpha-book", { lifecycle: "published", book_type: "novel" });
const ready = makeBook("beta-book", { lifecycle: "ready", book_type: "picture-book" });
const inProof = makeConcept("gamma-book", { book_type: "novel" });

const groupLabels = () => screen.getAllByTestId(selectors.shelf.group).map((label) => label.textContent);
const bookKeys = () => screen.getAllByTestId(selectors.shelf.book).map((book) => book.getAttribute("data-key"));
const positionOf = (key: string) => screen.getAllByTestId(selectors.shelf.book).find((book) => book.getAttribute("data-key") === key)?.style.transform;

it("stands finished books on the shelf by status, with concepts still in proof as their own group", async () => {
  stubStudioApi({ concepts: [inProof], books: [published, ready] });
  renderWithProviders(<Bookshelf />);
  await waitFor(() => { expect(screen.getAllByTestId(selectors.shelf.book)).toHaveLength(3); });
  expect(groupLabels()).toEqual(["Published1", "Ready to publish1", "shelf.groupInProof1"]);
  expect(bookKeys().sort()).toEqual(["alpha-book", "beta-book", "gamma-book"]);
  const proof = screen.getAllByTestId(selectors.shelf.book).find((book) => book.getAttribute("data-kind") === "proof");
  expect(proof).toHaveAttribute("href", "/concepts/gamma-book");
  expect(screen.getAllByTestId(selectors.shelf.book).find((book) => book.getAttribute("data-key") === "alpha-book")).toHaveAttribute("href", "/bookshelf/alpha-book");
});

it("regroups every book when the arrangement changes, and remembers the choice", async () => {
  stubStudioApi({ concepts: [inProof], books: [published, ready] });
  const user = userEvent.setup();
  renderWithProviders(<Bookshelf />);
  await waitFor(() => { expect(screen.getAllByTestId(selectors.shelf.book)).toHaveLength(3); });
  const before = positionOf("beta-book");
  await user.click(screen.getByTestId(selectors.shelf.grouping({ id: "type" })));
  await waitFor(() => { expect(groupLabels()).toEqual(["Novel2", "Picture book1"]); });
  expect(positionOf("beta-book")).not.toBe(before);
  expect(window.localStorage.getItem("book-studio.shelf.grouping")).toBe("type");
});

it("hides concepts in proof on request", async () => {
  stubStudioApi({ concepts: [inProof], books: [published] });
  const user = userEvent.setup();
  renderWithProviders(<Bookshelf />);
  await waitFor(() => { expect(screen.getAllByTestId(selectors.shelf.book)).toHaveLength(2); });
  await user.click(screen.getByRole("switch", { name: "shelf.includeProofs" }));
  await waitFor(() => { expect(bookKeys()).toEqual(["alpha-book"]); });
});

it("explains an empty shelf and points to concepts", async () => {
  stubStudioApi({ concepts: [], books: [] });
  renderWithProviders(<Bookshelf />);
  const empty = await screen.findByText(strings.shelf.emptyTitle);
  expect(within(empty.closest("div") as HTMLElement).getByRole("link", { name: "shelf.emptyAction" })).toHaveAttribute("href", "/concepts");
});
