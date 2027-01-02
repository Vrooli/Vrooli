import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { selectors } from "../../consts/selectors";
import { renderWithProviders } from "../../test-utils";
import { makeBook, makeBookDetail, stubStudioApi, type StudioCall } from "../../test-utils/studioFixtures";
import { BookDetail } from "./BookDetail";

afterEach(() => { vi.unstubAllGlobals(); });

const summary = makeBook("alpha-book");
const detail = makeBookDetail(summary);
const bodyOf = (calls: StudioCall[], path: string, method = "POST") => calls.find((call) => call.path === path && call.method === method)?.body;

it("shows where the book stands and moves it through its lifecycle", async () => {
  const calls = stubStudioApi({ concepts: [], books: [summary], onWrite: () => ({ ...detail, lifecycle: "archived" }) });
  const user = userEvent.setup();
  renderWithProviders(<BookDetail bookKey="alpha-book" />);
  expect(await screen.findByTestId(selectors.book.lifecycle({ id: "ready" }))).toHaveAttribute("aria-selected", "true");
  expect(screen.queryByTestId(selectors.book.lifecycle({ id: "withdrawn" }))).not.toBeInTheDocument();
  await user.click(screen.getByTestId(selectors.book.lifecycle({ id: "archived" })));
  await waitFor(() => { expect(bodyOf(calls, "/books/alpha-book", "PATCH")).toEqual({ lifecycle: "archived" }); });
  await waitFor(() => { expect(screen.getByTestId(selectors.book.lifecycle({ id: "archived" }))).toHaveAttribute("aria-selected", "true"); });
});

it("adds a publish link for a channel", async () => {
  const listing = { id: "1".repeat(32), channel: "kdp", label: "", url: "https://example.com/book", published_at: null, added_at: "2026-12-17T00:00:00Z" };
  const calls = stubStudioApi({ concepts: [], books: [summary], onWrite: () => ({ ...detail, listings: [listing], listing_count: 1 }) });
  const user = userEvent.setup();
  renderWithProviders(<BookDetail bookKey="alpha-book" />);
  const form = await screen.findByRole("form", { name: "book.listingFormLabel" });
  await user.type(within(form).getByRole("textbox", { name: "book.urlLabel" }), "https://example.com/book");
  await user.click(within(form).getByRole("button", { name: "book.addListing" }));
  await waitFor(() => { expect(bodyOf(calls, "/books/alpha-book/listings")).toEqual({ channel: "kdp", url: "https://example.com/book" }); });
  expect(await within(screen.getByTestId(selectors.book.listings)).findByRole("link", { name: "Amazon KDP" })).toHaveAttribute("href", "https://example.com/book");
});

it("records a sale and says the figures were entered by hand", async () => {
  const recorded = makeBookDetail(summary, {
    metrics: { units: 3, revenue: { amount: 29.97, currency: "USD" }, royalties: { amount: 0, currency: null }, reviews: 0, last_event_at: "2026-12-17T00:00:00Z", evidence: "recorded" },
    events: [{ id: "2".repeat(32), kind: "sale", at: "2026-12-17T00:00:00Z", channel: "kdp", quantity: 3, amount: 29.97, currency: "USD", note: "", evidence: null }],
  });
  const calls = stubStudioApi({ concepts: [], books: [summary], onWrite: () => recorded });
  const user = userEvent.setup();
  renderWithProviders(<BookDetail bookKey="alpha-book" />);
  const analytics = await screen.findByTestId(selectors.book.analytics);
  expect(analytics).toHaveTextContent("book.evidenceNone");
  const form = within(analytics).getByRole("form", { name: "book.eventFormLabel" });
  await user.type(within(form).getByRole("spinbutton", { name: "book.quantityLabel" }), "3");
  await user.type(within(form).getByRole("spinbutton", { name: "book.amountLabel" }), "29.97");
  await user.click(within(form).getByRole("button", { name: "book.recordEvent" }));
  await waitFor(() => { expect(bodyOf(calls, "/books/alpha-book/events")).toEqual({ kind: "sale", channel: "kdp", quantity: 3, amount: 29.97, currency: "USD" }); });
  await waitFor(() => { expect(analytics).toHaveTextContent("book.evidenceRecorded"); });
  expect(within(analytics).getByTestId(selectors.book.events)).toHaveTextContent("Sale");
});

it("offers only the analytics sources that exist, and names the ones that do not yet", async () => {
  stubStudioApi({ concepts: [], books: [summary] });
  renderWithProviders(<BookDetail bookKey="alpha-book" />);
  const form = await screen.findByRole("form", { name: "book.sourceFormLabel" });
  const kinds = within(form).getByRole("combobox", { name: "book.sourceKindLabel" });
  expect(within(kinds).getAllByRole("option").map((option) => option.textContent)).toEqual(["Entered by hand"]);
  expect(form).toHaveTextContent("book.sourcesPlanned");
});

it("shows a retry when the book cannot load", async () => {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))));
  renderWithProviders(<BookDetail bookKey="missing" />);
  expect(await screen.findByRole("alert")).toHaveTextContent("book.loadError");
});

it("asks for a listing before a book can be marked published, without calling the server", async () => {
  const calls = stubStudioApi({ concepts: [], books: [summary] });
  const user = userEvent.setup();
  renderWithProviders(<BookDetail bookKey="alpha-book" />);
  await user.click(await screen.findByTestId(selectors.book.lifecycle({ id: "published" })));
  expect(await screen.findByRole("alert")).toHaveTextContent("book.listingsHint");
  expect(calls).toHaveLength(0);
});

it("shows each currency when recorded sales mix currencies, instead of one false total", async () => {
  const mixed = makeBookDetail(summary, {
    metrics: {
      units: 2, revenue: { amount: null, currency: null, by_currency: { USD: 9.99, EUR: 8.5 } },
      royalties: { amount: 0, currency: null }, reviews: 0, last_event_at: "2026-12-17T00:00:00Z", evidence: "recorded",
    },
  });
  stubStudioApi({ concepts: [], books: [summary], bookDetails: { "alpha-book": mixed } });
  renderWithProviders(<BookDetail bookKey="alpha-book" />);
  const analytics = await screen.findByTestId(selectors.book.analytics);
  expect(analytics).toHaveTextContent("$9.99");
  expect(analytics).toHaveTextContent("€8.50");
  expect(analytics.textContent).not.toMatch(/undefined|NaN|\bnull\b/);
});
