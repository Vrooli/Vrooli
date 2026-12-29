import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { DICTATION_SCRIPTS } from "./scripts";

const { delay } = vi.hoisted(() => ({ delay: vi.fn(() => false) }));
vi.mock("react-router-dom", async original => ({
  ...await original<typeof import("react-router-dom")>(),
  useOutletContext: () => ({ shouldDelayPageChange: delay }),
}));

// Stub the recorder so the page test never touches the streaming provider; the
// button hands the page a fixed captured clip.
vi.mock("./DictationRecorder", () => ({
  DictationRecorder: ({ onCaptured, onTranscript, onTurnStart }: {
    onCaptured: (clip: unknown) => void;
    onTranscript: (text: string) => void;
    onTurnStart: () => void;
  }) => (<>
    <button type="button" data-testid="mock-start" onClick={onTurnStart}>start</button>
    <button type="button" data-testid="mock-transcript" onClick={() => onTranscript("new transcript")}>finish</button>
    <button
      type="button"
      data-testid="mock-capture"
      onClick={() =>
        onCaptured({
          audio: new Uint8Array([1, 2, 3, 4]),
          durationMs: 1_000,
          sampleRateHz: 16_000,
          transcript: "captured words",
        })
      }
    >
      capture
    </button>
  </>),
}));

const createClip = vi.fn();
const listClips = vi.fn();
vi.mock("./clipStore", () => ({
  corpusKey: ["dictation", "local-corpus"],
  createClip: (a: unknown) => createClip(a),
  listClips: () => listClips(),
}));
vi.mock("../../services/sttEngines", () => ({
  getRouteEvidence: () => Promise.resolve({ routeId: "local-default", eligibleRouteIds: ["local-default"] }),
}));

const pushToast = vi.fn();
vi.mock("@vrooli/react-component-library/ToastManager/1", () => ({
  useToastActions: () => ({ push: (...args: unknown[]) => pushToast(...args) }),
}));

import { DictationStudioPage } from "./DictationStudioPage";

beforeEach(() => {
  vi.clearAllMocks();
  delay.mockReturnValue(false);
  createClip.mockResolvedValue({ id: "c1" });
  listClips.mockResolvedValue([]);
});
afterEach(cleanup);

