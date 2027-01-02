import { afterEach, expect, it, vi } from "vitest";
import { cleanup, screen, fireEvent, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { StoreSetup } from "./StoreSetup";
import { request, readShops, type Shop } from "./shops";

vi.mock("./shops", async (original) => ({
  ...(await original<typeof import("./shops")>()),
  request: vi.fn(),
  readShops: vi.fn(),
}));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function show(shop = "play", profile = "release", complete = false) {
  const paper = {
    id: "account",
    name: "Developer",
    shops: [shop],
    state: complete ? "ok" : "missing",
    ends: "",
  };
  const office = {
    revision: 5,
    papers: [paper],
    seller: { kind: "me", name: "Owner" },
  };
  const review = {
    dashboard: "App Store Connect",
    url: "https://appstoreconnect.apple.com/apps",
  };
  const target = {
    id: shop,
    name: shop,
    building: "flat",
    reviewer: "",
    accepts: [],
    papers: [],
    checked_on: "",
    fee: "",
    stop: "",
    back: "",
    review_time: "",
    small_start: "",
    state: "none",
    actions: [],
    parts: complete
      ? []
      : [
          {
            field: "name",
            what: "Add name",
            who: "you",
            minutes: 2,
            waits_for: "",
            proof: "",
          },
        ],
    store_setup: { account: paper.id, business: [] },
    store_review: shop === "play" ? review : undefined,
    mac_app_store: shop === "mac" ? review : undefined,
  } satisfies Shop;
  vi.mocked(readShops).mockResolvedValue({ shops: [target] });
  vi.mocked(request).mockImplementation(async (path, body) => {
    if (path === "office")
      return body
        ? { ...office, revision: 6, papers: [{ ...paper, state: "ok" }] }
        : office;
    if (path.startsWith("shops/signer?"))
      return {
        revision: body ? 1 : 0,
        fingerprint: body || complete ? "a".repeat(64) : "",
      };
    throw new Error(path);
  });
  const props = {
    app: "clock",
    name: "Clock",
    profile,
    shop,
    onAgent: vi.fn(),
    onShop: vi.fn(),
    onBuild: vi.fn(),
    onProfile: vi.fn(),
    onWebsite: vi.fn(),
    onListing: vi.fn(),
    back: vi.fn(),
  };
  renderWithProviders(<StoreSetup {...props} />);
  return props;
}

it("lists five destinations and delegates only incomplete requirements", async () => {
  const props = show();
  fireEvent.click(await screen.findByText("Resolve together"));
  expect(props.onAgent).toHaveBeenCalledWith([
    expect.stringContaining("Google Play · Developer account"),
    expect.stringContaining("Signing key"),
    expect.stringContaining("Store listing"),
  ]);
  expect(screen.getAllByRole("option")).toHaveLength(5);
  fireEvent.change(screen.getByLabelText("Store"), {
    target: { value: "mac" },
  });
  expect(props.onShop).toHaveBeenCalledWith("mac");
  fireEvent.click(screen.getByText("Store listing"));
  expect(screen.getByText("Add name")).toBeInTheDocument();
  fireEvent.click(screen.getByText("Edit listing"));
  expect(props.onListing).toHaveBeenCalled();
});

it("records enrollment through the shared Office revision", async () => {
  show();
  fireEvent.click(await screen.findByText("Developer account"));
  fireEvent.change(screen.getByLabelText("Status"), {
    target: { value: "ok" },
  });
  fireEvent.click(screen.getByText("Save paper"));
  await screen.findByText("Resolve together");
  expect(request).toHaveBeenCalledWith(
    "office",
    {
      kind: "paper",
      revision: 5,
      id: "account",
      record: { status: "ok", ends: "" },
    },
    "PUT",
  );
  expect(screen.getByText("2 of 4 ready")).toBeInTheDocument();
});

it("never selects a direct-download signer for a Mac App Store package", async () => {
  show("mac");
  fireEvent.click(await screen.findByText("Signing key"));
  fireEvent.change(screen.getByLabelText("Public fingerprint"), {
    target: { value: Array(32).fill("AA").join(":") },
  });
  fireEvent.click(screen.getByText("Save fingerprint"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "shops/signer?app=clock&profile=release&shop=mas",
      { expected_revision: 0, fingerprint: "a".repeat(64) },
      "PUT",
    ),
  );
  expect(await screen.findByText("Fingerprint recorded")).toBeInTheDocument();
});

it("keeps setup accessible without a profile and offers profile creation when needed", async () => {
  const props = show("play", "");
  fireEvent.click(await screen.findByText("Signing key"));
  fireEvent.click(screen.getByText("Set up a build profile"));
  expect(props.onProfile).toHaveBeenCalled();
  expect(request).not.toHaveBeenCalledWith(expect.stringContaining("signer"));
});

it("links to App Store Connect for manual submission and never posts on review", async () => {
  show("mac", "release", true);
  fireEvent.click(await screen.findByText("Review submission"));
  expect(
    screen.getByRole("link", { name: /App Store Connect/ }),
  ).toHaveAttribute("href", "https://appstoreconnect.apple.com/apps");
  expect(screen.getByText("Record store status")).toBeInTheDocument();
  expect(vi.mocked(request).mock.calls.every((call) => !call[1])).toBe(true);
});

it("routes Linux to the website where downloads are served", async () => {
  const props = show("linux", "release", true);
  fireEvent.click(await screen.findByText("Review website"));
  expect(props.onWebsite).toHaveBeenCalled();
});

it("requests managed Linux signing only after explicit confirmation", async () => {
  show("linux");
  fireEvent.click(await screen.findByText("Signing key"));
  expect(screen.queryByLabelText("Public fingerprint")).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("Publisher email"), {
    target: { value: "publisher@example.com" },
  });
  fireEvent.click(screen.getByText("Set up managed key"));
  expect(vi.mocked(request).mock.calls.every((call) => !call[1])).toBe(true);
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByText("Set up managed key"));
  await screen.findByText("Managed Linux signer");
  expect(request).toHaveBeenCalledWith(
    "shops/signer?app=clock&profile=release&shop=linux",
    {
      name: "Owner",
      email: "publisher@example.com",
      confirm_managed_key: true,
    },
    "PUT",
  );
});
