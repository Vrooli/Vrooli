import { renderWithProviders } from "../test-utils";
import { i18n } from "../i18n";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { request } from "./request";
import Operations from "./Operations";

beforeEach(async () => {
  await i18n.changeLanguage("en");
});
vi.mock("./request", () => ({ request: vi.fn() }));
const api = vi.mocked(request);
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const ledger = {
  identities: {
    alpha: { id: "alpha", platform_id: "x", handle: "@team", status: "active" },
    beta: { id: "beta", platform_id: "x", handle: "@second", status: "draft" },
  },
  platforms: { x: { id: "x", action_kinds: ["engage", "publish"], daily_ceiling: 3 } },
  actions: {
    one: {
      id: "one",
      identity_id: "alpha",
      window: "2024-01-01",
      kind: "engage",
      rolled_count: 1,
      status: "scheduled",
    },
  },
  automation: { alpha: { enabled_kinds: ["engage"] } },
};

it("scopes pending work to the selected managed profile", async () => {
  const user = userEvent.setup();
  api.mockResolvedValue(ledger);
  renderWithProviders(<Operations />);
  expect(await screen.findByText(/1 pending/i)).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText(/Managed profile/i), "beta");
  expect(screen.getByText(/No pending actions/i)).toBeInTheDocument();
  expect(api.mock.calls).toEqual([["/channel-manager/overview"]]);
});

it("requires separate consent for a browser action and saves manual proof without dispatch", async () => {
  const user = userEvent.setup();
  api.mockResolvedValue(ledger);
  renderWithProviders(<Operations />);
  await user.click(await screen.findByText(/engage ·/));
  await user.click(screen.getByText(/Start browser action/i));
  expect(api).toHaveBeenCalledTimes(1);
  await user.type(screen.getByLabelText(/What confirms completion\?/i), "proof44");
  await user.click(screen.getByText(/Record completion/i));
  await waitFor(() => expect(api).toHaveBeenCalledTimes(3));
  expect(api.mock.calls[1]).toEqual([
    "/channel-manager/actions/one/complete",
    expect.objectContaining({ body: JSON.stringify({ evidence: "proof44" }) }),
  ]);
  expect(screen.getByText(/Completion recorded\./i)).toBeInTheDocument();
});

it("uses the release receipt operation for governed publications", async () => {
  const user = userEvent.setup();
  api.mockResolvedValue({
    ...ledger,
    actions: { one: { ...ledger.actions.one, kind: "publish" } },
    releases: { launch: { action_id: "one", identity_id: "alpha", draft_id: "launch" } },
  });
  renderWithProviders(<Operations />);
  await user.click(await screen.findByText(/publish ·/));
  expect(screen.queryByText(/Record completion/i)).toBeNull();
  await user.type(screen.getByLabelText(/Platform post ID/i), "92");
  await user.type(screen.getByLabelText(/Published address/i), "https://x.com/team/status/92");
  await user.click(screen.getByText(/Record release/i));
  await waitFor(() => expect(api.mock.calls[1]?.[0]).toBe("/channel-manager/actions/one/complete-release"));
});

it("recovers from a failed overview", async () => {
  const user = userEvent.setup();
  api.mockRejectedValueOnce(new Error("Offline")).mockResolvedValue(ledger);
  renderWithProviders(<Operations />);
  expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
  await user.click(screen.getByRole("button", { name: "Refresh operator tools" }));
  expect(await screen.findByText(/1 pending/i)).toBeInTheDocument();
});

