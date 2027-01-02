import { fireEvent, screen, waitFor } from "@testing-library/react";
import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { renderWithProviders as render } from "@vrooli/api-base/testing";

const savedConfig = {
  enabled: true,
  profileIds: ["p1"],
  threshold: 0.65,
  mode: "filter" as const,
  rejectBehavior: "drop" as const,
  fallbackWithoutVerification: false,
  extractionEnabled: true,
  minDecisionSeconds: 2,
  scoreSmoothing: 0.5,
};

vi.mock("../../services/speakerAdmin", () => ({
  getSpeakerStatus: vi.fn(),
  updateSpeakerConfig: vi.fn(),
  unbindSpeakerProfile: vi.fn(),
  deleteSpeakerProfile: vi.fn(),
  enrollSpeakerProfile: vi.fn(),
  listSpeakerProfileClips: vi.fn().mockResolvedValue([]),
  deleteSpeakerProfileClip: vi.fn(),
}));

import { SpeakerVerificationPage } from "./SpeakerVerificationPage";
import { getSpeakerStatus, updateSpeakerConfig, type SpeakerStatus } from "../../services/speakerAdmin";

const savedStatus: SpeakerStatus = {
  config: savedConfig,
  capability: "available",
  capabilityLabel: "Available",
  extractionAvailability: "available",
  resourceReady: true,
  profileConfigured: true,
  profileExists: true,
  profileCount: 1,
  profiles: [{
    id: "p1",
    displayName: "Alice",
    createdAt: "2026-05-17T00:00:00.000Z",
    modelName: "ecapa-tdnn",
    sampleRate: 16000,
    clipCount: 2,
    totalVoicedSeconds: 7.5,
  }],
};

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(getSpeakerStatus).mockResolvedValue(savedStatus);
  vi.mocked(updateSpeakerConfig).mockImplementation(patch => Promise.resolve({ ...savedConfig, ...patch }));
});

function renderWithClient() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<SpeakerVerificationPage />, { queryClient: qc });
}

describe("SpeakerVerificationPage", () => {
  it("keeps edits for retry and never submits an empty threshold", async () => {
    vi.mocked(updateSpeakerConfig).mockRejectedValueOnce(new Error("offline"));
    renderWithClient();
    const threshold = await screen.findByRole("spinbutton");
    const save = screen.getByRole("button", { name: strings.speakerAdmin.saveChanges });
    expect(save).toBeDisabled();
    fireEvent.change(threshold, { target: { value: "" } });
    expect(save).toBeDisabled();
    fireEvent.change(threshold, { target: { value: "0.725" } });
    fireEvent.click(save);
    expect(await screen.findByText(strings.speakerAdmin.configSaveError)).toBeInTheDocument();
    expect(threshold).toHaveValue(0.725);
    vi.mocked(getSpeakerStatus).mockResolvedValue({ ...savedStatus, config: { ...savedConfig, threshold: 0.725 } });
    fireEvent.click(save);
    expect(await screen.findByText(strings.speakerAdmin.configSaved)).toBeInTheDocument();
    expect(save).toBeDisabled();
    expect(vi.mocked(updateSpeakerConfig).mock.calls.map(([patch]) => patch)).toEqual([
      { threshold: 0.725 }, { threshold: 0.725 },
    ]);
  });

  it("renders status + enrolled profile from the speaker service", async () => {
    renderWithClient();
    await waitFor(() =>
      expect(screen.getByTestId(selectors.speakerAdmin.profileName({ id: "p1" }))).toHaveTextContent("Alice"),
    );
    expect(screen.getByTestId(selectors.speakerAdmin.profileModel({ id: "p1" }))).toHaveTextContent("ecapa-tdnn");
    // Profile count chip
    expect(screen.getByText(/1 profile/i)).toBeInTheDocument();
  });

  it.each([
    ["unsupported", strings.speakerAdmin.extractionUnsupported],
    ["unavailable", strings.speakerAdmin.extractionUnavailable],
  ] as const)("blocks a new extraction request when %s", async (extractionAvailability, message) => {
    vi.mocked(getSpeakerStatus).mockResolvedValue({
      ...savedStatus,
      extractionAvailability,
      config: { ...savedConfig, extractionEnabled: false },
    });
    renderWithClient();
    const extraction = await screen.findByRole("checkbox", { name: strings.speakerAdmin.configExtraction });
    expect(screen.getByText(message)).toBeInTheDocument();
    expect(screen.getByText(strings.speakerAdmin.extractionOff)).toBeInTheDocument();
    expect(extraction).toHaveAccessibleDescription(`${message} ${strings.speakerAdmin.extractionHelp}`);
    expect(extraction).not.toBeChecked();
    expect(extraction).toBeDisabled();
  });

  it("preserves a requested preference when the unavailable separator cannot serve it", async () => {
    vi.mocked(getSpeakerStatus).mockResolvedValue({ ...savedStatus, extractionAvailability: "unavailable" });
    renderWithClient();
    const extraction = await screen.findByRole("checkbox", { name: strings.speakerAdmin.configExtraction });
    expect(screen.getByText(strings.speakerAdmin.extractionUnavailable)).toBeInTheDocument();
    expect(screen.getByText(strings.speakerAdmin.extractionRequested)).toBeInTheDocument();
    expect(extraction).toBeChecked();
    expect(extraction).toBeEnabled();
    fireEvent.change(screen.getByRole("spinbutton", { name: /speakerAdmin\.configThreshold/ }), { target: { value: "0.8" } });
    fireEvent.click(screen.getByRole("button", { name: strings.speakerAdmin.saveChanges }));
    await waitFor(() => {
      const [patch] = vi.mocked(updateSpeakerConfig).mock.calls[0] ?? [];
      expect(patch).toEqual({ threshold: 0.8 });
    });
  });

  it("allows turning off a preference while the current separator is unsupported", async () => {
    vi.mocked(getSpeakerStatus).mockResolvedValue({ ...savedStatus, extractionAvailability: "unsupported" });
    renderWithClient();
    fireEvent.click(await screen.findByRole("checkbox", { name: strings.speakerAdmin.configExtraction }));
    fireEvent.click(screen.getByRole("button", { name: strings.speakerAdmin.saveChanges }));
    await waitFor(() => expect(vi.mocked(updateSpeakerConfig).mock.calls[0]?.[0]).toEqual({ extractionEnabled: false }));
  });

  it.each(["available", "unspecified"] as const)("allows opting in when the API reports %s", async (extractionAvailability) => {
    vi.mocked(getSpeakerStatus).mockResolvedValue({
      ...savedStatus,
      extractionAvailability,
      config: { ...savedConfig, extractionEnabled: false },
    });
    renderWithClient();
    const extraction = await screen.findByRole("checkbox", { name: strings.speakerAdmin.configExtraction });
    expect(extraction).toBeEnabled();
    fireEvent.click(extraction);
    fireEvent.click(screen.getByRole("button", { name: strings.speakerAdmin.saveChanges }));
    await waitFor(() => expect(vi.mocked(updateSpeakerConfig).mock.calls[0]?.[0]).toEqual({ extractionEnabled: true }));
  });
});
