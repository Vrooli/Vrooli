import { fireEvent, screen, waitFor, cleanup } from "@testing-library/react";
import { vi, expect, it, beforeEach, afterEach } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { Listing } from "./Listing";
import draft from "../../../api/internal/listing/drafts/nutrition-planner.json";
const api = vi.hoisted(() => vi.fn());
vi.mock("./shops", () => ({
  request: api,
  readShops: async () => ({
    shops: [
      {
        id: "ios",
        name: "App Store",
        accepts: ["ios"],
        limits: { short: 30 },
        questions: {
          sharing: "Who receives it?",
          location: "Does it use location?",
        },
      },
      {
        id: "win",
        name: "Windows",
        accepts: ["windows"],
        reviewer: "Microsoft",
        limits: { short: 35 },
      },
      { id: "website", name: "Your website", accepts: ["linux"] },
    ],
  }),
}));
const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
beforeEach(() => {
  api
    .mockReset()
    .mockResolvedValueOnce({
      artwork: {},
      capture: { version: "1.2", changed: 2, digest: "d" },
      listing: {
        ...draft,
        app: "nutrition-planner",
        brand: "",
        help: "",
        terms: "",
        privacy: "",
        leaving: "",
        revision: 0,
        price: { monthly_cents: 800, trial_days: 0, tax: true },
      },
    })
    .mockResolvedValue({
      ...draft,
      revision: 1,
      price: { monthly_cents: 800 },
    });
});
afterEach(cleanup);
it("keeps the picture order, captions by language and hidden pictures separate", async () => {
  const { container } = renderWithProviders(
    <Listing app="nutrition-planner" onBack={() => {}} />,
  );
  await screen.findByText("Pictures");
  expect(screen.getByText(/2 pictures changed in 1.2/)).toBeVisible();
  const count = () => container.querySelectorAll(".posters figure").length;
  expect(count()).toBe(6);
  click("Move picture 1 later");
  expect(screen.getByLabelText("Words on picture 2")).toHaveValue(
    draft.pictures[0]?.captions.en,
  );
  click("Leave picture 1 out");
  expect(count()).toBe(5);
  click("1 left out");
  expect(count()).toBe(6);
  fireEvent.change(screen.getByLabelText("Words on picture 1"), {
    target: { value: "Dinner, sorted" },
  });
  expect(container.querySelector(".pvf")).toHaveTextContent("Dinner, sorted");
  click("Deutsch");
  expect(container.querySelector(".posters")).not.toHaveTextContent(
    "Dinner, sorted",
  );
  click("Night");
  expect(container.querySelectorAll(".posters .poster.night")).toHaveLength(6);
  click("Windows");
  expect(count()).toBe(4);
  click("App Store");
  click("In a search");
  expect(container.querySelectorAll(".shelfp .poster")).toHaveLength(3);
  click("Save draft");
  await waitFor(() =>
    expect(api).toHaveBeenCalledWith(
      "shops/listing",
      expect.objectContaining({ look: "night" }),
      "PUT",
    ),
  );
});
it("previews shorter words, counts bytes and keeps price changes unpublished", async () => {
  const { container } = renderWithProviders(
    <Listing app="nutrition-planner" onBack={() => {}} />,
  );
  await screen.findByText("Words");
  click("Words");
  fireEvent.change(screen.getByLabelText("One line"), {
    target: { value: "Plans every meal around your real week" },
  });
  expect(screen.getByLabelText(/App Store allows/)).toHaveValue(
    "Plans every meal around your",
  );
  fireEvent.change(screen.getByLabelText(/search for/), {
    target: { value: "é".repeat(45) },
  });
  expect(screen.getByText(/10 bytes left/)).toBeVisible();
  click("Price");
  click("More");
  expect(screen.getByText("$9")).toBeVisible();
  expect(container.querySelector(".keep")).toHaveTextContent("$7.65");
  expect(container.querySelector(".keep")).toHaveTextContent("$8.06");
  click("Everyone");
  click("Leave it");
  expect(screen.getByText("$8")).toBeVisible();
  expect(api).toHaveBeenCalledTimes(1);
});
it("preserves local edits when a revision conflict arrives", async () => {
  renderWithProviders(<Listing app="nutrition-planner" onBack={() => {}} />);
  await screen.findByText("Words");
  click("Words");
  fireEvent.change(screen.getByLabelText("Name"), {
    target: { value: "Dinner" },
  });
  api.mockRejectedValueOnce(new Error("Conflict"));
  click("Save draft");
  expect(await screen.findByRole("alert")).toHaveTextContent("Conflict");
  expect(screen.getByLabelText("Name")).toHaveValue("Dinner");
});
it("keeps an uploaded picture tied to its version and discards local edits on request", async () => {
  renderWithProviders(<Listing app="nutrition-planner" onBack={vi.fn()} />);
  const upload = await screen.findByLabelText(/Use my own/);
  fireEvent.change(upload, {
    target: { files: [new File(["png"], "screen.png", { type: "image/png" })] },
  });
  fireEvent.change(await screen.findByLabelText("Version"), {
    target: { value: "1.3" },
  });
  click("Move picture 2 earlier");
  click("Words");
  fireEvent.change(screen.getByLabelText("One line"), {
    target: { value: "A long line with more than thirty letters" },
  });
  fireEvent.change(screen.getByLabelText(/App Store allows/), {
    target: { value: "Shorter" },
  });
  fireEvent.change(screen.getByLabelText("The longer story"), {
    target: { value: "Longer" },
  });
  fireEvent.change(screen.getByLabelText("Which shelf"), {
    target: { value: "Tools" },
  });
  click("Icon");
  fireEvent.change(screen.getByLabelText("Brand Manager reference"), {
    target: { value: "new-brand" },
  });
  click("Answers");
  fireEvent.change(screen.getByLabelText("Help"), {
    target: { value: "https://example.invalid" },
  });
  click("Price");
  click("Less");
  fireEvent.click(screen.getByLabelText(/sales tax/));
  click("Pictures");
  expect(screen.getByLabelText("Version")).toHaveValue("1.3");
  click("Discard edits");
  expect(screen.queryByLabelText("Version")).toBeNull();
  click("Words");
  expect(screen.getByLabelText("Which shelf")).toHaveValue(draft.category);
  expect(api).toHaveBeenCalledTimes(1);
});
it("requires an app, rejects non-images and warns before losing local edits", async () => {
  const empty = renderWithProviders(<Listing app="" onBack={vi.fn()} />);
  expect(screen.getByText("Choose an app on the street.")).toBeVisible();
  expect(api).not.toHaveBeenCalled();
  empty.unmount();
  renderWithProviders(<Listing app="nutrition-planner" onBack={vi.fn()} />);
  fireEvent.change(await screen.findByLabelText(/Use my own/), {
    target: {
      files: [new File(["text"], "notes.txt", { type: "text/plain" })],
    },
  });
  await screen.findByText(/Choose a PNG/);
  click("Words");
  fireEvent.change(screen.getByLabelText("Name"), {
    target: { value: "Changed" },
  });
  expect(
    window.dispatchEvent(new Event("beforeunload", { cancelable: true })),
  ).toBe(false);
  click("Discard edits");
  expect(
    window.dispatchEvent(new Event("beforeunload", { cancelable: true })),
  ).toBe(true);
});