const program = {
  id: "x-conservative",
  platform_id: "x",
  preconditions: ["region_locked", "unique_fingerprint"],
  phases: [{ allowed: ["engage"] }],
  provenance: { confidence: "speculative", revisit_trigger: "five completed runs" },
};
const activeProfile = {
  ...ledger.identities.alpha,
  display_label: "Campaign lead",
  environment_ref: "us-west",
  purpose: "brand",
  goals: ["Reply promptly"],
  notes: "Check each morning",
  attestations: { region_locked: true, unique_fingerprint: true },
  d009_acceptance_ref: "review-1",
  automation_mode: "operator-gated",
};
const configured = {
  ...ledger,
  identities: { ...ledger.identities, alpha: activeProfile },
  platforms: {
    x: { ...ledger.platforms.x, post_types: [{ id: "image_post", format_kind: "image" }] },
    site: { id: "site", action_kinds: ["publish"], manual_handoff_only: true },
  },
  programs: { one: program },
  portfolio: { minimum_post_gap_minutes: 30, window_minutes: 60, max_posts_per_window: 3 },
  flags: { alpha: [{ Metric: "reach", Value: 5, Baseline: 40 }] },
  activity_events: [
    {
      identity_id: "alpha",
      id: "old",
      event_type: "program.started",
      actor_type: "operator",
      occurred_at: "2024-01-01",
    },
    {
      identity_id: "alpha",
      id: "new",
      event_type: "action.queued",
      actor_type: "operator",
      occurred_at: "2024-02-01",
    },
    {
      identity_id: "beta",
      id: "other",
      event_type: "identity.created",
      actor_type: "operator",
      occurred_at: "2024-01-01",
    },
  ],
};
function clicker() {
  const user = userEvent.setup();
  return {
    user,
    click: async (name: RegExp) => {
      await user.click(await screen.findByText(name));
    },
    fill: async (label: RegExp, value: string) => {
      await user.type(await screen.findByLabelText(label), value);
    },
  };
}
function expectWrite(resource: string, fields: object, method = "POST") {
  const call = api.mock.calls.find(
    ([path, options]) =>
      path === "/channel-manager" + resource && options && "method" in options && options.method === method,
  );
  expect(call).toBeDefined();
  const options = call?.[1];
  if (!options || !("body" in options) || typeof options.body !== "string")
    throw new Error("Missing request body");
  expect(JSON.parse(options.body)).toMatchObject(fields);
}

it("creates a profile with only explicitly attested prerequisites and selects it", async () => {
  const { user, click, fill } = clicker();
  api
    .mockResolvedValueOnce({ ...configured, identities: {} })
    .mockResolvedValueOnce({})
    .mockResolvedValue(configured);
  renderWithProviders(<Operations />);
  const platform = await screen.findByLabelText(/^Platform$/i);
  await user.selectOptions(platform, "site");
  expect(screen.queryByText(/warming prerequisites/i)).toBeNull();
  await user.selectOptions(platform, "x");
  await fill(/Profile ID/i, "alpha");
  await fill(/Public handle/i, "@team");
  await fill(/Environment reference/i, "us-west");
  await fill(/Goals, one per line/i, "First goal{enter}Second goal");
  await click(/region locked/i);
  await click(/^Create profile$/);
  expect(await screen.findByText(/profile created/i)).toBeVisible();
  expectWrite("/identities", {
    id: "alpha",
    automation_mode: "manual",
    goals: ["First goal", "Second goal"],
    attestations: { region_locked: true, unique_fingerprint: false },
  });
  expect(screen.getByLabelText(/Managed profile/i)).toHaveValue("alpha");
  await click(/^New profile$/);
  await click(/^Cancel$/);
  expect(screen.queryByLabelText(/Profile ID/i)).toBeNull();
});

it("enforces prerequisites, starts warming, queues work, and records a real zero", async () => {
  const { click, fill } = clicker();
  const warming = { ...configured, identities: { alpha: { ...activeProfile, status: "warming" } } };
  api.mockResolvedValueOnce(configured).mockResolvedValueOnce({}).mockResolvedValue(warming);
  renderWithProviders(<Operations />);
  await click(/Warming program/i);
  await click(/Start warming/i);
  expect(await screen.findByText(/warming in progress/i)).toBeVisible();
  expectWrite("/identities/alpha/start", { program_id: "x-conservative" });
  await click(/Queue manual action/i);
  expectWrite("/actions", { identity_id: "alpha", kind: "engage" });
  await click(/^Record reach$/);
  expect(screen.getByText(/baseline of 40/)).toBeVisible();
  await fill(/People reached/i, "0");
  await click(/Save observation/i);
  expectWrite("/identities/alpha/observations", { metric: "reach", value: 0 });
  expect(await screen.findByText(/Reach recorded/i)).toBeVisible();
});

