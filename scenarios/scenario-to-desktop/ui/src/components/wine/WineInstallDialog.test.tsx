import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { WineInstallDialog } from "./WineInstallDialog";

const mocks = vi.hoisted(() => ({
  checkingWine: false,
  wineCheck: null as null | Record<string, unknown>,
  installStatus: null as null | Record<string, unknown>,
  mutate: vi.fn(),
  invalidateQueries: vi.fn(),
}));

vi.mock("@tanstack/react-query", () => ({
  useQuery: ({ queryKey }: { queryKey: string[] }) =>
    queryKey[0] === "wine-check"
      ? { data: mocks.wineCheck, isLoading: mocks.checkingWine }
      : { data: mocks.installStatus },
  useMutation: () => ({
    mutate: mocks.mutate,
    isPending: false,
    isError: false,
    error: null,
  }),
  useQueryClient: () => ({ invalidateQueries: mocks.invalidateQueries }),
}));

const onClose = vi.fn();
const onInstallComplete = vi.fn();

function renderDialog() {
  return render(
    <WineInstallDialog
      onClose={onClose}
      onInstallComplete={onInstallComplete}
    />,
  );
}

describe("WineInstallDialog modal states", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.checkingWine = false;
    mocks.wineCheck = null;
    mocks.installStatus = null;
  });

  it("shows the checking state as a single non-dismissible modal", () => {
    mocks.checkingWine = true;
    renderDialog();

    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    expect(screen.getByRole("dialog", { name: "Checking Wine status" })).toBeInTheDocument();
    expect(screen.getByText("Checking Wine status...")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /close/i })).not.toBeInTheDocument();
  });

  it("shows the already-installed state with its continue action", () => {
    mocks.wineCheck = { installed: true, version: "Wine 9" };
    renderDialog();

    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    expect(screen.getByRole("dialog", { name: "Wine is Installed" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("shows active installation progress without allowing dismissal", () => {
    mocks.installStatus = {
      status: "installing",
      method: "flatpak",
      log: ["Installing"],
      errorLog: [],
    };
    renderDialog();

    const dialog = screen.getByRole("dialog", { name: "Installing Wine..." });
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    fireEvent.keyDown(document, { key: "Escape" });
    fireEvent.click(screen.getByTestId("overlays.dialog.backdrop"));
    expect(dialog).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("shows install choices, selects a method, then starts that method", () => {
    mocks.wineCheck = {
      installed: false,
      recommendedMethod: "appimage",
      installMethods: [
        {
          id: "appimage",
          name: "AppImage",
          description: "Portable install",
          estimated: "2 minutes",
          requiresSudo: false,
          steps: ["Download package"],
        },
      ],
    };
    renderDialog();

    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    expect(screen.getByRole("dialog", { name: "Wine Required for Windows Builds" })).toBeInTheDocument();
    fireEvent.click(screen.getByText("AppImage"));
    expect(screen.getByRole("button", { name: "Continue" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    expect(mocks.mutate).toHaveBeenCalledWith("appimage");
  });
});
