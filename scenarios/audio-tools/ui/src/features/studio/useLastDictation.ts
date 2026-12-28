import { useEffect, useLayoutEffect, useState } from "react";
import { getStudioRecording, LAST_DICTATION, removeDictationAudio, saveDictationAudio, watchRemovedDictation, type StudioRecording } from "./studioFileStore";

interface Take {
  recording: StudioRecording;
  restored: boolean;
  removal?: "confirm" | "pending" | "failed";
}

type Outcome = Exclude<Awaited<ReturnType<typeof removeDictationAudio>>, "failed">;

// undefined reserves the initial restore. A late read cannot resurrect a
// recording after this workspace has captured and removed its own take.
export function useLastDictation() {
  const [state, setState] = useState<Take | Outcome>();
  const [url, setUrl] = useState<string>();
  const take = typeof state === "object" ? state : undefined;
  const recording = take?.recording;
  useEffect(() => {
    let cancelled = false;
    const removed = new Set<string>();
    let restoring = true;
    const stop = watchRemovedDictation(revision => {
      if (restoring) removed.add(revision);
      setState(current => typeof current === "object" && current.recording.revision === revision ? "removed" : current);
    });
    void getStudioRecording(LAST_DICTATION).then(found => {
      restoring = false;
      if (!cancelled && found && !(found.revision && removed.has(found.revision))) {
        setState(current => current ?? { recording: found, restored: true });
      }
      removed.clear();
    });
    return () => { cancelled = true; stop(); };
  }, []);

  useLayoutEffect(() => {
    if (!recording) {
      setUrl(undefined);
      return;
    }
    const src = URL.createObjectURL(recording.file);
    setUrl(src);
    return () => URL.revokeObjectURL(src);
  }, [recording]);

  function save(file: File) {
    setState({ recording: saveDictationAudio(file), restored: false });
  }

  async function remove() {
    if (!take || take.removal !== "confirm") return;
    const pending: Take = { ...take, removal: "pending" };
    setState(pending);
    const result = await removeDictationAudio(take.recording);
    setState(current => {
      if (current !== pending) return current;
      return result === "failed" ? { ...take, removal: "failed" } : result;
    });
  }

  function setConfirmation(removal?: "confirm") {
    setState(current => take && current === take ? { ...take, removal } : current);
  }

  return {
    take, url, save, remove,
    outcome: typeof state === "string" ? state : undefined,
    confirm: () => setConfirmation("confirm"),
    cancel: () => setConfirmation(),
  };
}