it("uses each shop’s character limit and resets one translation independently", async () => {
  renderWithProviders(<Listing app="nutrition-planner" onBack={() => {}} />);
  await screen.findByText("Words");
  click("Words");
  const change = (label: RegExp, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  change(/^One line$/, "🍱".repeat(30));
  expect(screen.getByText("30 characters. Fits everywhere")).toBeVisible();
  change(/^One line$/, "🍱".repeat(40));
  expect(screen.getByLabelText(/Windows allows/)).toHaveValue("🍱".repeat(35));
  change(/App Store allows/, "🍎".repeat(31));
  expect(screen.getByLabelText(/App Store allows/)).toHaveValue(
    "🍎".repeat(30),
  );
  click("Español");
  change(/^One line$/, "Una cena para toda la familia esta noche");
  change(/App Store allows/, "Cena");
  click("Use suggested line for App Store");
  expect(screen.getByLabelText(/App Store allows/)).toHaveValue(
    "Una cena para toda la familia",
  );
  click("English");
  expect(screen.getByLabelText(/App Store allows/)).toHaveValue(
    "🍎".repeat(30),
  );
});

it("keeps private network observations separate from confirmed answers", async () => {
  api
    .mockReset()
    .mockResolvedValueOnce({
      artwork: {},
      listing: {
        ...draft,
        app: "nutrition-planner",
        facts: {},
        revision: 1,
        price: { monthly_cents: 400 },
      },
      contacts: [
        {
          shop: "website",
          platform: "linux",
          version: "2",
          checked: "2026-12-26T00:00:00Z",
          digest: "abc",
          destinations_incomplete: true,
          app_hosts: ["sync.example.org"],
          other_hosts: ["checkout.example.org"],
        },
      ],
    })
    .mockResolvedValue({ ...draft, revision: 2 });
  renderWithProviders(<Listing app="nutrition-planner" onBack={vi.fn()} />);
  await screen.findByText("Answers");
  click("Answers");
  fireEvent.click(screen.getByText("Addresses seen during the walk"));
  expect(screen.getByText(/Some addresses couldn’t be verified/)).toBeVisible();
  expect(screen.getByText("sync.example.org")).toBeVisible();
  expect(screen.getByText("checkout.example.org")).toBeVisible();
  const input = screen.getByLabelText("Who receives it?");
  expect(input).toHaveValue("");
  fireEvent.change(input, { target: { value: "Our hosting provider" } });
  click("Save draft");
  await waitFor(() =>
    expect(api).toHaveBeenCalledWith(
      "shops/listing",
      expect.objectContaining({
        facts: {
          sharing: { source: "operator", value: "Our hosting provider" },
        },
      }),
      "PUT",
    ),
  );
  expect(JSON.stringify(api.mock.calls[1])).not.toContain("example.org");
});

it("restores the saved audience and clears a price-only edit without dropping trial edits", async () => {
  renderWithProviders(<Listing app="nutrition-planner" onBack={vi.fn()} />);
  await screen.findByText("Price");
  click("Price");
  click("More");
  click("Everyone");
  click("Leave it");
  expect(screen.queryByText("Save draft")).toBeNull();
  click("14 days");
  click("Less");
  click("Leave it");
  expect(screen.getByText("14 days")).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText("Save draft")).toBeEnabled();
  click("No");
  expect(screen.queryByText("Save draft")).toBeNull();
});