it("blocks warming without prerequisites and allows no assignment without approval", async () => {
  const { click } = clicker();
  api.mockResolvedValue({ ...configured, identities: { beta: ledger.identities.beta } });
  renderWithProviders(<Operations />);
  await click(/Warming program/i);
  expect(screen.getByRole("button", { name: /start warming/i })).toBeDisabled();
  await click(/^Profile$/);
  await click(/Device Control ·/);
  expect(screen.getByText(/Add the operator approval reference/i)).toBeVisible();
  await click(/^History$/);
  expect(screen.getByText(/identity created/)).toBeVisible();
  expect(api).toHaveBeenCalledTimes(1);
});

it("saves edits, scopes browser assignment and requires retirement confirmation", async () => {
  const { click, fill } = clicker();
  api.mockResolvedValue(configured);
  renderWithProviders(<Operations />);
  await click(/^Profile$/);
  await click(/^Edit profile$/);
  await fill(/Display name/i, " UK");
  await click(/^Save profile$/);
  expectWrite(
    "/identities/alpha",
    { display_label: "Campaign lead UK", d009_acceptance_ref: "review-1", automation_mode: "operator-gated" },
    "PUT",
  );
  await click(/Device Control ·/);
  await fill(/Session profile reference/i, "profile-123");
  await fill(/Workflow reference/i, "flow-123");
  await click(/^Assign browser$/);
  expectWrite("/identities/alpha/automation", {
    consumer_profile_key: "operator-account",
    session_profile_ref: "profile-123",
    workflow_ref: "flow-123",
    enabled_action_kinds: ["engage"],
  });
  await click(/^Retire profile$/);
  await click(/^Retire permanently$/);
  expect(api.mock.calls.some(([path]) => path.endsWith("/retire"))).toBe(false);
  await click(/stop queuing new work/i);
  await click(/^Retire permanently$/);
  expectWrite("/identities/alpha/retire", {});
});

it("submits an approved browser request, displays refusals, and keeps manual completion available", async () => {
  const { click } = clicker();
  api.mockResolvedValueOnce(configured).mockRejectedValueOnce(new Error("Verified operator required"));
  renderWithProviders(<Operations />);
  await click(/engage ·/);
  await click(/I approve running/i);
  await click(/Start browser action/i);
  expectWrite("/actions/one/dispatch-browser", {});
  expect(await screen.findByRole("alert")).toHaveTextContent("Verified operator required");
  expect(screen.getByRole("button", { name: /Record completion/i })).toBeEnabled();
});

it("sorts pending work, shows an existing execution and prevents dispatch before the window", async () => {
  const { click } = clicker();
  api.mockResolvedValue({
    ...configured,
    actions: {
      first: { ...ledger.actions.one, execution_id: "run-88", execution_error: "timeout" },
      next: { ...ledger.actions.one, id: "two", window: "2099-01-01", kind: "watch" },
    },
  });
  renderWithProviders(<Operations />);
  await click(/engage ·/);
  expect(screen.getByText(/run-88/)).toBeVisible();
  expect(screen.getByRole("alert")).toHaveTextContent("timeout");
  await click(/watch ·/);
  expect(screen.getByText(/scheduled for later/i)).toBeVisible();
  expect(screen.queryByText(/Start browser action/i)).toBeNull();
});

