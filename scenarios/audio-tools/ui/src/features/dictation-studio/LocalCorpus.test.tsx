import { Blob as BinaryBlob } from "node:buffer";
import { useState } from "react";
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { renderWithProviders } from "../../test-utils";
import { installStudioFiles } from "../../test-utils/mocks/studioFiles";
import { corpusExport, createClip, currentClip, listClips, prepareClip } from "./clipStore";
import { LocalCorpus } from "./LocalCorpus";

const { route, model, transcribe, push } = vi.hoisted(() => ({
  route: vi.fn(), model: vi.fn(), transcribe: vi.fn(), push: vi.fn(),
}));
vi.mock("../../services/sttEngines", () => ({ getRouteEvidence: route }));
vi.mock("../../services/models", () => ({ resolveModel: model }));
vi.mock("../../audio-integration/api/voice", () => ({ transcribeAudioDetailed: transcribe }));
vi.mock("@vrooli/react-component-library/ToastManager/1", () => ({ useToastActions: () => ({ push }) }));

const labels = strings.dictationStudio;
const ids = selectors.dictationStudio;
const input = {
  audio: Uint8Array.of(2, 0, 4, 0), sampleRateHz: 16000,
  source: "free" as const, tags: [], transcript: "first take", referenceText: "first text",
};
const revision = { ...input, source: "scripted" as const, transcript: "", referenceText: "a new line", tags: ["script"] };
const local = { id: "local-test", readiness: "available", engineIds: ["whisper-local"], providerIds: ["whisper-stt"] };
const urls = vi.fn(() => "blob:private");
const revoked = vi.fn();
let db: ReturnType<typeof installStudioFiles>;

function mount(showLab = false) {
  function Workspace() {
    const [id, select] = useState("");
    const [lab, open] = useState(showLab);
    return <LocalCorpus lab={lab} id={id} select={select} onCompare={() => open(true)} />;
  }
  return renderWithProviders(<Workspace />);
}

const button = (name: string) => screen.getByRole("button", { name });
const editor = () => screen.findByRole("textbox", { name: labels.referenceLabel });

beforeEach(() => {
  db = installStudioFiles();
  vi.stubGlobal("Blob", BinaryBlob);
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL = urls;
    static revokeObjectURL = revoked;
  });
  vi.clearAllMocks();
  route.mockResolvedValue({ routeId: "local-main", eligibleRouteIds: ["local-main"], platform: "linux", condition: "cpu" });
  model.mockResolvedValue({ ok: true, data: { model: local } });
  transcribe.mockResolvedValue({ text: input.referenceText, speakerPolicy: "applied" });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Corpus", () => {
  it("separates notes from clips, orders identical timestamps deterministically and rejects a stale revision", async () => {
    const first = { ...prepareClip(input), id: "a", savedAt: 20 };
    const second = { ...prepareClip(revision), id: "b", savedAt: 20 };
    db.write("dictate-last", { file: first.wav });
    db.write(["corpus", "b"], second);
    db.write(["corpus", "a"], first);
    expect((await listClips()).map(c => c.id)).toEqual(["a", "b"]);
    await currentClip(first, { referenceText: " revised ", tags: [" local ", "local"] });
    await expect(currentClip(first, "delete")).rejects.toThrow();
    await expect(currentClip(first)).rejects.toThrow();
    expect((await listClips())[0]).toMatchObject({ revision: 2, tags: ["local"], referenceText: "revised" });
    expect(db.read("dictate-last")).toEqual({ file: first.wav });
    await expect(corpusExport([])).rejects.toThrow();
  });

  it("surfaces storage unavailability and refreshes after recovery", async () => {
    db.faults.open = true;
    mount();
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.corpusError);
    db.faults.open = false;
    fireEvent.click(button(labels.refresh));
    await screen.findByText(labels.corpusEmpty);
    db.faults.rollback = true;
    await expect(createClip(input)).rejects.toThrow();
    expect(await listClips()).toEqual([]);
    db.write(["corpus", "bad"], { ...prepareClip(input), wav: null });
    await expect(listClips()).rejects.toThrow();
  });

  it("requires a saved reference, edits tags and revokes the previous playback URL", async () => {
    const user = userEvent.setup();
    await createClip(input);
    const view = mount();
    const reference = await editor();
    expect(reference).toHaveValue(input.referenceText);
    expect(button(labels.saveChanges)).toBeDisabled();
    await user.clear(reference);
    expect(button(labels.saveChanges)).toBeDisabled();
    expect(button(labels.compareLocal)).toBeDisabled();
    await user.type(reference, "corrected");
    await user.type(screen.getByTestId(ids.tagInput), "speech{Enter}");
    await user.click(button(labels.saveChanges));
    await waitFor(() => expect(push).toHaveBeenCalledWith({ title: labels.saveSuccess }));
    expect((await listClips())[0]).toMatchObject({ tags: ["speech"], referenceText: "corrected" });
    expect(button(labels.compareLocal)).toBeEnabled();
    expect(screen.getByTestId(ids.reviewAudio)).toHaveAttribute("src", "blob:private");
    view.unmount();
    expect(revoked).toHaveBeenCalledWith("blob:private");
  });

  it("supports both clip pickers, cancels deletion and deletes only on confirmation", async () => {
    await createClip(input);
    await createClip(revision);
    mount();
    const rows = await listClips();
    const free = rows.find(c => c.source === "free");
    const scripted = rows.find(c => c.source === "scripted");
    if (!free || !scripted) throw new Error("Missing clip");
    await editor();
    fireEvent.click(screen.getByTestId(ids.clipRow({ id: scripted.id })).querySelector("button")!);
    expect(await editor()).toHaveValue(scripted.referenceText);
    fireEvent.change(screen.getByRole("combobox"), { target: { value: free.id } });
    expect(await editor()).toHaveValue(free.referenceText);
    fireEvent.click(screen.getByTestId(ids.clipDelete({ id: free.id })));
    fireEvent.click(button(labels.cancel));
    expect(await listClips()).toHaveLength(2);
    fireEvent.click(button(labels.deleteClip));
    fireEvent.click(button(labels.confirmDelete));
    await waitFor(() => expect(push).toHaveBeenCalledWith({ title: labels.clipDeleted }));
    expect(await listClips()).toEqual([scripted]);
  });

  it("blocks edits and export if storage changed behind the visible selection", async () => {
    await createClip(input);
    mount();
    const reference = await editor();
    const [original] = await listClips();
    if (!original) throw new Error("Missing clip");
    await currentClip(original, { referenceText: "revised elsewhere", tags: [] });
    fireEvent.change(reference, { target: { value: "my version" } });
    fireEvent.click(button(labels.saveChanges));
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.storageError);
    fireEvent.click(button(labels.exportCorpus));
    await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(2));
    expect((await listClips())[0]?.referenceText).toBe("revised elsewhere");
  });

  it("exports exactly once after an explicit click and never invokes recognition", async () => {
    await createClip(input);
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    try {
      mount();
      await editor();
      expect(click).not.toHaveBeenCalled();
      fireEvent.click(button(labels.exportCorpus));
      await waitFor(() => expect(click).toHaveBeenCalledOnce());
      expect(click.mock.contexts[0]).toMatchObject({ download: "pan-corpus.json" });
      expect(transcribe).not.toHaveBeenCalled();
    } finally {
      click.mockRestore();
    }
  });
});