it("copies only answered declarations with the store’s wording", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  const descriptor = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", {
    value: { writeText },
    configurable: true,
  });
  try {
    renderWithProviders(
      <Listing app="nutrition-planner" part="answers" onBack={vi.fn()} />,
    );
    const copy = await screen.findByRole("button", {
      name: "Copy answered questions for App Store",
    });
    expect(copy).toBeDisabled();
    fireEvent.change(screen.getByLabelText("Who receives it?"), {
      target: { value: "Our host" },
    });
    expect(copy).toHaveTextContent("Copy answered");
    fireEvent.click(copy);
    await screen.findByText("Copied answers");
    expect(writeText).toHaveBeenCalledWith("Who receives it?\nOur host");
  } finally {
    if (descriptor) Object.defineProperty(navigator, "clipboard", descriptor);
    else Reflect.deleteProperty(navigator, "clipboard");
  }
});

it("keeps a rejected desktop source separate from web previews and rechecks it", async () => {
  api
    .mockReset()
    .mockResolvedValueOnce({
      listing: { ...draft, app: "nutrition-planner" },
      artwork: { icon: "web.png", desktop: "invalid" },
    })
    .mockResolvedValueOnce({
      artwork: {
        icon: "web.png",
        desktop: "dedicated",
        desktop_icon: "desktop.png",
      },
    });
  const { container } = renderWithProviders(
    <Listing app="nutrition-planner" part="icon" onBack={() => {}} />,
  );
  expect(await screen.findByText("The desktop icon won’t build")).toBeVisible();
  expect(container.querySelectorAll(".rejected-icon")).toHaveLength(3);
  click("Check again");
  await waitFor(() =>
    expect(container.querySelectorAll(".rejected-icon")).toHaveLength(0),
  );
  expect(
    container.querySelectorAll('.cuts img[src="desktop.png"]'),
  ).toHaveLength(3);
  expect(container.querySelectorAll('.cuts img[src="web.png"]')).toHaveLength(
    4,
  );
});
