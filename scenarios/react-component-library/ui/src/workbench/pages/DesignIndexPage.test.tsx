import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { UseQueryResult } from "@tanstack/react-query";
import { webcrypto } from "node:crypto";
import { useLocation } from "react-router-dom";

import { renderWithProviders } from "../../test-utils";

vi.mock("../workspaces/useWorkspaces", () => ({
  useWorkspaces: vi.fn(),
}));

// The brief flow does not depend on EX9 HTML parsing; isolate the capture
// importer so an unrelated capture-path source failure cannot mask these tests.
vi.mock("../studio/htmlImport", () => ({
  htmlTemplate: vi.fn((_parsed, _regionId, name, sourcePreview) => ({
    id: "html-import-test",
    name,
    tagline: "Imported HTML",
    category: "operations",
    slotHint: "main",
    idea: "Imported fixture",
    palette: {},
    display: "desktop",
    radius: 8,
    spec: {
      id: "page",
      type: "page",
      props: { sourceHtml: sourcePreview },
      children: [
        { id: "incident-title", type: "text", props: { text: "Incident overview" } },
        { id: "incident-status", type: "text", props: { text: "Current status" } },
      ],
    },
    local: true,
  })),
  parseHtml: vi.fn((source: string) => ({
    title: "Incident overview",
    layers: 2,
    sourcePreview: () => source,
    regionSpec: () => ({
      id: "page",
      type: "page",
      props: {},
      children: [
        { id: "incident-title", type: "text", props: { text: "Incident overview" } },
        { id: "incident-status", type: "text", props: { text: "Current status" } },
      ],
    }),
  })),
}));

vi.mock("../../api/workspaces", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/workspaces")>();
  return {
    ...actual,
    getWorkspace: vi.fn(),
    forkWorkspace: vi.fn(),
    createWorkspace: vi.fn(),
    createWorkspaceWithAsset: vi.fn(),
    saveWorkspace: vi.fn(),
    saveWorkspaceWithAsset: vi.fn(),
    uploadWorkspaceAsset: vi.fn(),
    listWorkspaceAssets: vi.fn(),
  };
});

import {
  forkWorkspace,
  createWorkspace,
  createWorkspaceWithAsset,
  listWorkspaceAssets,
  saveWorkspace,
  saveWorkspaceWithAsset,
  uploadWorkspaceAsset,
  getWorkspace,
  WorkspaceProvenance,
  WorkspacePageSourceKind,
  WorkspacePageSourceIdentitySchema,
  WorkspaceStateSchema,
  DisplayDevice,
  type Workspace,
  type WorkspaceSummary,
} from "../../api/workspaces";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import * as workspaceHook from "../workspaces/useWorkspaces";
import { DesignIndexPage } from "./DesignIndexPage";

function queryResult<T>(
  value: T | undefined,
  options: { isLoading?: boolean; isError?: boolean } = {},
): UseQueryResult<T> {
  return {
    data: value,
    error: options.isError ? new Error("unavailable") : null,
    isError: options.isError ?? false,
    isLoading: options.isLoading ?? false,
    isFetching: false,
    isSuccess: !options.isError && value !== undefined,
    refetch: vi.fn(),
  } as unknown as UseQueryResult<T>;
}

const WORKSPACE_NAME = "Harbor Workspace";
const CURATED_NAME = "Curated onboarding";
const FORK_ERROR = "Template service is unavailable.";
const CREATE_ERROR = "Workspace service is unavailable.";
const UPLOAD_FAILURE = "image upload failed";
const PENDING_BRIEF_STORAGE_KEY = "rcl.workbench.design-brief.pending.v1";
const DESIGN_PATH_COPY = {
  briefHeading: strings.workbench.designIndex.briefHeading,
  captureHeading: strings.workbench.designIndex.captureHeading,
  pageName: strings.workbench.designIndex.pageName,
  purpose: strings.workbench.designIndex.purposeLabel,
  user: strings.workbench.designIndex.userLabel,
  action: strings.workbench.designIndex.actionLabel,
  manifest: strings.workbench.designIndex.manifestLabel,
  artifacts: strings.workbench.designIndex.artifactsLabel,
  template: strings.workbench.designIndex.reviewedTemplate,
  createRevision: strings.workbench.designIndex.createRevision,
  captureError: strings.workbench.designIndex.captureL0Required,
};

function CurrentRoute() {
  const location = useLocation();
  return <output data-testid="current-route">{`${location.pathname}${location.search}`}</output>;
}

const validCaptureManifest = () => ({
  schema_version: "ux-capture.v1",
  id: "123e4567-e89b-12d3-a456-426614174000",
  captured_at: "2026-11-21T12:00:00Z",
  source: { kind: "scenario", scenario: "demo", route: "/", build_id: "build-1" },
  session: { id: "session-1" },
  viewport: { width: 1280, height: 720 },
  lenses: Object.fromEntries(
    ["L0", "L1", "L2", "L3", "L4", "L5", "L6"].map((lens) => [lens, { status: "present" }]),
  ),
  artifacts: [],
  privacy: { redaction_status: "complete" },
});

function workspaceFixture(overrides: Partial<Workspace> = {}): Workspace {
  return {
    $typeName: "vrooli.react_component_library.v1.workspace.Workspace",
    id: "ws_fixture",
    name: "Fixture workspace",
    summary: "",
    provenance: WorkspaceProvenance.AUTHORED,
    tags: [],
    bindingScenario: "",
    bindingPage: "",
    themeJson: "{}",
    optionsJson: "{}",
    revision: 1,
    createdAt: "2026-11-21T00:00:00Z",
    updatedAt: "2026-11-21T00:00:00Z",
    pages: [],
    originWorkspaceId: "",
    ...overrides,
  };
}

const workspaces: WorkspaceSummary[] = [
  {
    $typeName: "vrooli.react_component_library.v1.workspace.WorkspaceSummary",
    id: "ws_harbor",
    name: WORKSPACE_NAME,
    summary: "Four-step onboarding",
    provenance: WorkspaceProvenance.AUTHORED,
    tags: [],
    bindingScenario: "harbor",
    bindingPage: "welcome",
    pageCount: 4,
    displayCount: 12,
    stateCount: 16,
    revision: 2,
    createdAt: "2026-11-18T10:00:00Z",
    updatedAt: "2026-11-18T12:00:00Z",
    originWorkspaceId: "",
  },
  {
    $typeName: "vrooli.react_component_library.v1.workspace.WorkspaceSummary",
    id: "ws_curated",
    name: CURATED_NAME,
    summary: "",
    provenance: WorkspaceProvenance.CURATED,
    tags: [],
    bindingScenario: "",
    bindingPage: "",
    pageCount: 2,
    displayCount: 6,
    stateCount: 8,
    revision: 1,
    createdAt: "2026-11-17T10:00:00Z",
    updatedAt: "2026-11-17T12:00:00Z",
    originWorkspaceId: "",
  },
];

