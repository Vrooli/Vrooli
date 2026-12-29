import { render, screen, waitFor } from "@/test-utils";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { DesktopAppearancePreview } from "./DesktopAppearancePreview";
import * as api from "../../lib/api";

vi.mock("../../lib/api", async () => {
  const actual = await vi.importActual<typeof import("../../lib/api")>(
    "../../lib/api",
  );
  return {
    ...actual,
    fetchDesktopPreview: vi.fn(),
    getDesktopArtworkPreviewUrl: (scenario: string, file: string) =>
      `/preview/${scenario}/${file}`,
  };
});

const fetchPreviewMock = vi.mocked(api.fetchDesktopPreview);

const basePreview = {
  scenario: "demo",
  display_name: "Demo Studio",
  styling: {
    splashBackgroundStart: "#0b1020",
    splashBackgroundEnd: "#172a45",
    splashTextColor: "#ffffff",
    splashAccentColor: "#00ff88",
  },
  styling_source: "default",
  customized: false,
  artwork: {
    splash: false,
    installer_header: false,
    installer_sidebar: false,
  },
};

describe("DesktopAppearancePreview", () => {
  beforeEach(() => {
    fetchPreviewMock.mockReset();
  });

  it("shows shared defaults and default installer artwork", async () => {
    fetchPreviewMock.mockResolvedValue(basePreview);
    render(<DesktopAppearancePreview scenarioName="demo" />);
    expect(screen.getByText("Loading desktop appearance preview…")).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText("Shared defaults")).toBeInTheDocument();
    });
    expect(screen.getByText("Demo Studio")).toBeInTheDocument();
    expect(
      screen.getByText(/Default branded header and sidebar/),
    ).toBeInTheDocument();
    expect(fetchPreviewMock).toHaveBeenCalledWith("demo");
  });

  it("shows custom artwork previews with accessible labels", async () => {
    fetchPreviewMock.mockResolvedValue({
      ...basePreview,
      styling_source: "custom",
      customized: true,
      artwork: { splash: true, installer_header: true, installer_sidebar: true },
    });
    render(<DesktopAppearancePreview scenarioName="demo" />);
    await waitFor(() => {
      expect(screen.getByText("Scenario customization")).toBeInTheDocument();
    });
    expect(screen.getByAltText("Custom splash artwork")).toHaveAttribute(
      "src",
      "/preview/demo/splash.png",
    );
    expect(
      screen.getByAltText("Custom installer header artwork"),
    ).toHaveAttribute("src", "/preview/demo/installerHeader.bmp");
    expect(
      screen.getByAltText("Custom installer sidebar artwork"),
    ).toHaveAttribute("src", "/preview/demo/installerSidebar.bmp");
  });

  it("shows resolved shared defaults beside scenario overrides", async () => {
    fetchPreviewMock.mockResolvedValue({
      ...basePreview,
      styling: {
        splashBackgroundStart: "#17162f",
        splashBackgroundEnd: "#242043",
        splashTextColor: "#f8f6ff",
        splashAccentColor: "#ffd166",
      },
      default_styling: {
        splashBackgroundStart: "#17162f",
        splashBackgroundEnd: "#242043",
        splashTextColor: "#f8f6ff",
        splashAccentColor: "#ffcf70",
      },
      styling_overrides: { splashAccentColor: "#ffd166" },
      styling_source: "custom",
      customized: true,
    });
    render(<DesktopAppearancePreview scenarioName="demo" />);
    await waitFor(() => {
      expect(screen.getByText("Scenario customization")).toBeInTheDocument();
    });
    const overrideRow = screen.getByText(/Scenario override/).closest("li");
    expect(overrideRow).toHaveTextContent("#ffd166");
    expect(overrideRow).toHaveTextContent("#ffcf70");
    expect(screen.getAllByText("Shared default")).toHaveLength(3);
  });

  it("previews shared default installer artwork instead of only describing it", async () => {
    fetchPreviewMock.mockResolvedValue({
      ...basePreview,
      artwork: {
        splash: false,
        installer_header: false,
        installer_sidebar: false,
        splash_source: "shared",
        installer_header_source: "shared",
        installer_sidebar_source: "shared",
      },
    });
    render(<DesktopAppearancePreview scenarioName="demo" />);
    await waitFor(() => {
      expect(
        screen.getByAltText("Shared default installer header artwork"),
      ).toHaveAttribute("src", "/preview/demo/installerHeader.bmp");
    });
    expect(
      screen.getByAltText("Shared default installer sidebar artwork"),
    ).toHaveAttribute("src", "/preview/demo/installerSidebar.bmp");
    expect(screen.getByText("Shared splash branding")).toBeInTheDocument();
  });

  it("surfaces license provenance blockers with a safe action without choosing a license", async () => {
    fetchPreviewMock.mockResolvedValue({
      ...basePreview,
      license_provenance: {
        status: "missing",
        reason:
          "scenario has no explicit publisher license declaration or LICENSE notice",
      },
    });
    render(
      <DesktopAppearancePreview scenarioName="demo" signingEnabled />,
    );
    await waitFor(() => {
      expect(screen.getByText("License provenance")).toBeInTheDocument();
    });
    expect(
      screen.getByText(/Public release readiness blocked/),
    ).toHaveTextContent("missing");
    expect(
      screen.getByText(/scenario has no explicit publisher license declaration/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Private unsigned previews remain available/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Scenario-to-Desktop does not choose a license for you/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Signing is enabled for this build/),
    ).toBeInTheDocument();
    expect(screen.queryByText(/\bMIT\b/)).not.toBeInTheDocument();
  });

  it("reports matched license provenance with its recorded declaration and notice", async () => {
    fetchPreviewMock.mockResolvedValue({
      ...basePreview,
      license: "TEST",
      license_provenance: {
        status: "matched",
        declarations: [
          { source: ".vrooli/service.json#service.license", value: "TEST" },
        ],
        notice: {
          origin: "scenarios/demo/LICENSE",
          sha256: "sha256:abc",
          bytes: 42,
        },
      },
    });
    render(<DesktopAppearancePreview scenarioName="demo" />);
    await waitFor(() => {
      expect(
        screen.getByText(/Explicit declaration/),
      ).toHaveTextContent("TEST");
    });
    expect(screen.getByText(/scenarios\/demo\/LICENSE/)).toBeInTheDocument();
    expect(
      screen.queryByText(/Public release readiness blocked/),
    ).not.toBeInTheDocument();
  });

  it("ignores stale preview responses after the scenario changes", async () => {
    let resolveFirst: ((value: typeof basePreview) => void) | undefined;
    const first = new Promise<typeof basePreview>((resolve) => {
      resolveFirst = resolve;
    });
    fetchPreviewMock.mockImplementation((scenario: string) =>
      scenario === "first"
        ? first
        : Promise.resolve({ ...basePreview, scenario: "second", display_name: "Second" }),
    );
    const view = render(<DesktopAppearancePreview scenarioName="first" />);
    view.rerender(<DesktopAppearancePreview scenarioName="second" />);
    await waitFor(() => {
      expect(screen.getByText("Second")).toBeInTheDocument();
    });
    resolveFirst?.({
      ...basePreview,
      scenario: "first",
      display_name: "First",
    });
    await waitFor(() => {
      expect(screen.queryByText("First")).not.toBeInTheDocument();
    });
    expect(screen.getByText("Second")).toBeInTheDocument();
  });

  it("falls back to safe palette values and explains empty and error states", async () => {
    render(<DesktopAppearancePreview scenarioName=" " />);
    expect(
      screen.getByText("Choose a scenario to preview its desktop appearance."),
    ).toBeInTheDocument();

    fetchPreviewMock.mockResolvedValue({
      ...basePreview,
      styling: {
        ...basePreview.styling,
        splashBackgroundStart: "url(javascript:alert(1))",
      },
    });
    render(<DesktopAppearancePreview scenarioName="unsafe" />);
    await waitFor(() => {
      expect(screen.getAllByText("#17162f").length).toBeGreaterThan(0);
    });

    fetchPreviewMock.mockRejectedValue(new Error("scenario not found"));
    render(<DesktopAppearancePreview scenarioName="missing" />);
    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent("scenario not found");
    });
  });
});