describe("Experiment Lab", () => {
  it("refreshes unavailable route evidence without invoking replay", async () => {
    route.mockRejectedValueOnce(new Error("private")).mockResolvedValueOnce({
      fallback: true, eligibleRouteIds: [], routeId: "", ruleSha256: "abc",
    });
    mount(true);
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.routeUnavailable);
    fireEvent.click(screen.getAllByRole("button", { name: labels.refresh })[0]!);
    const evidence = await screen.findByTestId(ids.routeEvidence);
    expect(evidence).toHaveTextContent(labels.routeFallback);
    expect(evidence).toHaveTextContent("abc");
    expect(transcribe).not.toHaveBeenCalled();
  });

  it("compares the selected clip only against a pinned local replay", async () => {
    await createClip(input);
    mount();
    await editor();
    fireEvent.click(button(labels.compareLocal));
    expect(await screen.findByTestId(ids.routeEvidence)).toHaveTextContent("local-main");
    expect(model).not.toHaveBeenCalled();
    fireEvent.click(button(labels.startExperiment));
    await screen.findByText(labels.exactMatch);
    const comparison = screen.getByTestId(ids.compareResults);
    expect(comparison).toHaveTextContent(labels.differs);
    expect(comparison).toHaveTextContent(local.id);
    expect(transcribe).toHaveBeenCalledExactlyOnceWith(expect.any(BinaryBlob), "en", {
      providerTier: "local", providerId: "whisper-stt", modelId: local.id, initialPrompt: undefined,
    }, expect.any(AbortSignal));
    expect((await listClips())[0]?.transcript).toBe(input.transcript);
  });

  it.each([
    ["degraded", labels.replayUnverified, undefined], ["rejected", labels.speakerRejected, undefined],
    ["unknown", labels.replayError, undefined], ["degraded", labels.replayNotIsolated, "separation_unavailable"],
    ["rejected", labels.excludeShortSpeech, "insufficient_speech"],
  ])("withholds text from %s verification (%s)", async (speakerPolicy, message, speakerPolicyCause) => {
    await createClip(input);
    transcribe.mockResolvedValueOnce({ text: "hidden transcript", speakerPolicy, speakerPolicyCause });
    mount(true);
    fireEvent.click(await screen.findByTestId(ids.startExperiment));
    expect(await screen.findByRole("alert")).toHaveTextContent(message);
    expect(document.body).not.toHaveTextContent("hidden transcript");
  });

  it("refuses to send a clip removed during model resolution", async () => {
    await createClip(input);
    mount(true);
    const start = await screen.findByTestId(ids.startExperiment);
    const [clip] = await listClips();
    if (!clip) throw new Error("Missing clip");
    model.mockImplementationOnce(async () => {
      await currentClip(clip, "delete");
      return { ok: true, data: { model: local } };
    });
    fireEvent.click(start);
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.replayError);
    expect(transcribe).not.toHaveBeenCalled();
  });

  it("aborts a replay on cancellation or tab departure and ignores a late result", async () => {
    await createClip(input);
    const view = mount(true);
    let done: (reply: { text: string }) => void = () => {};
    transcribe.mockImplementation(() => new Promise(resolve => { done = resolve; }));
    fireEvent.click(await screen.findByTestId(ids.startExperiment));
    await waitFor(() => expect(transcribe).toHaveBeenCalledOnce());
    fireEvent.click(button(labels.cancel));
    expect(transcribe.mock.calls[0]?.[3]?.aborted).toBe(true);
    await act(async () => { done({ text: "late" }); await Promise.resolve(); });
    expect(screen.getByTestId(ids.compareResults)).not.toHaveTextContent("late");
    fireEvent.click(button(labels.startExperiment));
    await waitFor(() => expect(transcribe).toHaveBeenCalledTimes(2));
    view.unmount();
    expect(transcribe.mock.calls[1]?.[3]?.aborted).toBe(true);
  });
});
