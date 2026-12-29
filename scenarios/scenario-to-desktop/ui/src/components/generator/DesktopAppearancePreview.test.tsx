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
