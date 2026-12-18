import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { ModelStorageInventory } from "../api/models";
import { TestAppRouter } from "../app/routes";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";

const observedAt = "2026-11-26T18:00:00Z";
const inventory: ModelStorageInventory = {
  observed_at: observedAt,
  coverage: {
    status: "partial",
    scope: "Declared model storage and known local model caches.",
    entries_scanned: 5,
    max_entries: 5,
    evidence: ["Model scan reached its entry limit."],
    excluded: ["Other users’ storage"],
  },
  allocated_bytes: 2 ** 30,
  roots: [
    {
      id: "ollama/models",
      owner: "ollama",
      entry: "models",
      kind: "declared",
      path: "/state/ollama/models",
      status: "measured",
      allocated_bytes: 2 ** 30,
      budget_bytes: 2 ** 31,
      policy: "approval_required",
      shared_with: ["ollama/custom-alias"],
    },
    {
      id: "cache/hugging-face",
      owner: "cache",
      entry: "hugging-face",
      kind: "known_path",
      status: "unknown",
      policy: "uncovered",
      evidence: "Permission denied when inspecting the cache.",
    },
  ],
  findings: [
    {
      code: "MODEL_RETENTION_UNCOVERED",
      severity: "error",
      root_id: "cache/hugging-face",
      owner: "cache",
      path: "/cache/hugging-face",
      allocated_bytes: 2 ** 30,
      message: "The cache has no retention policy.",
    },
  ],
  runtime: {
    status: "observed",
    approval: "operator",
    policy: {
      check_interval_seconds: 1800,
      idle_window_seconds: 1_209_600,
      notify_below_free_percent: 30,
      evict_below_free_percent: 25,
      evict_until_free_percent: 30,
      registry_tag_refetch_penalty: 2,
    },
    decision: {
      observed_at: observedAt,
      band: "ok",
      filesystems: null,
      stores: [
        {
          resource: "ollama",
          store_bytes: 2 ** 30,
          budget_bytes: 2 ** 31,
          over_budget_bytes: 0,
          usage_tracked: true,
          filesystem: "device-1",
        },
      ],
      candidates: [
        {
          resource: "ollama",
          name: "embed-local",
          digest: "sha256:0033",
          bytes: 2 ** 30,
          unique_bytes: 2 ** 29,
          last_activity: observedAt,
          eligible: false,
          held: "loaded in memory",
          reacquire: ["resource-ollama", "models", "pull", "embed-local"],
          reacquire_exact: false,
        },
      ],
      selected: null,
      selected_bytes: 0,
    },
    model_verdicts: [
      { owner: "ollama", model: "embed-local", policy: "protected", policy_reason: "Active model residency." },
    ],
  },
  image_tools: {
    status: "observed",
    report: {
      observed_at: observedAt,
      policy: { floor_bytes: "1073741824", reserve_bytes: "2147483648", ample_bytes: "4294967296", auto_offload: true },
      free_bytes: "34359738368",
      headroom_bytes: "-536870912",
      selected_bytes: "1073741824",
      candidates: [
        { model_id: "image-model", bytes: "1073741824", bytes_basis: "allocated", selected: true, selection_reason: "reserve_deficit" },
      ],
    },
  },
  receipts: [
    {
      id: "receipt-01",
      owner: "image-tools",
      model: "old-image-model",
      at: observedAt,
      outcome: "removed",
      bytes: 2 ** 29,
      bytes_basis: "owner_allocated_estimate",
    },
  ],
  receipt_sources: [
    { owner: "image-tools", status: "observed" },
    { owner: "ollama", status: "unknown", evidence: "Owner receipt store unavailable." },
  ],
};

const inventoryResponse = (report: ModelStorageInventory = inventory) =>
  new Response(JSON.stringify(report), { status: 200 });
const offlineResponse = () =>
  new Response(JSON.stringify({ code: "unavailable", message: "Test service unavailable" }), { status: 503 });

const renderModels = () =>
  renderWithProviders(<TestAppRouter initialEntries={["/models"]} />, { withoutRouter: true });

