import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { installStudioFiles } from "../../test-utils/mocks/studioFiles";
import {
  clearStudioFiles, deleteStudioFile, getStudioFile, getStudioRecording, LAST_DICTATION,
  putStudioFile, recordingSaved, removeDictationAudio, saveDictationAudio, watchRemovedDictation,
} from "./studioFileStore";

let db: ReturnType<typeof installStudioFiles>;
const take = new File(["one"], "take.wav", { type: "audio/wav" });
beforeEach(async () => {
  db = installStudioFiles();
  await clearStudioFiles();
});
afterEach(() => vi.unstubAllGlobals());

describe("Studio recording ownership", () => {
  it("refuses to remove a newer recording with an identical file identity", async () => {
    const older = saveDictationAudio(take);
    expect(await recordingSaved(older)).toBe(true);
    const latest = saveDictationAudio(take);
    expect(await recordingSaved(latest)).toBe(true);
    expect(await removeDictationAudio(older)).toBe("changed");
    expect(await getStudioRecording(LAST_DICTATION)).toEqual(latest);
    expect(await removeDictationAudio(latest)).toBe("removed");
    expect(await getStudioRecording(LAST_DICTATION)).toBeNull();
  });

  it("announces removals after commit and only accepts revisions from peers", async () => {
    const closed = vi.fn();
    const posted = vi.fn();
    let receive: ((event: { data: unknown }) => void) | undefined;
    vi.stubGlobal("BroadcastChannel", class {
      postMessage = posted;
      close = closed;
      set onmessage(fn: typeof receive) { receive = fn; }
    });
    const removed = vi.fn();
    const unsubscribe = watchRemovedDictation(removed);
    receive?.({ data: 56 });
    receive?.({ data: "known" });
    expect(removed).toHaveBeenCalledExactlyOnceWith("known");
    const saved = saveDictationAudio(take);
    await recordingSaved(saved);
    db.faults.rollback = true;
    expect(await removeDictationAudio(saved)).toBe("failed");
    expect(posted).not.toHaveBeenCalled();
    expect(db.read(LAST_DICTATION)).toEqual(saved);
    expect(await removeDictationAudio(saved)).toBe("removed");
    expect(posted).toHaveBeenCalledExactlyOnceWith(saved.revision);
    unsubscribe();
    expect(closed).toHaveBeenCalledTimes(2);
  });

  it.each([take, new Blob(["sound"], { type: "audio/wav" })])("migrates a legacy file once", async file => {
    db.write(LAST_DICTATION, file);
    const loaded = await getStudioRecording(LAST_DICTATION);
    expect(loaded?.file).toBeInstanceOf(File);
    expect(loaded?.revision).toBeTruthy();
    expect(await getStudioRecording(LAST_DICTATION)).toEqual(loaded);
    expect(db.read(LAST_DICTATION)).toEqual(loaded);
  });

  it("preserves legacy playback without granting deletion after a failed migration", async () => {
    db.write(LAST_DICTATION, take);
    db.faults.rollback = true;
    const loaded = await getStudioRecording(LAST_DICTATION);
    if (!loaded) throw new Error("Missing recording");
    expect(loaded.file).toBe(take);
    expect(loaded.revision).toBeUndefined();
    expect(await removeDictationAudio(loaded)).toBe("failed");
  });

  it("retains a temporary take when quota rolls back, never deleting a committed peer", async () => {
    db.write(LAST_DICTATION, { file: take, revision: "peer" });
    db.faults.rollback = true;
    const temporary = saveDictationAudio(take);
    expect(await recordingSaved(temporary)).toBe(false);
    expect(await getStudioRecording(LAST_DICTATION)).toBe(temporary);
    expect(await removeDictationAudio(temporary)).toBe("temporary");
    expect((await getStudioRecording(LAST_DICTATION))?.revision).toBe("peer");
  });

  it("restores a valid result and drops an invalid trace without losing its audio", async () => {
    const result = { text: "transcript", trace: "local" };
    db.write("project", { file: take, result });
    expect(await getStudioRecording("project")).toEqual({ file: take, result });
    db.write("project", { file: take, result: { ...result, trace: 88 } });
    expect(await getStudioRecording("project")).toEqual({ file: take });
    db.write("project", { file: "not audio" });
    expect(await getStudioFile("project")).toBeNull();
  });

  it("supports a temporary file when the browser denies access", async () => {
    db.faults.open = true;
    await putStudioFile("local", take);
    expect(await getStudioFile("local")).toBe(take);
    await deleteStudioFile("local");
    expect(await getStudioFile("local")).toBeNull();
    db.faults.open = false;
    await putStudioFile("local", take);
    expect(db.read("local")).toEqual({ file: take });
    await deleteStudioFile("local");
    expect(db.read("local")).toBeUndefined();
  });
});
