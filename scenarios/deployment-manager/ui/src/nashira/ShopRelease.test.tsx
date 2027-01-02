import {
  act,
  cleanup,
  fireEvent,
  screen,
  waitFor,
} from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { ShopPage } from "./ShopPage";
import { request, type Shop } from "./shops";

vi.mock("./shops", async (original) => ({
  ...(await original<typeof import("./shops")>()),
  request: vi.fn(),
}));
vi.mock("./BusinessScope", () => ({ AppIcon: () => null }));
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.resetAllMocks();
});

const profile = {
  id: "prod",
  scenario: "notes",
  name: "Notes",
  version: 1,
  tiers: [2],
};
const digest = "sha256:" + "b".repeat(64);
const version = "2.0.0";
const shop: Shop = {
  id: "website",
  name: "Website",
  building: "awning",
  state: "ready",
  profile: profile.id,
  version,
  digest,
  approval_id: "approval",
  actions: ["open"],
  parts: [],
  reviewer: "You",
  papers: [],
  accepts: ["linux"],
  checked_on: "2026-12-25",
  fee: "",
  stop: "Pause",
  back: "Restore",
  review_time: "Immediate",
  small_start: "Everyone",
};
const step = {
  what: "Set a support link",
  field: "help",
  who: "you",
  minutes: 2,
  waits_for: "",
  proof: "",
};

function show(
  changes: Partial<Shop>,
  data: {
    refusals?: unknown[] | Error;
    walk?: unknown;
    trial?: unknown;
    report?: unknown;
    operation?: Error;
    receipt?: { state: string; message: string };
  } = {},
) {
  vi.mocked(request).mockImplementation(async (path) => {
    if (path.startsWith("business/people?")) {
      if (data.refusals instanceof Error) throw data.refusals;
      return data.refusals ?? [];
    }
    if (path.startsWith("shopper/walk?"))
      return data.walk ?? { disposition: "unknown" };
    if (path.includes("/packages?")) return data.report;
    if (path.includes("/installer?")) return { state: "none" };
    if (path.includes("/trial?")) {
      if (data.trial instanceof Error) throw data.trial;
      return data.trial;
    }
    if (data.operation) throw data.operation;
    if (data.receipt) return { ...data.receipt, at: "2026-12-25T00:00:00Z" };
    return { message: "Request accepted", at: "2026-12-25T00:00:00Z" };
  });
  const navigation = {
    back: vi.fn(),
    office: vi.fn(),
    listing: vi.fn(),
    prepare: vi.fn(),
    versions: vi.fn(),
    storePage: vi.fn(),
  };
  renderWithProviders(
    <ShopPage
      {...navigation}
      profile={profile}
      name="Notes"
      shop={{ ...shop, ...changes }}
      preparing={false}
      trialSource={data.trial ? "linux" : undefined}
    />,
  );
  return navigation;
}
async function hold(button: HTMLElement) {
  vi.useFakeTimers();
  fireEvent.keyDown(button, { key: "Enter" });
  await act(() => vi.advanceTimersByTimeAsync(1000));
  vi.useRealTimers();
}