it("checks captions, reports descriptor failures and handles malformed previews", async () => {
  const { click, fill } = clicker();
  api
    .mockResolvedValueOnce(configured)
    .mockResolvedValueOnce({
      Caption: "Short",
      CaptionTruncated: true,
      ReleaseAllowed: false,
      BlockingErrors: ["Missing disclosure"],
    })
    .mockResolvedValueOnce({
      Caption: "Short",
      CaptionTruncated: false,
      ReleaseAllowed: true,
      MediaPresentation: "native",
    })
    .mockResolvedValueOnce({});
  renderWithProviders(<Operations />);
  await click(/^Releases$/);
  expect(screen.getByText(/no releases yet/i)).toBeVisible();
  await click(/Check a post against/i);
  await fill(/^Caption$/, "Short");
  await fill(/Width in pixels/, "1200");
  await fill(/Height in pixels/, "900");
  await click(/^Check post$/);
  expect(await screen.findByText(/Missing disclosure · Caption shortened/)).toBeVisible();
  expectWrite("/releases/preview", {
    post_type: "image_post",
    format_kind: "image",
    media_width: 1200,
    media_height: 900,
    disclosure_visible: false,
  });
  await click(/Disclosure is visible/i);
  await click(/^Check post$/);
  expect(await screen.findByText(/Format checks passed/)).toBeVisible();
  await click(/^Check post$/);
  expect(await screen.findByText(/Unable to reach Channel Manager/)).toBeVisible();
});

it("submits attributed measurements only for published releases", async () => {
  const { click, fill } = clicker();
  api.mockResolvedValue({
    ...configured,
    releases: {
      a: {
        id: "release-a",
        identity_id: "alpha",
        draft_id: "Launch",
        status: "published",
        published_url: "https://example.test/post",
        delivery_status: "delivered",
      },
      b: { id: "release-b", identity_id: "alpha", draft_id: "Other", status: "queued" },
    },
    metric_samples: {
      one: { release_id: "release-a", metric: "views", value: 55, delivery_status: "pending" },
    },
  });
  renderWithProviders(<Operations />);
  await click(/^Releases$/);
  await click(/Other · queued/);
  expect(screen.getByText(/Awaiting publication/)).toBeVisible();
  expect(screen.getByRole("button", { name: /Record and send/ })).not.toBeVisible();
  await click(/Launch · published/);
  expect(screen.getByText(/views · 55 · pending/)).toBeVisible();
  await fill(/Sample reference/, "sample-1");
  await fill(/^Metric$/, "likes");
  await fill(/^Value$/, "4");
  await click(/Record and send/);
  expectWrite("/releases/release-a/metrics", { sample_id: "sample-1", metric: "likes", value: 4 });
});

it("keeps history in newest-first order and saves rolling limits as numbers", async () => {
  const { user, click } = clicker();
  api.mockResolvedValue(configured);
  renderWithProviders(<Operations />);
  await click(/^History$/);
  expect(screen.getAllByText(/program started|action queued/).map((n) => n.textContent)).toEqual([
    "action queued",
    "program started",
  ]);
  expect(screen.queryByText(/identity created/)).toBeNull();
  await click(/Publishing limits across/);
  const ceiling = screen.getByLabelText(/max posts per window/i);
  await user.clear(ceiling);
  await user.type(ceiling, "1");
  await click(/^Save limits$/);
  expectWrite("/portfolio", { max_posts_per_window: 1, minimum_post_gap_minutes: 30, window_minutes: 60 });
});

it("recovers from malformed data and hides editing for retired profiles", async () => {
  const { user, click } = clicker();
  api
    .mockResolvedValueOnce(null)
    .mockResolvedValue({ ...ledger, identities: { alpha: { ...activeProfile, status: "retired" } } });
  renderWithProviders(<Operations />);
  expect(await screen.findByRole("alert")).toHaveTextContent("Unable to reach Channel Manager");
  await user.click(screen.getByRole("button", { name: /Refresh operator tools/ }));
  await click(/^Profile$/);
  expect(screen.queryByText(/Edit profile/)).toBeNull();
  await click(/^History$/);
  expect(screen.getByText(/No activity yet/)).toBeVisible();
});

it("keeps manual-only platforms free of browser controls despite an operator reference", async () => {
  const { click } = clicker();
  api.mockResolvedValue({ ...configured, identities: { alpha: { ...activeProfile, platform_id: "site" } } });
  renderWithProviders(<Operations />);
  await click(/^Profile$/);
  await click(/Device Control ·/);
  expect(screen.getByText(/allows manual handoffs only/)).toBeVisible();
  expect(screen.queryByLabelText(/Workflow reference/)).toBeNull();
});
