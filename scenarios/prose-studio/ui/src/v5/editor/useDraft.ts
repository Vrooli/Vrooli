import { useCallback, useEffect, useRef, useState } from "react";
import { useBlocker, useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { desk, deskKeys, type Piece } from "../desk";
import {
  type Feedback,
  path,
  type Draft,
  errorMessage,
  fetchPiece,
  piecePath,
} from "./data";

export type Workspace = ReturnType<typeof useDraft>;

const checkInputs = ["text", "brief", "format", "source", "situation"] as const;

// One writer per mounted piece. Keystrokes arriving during a PUT belong to
// the next generation. A stale response must never replace that buffer.
export function useDraft(initial: Piece) {
  const cache = useQueryClient();
  const navigate = useNavigate();
  const [session] = useState(() => crypto.randomUUID());
  const [piece, setPiece] = useState(initial);
  const [pending, setPending] = useState<Partial<Draft>>({});
  const [error, setError] = useState("");
  const [remote, setRemote] = useState<Piece>();
  const [busy, setBusy] = useState(false);
  const saved = useRef(initial);
  const edits = useRef<Partial<Draft>>({});
  const writing = useRef<Promise<void>>();
  const base = piecePath(initial.id);
  const dirty = Object.keys(pending).length > 0;
  const blocked = useBlocker(dirty || busy);
  const commit = useCallback(
    (next: Piece) => {
      const previous = saved.current;
      const keepChecks =
        next.currentChecks === undefined &&
        previous.currentChecks !== undefined &&
        checkInputs.every((key) => next[key] === previous[key]);
      const committed =
        keepChecks
          ? { ...next, currentChecks: previous.currentChecks }
          : next;
      saved.current = committed;
      setPiece(committed);
      cache.setQueryData(deskKeys.piece(committed.id), committed);
      void cache.invalidateQueries({
        queryKey: deskKeys.all,
        refetchType: "active",
        predicate: (q) =>
          q.queryKey.length !== 3 ||
          q.queryKey[1] !== "piece" ||
          q.queryKey[2] !== committed.id,
      });
    },
    [cache],
  );
  useEffect(() => {
    if (
      !busy &&
      !dirty &&
      !error &&
      initial.generation > saved.current.generation
    ) {
      saved.current = initial;
      setPiece(initial);
    }
  }, [initial, busy, dirty, error]);
  const edit = useCallback((change: Partial<Draft>) => {
    edits.current = { ...edits.current, ...change };
    setPending(edits.current);
  }, []);
  const fail = useCallback(
    async (e: unknown) => {
      setError(errorMessage(e));
      if (
        e instanceof Error &&
        "status" in e &&
        (e.status === 412 || e.status === 409)
      ) {
        try {
          setRemote(await fetchPiece(initial.id));
        } catch {
          /* keep the original error and retry action */
        }
      }
    },
    [initial.id],
  );
  const flush = useCallback(async () => {
    if (!writing.current) {
      writing.current = (async () => {
        while (Object.keys(edits.current).length) {
          const sent = edits.current;
          const result = await desk<Piece>(
            base + "/working",
            "PUT",
            { ...sent, session },
            saved.current.generation,
            crypto.randomUUID(),
          );
          const rest: Partial<Draft> = Object.fromEntries(
            Object.entries(edits.current).filter(
              ([key, value]) => value !== sent[key as keyof Draft],
            ),
          );
          edits.current = rest;
          setPending(rest);
          commit(result);
        }
      })().finally(() => {
        writing.current = undefined;
      });
    }
    await writing.current;
    return saved.current;
  }, [session, commit, base, initial.id]);
  useEffect(() => {
    if (!dirty || error || busy) return;
    const timer = setTimeout(
      () => {
        void flush().catch(fail);
      },
      blocked.state === "blocked" ? 0 : 480,
    );
    return () => clearTimeout(timer);
  }, [dirty, pending, error, busy, flush, fail, blocked.state]);
  useEffect(() => {
    if (blocked.state === "blocked") {
      if (error) blocked.reset();
      else if (!dirty && !busy) blocked.proceed();
    }
  }, [blocked, error, busy, dirty]);
  useEffect(() => {
    if (!dirty) return;
    function warn(e: BeforeUnloadEvent) {
      e.preventDefault();
    }
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  const lock = useRef(false);
  function run(operation: (current: Piece) => Promise<void>) {
    if (lock.current || remote) return;
    lock.current = true;
    setBusy(true);
    setError("");
    void flush()
      .then(operation)
      .catch(fail)
      .finally(() => {
        lock.current = false;
        setBusy(false);
      });
  }
  function save(
    endpoint: string,
    body: unknown,
    after?: (next: Piece) => void,
    method = "POST",
  ) {
    run(async (current) => {
      const next = await desk<Piece>(
        base + endpoint,
        method,
        body,
        current.generation,
        crypto.randomUUID(),
      );
      commit(next);
      after?.(next);
    });
  }
  function propose(candidate: string, message: string, passage?: string) {
    run(async (current) => {
      const request = await desk<Feedback>(
        base + "/requests",
        "POST",
        { message, candidate, passage, count: 1 },
        current.generation,
        crypto.randomUUID(),
      );
      cache.setQueryData(["feedback", request.id], request);
      commit(await fetchPiece(initial.id));
      await navigate(
        path(initial.id, "revise?request=" + encodeURIComponent(request.id)),
      );
    });
  }
  function resolve(useLocal: boolean) {
    if (!remote) return;
    if (!useLocal) {
      edits.current = {};
      setPending({});
    }
    commit(remote);
    setRemote(undefined);
    setError("");
  }
  return {
    piece: { ...piece, ...pending },
    saved: piece,
    edit,
    save,
    commit,
    run,
    dirty,
    busy,
    error,
    remote,
    propose,
    resolve,
    clear: () => setError(""),
  };
}