it.each([
  ["ready_to_send", "submit", "send for review", "The ZIP is private"],
  ["ready", "open", "open", "Google approved this version"],
])(
  "binds the Chrome %s decision to this exact approval and build",
  async (state, verb, label, explanation) => {
    show({ id: "chrome", state, actions: [verb] });
    expect(screen.getByText(new RegExp(explanation))).toBeVisible();
    const button = screen.getByRole("button", { name: "Hold to " + label });
    expect(button).toBeEnabled();
    await hold(button);
    expect(request).toHaveBeenCalledWith(
      "shops/chrome/" + verb,
      expect.objectContaining({
        profile: "prod",
        app: "notes",
        digest,
        version,
        approval_id: "approval",
      }),
    );
    expect(await screen.findByText(/Request accepted/)).toHaveFocus();
  },
);
it.each([
  ["in_review", "Review requested"],
  ["waiting", "Publication requested"],
])("keeps %s distinct from a public Chrome installation", (state, message) => {
  show({
    id: "chrome",
    state,
    actions: ["observe"],
    chrome_item: "a".repeat(32),
  });
  expect(screen.getByText(message)).toBeVisible();
  expect(screen.queryByText("Hold to open")).toBeNull();
  expect(screen.queryByRole("link")).toBeNull();
});
it("separates a public install check from work for the next version", () => {
  show({
    id: "chrome",
    state: "listed",
    actions: ["observe"],
    chrome_item: "a".repeat(32),
    parts: [
      step,
      {
        ...step,
        what: "Verify this installation",
        shop_action: "verify-install",
        minutes: 0,
      },
    ],
  });
  expect(screen.getByText("Before the next update")).toBeVisible();
  expect(screen.getByText(step.what)).toBeVisible();
  expect(screen.getByRole("link")).toHaveAttribute(
    "href",
    "https://chromewebstore.google.com/detail/" + "a".repeat(32),
  );
  expect(screen.getByText(/Installation stays unverified/)).toBeVisible();
});
it("pauses the live release rather than the pending approval and focuses its refusal", async () => {
  show(
    { state: "open", actions: ["halt"], release_id: "live" },
    { operation: new Error("This release has been superseded") },
  );
  await hold(screen.getByText("Hold to pause updates"));
  expect(request).toHaveBeenCalledWith(
    "shops/website/halt",
    expect.objectContaining({ approval_id: "live" }),
  );
  expect(
    await screen.findByText("This release has been superseded"),
  ).toHaveFocus();
  expect(screen.queryByText(/Request accepted/)).toBeNull();
});
it("shows a stopped launch trial and the stable version operators can review", async () => {
  const { versions } = show(
    {},
    {
      trial: {
        state: "stopped",
        stop_cause: "launch_failed",
        admitted: 3,
        failed: 1,
        version,
        stable_version: "1.0.0",
      },
    },
  );
  expect(await screen.findByText("2.0.0 stopped itself")).toBeVisible();
  expect(
    screen.getByText(/1 of 3 installations failed to open/),
  ).toHaveTextContent("Stable version · 1.0.0");
  expect(screen.queryByText("Hold to open")).toBeNull();
  fireEvent.click(screen.getByText("Review versions"));
  expect(versions).toHaveBeenCalledOnce();
});
it("does not bypass version review if the trial cannot be read", async () => {
  show({}, { trial: new Error("offline") });
  expect(
    await screen.findByText(/Couldn’t check the current trial/),
  ).toBeVisible();
  expect(screen.queryByText("Hold to open")).toBeNull();
});
const refusal = {
  id: 1,
  revision: 2,
  shop: "App Store",
  app: "notes",
  kind: "Store refusal",
  body: "Login failed",
  draft: "We checked",
  answered: false,
  sign_in: { digest, version, recorded_at: "2026-12-25T00:00:00Z" },
};
it.each([
  ["current", [refusal], "Review reply"],
  [
    "older build",
    [{ ...refusal, sign_in: { ...refusal.sign_in, version: "1" } }],
    "Read store refusal",
  ],
  [
    "other bytes",
    [
      {
        ...refusal,
        sign_in: { ...refusal.sign_in, digest: "sha256:" + "c".repeat(64) },
      },
    ],
    "Read store refusal",
  ],
  ["multiple", [refusal, { ...refusal, id: 2 }], "2 store refusals"],
] as const)(
  "offers the iOS reply shortcut only for one matching sign-in check (%s)",
  async (kind, items, heading) => {
    show(
      { id: "ios", state: "working", actions: ["status"] },
      { refusals: [...items] },
    );
    expect(await screen.findByText(new RegExp(heading))).toBeVisible();
    expect(screen.getAllByText("Login failed")).toHaveLength(items.length);
    expect(Boolean(screen.queryByText(/Manual sign-in confirmed ·/))).toBe(
      kind === "current",
    );
    expect(screen.getByText("Check status")).toBeVisible();
  },
);
it("recovers a failed refusal lookup without resending the build", async () => {
  const data: { refusals: Error | unknown[] } = {
    refusals: new Error("offline"),
  };
  show({ id: "ios", state: "refused", actions: ["check"] }, data);
  const retry = await screen.findByText("Try again");
  data.refusals = [refusal];
  fireEvent.click(retry);
  expect(await screen.findByText("Login failed")).toBeVisible();
  expect(screen.queryByText("Try again")).toBeNull();
  expect(
    vi.mocked(request).mock.calls.every(([, body]) => body === undefined),
  ).toBe(true);
});
it("puts a failed walk before the private installer and keeps the public check available", async () => {
  show(
    { state: "stuck", actions: ["observe"], private_installer: true },
    {
      walk: {
        disposition: "failed",
        steps: [
          {
            id: "gets",
            decision: { verdict: "turned_back", reason: "Wrong installer" },
          },
        ],
      },
    },
  );
  const inspect = await screen.findByText("See what happened");
  const walk = screen.getByRole("region", { name: "Shopper’s six steps" });
  const installer = await screen.findByText("Try it on your computer");
  expect(walk.compareDocumentPosition(installer)).toBe(
    Node.DOCUMENT_POSITION_FOLLOWING,
  );
  fireEvent.click(inspect);
  expect(screen.getByRole("dialog")).toHaveTextContent("Wrong installer");
  expect(screen.getByText("Check the public copy")).toBeVisible();
});
it("surfaces Gatekeeper refusal instead of an in-progress Mac build", async () => {
  show(
    { id: "mac", state: "working", actions: ["check"] },
    {
      report: {
        schema: "vrooli.desktop-package.v1",
        app: "notes",
        shop: "mac",
        version,
        status: "gatekeeper_refused",
        file: "main-executable",
        architecture: "arm64",
        bytes: 20,
        identity: "Company.App",
        sha256: "b".repeat(64),
        checks: [
          "bundle_identity",
          "arm64",
          "developer_id",
          "hardened_runtime",
        ],
        created_at: "2026-01-01T00:00:00Z",
      },
    },
  );
  expect(
    await screen.findByText(/Gatekeeper refused the local build of 2.0.0/),
  ).toBeVisible();
  expect(screen.getByText("See what to fix")).toBeVisible();
  expect(screen.getByText("Check requirements")).toBeVisible();
});
it.each([0, 9])(
  "distinguishes closed Play testing on day %i from a public release",
  (day) => {
    const { storePage, prepare } = show({
      id: "play",
      state: "none",
      actions: [],
      store_page: { revision: 1, fields: [], answers: [] },
      parts: [step],
      opening: {
        days: 14,
        date: "2026-12-30",
        steps: [{ name: "Production access", kind: "check", days: 1 }],
        play: {
          day,
          minimum: 12,
          duration: 14,
          people: 12,
          access: false,
          reason: "Check participation",
          required: true,
          pending: true,
          since: "2026-12-16",
          checked: "2026-12-24",
          today: "2026-12-25",
        },
      },
    });
    expect(
      screen.getByText(
        day
          ? /Closed test · Day 9 of 14/
          : /Closed test · 12 people for 14 days/,
      ),
    ).toBeVisible();
    expect(screen.getByText(/Estimated opening/)).toHaveTextContent(
      "Production access",
    );
    fireEvent.click(screen.getByText("Prepare Google Play page"));
    expect(storePage).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByText("See the opening checklist"));
    expect(prepare).toHaveBeenCalledOnce();
  },
);
it.each([
  ["refused", "Web address · missing", "alert"],
  ["not_sure", "Couldn’t check the listing", "alert"],
  ["ready", "Requirements met", "status"],
])(
  "announces and focuses a %s requirement receipt",
  async (state, message, role) => {
    show(
      { state: "none", actions: ["check"] },
      { receipt: { state, message } },
    );
    fireEvent.click(screen.getByText("Check requirements"));
    const receipt = await screen.findByText(new RegExp(message));
    expect(receipt).toHaveAttribute("role", role);
    expect(receipt).toHaveFocus();
  },
);