async function sha256(value: string | Uint8Array): Promise<string> {
  const bytes = new Uint8Array(
    await webcrypto.subtle.digest(
      "SHA-256",
      typeof value === "string" ? new TextEncoder().encode(value) : value,
    ),
  );
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

const refreshUrl = "https://example.test/campaign/spring?theme=night";
const refreshHtml =
  "<html><head><title>Incident overview</title></head><body><h1>New content</h1></body></html>";
const refreshSpec = {
  id: "page",
  type: "page",
  props: { sourceHtml: refreshHtml },
  children: [
    { id: "incident-title", type: "text", props: { text: "Incident overview" } },
    { id: "incident-status", type: "text", props: { text: "Current status" } },
  ],
};

async function refreshBundle(captureId: string) {
  const pixelBytes = new Uint8Array([8, 7, 6]);
  const htmlBytes = new TextEncoder().encode(refreshHtml);
  const pixels = new File([pixelBytes], "screen.png", { type: "image/png" });
  const html = new File([refreshHtml], "page.html", { type: "text/html" });
  const manifest = {
    schema_version: "ux-capture.v1",
    id: captureId,
    captured_at: "2026-12-01T12:00:00Z",
    source: { kind: "url", url: refreshUrl },
    session: { id: "refresh-session" },
    viewport: { width: 1440, height: 900 },
    lenses: Object.fromEntries(
      ["L0", "L1", "L2", "L3", "L4", "L5", "L6"].map((lens) => [lens, { status: "present" }]),
    ),
    artifacts: [
      {
        kind: "pixels",
        path: "screen.png",
        media_type: "image/png",
        size_bytes: pixels.size,
        sha256: await sha256(pixelBytes),
      },
      {
        kind: "frozen-page",
        path: "page.html",
        media_type: "text/html",
        size_bytes: html.size,
        sha256: await sha256(htmlBytes),
      },
    ],
    privacy: { redaction_status: "complete", external: true, ephemeral: true },
  };
  const manifestFile = new File([JSON.stringify(manifest)], "capture.json", {
    type: "application/json",
  });
  return { manifest, manifestFile, pixels, html };
}

async function refreshFixture() {
  const baseline = await sha256(
    JSON.stringify({ ...refreshSpec, props: { sourceHtml: refreshHtml } }),
  );
  const state = create(WorkspaceStateSchema, {
    id: "state-original",
    name: "Operator state label",
    argsJson: JSON.stringify({ spec: { ...refreshSpec, props: { sourceHtml: refreshHtml } } }),
    scenarioDataJson: '{"operator":"keep"}',
    status: 3,
    captureId: "old",
    sortOrder: 7,
  });
  const identity = create(WorkspacePageSourceIdentitySchema, {
    schemaVersion: "rcl.workspace-page-source/v1",
    kind: WorkspacePageSourceKind.EXTERNAL_URL,
    sourceUri: new URL(refreshUrl).href,
    sourceRevision: "",
    sourceDigestSha256: await sha256(refreshHtml),
    captureId: "old-capture",
    captureManifestSha256: "old-manifest",
    capturedAt: "old",
    sourceBuildId: "",
    mappedPageDigestSha256: baseline,
  });
  const page = {
    id: "page-original",
    name: "Incident overview",
    route: "/campaign/spring?theme=night",
    pageTypeId: "",
    sortOrder: 0,
    specJson: JSON.stringify({ ...refreshSpec, props: { sourceHtml: refreshHtml } }),
    sourceIdentity: identity,
    displays: [
      {
        id: "display-original",
        device: DisplayDevice.DESKTOP,
        width: 1440,
        height: 900,
        sortOrder: 0,
        states: [state],
      },
    ],
  } as Workspace["pages"][number];
  const workspace = workspaceFixture({
    id: "ws_url_existing",
    provenance: WorkspaceProvenance.IMPORTED,
    tags: ["url-capture", "editable-reference"],
    name: "Existing reference",
    revision: 4,
    summary: "preserve unrelated metadata",
    themeJson: '{"keep":true}',
    optionsJson: '{"keep":true}',
    pages: [page],
  });
  const summary: WorkspaceSummary = {
    ...workspaces[0]!,
    id: workspace.id,
    name: workspace.name,
    provenance: workspace.provenance,
    tags: workspace.tags,
    pageCount: 1,
  };
  vi.mocked(workspaceHook.useWorkspaces).mockReturnValue(queryResult([summary]));
  vi.mocked(getWorkspace).mockResolvedValue(workspace);
  vi.mocked(saveWorkspace).mockImplementation((saved) =>
    Promise.resolve({ ...saved, revision: 5 }),
  );
  vi.mocked(saveWorkspaceWithAsset).mockImplementation((saved) =>
    Promise.resolve({ workspace: { ...saved, revision: 5 }, asset: {} as never }),
  );
  vi.mocked(uploadWorkspaceAsset).mockResolvedValue({} as never);
  vi.mocked(listWorkspaceAssets).mockResolvedValue([]);
  vi.stubGlobal("crypto", webcrypto);
  Object.defineProperty(File.prototype, "arrayBuffer", {
    configurable: true,
    value(this: File) {
      return new Promise<ArrayBuffer>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(reader.result as ArrayBuffer);
        reader.onerror = () => reject(reader.error ?? new Error("file read failed"));
        reader.readAsArrayBuffer(this);
      });
    },
  });
  return { workspace, baseline };
}

async function submitRefresh(bundle: Awaited<ReturnType<typeof refreshBundle>>) {
  renderWithProviders(<DesignIndexPage />);
  await screen.findByTestId("design-index-page");
  fireEvent.change(screen.getByLabelText(strings.workbench.designIndex.refreshWorkspaceLabel), {
    target: { value: "ws_url_existing" },
  });
  fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
    target: { files: [bundle.manifestFile] },
  });
  fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
    target: { files: [bundle.pixels, bundle.html] },
  });
  fireEvent.click(
    screen.getByRole("button", { name: strings.workbench.designIndex.refreshCapture }),
  );
}

function retryCaptureImport(buttonName: string = strings.workbench.designIndex.refreshCapture) {
  fireEvent.click(screen.getByRole("button", { name: buttonName }));
}