describe("Models page", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("renders scope, deduplicated allocation, budget, owner verdicts, estimates, and receipts from a read-only request", async () => {
    const fetch = vi.fn().mockResolvedValue(inventoryResponse());
    vi.stubGlobal("fetch", fetch);
    renderModels();

    const footprint = await screen.findByRole("region", { name: strings.models.footprint });
    expect(within(footprint).getByText(strings.models.status.partial)).toBeVisible();
    expect(within(footprint).getByText(/Model scan reached its entry limit/)).toBeVisible();
    expect(within(footprint).getByText(/Other users’ storage/)).toBeVisible();
    expect(within(footprint).getByText(/2 GiB/)).toBeVisible();
    expect(within(footprint).getByText(/ollama\/custom-alias/)).toBeVisible();
    expect(within(footprint).getByText(strings.models.policy.uncovered)).toBeVisible();
    expect(within(footprint).getByText(strings.models.findingError)).toBeVisible();
    expect(within(footprint).getByText(/The cache has no retention policy/)).toBeVisible();

    const preview = screen.getByRole("region", { name: strings.models.preview });
    expect(within(preview).getByText(/loaded in memory/)).toBeVisible();
    expect(within(preview).getByText(/Active model residency/)).toBeVisible();
    expect(within(preview).getByText(strings.models.status.selected)).toBeVisible();
    expect(within(preview).getAllByText(/512 MiB/)).toHaveLength(2);
    expect(within(preview).getByText(strings.models.reacquireTag)).not.toBeVisible();
    await userEvent.click(within(preview).getByText(strings.models.modelDetails));
    expect(within(preview).getByText(strings.models.reacquireTag)).toBeVisible();

    const receipts = screen.getByRole("region", { name: strings.models.receipts });
    expect(within(receipts).getByText(/old-image-model/)).toBeVisible();
    expect(within(receipts).getByText(/Owner receipt store unavailable/)).toBeVisible();
    expect(within(receipts).getByText(strings.models.status.removed)).toBeVisible();
    expect(within(receipts).getByText(/owner_allocated_estimate/)).toBeVisible();
    expect(fetch).toHaveBeenCalledOnce();
    expect(fetch).toHaveBeenCalledWith(expect.stringMatching(/\/api\/v1\/storage\/models$/), expect.objectContaining({ method: "GET" }));
  });

  it("shows unknowns and handles null slices without implying zero measured bytes", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(inventoryResponse({
      ...inventory,
      allocated_bytes: undefined,
      roots: null,
      findings: null,
      comparison: { status: "unknown", evidence: "Waiting for a comparable earlier scan.", roots: null },
      runtime: {
        status: "unknown",
        evidence: "The scheduler has no completed observation.",
        approval: "report_only",
        policy: inventory.runtime.policy,
      },
      image_tools: { status: "unknown", evidence: "Image Tools unavailable." },
      receipts: null,
      receipt_sources: null,
    })));
    renderModels();

    const footprint = await screen.findByRole("region", { name: strings.models.footprint });
    expect(within(footprint).getByText(strings.models.unknown)).toBeVisible();
    expect(within(footprint).queryByText(/^0 B$/)).not.toBeInTheDocument();
    expect(within(footprint).getByText(strings.models.noRoots)).toBeVisible();
    expect(within(footprint).getByText(/Waiting for a comparable earlier scan/)).toBeVisible();
    expect(within(footprint).queryByText(strings.models.allocatedChange)).not.toBeInTheDocument();
    expect(screen.getByText(/The scheduler has no completed observation/)).toBeVisible();
    expect(screen.getByText(strings.models.reportOnly)).toBeVisible();
    await userEvent.click(screen.getByText(strings.models.configuredThresholds));
    expect(screen.getByText(strings.models.idleWindow).nextElementSibling).toHaveTextContent(/^14 days$/);
    expect(screen.getByText(strings.models.pressureIdleWindow).nextElementSibling).toHaveTextContent(strings.models.unknown);
    expect(screen.getByText(strings.models.evictThreshold).nextElementSibling).toHaveTextContent(/^25%$/);
    expect(screen.getByText(strings.models.budgetEviction).nextElementSibling).toHaveTextContent(strings.models.unknown);
    expect(screen.getByText(strings.models.noReceipts)).toBeVisible();
    expect(screen.queryByText(strings.models.selectedEstimate)).not.toBeInTheDocument();
  });

  it.each([
    [false, strings.models.budgetEvictionDisabled],
    [true, strings.models.budgetEvictionEnabled],
  ])("shows both idle windows with budget eviction set to %s", async (budgetEviction, expectedState) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(inventoryResponse({
      ...inventory,
      runtime: {
        ...inventory.runtime,
        policy: {
          ...inventory.runtime.policy!,
          pressure_idle_window_seconds: 21_600,
          budget_eviction: budgetEviction,
        },
      },
    })));
    renderModels();

    await userEvent.click(await screen.findByText(strings.models.configuredThresholds));
    expect(screen.getByText(strings.models.idleWindow).nextElementSibling).toHaveTextContent(/^14 days$/);
    expect(screen.getByText(strings.models.pressureIdleWindow).nextElementSibling).toHaveTextContent(/^6 hr$/);
    expect(screen.queryByText(strings.models.currentPressureIdleWindow)).not.toBeInTheDocument();
    expect(screen.getByText(strings.models.budgetEviction).nextElementSibling).toHaveTextContent(expectedState);
  });

  it("shows the policy ramp and the observed idle cutoff on each pressured filesystem", async () => {
    await setLocale("en");
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(inventoryResponse({
      ...inventory,
      runtime: {
        ...inventory.runtime,
        policy: {
          ...inventory.runtime.policy!,
          pressure_idle_window_seconds: 21_600,
          pressure_idle_minimum_seconds: 3_600,
          pressure_idle_minimum_at_free_percent: 5,
        },
        decision: {
          ...inventory.runtime.decision!,
          band: "evict",
          filesystems: [
            { id: "device-1", path: "/state", free_bytes: 20, total_bytes: 100, free_percent: 20,
              projected_free_percent: 30, band: "evict", pressure_idle_window_seconds: 17_100 },
            { id: "device-2", path: "/cache", free_bytes: 5, total_bytes: 100, free_percent: 5,
              projected_free_percent: 30, band: "evict", pressure_idle_window_seconds: 3_600 },
            { id: "device-3", path: "/home", free_bytes: 60, total_bytes: 100, free_percent: 60,
              projected_free_percent: 60, band: "ok" },
          ],
        },
      },
    })));
    renderModels();

    await userEvent.click(await screen.findByText(i18n.t(strings.models.configuredThresholds)));
    expect(screen.getByText(i18n.t(strings.models.pressureIdleWindow)).nextElementSibling)
      .toHaveTextContent(/^Shrinks from 6 hr just below 25% free to 1 hr at 5% free or less\.$/);
    const cutoffs = screen.getAllByText(i18n.t(strings.models.currentPressureIdleWindow));
    expect(cutoffs.map((label) => label.nextElementSibling?.textContent)).toEqual(["4.8 hr", "1 hr"]);
  });

  it("distinguishes a recorded eviction start from completion even when the operation ID matches", async () => {
    const attempt = {
      id: "owner-operation-01",
      owner: "ollama",
      model: "evicted-model",
      at: observedAt,
      bytes: 2 ** 29,
      bytes_basis: "owner_unique_file_estimate",
      digest: "sha256:8989",
      reacquire: ["resource-ollama", "models", "reacquire", "evicted-model"],
      reacquire_exact: true,
    };
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(inventoryResponse({
      ...inventory,
      receipts: [{ ...attempt, outcome: "evicted" }, { ...attempt, outcome: "evicting" }],
    })));
    renderModels();

    const receipts = await screen.findByRole("region", { name: strings.models.receipts });
    expect(within(receipts).getByText(strings.models.status.removed)).toBeVisible();
    expect(within(receipts).getByText(strings.models.status.evicting)).toBeVisible();
    const details = within(receipts).getAllByText(strings.models.receiptDetails);
    expect(details).toHaveLength(2);
    await userEvent.click(details[0]!);
    expect(within(receipts).getAllByText(strings.models.reacquireExact)[0]).toBeVisible();
  });

  it("uses recorded root comparisons and idle dates without inferring missing values", async () => {
    const candidate = inventory.runtime.decision?.candidates?.[0];
    const decision = inventory.runtime.decision;
    expect(candidate).toBeDefined();
    expect(decision).toBeDefined();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(inventoryResponse({
      ...inventory,
      comparison: {
        status: "observed",
        prior_observed_at: "2026-11-25T18:00:00Z",
        roots: [
          { root_id: "ollama/models", previous_allocated_bytes: 2 ** 29, allocated_delta_bytes: 2 ** 29 },
          { root_id: "cache/hugging-face", evidence: "The cache has no comparable prior measurement." },
        ],
      },
      runtime: {
        ...inventory.runtime,
        decision: {
          ...decision!,
          candidates: [{ ...candidate!, held: "Still within the idle window", idle_eligible_after: "2026-12-06T18:00:00Z" }],
        },
      },
    })));
    renderModels();

    const footprint = await screen.findByRole("region", { name: strings.models.footprint });
    expect(within(footprint).getByText(strings.models.priorScan)).toBeVisible();
    expect(within(footprint).getByText(/^\+512 MiB$/)).toBeVisible();
    expect(within(footprint).getByText(/no comparable prior measurement/)).toBeVisible();
    expect(within(footprint).getAllByText(strings.models.allocatedChange)).toHaveLength(1);
    expect(screen.getByText(strings.models.earliestIdle)).toBeVisible();
    expect(screen.getByText(strings.models.earliestIdleAt)).toBeVisible();
  });

  it("shows pressure shortfalls, policy holds, budget findings, and failed receipts from different owners", async () => {
    const decision = inventory.runtime.decision!;
    const model = decision.candidates![0]!;
    const store = decision.stores![0]!;
    const receipt = inventory.receipts![0]!;
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(inventoryResponse({
      ...inventory,
      coverage: { ...inventory.coverage, status: "complete", evidence: undefined },
      comparison: { status: "unknown", roots: [] },
      roots: [
        { ...inventory.roots![0]!, canonical_path: "/data/effective-models" },
        { id: "other/models", owner: "other", entry: "models", kind: "owner_reported", status: "absent", policy: "alarm_only" },
      ],
      findings: [{ code: "MODEL_STORAGE_OVER_BUDGET", severity: "warning", root_id: "ollama/models", owner: "ollama", message: "Declared budget exceeded." }],
      runtime: {
        status: "partial",
        evidence: "One runtime store is unavailable.",
        model_verdicts: [{ owner: "ollama", model: "preview-candidate", policy: "approval_required" }],
        decision: {
          ...decision,
          band: "evict",
          filesystems: [{ id: "device-1", path: "/data", free_bytes: 8192, total_bytes: 102400, free_percent: 8, projected_free_percent: 10, band: "evict", shortfall: "Projected free space stays below the threshold." }],
          stores: [
            { ...store, model_root: "/data/effective-models", usage_tracked: false, over_budget_bytes: 2 ** 29 },
            { resource: "ollaya", store_bytes: 0, budget_bytes: 0, over_budget_bytes: 0, filesystem: "", usage_tracked: false, error: "Could not inspect Ollaya." },
          ],
          candidates: [
            { ...model, name: "preview-candidate", eligible: true, held: undefined, selected_for: "budget" },
            { ...model, name: "eligible-candidate", eligible: true, held: undefined },
          ],
        },
      },
      image_tools: {
        status: "observed",
        model_verdicts: [{ owner: "image-tools", model: "active-image-model", policy: "protected", policy_reason: "in_use" }],
        report: {
          ...inventory.image_tools.report,
          policy: { floor_bytes: "0", reserve_bytes: "1073741824", ample_bytes: "2147483648", auto_offload: false },
          candidates: [{ model_id: "active-image-model", protected: ["in_use"] }],
          shortfall_bytes: "1073741824",
        },
      },
      receipts: [
        { ...receipt, outcome: "failed", error: "Owner permission was denied.", reason: "Eviction attempt declined." },
        { ...receipt, id: "receipt-02", model: "skipped-model", outcome: "skipped" },
      ],
    })));
    renderModels();

    const footprint = await screen.findByRole("region", { name: strings.models.footprint });
    expect(within(footprint).getByText(strings.models.status.complete)).toBeVisible();
    expect(within(footprint).getByText(strings.models.noComparison)).toBeVisible();
    expect(within(footprint).getByText(/Declared budget exceeded/)).toBeVisible();

    const preview = screen.getByRole("region", { name: strings.models.preview });
    expect(within(preview).getByText(/Could not inspect Ollaya/)).toBeVisible();
    expect(within(preview).getByText(/Projected free space stays below/)).toBeVisible();
    expect(within(preview).getByText(strings.models.shortfall)).toBeVisible();
    expect(within(preview).getByText(strings.models.status.eligible)).toBeVisible();
    expect(within(preview).getByText(/^in_use$/)).toBeVisible();

    const receipts = screen.getByRole("region", { name: strings.models.receipts });
    expect(within(receipts).getByText(strings.models.status.failed)).toBeVisible();
    expect(within(receipts).getByText(/Owner permission was denied/)).toBeVisible();
    expect(within(receipts).getByText(strings.models.status.skipped)).toBeVisible();
  });

  it("recovers from a failed load and identifies retained data when a refresh fails", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(offlineResponse())
      .mockResolvedValueOnce(inventoryResponse())
      .mockResolvedValueOnce(offlineResponse());
    vi.stubGlobal("fetch", fetch);
    const user = userEvent.setup();
    renderModels();

    expect(await screen.findByRole("alert")).toHaveTextContent(strings.errors.unavailable);
    expect(screen.queryByRole("region", { name: strings.models.footprint })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: strings.models.refresh }));
    expect(await screen.findByRole("region", { name: strings.models.footprint })).toBeVisible();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: strings.models.refresh }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.models.refreshFailed);
    expect(screen.getByRole("region", { name: strings.models.footprint })).toBeVisible();
    expect(fetch.mock.calls.map((call) => call[1])).toEqual(Array.from({ length: 3 }, () => expect.objectContaining({ method: "GET" })));
  });

  it("renders the populated Models route without accessibility violations", async () => {
    await setLocale("en");
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(inventoryResponse()));
    const { container } = renderModels();
    await screen.findByText(/old-image-model/);
    await expectNoA11yViolations(container);
  });
});
