import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";

vi.mock("../api/destinations", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../api/destinations")>()),
  listDestinations: vi.fn(),
  getDestinationUsage: vi.fn(),
  createDestination: vi.fn(),
  updateDestination: vi.fn(),
  deleteDestination: vi.fn(),
}));

import * as api from "../api/destinations";
import { BackendKind, CapPolicy, UsageState } from "../api/destinations";
import { DestinationsPage } from "./DestinationsPage";

const dest = {
  id: "d1",
  name: "local",
  backendKind: BackendKind.FILESYSTEM,
  location: "/var/backups",
  capBytes: 100n * 1024n ** 3n,
  capPolicy: CapPolicy.ALERT_BLOCK,
  encryptionAlgorithm: "AES256-GCM",
  secretRef: "vrooli/kopia/d1:repository-passphrase",
  usageBytes: 10n * 1024n ** 3n,
  usageState: UsageState.WITHIN,
};

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.listDestinations).mockResolvedValue([dest] as never);
  vi.mocked(api.getDestinationUsage).mockResolvedValue({
    usageBytes: dest.usageBytes,
    capBytes: dest.capBytes,
    usageState: dest.usageState,
    capPolicy: dest.capPolicy,
  } as never);
  vi.mocked(api.createDestination).mockResolvedValue({ id: "d2" } as never);
  vi.mocked(api.deleteDestination).mockResolvedValue(undefined);
});

afterEach(() => cleanup());

describe("DestinationsPage", () => {
  it("lists destinations with their secret reference shown read-only", async () => {
    renderWithProviders(<DestinationsPage />);
    const row = await screen.findByTestId(selectors.destinations.row({ id: "d1" }));
    expect(row).toHaveTextContent("vrooli/kopia/d1:repository-passphrase");
  });

  it("uses live repository usage instead of the stale catalog value", async () => {
    vi.mocked(api.listDestinations).mockResolvedValue([
      { ...dest, usageBytes: 0n, usageState: UsageState.UNSPECIFIED },
    ] as never);
    vi.mocked(api.getDestinationUsage).mockResolvedValue({
      usageBytes: 10n * 1024n ** 3n,
      capBytes: 100n * 1024n ** 3n,
      usageState: UsageState.WITHIN,
      capPolicy: CapPolicy.ALERT_BLOCK,
    } as never);
    renderWithProviders(<DestinationsPage />);
    await screen.findByTestId(selectors.destinations.row({ id: "d1" }));
    expect(await screen.findByRole("progressbar", { name: /within/i })).toBeInTheDocument();
    expect(api.getDestinationUsage).toHaveBeenCalledWith("d1");
  });

  it("requires name and location before creating", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DestinationsPage />);
    await user.click(screen.getByTestId(selectors.destinations.createButton));
    await user.click(screen.getByTestId(selectors.destinations.formSubmit));
    expect(screen.getByText(strings.destinations.nameRequired)).toBeInTheDocument();
    expect(api.createDestination).not.toHaveBeenCalled();
  });

  it("creates a destination, converting the GB cap to bytes", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DestinationsPage />);
    await user.click(screen.getByTestId(selectors.destinations.createButton));
    await user.type(screen.getByTestId(selectors.destinations.formName), "offsite");
    await user.type(screen.getByTestId(selectors.destinations.formLocation), "s3://bucket/dbm");
    const cap = screen.getByTestId(selectors.destinations.formCap);
    await user.clear(cap);
    await user.type(cap, "2");
    await user.click(screen.getByTestId(selectors.destinations.formSubmit));
    expect(api.createDestination).toHaveBeenCalledWith(
      expect.objectContaining({ name: "offsite", location: "s3://bucket/dbm", capBytes: 2n * 1024n ** 3n }),
    );
  });

  it("previews the derived kopia repository path for a filesystem destination", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DestinationsPage />);
    await user.click(screen.getByTestId(selectors.destinations.createButton));
    await user.type(screen.getByTestId(selectors.destinations.formName), "elements-local");
    await user.type(screen.getByTestId(selectors.destinations.formLocation), "/media/usb/vrooli-backups");
    const preview = await screen.findByTestId(selectors.destinations.formRepoPreview);
    expect(preview).toHaveTextContent("/media/usb/vrooli-backups/repositories/elements-local.kopia");
  });

  it("rejects a non-slug destination name", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DestinationsPage />);
    await user.click(screen.getByTestId(selectors.destinations.createButton));
    await user.type(screen.getByTestId(selectors.destinations.formName), "Elements Local");
    await user.type(screen.getByTestId(selectors.destinations.formLocation), "/media/usb");
    await user.click(screen.getByTestId(selectors.destinations.formSubmit));
    expect(screen.getByText(strings.destinations.nameInvalid)).toBeInTheDocument();
    expect(api.createDestination).not.toHaveBeenCalled();
  });

  it("shows the nested repository path on a destination row", async () => {
    vi.mocked(api.listDestinations).mockResolvedValue([
      { ...dest, repositoryLocation: "/var/backups/repositories/local.kopia" },
    ] as never);
    renderWithProviders(<DestinationsPage />);
    const row = await screen.findByTestId(selectors.destinations.row({ id: "d1" }));
    expect(row).toHaveTextContent("/var/backups/repositories/local.kopia");
  });

  it("locks the submitted scope, reports failure, and clears it on cancellation", async () => {
    const user = userEvent.setup();
    let fail!: (reason: Error) => void;
    vi.mocked(api.deleteDestination).mockImplementationOnce(() => new Promise((_, reject) => { fail = reject; }));
    renderWithProviders(<DestinationsPage />);
    const open = await screen.findByTestId(selectors.destinations.deleteButton);
    await user.click(open);
    const checkbox = screen.getByRole("checkbox", { name: strings.destinations.deleteRepo });
    await user.click(checkbox);
    await user.click(screen.getByTestId(`${selectors.destinations.deleteConfirmPrefix}-confirm`));
    expect(checkbox).toBeDisabled();
    await user.keyboard("{Escape}");
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    fail(new Error("Destination still in use"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Destination still in use");
    expect(checkbox).toBeChecked();
    expect(checkbox).toBeEnabled();
    await user.click(screen.getByTestId(`${selectors.destinations.deleteConfirmPrefix}-cancel`));
    await user.click(open);
    expect(screen.getByRole("checkbox", { name: strings.destinations.deleteRepo })).not.toBeChecked();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    await user.click(screen.getByTestId(`${selectors.destinations.deleteConfirmPrefix}-confirm`));
    expect(api.deleteDestination).toHaveBeenLastCalledWith("d1", false);
  });

  it("passes the delete-repository choice through delete", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DestinationsPage />);
    await screen.findByTestId(selectors.destinations.row({ id: "d1" }));
    await user.click(screen.getByTestId(selectors.destinations.deleteButton));
    await user.click(screen.getByTestId(selectors.destinations.deleteRepoToggle));
    await user.click(screen.getByTestId(`${selectors.destinations.deleteConfirmPrefix}-confirm`));
    expect(api.deleteDestination).toHaveBeenCalledWith("d1", true);
  });
});