describe("DesignIndexPage", () => {
  beforeEach(() => {
    vi.mocked(workspaceHook.useWorkspaces).mockReturnValue(queryResult(workspaces));
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    window.sessionStorage.removeItem(PENDING_BRIEF_STORAGE_KEY);
    vi.unstubAllGlobals();
    Reflect.deleteProperty(File.prototype, "arrayBuffer");
  });

  it("lists authored workspaces with counts and studio open actions", async () => {
    renderWithProviders(<DesignIndexPage />);

    expect(await screen.findByTestId("design-index-page")).toHaveAttribute(
      "data-experience-surface",
      "design-overview",
    );
    expect(await screen.findByText(WORKSPACE_NAME)).toBeInTheDocument();
    expect(screen.getAllByTestId("design-workspace-row")).toHaveLength(1);
    expect(
      screen.getByText(new RegExp(`12 ${strings.workbench.designIndex.displays}`)),
    ).toBeInTheDocument();

    const openLinks = screen.getAllByRole("link", {
      name: strings.workbench.designIndex.open,
    });
    expect(openLinks[0]).toHaveAttribute("href", "/design?workspace=ws_harbor");
  });

  it("shows curated templates and their fork action", async () => {
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);

    expect(screen.getAllByTestId("design-template-card")).toHaveLength(1);
    expect(screen.getAllByText(CURATED_NAME)).toHaveLength(2);
    expect(
      screen.getByRole("button", { name: strings.workbench.designIndex.useTemplate }),
    ).toBeInTheDocument();
  });

  it("keeps the template preview pending when a fetched workspace has no page", async () => {
    vi.mocked(getWorkspace).mockResolvedValue(
      workspaceFixture({ id: "ws_curated", name: CURATED_NAME }),
    );
    renderWithProviders(<DesignIndexPage />);
    expect(await screen.findByTestId("design-template-card")).toBeInTheDocument();
    await waitFor(() => expect(getWorkspace).toHaveBeenCalledWith("ws_curated"));
    expect(document.querySelector(".wb-template-thumb.is-pending")).toBeInTheDocument();
  });

  it("shows a fork error and lets the person retry using the template", async () => {
    vi.mocked(forkWorkspace)
      .mockRejectedValueOnce(new Error(FORK_ERROR))
      .mockResolvedValueOnce({ id: "ws_forked" } as Workspace);
    renderWithProviders(<DesignIndexPage />);

    const useTemplate = await screen.findByRole("button", {
      name: strings.workbench.designIndex.useTemplate,
    });
    fireEvent.click(useTemplate);

    expect(await screen.findByText(FORK_ERROR)).toBeInTheDocument();
    fireEvent.click(useTemplate);
    await waitFor(() => expect(forkWorkspace).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByText(FORK_ERROR)).toBeNull());
  });

  it("shows a workspace creation error and allows retry", async () => {
    vi.mocked(createWorkspace)
      .mockRejectedValueOnce(new Error(CREATE_ERROR))
      .mockResolvedValueOnce({ id: "ws_created" } as Workspace);
    renderWithProviders(<DesignIndexPage />);

    const createButton = await screen.findByRole("button", {
      name: strings.workbench.designIndex.newWorkspace,
    });
    fireEvent.click(createButton);
    expect(await screen.findByText(CREATE_ERROR)).toBeInTheDocument();

    fireEvent.click(createButton);
    await waitFor(() => expect(createWorkspace).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByText(CREATE_ERROR)).toBeNull());
  });

  it("uses translated fallback errors when workspace operations reject with non-Errors", async () => {
    vi.mocked(createWorkspace).mockRejectedValueOnce("offline");
    renderWithProviders(<DesignIndexPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: strings.workbench.designIndex.newWorkspace }),
    );
    expect(await screen.findByText(strings.workbench.designIndex.createFailed)).toBeInTheDocument();
  });

  it("focuses the named-workspace action for the keyboard shortcut route", async () => {
    renderWithProviders(<DesignIndexPage />, { route: "/design?new=1" });
    const action = await screen.findByRole("button", {
      name: strings.workbench.designIndex.newWorkspace,
    });
    await waitFor(() => expect(action).toHaveFocus());
    expect(createWorkspace).not.toHaveBeenCalled();
  });

  it("moves focus to the curated shelf when its deep link is opened", async () => {
    const scrollIntoView = vi.fn();
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", {
      configurable: true,
      value: scrollIntoView,
    });
    renderWithProviders(<DesignIndexPage />, { route: "/design#curated-templates" });
    const shelf = await screen.findByRole("region", {
      name: strings.workbench.designIndex.templates,
    });
    await waitFor(() => expect(shelf).toHaveFocus());
    expect(scrollIntoView).toHaveBeenCalledWith({ block: "start" });
  });

  it("rejects duplicate uploaded names before digesting capture artifacts", async () => {
    const manifest = {
      ...validCaptureManifest(),
      artifacts: [
        {
          kind: "pixels",
          path: "screen.png",
          media_type: "image/png",
          size_bytes: 1,
          sha256: "a".repeat(64),
        },
      ],
    };
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: { files: [new File([JSON.stringify(manifest)], "capture.json")] },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: { files: [new File(["a"], "screen.png"), new File(["b"], "screen.png")] },
    });
    fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));
    expect(
      await screen.findByText(
        strings.workbench.designIndex.captureDuplicateArtifact.replace("{{name}}", "screen.png"),
      ),
    ).toBeInTheDocument();
  });

  it("rejects an oversized uploaded evidence set before reading its files", async () => {
    const manifest = {
      ...validCaptureManifest(),
      artifacts: [
        {
          kind: "other",
          path: "evidence.bin",
          media_type: "application/octet-stream",
          size_bytes: 0,
          sha256: "a".repeat(64),
        },
      ],
    };
    const oversized = new File(["x"], "evidence.bin");
    Object.defineProperty(oversized, "size", { value: 64 * 1024 * 1024 + 1 });
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: { files: [new File([JSON.stringify(manifest)], "capture.json")] },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: { files: [oversized] },
    });
    fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));
    expect(
      await screen.findByText(strings.workbench.designIndex.captureArtifactLimit),
    ).toBeInTheDocument();
  });

  it("shows the translated fallback when using a template fails without an Error", async () => {
    vi.mocked(forkWorkspace).mockRejectedValueOnce("offline");
    renderWithProviders(<DesignIndexPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: strings.workbench.designIndex.useTemplate }),
    );
    expect(await screen.findByText(strings.workbench.designIndex.forkFailed)).toBeInTheDocument();
  });

  it("keeps the brief and EX9 revision journeys distinct from the saved-workspace shelf", async () => {
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);

    expect(screen.getByText(DESIGN_PATH_COPY.briefHeading)).toBeInTheDocument();
    expect(screen.getByText(DESIGN_PATH_COPY.captureHeading)).toBeInTheDocument();
    const templateSelect = screen
      .getByText(DESIGN_PATH_COPY.template)
      .parentElement?.querySelector("select");
    expect(templateSelect).toHaveValue("ws_curated");
    expect(screen.getByLabelText(DESIGN_PATH_COPY.purpose)).toBeInTheDocument();
    expect(screen.getByLabelText(DESIGN_PATH_COPY.user)).toBeInTheDocument();
    expect(screen.getByLabelText(DESIGN_PATH_COPY.action)).toBeInTheDocument();
    expect(screen.getByLabelText(DESIGN_PATH_COPY.manifest)).toBeInTheDocument();
    expect(screen.getByLabelText(DESIGN_PATH_COPY.artifacts)).toBeInTheDocument();
    expect(screen.getByText(strings.workbench.designIndex.captureNote)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: strings.workbench.designIndex.newWorkspace }),
    ).toBeInTheDocument();
    expect(screen.getByText(strings.workbench.designIndex.templates)).toBeInTheDocument();
  });

  it("shows the exact local filenames selected for an EX9 revision", async () => {
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);

    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: { files: [new File(["{}"], "capture-manifest.json")] },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: {
        files: [new File(["png"], "screen-1440.png"), new File(["html"], "frozen-page.html")],
      },
    });

    const selectedFiles = screen.getByRole("status", {
      name: strings.workbench.designIndex.captureSelectedFiles,
    });
    expect(selectedFiles).toBeInTheDocument();
    expect(
      within(selectedFiles)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual(["capture-manifest.json", "screen-1440.png", "frozen-page.html"]);
  });

  it("forks a reviewed RCL workspace and saves the requested purpose, user, and action", async () => {
    const forked = {
      $typeName: "vrooli.react_component_library.v1.workspace.Workspace",
      id: "ws_brief",
      name: "Incident review",
      revision: 1,
      summary: "",
      provenance: WorkspaceProvenance.FORKED,
      tags: [],
      bindingScenario: "",
      bindingPage: "",
      themeJson: "{}",
      optionsJson: "{}",
      createdAt: "2026-11-21T00:00:00Z",
      updatedAt: "2026-11-21T00:00:00Z",
      pages: [],
      originWorkspaceId: "ws_curated",
    } as Workspace;
    vi.mocked(forkWorkspace).mockResolvedValue(forked);
    vi.mocked(saveWorkspace).mockResolvedValue(forked);
    renderWithProviders(<DesignIndexPage />);

    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.pageName), {
      target: { value: "Incident review" },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.purpose), {
      target: { value: "Review incidents" },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.user), {
      target: { value: "On-call engineer" },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.action), {
      target: { value: "Assign an incident" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: strings.workbench.designIndex.buildFromBrief }),
    );

    await waitFor(() =>
      expect(forkWorkspace).toHaveBeenCalledWith("ws_curated", "Incident review"),
    );
    await waitFor(() =>
      expect(saveWorkspace).toHaveBeenCalledWith(
        expect.objectContaining({
          summary: strings.workbench.designIndex.briefSummary,
          tags: expect.arrayContaining(["design-brief"]),
        }),
        1,
      ),
    );
  });

  it("retries a rejected brief save on the same fork", async () => {
    const forked = workspaceFixture({ id: "ws_brief" });
    const refreshed = workspaceFixture({ id: "ws_brief" });
    vi.mocked(forkWorkspace).mockResolvedValue(forked);
    vi.mocked(saveWorkspace).mockRejectedValueOnce("offline");
    vi.mocked(getWorkspace).mockResolvedValue(refreshed);
    renderWithProviders(
      <>
        <CurrentRoute />
        <DesignIndexPage />
      </>,
    );
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.pageName), {
      target: { value: "Review" },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.purpose), {
      target: { value: "Review incidents" },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.user), {
      target: { value: "Operator" },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.action), {
      target: { value: "Assign" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: strings.workbench.designIndex.buildFromBrief }),
    );
    expect(
      await screen.findByText(strings.workbench.designIndex.briefCreateFailed),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(DESIGN_PATH_COPY.template)).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: strings.workbench.designIndex.retryBrief }));
    await waitFor(() => expect(saveWorkspace).toHaveBeenCalledTimes(2));
    expect(forkWorkspace).toHaveBeenCalledTimes(1);
    expect(saveWorkspace).toHaveBeenLastCalledWith(
      expect.objectContaining({ id: "ws_brief", tags: expect.arrayContaining(["design-brief"]) }),
      forked.revision,
    );
    await waitFor(() =>
      expect(screen.getByTestId("current-route")).toHaveTextContent("/design?workspace=ws_brief"),
    );
  });

  it("restores the same brief identity and workspace after returning to Design", async () => {
    await setLocale("en");
    const pending = {
      workspaceId: "ws_recovered",
      templateId: "ws_curated",
      templateRevision: 1,
      templateName: CURATED_NAME,
      name: "Incident review",
      purpose: "Review incidents",
      user: "On-call engineer",
      action: "Assign an incident",
    };
    const forked = workspaceFixture({ id: pending.workspaceId, name: pending.name });
    window.sessionStorage.setItem(PENDING_BRIEF_STORAGE_KEY, JSON.stringify(pending));
    vi.mocked(getWorkspace).mockResolvedValue(forked);
    vi.mocked(saveWorkspace).mockResolvedValue({ ...forked, revision: forked.revision + 1 });
    vi.mocked(forkWorkspace).mockClear();

    renderWithProviders(
      <>
        <CurrentRoute />
        <DesignIndexPage />
      </>,
      { route: "/design" },
    );

    const recovery = await screen.findByRole("status", {
      name: "Pending brief recovery",
    });
    expect(recovery).toHaveTextContent(pending.workspaceId);
    expect(recovery).toHaveTextContent(`${CURATED_NAME} (${pending.templateId}@1)`);
    expect(screen.getByLabelText(i18n.t(strings.workbench.designIndex.pageName))).toHaveValue(
      pending.name,
    );
    expect(screen.getByLabelText(i18n.t(strings.workbench.designIndex.purposeLabel))).toHaveValue(
      pending.purpose,
    );
    expect(screen.getByLabelText(i18n.t(strings.workbench.designIndex.userLabel))).toHaveValue(
      pending.user,
    );
    expect(screen.getByLabelText(i18n.t(strings.workbench.designIndex.actionLabel))).toHaveValue(
      pending.action,
    );

    const resume = screen.getByRole("button", {
      name: "Retry saving this draft",
    });
    await waitFor(() => expect(resume).toBeEnabled());
    fireEvent.click(resume);
    await waitFor(() =>
      expect(saveWorkspace).toHaveBeenCalledWith(
        expect.objectContaining({
          id: pending.workspaceId,
          tags: expect.arrayContaining(["design-brief"]),
        }),
        forked.revision,
      ),
    );
    expect(forkWorkspace).not.toHaveBeenCalled();
    await waitFor(() =>
      expect(screen.getByTestId("current-route")).toHaveTextContent(
        `/design?workspace=${pending.workspaceId}`,
      ),
    );
    expect(window.sessionStorage.getItem(PENDING_BRIEF_STORAGE_KEY)).toBeNull();
  });

  it.each(["absent", "partial"] as const)(
    "rejects an EX9 capture whose L0 status is %s before creating a workspace",
    async (l0Status) => {
      const lenses = Object.fromEntries(
        ["L0", "L1", "L2", "L3", "L4", "L5", "L6"].map((lens) => [
          lens,
          lens === "L0"
            ? { status: l0Status, reason: "The screenshot is unavailable." }
            : { status: "present" },
        ]),
      );
      const manifest = {
        schema_version: "ux-capture.v1",
        id: "123e4567-e89b-12d3-a456-426614174000",
        captured_at: "2026-11-21T12:00:00Z",
        source: { kind: "scenario", scenario: "demo", route: "/", build_id: "build-1" },
        session: { id: "session-1" },
        viewport: { width: 1280, height: 720 },
        lenses,
        artifacts: [],
        privacy: { redaction_status: "complete" },
      };
      vi.mocked(forkWorkspace).mockClear();
      vi.mocked(saveWorkspace).mockClear();
      vi.mocked(uploadWorkspaceAsset).mockClear();
      renderWithProviders(<DesignIndexPage />);
      await screen.findByText(WORKSPACE_NAME);

      const manifestFile = new File([JSON.stringify(manifest)], "capture.json", {
        type: "application/json",
      });
      Object.defineProperty(manifestFile, "text", {
        value: () => Promise.resolve(JSON.stringify(manifest)),
      });
      fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
        target: { files: [manifestFile] },
      });
      fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
        target: { files: [new File(["artifact"], "unused.bin")] },
      });
      fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));

      expect(await screen.findByText(DESIGN_PATH_COPY.captureError)).toBeInTheDocument();
      expect(forkWorkspace).not.toHaveBeenCalled();
      expect(saveWorkspace).not.toHaveBeenCalled();
      expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
    },
  );

  it("requires L1 frozen-page evidence before starting a capture revision", async () => {
    const lenses = Object.fromEntries(
      ["L0", "L1", "L2", "L3", "L4", "L5", "L6"].map((lens) => [
        lens,
        lens === "L1"
          ? { status: "absent", reason: "The frozen page was not captured." }
          : { status: "present" },
      ]),
    );
    const manifest = {
      schema_version: "ux-capture.v1",
      id: "123e4567-e89b-12d3-a456-426614174000",
      captured_at: "2026-11-21T12:00:00Z",
      source: { kind: "scenario", scenario: "demo", route: "/", build_id: "build-1" },
      session: { id: "session-1" },
      viewport: { width: 1280, height: 720 },
      lenses,
      artifacts: [],
      privacy: { redaction_status: "complete" },
    };
    vi.stubGlobal("crypto", webcrypto);
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);
    const manifestFile = new File([JSON.stringify(manifest)], "capture.json", {
      type: "application/json",
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: { files: [manifestFile] },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: { files: [new File(["unused"], "unused.bin")] },
    });
    fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));

    expect(
      await screen.findByText(strings.workbench.designIndex.captureL1Required),
    ).toBeInTheDocument();
    expect(createWorkspace).not.toHaveBeenCalled();
  });

  it.each([
    [390, DisplayDevice.PHONE],
    [768, DisplayDevice.TABLET],
    [1280, DisplayDevice.DESKTOP],
  ] as const)("creates an editable EX9 revision for a %s pixel viewport", async (width, device) => {
    const pixelBytes = new Uint8Array([1, 2, 3]);
    const htmlText =
      "<!doctype html><html><head><title>Incident overview</title></head><body><main><h1>Incident overview</h1><p>Current status</p></main></body></html>";
    const htmlBytes = new TextEncoder().encode(htmlText);
    const pixels = new File([pixelBytes], "screen.png", { type: "image/png" });
    const html = new File([htmlText], "page.html", { type: "text/html" });
    const digest = async (input: Uint8Array) => {
      const bytes = new Uint8Array(await webcrypto.subtle.digest("SHA-256", input));
      return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
    };
    const manifest = {
      schema_version: "ux-capture.v1",
      id: "123e4567-e89b-12d3-a456-426614174000",
      captured_at: "2026-11-21T12:00:00Z",
      source: { kind: "scenario", scenario: "demo", route: "/incidents", build_id: "build-1" },
      session: { id: "session-1" },
      viewport: { width, height: 720 },
      lenses: Object.fromEntries(
        ["L0", "L1", "L2", "L3", "L4", "L5", "L6"].map((lens) => [lens, { status: "present" }]),
      ),
      artifacts: [
        {
          kind: "pixels",
          path: "artifacts/screen.png",
          media_type: "image/png",
          size_bytes: pixels.size,
          sha256: await digest(pixelBytes),
        },
        {
          kind: "frozen-page",
          path: "artifacts/page.html",
          media_type: "text/html",
          size_bytes: html.size,
          sha256: await digest(htmlBytes),
        },
      ],
      privacy: { redaction_status: "complete" },
    };
    const created = { id: "ws_capture_revision" } as Workspace;
    vi.mocked(createWorkspaceWithAsset).mockResolvedValue({
      workspace: created,
      asset: {} as never,
    });
    vi.mocked(uploadWorkspaceAsset).mockResolvedValue({} as never);
    vi.stubGlobal("crypto", webcrypto);
    Object.defineProperty(File.prototype, "arrayBuffer", {
      configurable: true,
      value(this: File) {
        return new Promise<ArrayBuffer>((resolve, reject) => {
          const reader = new FileReader();
          reader.onload = () => resolve(reader.result as ArrayBuffer);
          reader.onerror = () =>
            reject(reader.error ?? new Error("The file could not be read as an ArrayBuffer."));
          reader.readAsArrayBuffer(this);
        });
      },
    });
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: {
        files: [new File([JSON.stringify(manifest)], "capture.json", { type: "application/json" })],
      },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: { files: [pixels, html] },
    });
    fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));

    await waitFor(() => expect(createWorkspaceWithAsset).toHaveBeenCalledTimes(1));
    const [options, uploadedPixels, idempotencyKey, fidelity] =
      vi.mocked(createWorkspaceWithAsset).mock.calls[0]!;
    expect(options.provenance).toBe(WorkspaceProvenance.IMPORTED);
    expect(options.tags).toContain("ex9-capture");
    const state = options.pages?.[0]?.displays[0]?.states[0];
    const stateArgs = JSON.parse(state?.argsJson ?? "{}") as {
      spec?: { children?: Array<{ props?: { text?: string } }> };
    };
    const spec = stateArgs.spec ?? {};
    expect(state?.status).toBeDefined();
    expect(state?.captureId).toBe(manifest.id);
    expect(options.pages?.[0]?.displays[0]?.width).toBe(width);
    expect(options.pages?.[0]?.displays[0]?.device).toBe(device);
    expect(spec).toEqual(
      expect.objectContaining({
        props: expect.objectContaining({
          sourceHtml: expect.stringContaining("Incident overview"),
        }),
      }),
    );
    expect(JSON.stringify(spec)).toContain("Incident overview");
    expect(JSON.stringify(spec)).toContain("Current status");
    expect(uploadedPixels).toBe(pixels);
    expect(idempotencyKey).toBe(manifest.id);
    expect(fidelity).toBe("captured");
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
  });

  it("imports a public URL capture with durable page source identity", async () => {
    const sourceUrl = "https://example.test/campaign/spring?theme=night";
    const pixelBytes = new Uint8Array([9, 8, 7]);
    const htmlText =
      "<!doctype html><html><head><title>Spring campaign</title></head><body><main><h1>Spring campaign</h1></main></body></html>";
    const htmlBytes = new TextEncoder().encode(htmlText);
    const pixels = new File([pixelBytes], "url-screen.png", { type: "image/png" });
    const html = new File([htmlText], "url-page.html", { type: "text/html" });
    const digest = async (input: Uint8Array) => {
      const bytes = new Uint8Array(await webcrypto.subtle.digest("SHA-256", input));
      return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
    };
    const manifest = {
      schema_version: "ux-capture.v1",
      id: "123e4567-e89b-12d3-a456-426614174001",
      captured_at: "2026-11-21T12:00:00Z",
      source: { kind: "url", url: sourceUrl },
      session: { id: "public-session" },
      viewport: { width: 1440, height: 900 },
      lenses: Object.fromEntries(
        ["L0", "L1", "L2", "L3", "L4", "L5", "L6"].map((lens) => [lens, { status: "present" }]),
      ),
      artifacts: [
        {
          kind: "pixels",
          path: "artifacts/url-screen.png",
          media_type: "image/png",
          size_bytes: pixels.size,
          sha256: await digest(pixelBytes),
        },
        {
          kind: "frozen-page",
          path: "artifacts/url-page.html",
          media_type: "text/html",
          size_bytes: html.size,
          sha256: await digest(htmlBytes),
        },
      ],
      privacy: { redaction_status: "complete", external: true, ephemeral: true },
    };
    const created = { id: "ws_url_capture" } as Workspace;
    vi.mocked(createWorkspaceWithAsset).mockResolvedValue({
      workspace: created,
      asset: {} as never,
    });
    vi.mocked(uploadWorkspaceAsset).mockResolvedValue({} as never);
    vi.stubGlobal("crypto", webcrypto);
    Object.defineProperty(File.prototype, "arrayBuffer", {
      configurable: true,
      value(this: File) {
        return new Promise<ArrayBuffer>((resolve, reject) => {
          const reader = new FileReader();
          reader.onload = () => resolve(reader.result as ArrayBuffer);
          reader.onerror = () => reject(reader.error ?? new Error("file read failed"));
          reader.readAsArrayBuffer(this);
        });
      },
    });
    renderWithProviders(<DesignIndexPage />);
    await screen.findByText(WORKSPACE_NAME);
    const manifestFile = new File([JSON.stringify(manifest)], "capture.json", {
      type: "application/json",
    });
    Object.defineProperty(manifestFile, "text", {
      value: () => Promise.resolve(JSON.stringify(manifest)),
    });
    Object.defineProperty(html, "text", { value: () => Promise.resolve(htmlText) });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: { files: [manifestFile] },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: { files: [pixels, html] },
    });
    fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));

    await waitFor(() => expect(createWorkspaceWithAsset).toHaveBeenCalledTimes(1));
    const [options, uploadedPixels, idempotencyKey, fidelity] =
      vi.mocked(createWorkspaceWithAsset).mock.calls[0]!;
    const page = options.pages?.[0];
    const sourceIdentity = page?.sourceIdentity;
    expect(options.name).toContain("example.test");
    expect(options.tags).toEqual(expect.arrayContaining(["url-capture", "editable-reference"]));
    expect(page?.route).toBe("/campaign/spring?theme=night");
    expect(sourceIdentity).toEqual(
      expect.objectContaining({
        schemaVersion: "rcl.workspace-page-source/v1",
        kind: WorkspacePageSourceKind.EXTERNAL_URL,
        sourceUri: new URL(sourceUrl).href,
        captureId: manifest.id,
        sourceDigestSha256: await digest(htmlBytes),
      }),
    );
    expect(uploadedPixels).toBe(pixels);
    expect(idempotencyKey).toBe(manifest.id);
    expect(fidelity).toBe("captured");
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
  });

  it("refreshes a clean URL capture in the same workspace and preserves unrelated metadata", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174010");
    const { workspace } = await refreshFixture();
    await submitRefresh(bundle);
    await waitFor(() => expect(saveWorkspaceWithAsset).toHaveBeenCalledTimes(1));
    expect(createWorkspace).not.toHaveBeenCalled();
    expect(saveWorkspaceWithAsset).toHaveBeenCalledWith(
      expect.objectContaining({
        id: workspace.id,
        name: workspace.name,
        tags: workspace.tags,
      summary: expect.stringContaining("preserve unrelated metadata"),
        themeJson: workspace.themeJson,
        optionsJson: workspace.optionsJson,
        pages: [
          expect.objectContaining({
            id: "page-original",
            name: "Incident overview",
            route: "/campaign/spring?theme=night",
            sourceIdentity: expect.objectContaining({ captureId: bundle.manifest.id }),
            displays: [
              expect.objectContaining({
                id: "display-original",
                device: DisplayDevice.DESKTOP,
                width: 1440,
                height: 900,
                states: [
                  expect.objectContaining({
                    id: "state-original",
                    name: "Operator state label",
                    scenarioDataJson: '{"operator":"keep"}',
                    sortOrder: 7,
                  }),
                ],
              }),
            ],
          }),
        ],
      }),
      workspace.revision,
      bundle.pixels,
      "captured",
    );
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
    expect(getWorkspace).toHaveBeenCalledWith(workspace.id);
  });

  it("refuses to refresh when the mapped page has local edits", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174011");
    const { workspace } = await refreshFixture();
    workspace.pages[0]!.specJson = JSON.stringify({
      id: "changed",
      type: "page",
      props: {},
      children: [],
    });
    await submitRefresh(bundle);
    expect(
      await screen.findByText(strings.workbench.designIndex.refreshLocalChanges),
    ).toBeInTheDocument();
    expect(saveWorkspace).not.toHaveBeenCalled();
    expect(createWorkspace).not.toHaveBeenCalled();
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
  });

  it("refuses to refresh when the capture viewport differs from the saved display", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174015");
    const { workspace } = await refreshFixture();
    workspace.pages[0]!.displays[0]!.width = 1280;
    workspace.pages[0]!.displays[0]!.height = 720;
    await submitRefresh(bundle);
    expect(
      await screen.findByText(strings.workbench.designIndex.refreshLocalChanges),
    ).toBeInTheDocument();
    expect(saveWorkspace).not.toHaveBeenCalled();
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
  });

  it("refuses to refresh when only the Studio state composition has local edits", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174013");
    const { workspace } = await refreshFixture();
    workspace.pages[0]!.displays[0]!.states[0]!.argsJson = JSON.stringify({
      spec: { id: "studio-edit", type: "page", props: {}, children: [] },
    });
    await submitRefresh(bundle);
    expect(
      await screen.findByText(strings.workbench.designIndex.refreshLocalChanges),
    ).toBeInTheDocument();
    expect(saveWorkspace).not.toHaveBeenCalled();
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
  });

  it("does not save or upload an exact replay of the selected capture", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174012");
    const { workspace } = await refreshFixture();
    Object.assign(workspace.pages[0]!.sourceIdentity!, {
      captureId: bundle.manifest.id,
      captureManifestSha256: await sha256(JSON.stringify(bundle.manifest)),
      sourceDigestSha256: await sha256(refreshHtml),
      mappedPageDigestSha256: await sha256(JSON.stringify(refreshSpec)),
    });
    vi.mocked(listWorkspaceAssets).mockResolvedValue([
      { sha256: await sha256(new Uint8Array([8, 7, 6])), mime: "image/png", fidelity: "captured" },
    ] as never);
    await submitRefresh(bundle);
    await waitFor(() => expect(getWorkspace).toHaveBeenCalledWith("ws_url_existing"));
    expect(saveWorkspace).not.toHaveBeenCalled();
    expect(saveWorkspaceWithAsset).not.toHaveBeenCalled();
    expect(createWorkspace).not.toHaveBeenCalled();
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
  });

  it("repairs a legacy partial refresh by uploading its missing captured image on exact replay", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174016");
    const { workspace } = await refreshFixture();
    Object.assign(workspace.pages[0]!.sourceIdentity!, {
      captureId: bundle.manifest.id,
      captureManifestSha256: await sha256(JSON.stringify(bundle.manifest)),
      sourceDigestSha256: await sha256(refreshHtml),
      mappedPageDigestSha256: await sha256(JSON.stringify(refreshSpec)),
    });
    vi.mocked(uploadWorkspaceAsset).mockRejectedValueOnce(new Error(UPLOAD_FAILURE));

    await submitRefresh(bundle);
    expect(await screen.findByText((text) => text === UPLOAD_FAILURE)).toBeInTheDocument();
    expect(saveWorkspaceWithAsset).not.toHaveBeenCalled();
    expect(uploadWorkspaceAsset).toHaveBeenCalledTimes(1);

    retryCaptureImport();
    await waitFor(() => expect(uploadWorkspaceAsset).toHaveBeenCalledTimes(2));
    expect(listWorkspaceAssets).toHaveBeenCalledWith(workspace.id);
    expect(saveWorkspaceWithAsset).not.toHaveBeenCalled();
  });

  it("does not duplicate a captured image when an atomic refresh response was lost", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174018");
    const { workspace } = await refreshFixture();
    Object.assign(workspace.pages[0]!.sourceIdentity!, {
      captureId: bundle.manifest.id,
      captureManifestSha256: await sha256(JSON.stringify(bundle.manifest)),
      sourceDigestSha256: await sha256(refreshHtml),
      mappedPageDigestSha256: await sha256(JSON.stringify(refreshSpec)),
    });
    vi.mocked(listWorkspaceAssets).mockResolvedValueOnce([
      {
        sha256: await sha256(new Uint8Array([8, 7, 6])),
        mime: "image/png",
        fidelity: "captured",
      },
    ] as never);

    await submitRefresh(bundle);
    await waitFor(() => expect(getWorkspace).toHaveBeenCalledWith(workspace.id));
    expect(listWorkspaceAssets).toHaveBeenCalledWith(workspace.id);
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
    expect(saveWorkspaceWithAsset).not.toHaveBeenCalled();
  });

  it("keeps a failed atomic first import from creating an incomplete workspace", async () => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174017");
    await refreshFixture();
    vi.mocked(createWorkspaceWithAsset).mockRejectedValueOnce(new Error(UPLOAD_FAILURE));
    renderWithProviders(<DesignIndexPage />);
    await screen.findByTestId("design-index-page");
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: { files: [bundle.manifestFile] },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: { files: [bundle.pixels, bundle.html] },
    });
    retryCaptureImport(strings.workbench.designIndex.createRevision);

    expect(await screen.findByText((text) => text === UPLOAD_FAILURE)).toBeInTheDocument();
    expect(createWorkspace).not.toHaveBeenCalled();
    expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
  });

  it.each([
    ["missing ephemeral status", { redaction_status: "complete", external: true }],
    ["non-external status", { redaction_status: "complete", external: false, ephemeral: true }],
  ])("rejects a URL capture with %s", async (_label, privacy) => {
    const bundle = await refreshBundle("123e4567-e89b-12d3-a456-426614174014");
    (bundle.manifest as { privacy: unknown }).privacy = privacy;
    bundle.manifestFile = new File([JSON.stringify(bundle.manifest)], "capture.json", {
      type: "application/json",
    });
    await refreshFixture();
    renderWithProviders(<DesignIndexPage />);
    await screen.findByTestId("design-index-page");
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
      target: { files: [bundle.manifestFile] },
    });
    fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
      target: { files: [bundle.pixels, bundle.html] },
    });
    fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));
    expect(
      await screen.findByText(strings.workbench.designIndex.captureUrlPrivacyRequired),
    ).toBeInTheDocument();
    expect(createWorkspace).not.toHaveBeenCalled();
    expect(saveWorkspace).not.toHaveBeenCalled();
  });

  it.each([
    ["a non-object JSON value", "null", strings.workbench.designIndex.captureInvalidManifest],
    [
      "an unsupported schema",
      JSON.stringify({ ...validCaptureManifest(), schema_version: "v2" }),
      strings.workbench.designIndex.captureInvalidManifest,
    ],
    [
      "a malformed capture id",
      JSON.stringify({ ...validCaptureManifest(), id: "capture-1" }),
      strings.workbench.designIndex.captureInvalidManifest,
    ],
    [
      "a non-scenario source",
      JSON.stringify({
        ...validCaptureManifest(),
        source: { ...validCaptureManifest().source, kind: "browser" },
      }),
      strings.workbench.designIndex.captureScenarioRequired,
    ],
    [
      "an external URL with an unsafe scheme",
      JSON.stringify({
        ...validCaptureManifest(),
        source: { kind: "url", url: "javascript:alert(1)" },
      }),
      strings.workbench.designIndex.captureUrlRequired,
    ],
    [
      "an external URL with embedded credentials",
      JSON.stringify({
        ...validCaptureManifest(),
        source: { kind: "url", url: "https://user:secret@example.test/" },
      }),
      strings.workbench.designIndex.captureUrlRequired,
    ],
    [
      "an empty scenario",
      JSON.stringify({
        ...validCaptureManifest(),
        source: { ...validCaptureManifest().source, scenario: "" },
      }),
      strings.workbench.designIndex.captureScenarioRequired,
    ],
    [
      "a non-string revision",
      JSON.stringify({
        ...validCaptureManifest(),
        source: { ...validCaptureManifest().source, revision: 7 },
      }),
      strings.workbench.designIndex.captureScenarioRequired,
    ],
    [
      "an invalid timestamp",
      JSON.stringify({ ...validCaptureManifest(), captured_at: "yesterday" }),
      strings.workbench.designIndex.captureViewportRequired,
    ],
    [
      "a non-positive viewport",
      JSON.stringify({ ...validCaptureManifest(), viewport: { width: 0, height: 720 } }),
      strings.workbench.designIndex.captureViewportRequired,
    ],
    [
      "incomplete redaction",
      JSON.stringify({ ...validCaptureManifest(), privacy: { redaction_status: "partial" } }),
      strings.workbench.designIndex.captureRedactionRequired,
    ],
    [
      "a malformed privacy flag",
      JSON.stringify({
        ...validCaptureManifest(),
        privacy: { redaction_status: "complete", external: "yes" },
      }),
      strings.workbench.designIndex.captureInvalidManifest,
    ],
    [
      "a missing lens",
      JSON.stringify({
        ...validCaptureManifest(),
        lenses: { ...validCaptureManifest().lenses, L4: undefined },
      }),
      strings.workbench.designIndex.captureLensInvalid,
    ],
    [
      "an unsupported lens status",
      JSON.stringify({
        ...validCaptureManifest(),
        lenses: { ...validCaptureManifest().lenses, L2: { status: "unknown" } },
      }),
      strings.workbench.designIndex.captureLensInvalid,
    ],
    [
      "a partial lens without a reason",
      JSON.stringify({
        ...validCaptureManifest(),
        lenses: { ...validCaptureManifest().lenses, L3: { status: "partial" } },
      }),
      strings.workbench.designIndex.captureLensInvalid,
    ],
    [
      "an invalid artifact declaration",
      JSON.stringify({ ...validCaptureManifest(), artifacts: [null] }),
      strings.workbench.designIndex.captureArtifactInvalid,
    ],
    [
      "a path traversal artifact",
      JSON.stringify({
        ...validCaptureManifest(),
        artifacts: [
          {
            kind: "pixels",
            path: "../screen.png",
            media_type: "image/png",
            size_bytes: 1,
            sha256: "a".repeat(64),
          },
        ],
      }),
      strings.workbench.designIndex.captureArtifactInvalid,
    ],
    [
      "an empty artifact list",
      JSON.stringify({ ...validCaptureManifest(), artifacts: [] }),
      strings.workbench.designIndex.captureArtifactsRequired,
    ],
    [
      "optional privacy and source metadata",
      JSON.stringify({
        ...validCaptureManifest(),
        source: { ...validCaptureManifest().source, revision: "r1" },
        privacy: { redaction_status: "complete", external: true, ephemeral: false },
      }),
      strings.workbench.designIndex.captureArtifactsRequired,
    ],
    [
      "a documented partial lens",
      JSON.stringify({
        ...validCaptureManifest(),
        lenses: {
          ...validCaptureManifest().lenses,
          L2: { status: "partial", reason: "Not available in this capture." },
        },
      }),
      strings.workbench.designIndex.captureArtifactsRequired,
    ],
  ] as const)(
    "rejects %s without mutating workspace data",
    async (_label, manifestText, expectedError) => {
      const manifestFile = new File([manifestText], "capture.json", { type: "application/json" });
      const artifactFile = new File(["unused"], "unused.bin");
      renderWithProviders(<DesignIndexPage />);
      await screen.findByText(WORKSPACE_NAME);
      fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.manifest), {
        target: { files: [manifestFile] },
      });
      fireEvent.change(screen.getByLabelText(DESIGN_PATH_COPY.artifacts), {
        target: { files: [artifactFile] },
      });
      fireEvent.click(screen.getByRole("button", { name: DESIGN_PATH_COPY.createRevision }));

      expect(await screen.findByText(expectedError)).toBeInTheDocument();
      expect(createWorkspace).not.toHaveBeenCalled();
      expect(uploadWorkspaceAsset).not.toHaveBeenCalled();
    },
  );

  it("shows a loading state while the workspace list is pending", () => {
    vi.mocked(workspaceHook.useWorkspaces).mockReturnValue(
      queryResult<WorkspaceSummary[]>(undefined, { isLoading: true }),
    );
    renderWithProviders(<DesignIndexPage />);
    expect(screen.getByTestId("design-index-loading")).toBeInTheDocument();
  });

  it("shows an honest empty state when no authored workspace exists", async () => {
    vi.mocked(workspaceHook.useWorkspaces).mockReturnValue(queryResult([]));
    renderWithProviders(<DesignIndexPage />);
    expect(await screen.findByText(strings.workbench.designIndex.emptyTitle)).toBeInTheDocument();
    expect(screen.getByText(strings.workbench.designIndex.noTemplates)).toBeInTheDocument();
  });

  it("labels imported and forked workspace provenance in the saved shelf", async () => {
    vi.mocked(workspaceHook.useWorkspaces).mockReturnValue(
      queryResult([
        {
          ...workspaces[0]!,
          id: "ws_imported",
          name: "Imported capture",
          provenance: WorkspaceProvenance.IMPORTED,
          pageCount: 1,
          displayCount: 1,
          stateCount: 1,
        },
        {
          ...workspaces[0]!,
          id: "ws_forked",
          name: "Forked design",
          provenance: WorkspaceProvenance.FORKED,
        },
      ]),
    );
    renderWithProviders(<DesignIndexPage />);
    expect(await screen.findAllByTestId("design-workspace-row")).toHaveLength(2);
    expect(screen.getByText(strings.workbench.designIndex.provenanceImported)).toBeInTheDocument();
    expect(screen.getByText(strings.workbench.designIndex.provenanceForked)).toBeInTheDocument();
  });

  it("reports an unavailable workspace service instead of an empty list", async () => {
    vi.mocked(workspaceHook.useWorkspaces).mockReturnValue(
      queryResult<WorkspaceSummary[]>(undefined, { isError: true }),
    );
    renderWithProviders(<DesignIndexPage />);
    expect(await screen.findByText(strings.workbench.designIndex.errorTitle)).toBeInTheDocument();
  });
});