it("keeps requirement checks reachable during active preparation", async () => {
  show({ state: "working", actions: ["check"], parts: [step] });
  expect(
    screen.getByRole("button", { name: "Your part · 2 min" }),
  ).toBeVisible();
  fireEvent.click(screen.getByText("Check requirements"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "shops/website/check",
      expect.objectContaining({ version, digest }),
    ),
  );
});

it("explains a changed predecessor despite a saved shopper pass", async () => {
  const what =
    "Run the shopper again from the version currently offered on the website.";
  show(
    {
      state: "stuck",
      approval_id: undefined,
      actions: ["check", "status", "observe", "pack"],
      parts: [{ ...step, field: "", who: "agent", what, minutes: 0 }],
    },
    { walk: { disposition: "pass" } },
  );
  expect(await screen.findByText(what)).toBeVisible();
  expect(screen.queryByText("Hold to open")).toBeNull();
  expect(
    vi.mocked(request).mock.calls.every(([, body]) => body === undefined),
  ).toBe(true);
});

it.each(["prod", "other"])(
  "offers the reported iOS access check only in its own profile (%s)",
  async (id) => {
    show(
      {
        id: "ios",
        profile: id,
        state: "none",
        actions: [],
        approval_id: undefined,
        version: undefined,
        digest: undefined,
        store_review: {
          dashboard: "App Store Connect",
          url: "https://appstoreconnect.apple.com/apps",
          latest: {
            digest: digest.slice(7),
            version,
            stage: "changes_requested",
            reason: "access",
            reference: "review.12",
            revision: 1,
            recorded_at: "2026-12-25T01:00:00Z",
          },
        },
      },
      { refusals: [refusal] },
    );
    expect(
      await screen.findByText(
        id === "prod" ? /Review reply/ : /Read store refusal/,
      ),
    ).toBeVisible();
    expect(!!screen.queryByText(/Manual sign-in confirmed ·/)).toBe(
      id === "prod",
    );
    expect(!!screen.queryByText(/review\.12/)).toBe(id === "prod");
    expect(screen.queryByText("Hold to open")).toBeNull();
  },
);