describe("DictationStudioPage", () => {
  it("renders the three tabs and has no a11y violations", async () => {
    const { container } = renderWithProviders(
      <main>
        <DictationStudioPage />
      </main>,
    );
    expect(screen.getByRole("tab", { name: strings.dictationStudio.tabRecord })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: strings.dictationStudio.tabCorpus })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: strings.dictationStudio.tabLab })).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it("captures a turn, pre-fills the transcript, and saves a free-form clip", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationStudioPage />);

    // Save is disabled before any capture.
    expect(screen.getByTestId(selectors.dictationStudio.saveClip)).toBeDisabled();

    await user.click(screen.getByTestId("mock-capture"));
    await waitFor(() =>
      expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue("captured words"),
    );

    await user.click(screen.getByTestId(selectors.dictationStudio.saveClip));
    await waitFor(() =>
      expect(createClip).toHaveBeenCalledWith(
        expect.objectContaining({
          referenceText: "captured words",
          transcript: "captured words",
          sampleRateHz: 16_000,
          source: "free",
        }),
      ),
    );
    expect(pushToast).toHaveBeenCalled();
  });

  it("keeps a failed save editable, hides storage internals and accepts an explicit retry", async () => {
    const user = userEvent.setup();
    createClip.mockRejectedValueOnce(new Error("private storage detail"));
    renderWithProviders(<DictationStudioPage />);
    await user.click(screen.getByTestId("mock-capture"));
    const save = screen.getByTestId(selectors.dictationStudio.saveClip);
    await user.click(save);
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.dictationStudio.storageError);
    expect(document.body).not.toHaveTextContent("private storage detail");
    expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue("captured words");
    await user.click(save);
    await waitFor(() => expect(save).toBeDisabled());
    expect(createClip).toHaveBeenCalledTimes(2);
    expect(pushToast).toHaveBeenCalledTimes(1);
  });

  it("marks scripted captures with the scripted source and prompt text", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationStudioPage />);

    await user.click(screen.getByRole("button", { name: strings.dictationStudio.modeScripted }));
    await user.type(screen.getByTestId(selectors.dictationStudio.promptInput), "read this aloud");
    await user.click(screen.getByTestId("mock-capture"));

    await waitFor(() =>
      expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue("read this aloud"),
    );
    await user.click(screen.getByTestId(selectors.dictationStudio.saveClip));
    await waitFor(() =>
      expect(createClip).toHaveBeenCalledWith(
        expect.objectContaining({ referenceText: "read this aloud", source: "scripted" }),
      ),
    );
  });

  it("selects a built-in script, pre-fills prompt text, and applies recommended tags", async () => {
    const user = userEvent.setup();
    const script = DICTATION_SCRIPTS[0]!;
    renderWithProviders(<DictationStudioPage />);

    await user.click(screen.getByRole("button", { name: strings.dictationStudio.modeScripted }));
    await user.selectOptions(screen.getByTestId(selectors.dictationStudio.scriptPicker), script.id);

    expect(screen.getByTestId(selectors.dictationStudio.promptInput)).toHaveValue(script.text);
    expect(screen.getByTestId(selectors.dictationStudio.promptInput)).toHaveAttribute("readonly");
    expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue(script.text);
    expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveAttribute("readonly");
    for (const tag of script.tags) {
      expect(screen.getByText(tag)).toBeInTheDocument();
    }

    await user.click(screen.getByTestId("mock-capture"));
    await waitFor(() =>
      expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue(script.text),
    );
    await user.click(screen.getByTestId(selectors.dictationStudio.saveClip));

    await waitFor(() =>
      expect(createClip).toHaveBeenCalledWith(
        expect.objectContaining({ referenceText: script.text, tags: script.tags, source: "scripted" }),
      ),
    );
  });

  it("switches to the Corpus tab and lists clips", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationStudioPage />);
    await user.click(screen.getByRole("tab", { name: strings.dictationStudio.tabCorpus }));
    await waitFor(() => expect(listClips).toHaveBeenCalled());
    expect(await screen.findByText(strings.dictationStudio.corpusEmpty)).toBeInTheDocument();
  });

  it("switches to the Experiment Lab tab", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationStudioPage />);
    await user.click(screen.getByRole("tab", { name: strings.dictationStudio.tabLab }));
    expect(await screen.findByTestId(selectors.dictationStudio.routeEvidence)).toHaveTextContent("local-default");
    expect(await screen.findByText(strings.dictationStudio.corpusEmpty)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.dictationStudio.startExperiment)).not.toBeInTheDocument();
  });

  it("disables stale saves when a new turn returns text without its own recording", () => {
    renderWithProviders(<DictationStudioPage />);
    fireEvent.click(screen.getByTestId("mock-capture"));
    const save = screen.getByTestId(selectors.dictationStudio.saveClip);
    expect(save).toBeEnabled();
    fireEvent.click(screen.getByTestId("mock-start"));
    fireEvent.click(screen.getByTestId("mock-transcript"));
    expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue("new transcript");
    expect(save).toBeDisabled();
    expect(createClip).not.toHaveBeenCalled();
  });

  it("keeps a scripted prompt when the stream returns different words and allows switching back", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DictationStudioPage />);
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.modeScripted }));
    await user.type(screen.getByTestId(selectors.dictationStudio.promptInput), "prompt");
    await user.click(screen.getByTestId("mock-transcript"));
    expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue("prompt");
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.modeFree }));
    expect(screen.queryByTestId(selectors.dictationStudio.promptInput)).toBeNull();
  });

  it("guards keyboard and pointer navigation during the same pending save", async () => {
    delay.mockReturnValue(true);
    renderWithProviders(<DictationStudioPage />);
    const record = screen.getByRole("tab", { name: strings.dictationStudio.tabRecord });
    const lab = screen.getByRole("tab", { name: strings.dictationStudio.tabLab });
    for (const key of ["ArrowRight", "End", "ArrowLeft"]) {
      expect(fireEvent.keyDown(record, { key })).toBe(false);
    }
    fireEvent.click(lab);
    expect(record).toHaveAttribute("aria-selected", "true");
    delay.mockReturnValue(false);
    fireEvent.click(lab);
    expect(await screen.findByTestId(selectors.dictationStudio.routeEvidence)).toBeVisible();
  });
});
