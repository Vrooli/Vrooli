import { useCallback, useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import {
  captureActions,
  claim,
  displayOrigin,
  publicSurface,
  getBrowserHistory,
  navigateBrowser,
  openExtensionPopup,
  RecordingInterrupted,
  release,
  resizeBrowser,
  returnControl,
  sendInput,
  shareTurn,
  surfaceKey,
  surfacesKey,
  takeControl,
  type Claim,
  type Input,
  type Navigation,
  type Recording,
  type Size,
  type Surface,
  type TransportGroup,
} from "../api/surfaces";
import { DeviceControlApiError } from "../api/client";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import type { Viewer } from "./useViewer";
import { InputQueue, isMove } from "./inputQueue";
import { matchesRequest, matchesTurn, type AgentTurn, type TurnRequest } from "./agentTurn";
import { launchDeviceApp } from "../api/deviceControl";

interface Turn {
  claim: Claim;
  commands: InputQueue;
  pointerHeld: boolean;
  lastController?: string;
}

type Operation = "acquire" | "release" | "return" | "start" | "stop" | "navigate" | "viewport";

function valid(receipt: Claim) {
  return (
    !!receipt.lease_id &&
    receipt.driver === "human" &&
    !!receipt.control_id &&
    Date.parse(receipt.lease_expires_at) > Date.now()
  );
}

// The lease only exists in this mounted viewer. The inventory, browser
// history, query cache, logs and saved programs never receive its token.
export function useControl(surface: Surface, viewer: Viewer, onReview: (recording: Recording) => void) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const { id } = surface;
  const [busy, setBusy] = useState<Operation>();
  const [error, setError] = useState<unknown>();
  const [mine, setMine] = useState(false);
  const [ack, setAck] = useState<{ ms: number; count: number }>();
  const [recording, setRecording] = useState<Recording>();
  const [routes, setRoutes] = useState<Partial<Record<TransportGroup, string>>>({});
  const available = surface.kind === "desktop" || surface.kind === "browser" ? undefined : surface.transports;
  function chooseRoute(group: TransportGroup, name: string) {
    if (!turn.current || pending.current || (name && !available?.[group]?.includes(name))) return;
    setRoutes((current) => ({ ...current, [group]: name }));
    setError(undefined);
  }
  const turn = useRef<Turn>();
  const queued = useRef<Input[]>([]);
  const epoch = useRef(0);
  const pending = useRef<Operation>();
  const gate = useRef(viewer.canSend);
  gate.current = viewer.canSend;

  const refresh = useCallback(() => {
    void query.invalidateQueries({ queryKey: surfaceKey(id) });
    void query.invalidateQueries({ queryKey: surfacesKey });
    void query.invalidateQueries({ queryKey: ["sessions"] });
    void query.invalidateQueries({ queryKey: ["recordings", id] });
  }, [id, query]);

  const clear = useCallback(() => {
    epoch.current++;
    turn.current?.commands.close();
    turn.current = undefined;
    pending.current = undefined;
    queued.current = [];
    setMine(false);
    setAck(undefined);
    setRoutes({});
    setRecording(undefined);
    setBusy(undefined);
  }, []);

  const lose = useCallback(
    (reason?: unknown) => {
      const held = turn.current;
      clear();
      if (reason) setError(reason);
      if (held)
        void release(id, held.claim.lease_id)
          .catch(() => undefined)
          .finally(refresh);
    },
    [id, clear, refresh],
  );

  useEffect(() => {
    const abandon = () => {
      if (turn.current || pending.current) lose(t(strings.live.expired));
    };
    const onVisibility = () => {
      if (document.hidden) abandon();
    };
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("pagehide", abandon);
    window.addEventListener("offline", abandon);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("pagehide", abandon);
      window.removeEventListener("offline", abandon);
      abandon();
    };
  }, [lose, t]);

  useEffect(() => {
    if (!mine) return;
    const held = turn.current;
    if (!held) return;
    const latest = query.getQueryData<Surface>(surfaceKey(id)) ?? surface;
    if (
      latest.availability !== "ready" ||
      latest.driver !== "human" ||
      held.claim.control_id !== latest.control_id ||
      !latest.capabilities.includes("input")
    ) {
      lose(t(strings.live.expired));
      return;
    }
    if (!viewer.ready && held.pointerHeld) lose(t(strings.live.inputPaused));
  }, [mine, surface, lose, t, viewer.ready, id, query]);

  useEffect(() => {
    if (!mine) return;
    const held = turn.current;
    if (!held) return;
    let timer: number;
    let expiry: number;
    let disposed = false;
    function renew() {
      if (!held || disposed || held !== turn.current) return;
      const remaining = Date.parse(held.claim.lease_expires_at) - Date.now();
      // A renewal request can take longer than the remaining grant. The
      // local control state must expire even if no new input arrives.
      window.clearTimeout(expiry);
      expiry = window.setTimeout(
        () => {
          if (!disposed && turn.current === held) lose(t(strings.live.expired));
        },
        Math.max(0, remaining),
      );
      timer = window.setTimeout(
        () => {
          if (
            turn.current !== held ||
            disposed ||
            pending.current === "release" ||
            pending.current === "return"
          )
            return;
          void claim(id, held.claim.lease_id)
            .then((next) => {
              if (turn.current !== held || disposed) return;
              if (!valid(next) || held.claim.control_id !== next.control_id) {
                lose(t(strings.live.expired));
                return;
              }
              held.claim = next;
              renew();
            })
            .catch((reason: unknown) => {
              if (!disposed && turn.current === held) lose(reason);
            });
        },
        Math.max(1000, remaining / 2),
      );
    }
    renew();
    return () => {
      disposed = true;
      window.clearTimeout(timer);
      window.clearTimeout(expiry);
    };
  }, [mine, id, lose, t]);

  function failed(reason: unknown) {
    if (reason instanceof RecordingInterrupted) {
      setRecording(undefined);
      setError(t(strings.live.interrupted));
      refresh();
      return;
    }
    if (reason instanceof DeviceControlApiError) {
      if (reason.code === "recording_inactive") setRecording(undefined);
      if (reason.code === "frame_changed" || reason.code === "origin_changed") viewer.refresh();
      if (
        reason.status === 401 ||
        reason.status === 403 ||
        ["offline", "lease_invalid", "control_busy"].includes(reason.code)
      ) {
        lose(reason);
        return;
      }
      setError(reason);
    } else setError(t(strings.live.commandError));
    refresh();
  }

  function prepareInput(input: Input): Input | undefined {
    if (!gate.current()) {
      setError(t(strings.live.inputPaused));
      return undefined;
    }
    if (surface.capabilities.includes("frame-revision")) {
      const source = painted.current?.revision;
      if (!source) return undefined;
      input = { ...input, expected_input_source: source };
    }
    if (surface.kind === "desktop" && (input.type === "tap" || input.type === "key")) {
      const frame = painted.current;
      if (
        !frame?.revision ||
        (input.type === "tap" && (input.width !== frame.size.width || input.height !== frame.size.height))
      ) {
        setError(t(strings.live.inputPaused));
        return undefined;
      }
      input = { ...input, frame_revision: frame.revision };
    }
    // A pinned route may disappear while the operator is in control.
    // Do not silently send the action over a different connection.
    if (
      input.type === "key" ||
      input.type === "text" ||
      input.type === "media" ||
      input.type === "property"
    ) {
      const group = input.type === "key" || input.type === "text" ? "input" : input.type;
      const selected = routes[group];
      if (selected) {
        if (!available?.[group]?.includes(selected)) {
          setError(t(strings.routing.lost));
          return undefined;
        }
        input = { ...input, transport: selected };
      }
    }
    return input;
  }

  function attach(receipt: Claim) {
    if (!valid(receipt)) {
      queued.current = [];
      if (receipt.lease_id)
        void release(id, receipt.lease_id)
          .catch(() => undefined)
          .finally(refresh);
      setError(t(strings.live.expired));
      return;
    }
    const token = receipt.lease_id;
    const held: Turn = {
      claim: receipt,
      pointerHeld: false,
      commands: new InputQueue(
        async (event) => {
          if (turn.current !== held || !valid(held.claim) || !gate.current()) {
            if (turn.current === held) lose(t(strings.live.inputPaused));
            return;
          }
          if (event.expected_input_source && event.expected_input_source !== viewer.painted.current?.revision) {
            setError(t(strings.live.inputPaused));
            return;
          }
          if ("frame_revision" in event && event.frame_revision !== viewer.painted.current?.revision) {
            setError(t(strings.live.inputPaused));
            return;
          }
          const start = performance.now();
          if (event.type === "pointer" && event.action === "down") held.pointerHeld = true;
          await sendInput(id, held.claim.lease_id, event);
          if (turn.current !== held) return;
          if (event.type === "pointer" && event.action === "up") held.pointerHeld = false;
          const controller =
            event.type === "controller" ? JSON.stringify([event.buttons, event.axes]) : undefined;
          const heartbeat = !!controller && held.lastController === controller;
          held.lastController = controller;
          if (!heartbeat && !isMove(event) && event.type !== "clear") {
            const ms = Math.round(performance.now() - start);
            setAck((old) => ({ ms, count: (old?.count ?? 0) + 1 }));
          }
        },
        (reason) => {
          if (held.pointerHeld) lose(t(strings.live.commandError));
          else failed(reason);
        },
      ),
    };
    // Desktop claims retire the observation stream before the reply arrives.
    // Attach the verified turn while visible. Its fresh stream must paint a
    // matching revision before command delivery is allowed.
    if (document.hidden || (!gate.current() && surface.kind !== "desktop")) {
      queued.current = [];
      void release(id, token)
        .catch(() => undefined)
        .finally(refresh);
      setError(t(strings.live.inputPaused));
      return;
    }
    turn.current = held;
    query.setQueryData(surfaceKey(id), publicSurface(receipt));
    setMine(true);
    setAck(undefined);
    void query.invalidateQueries({ queryKey: surfacesKey });
    const pendingInputs = queued.current.splice(0);
    for (const queuedInput of pendingInputs) {
      if (turn.current !== held) break;
      const prepared = prepareInput(queuedInput);
      if (!prepared) continue;
      if (!held.commands.push(prepared)) {
        lose(t(strings.live.queueFull));
        break;
      }
    }
  }

  function begin(action: Operation, run: (request: number) => Promise<void>) {
    if (pending.current) return;
    const request = epoch.current;
    pending.current = action;
    setBusy(action);
    setError(undefined);
    return run(request)
      .catch((reason: unknown) => {
        if (action === "acquire") queued.current = [];
        if (request === epoch.current) failed(reason);
      })
      .finally(() => {
        if (epoch.current === request) {
          pending.current = undefined;
          setBusy(undefined);
        }
      });
  }

  // React Query can receive a replacement turn before the dialog rerenders.
  // A reviewed handoff must never become an ordinary claim or release.
  function latestSurface() {
    return query.getQueryData<Surface>(surfaceKey(id)) ?? surface;
  }

  function acquire(reviewed?: AgentTurn) {
    if (turn.current || document.hidden || !viewer.canAcquire) {
      queued.current = [];
      return;
    }
    const latest = latestSurface();
    if (
      !latest.capabilities.includes("input") ||
      latest.availability !== "ready" ||
      (reviewed ? reviewed.driver !== "agent" || !matchesTurn(latest, reviewed) : latest.driver !== "idle")
    ) {
      queued.current = [];
      setError(t(strings.live.turnChanged));
      return;
    }
    return begin("acquire", async (request) => {
      const next = reviewed ? await takeControl(id, reviewed.controlID) : await claim(id);
      await query.cancelQueries({ queryKey: surfaceKey(id) });
      if (request !== epoch.current || document.hidden) {
        await release(id, next.lease_id).finally(refresh);
        return;
      }
      attach(next);
    });
  }

  async function launch(app: string) {
    const held = turn.current;
    if (held) {
      clear();
      await release(id, held.claim.lease_id).catch(() => undefined);
      refresh();
    }
    try {
      const result = await launchDeviceApp(surface.device?.id ?? id, app);
      if (result.status === "failed" || result.status === "not_installed") {
        setError(result.detail ?? result.status);
      }
    } catch (reason) {
      failed(reason);
    }
  }

  function finish() {
    const held = turn.current;
    if (!held || pending.current === "return") return;
    // Releasing must also work while a navigation or recording is pending.
    // Invalidate that operation before its response can change this viewer.
    clear();
    begin("release", async () => {
      await release(id, held.claim.lease_id).finally(refresh);
    });
  }

  function resume(reviewed: AgentTurn) {
    const held = turn.current;
    if (
      !held ||
      !valid(held.claim) ||
      reviewed.driver !== "human" ||
      reviewed.controlID !== held.claim.control_id ||
      reviewed.runID !== held.claim.return_to_run_id ||
      !matchesTurn(latestSurface(), reviewed)
    ) {
      setError(t(strings.live.turnChanged));
      return;
    }
    handoff(held, () => returnControl(id, held.claim.lease_id, reviewed.controlID, reviewed.runID));
  }

  function approveTurn(request: TurnRequest) {
    const held = turn.current;
    const latest = latestSurface();
    if (
      !held?.claim.control_id ||
      held.claim.control_id !== latest.control_id ||
      latest.driver !== "human" ||
      recording ||
      !matchesRequest(latest, request) ||
      !latest.capabilities.includes("share") ||
      !gate.current() ||
      !valid(held.claim)
    ) {
      setError(t(strings.guest.expired));
      return;
    }
    const { lease_id, control_id } = held.claim;
    handoff(held, () => shareTurn(id, lease_id, request.request_id, control_id));
  }

  function handoff(held: Turn, transfer: () => Promise<Surface>) {
    begin("return", async () => {
      held.commands.close();
      await held.commands.idle();
      if (turn.current !== held) return;
      try {
        await transfer();
      } catch (reason) {
        // A rejected handoff can leave the current grant active. Release
        // only our own grant and never resume input after an uncertain result.
        if (turn.current === held) lose(reason);
        return;
      }
      if (turn.current === held) clear();
      refresh();
    });
  }

  function command(action: Operation, perform: (lease: string) => Promise<void>) {
    const held = turn.current;
    if (!held || !valid(held.claim)) return;
    begin(action, async () => {
      await held.commands.idle();
      if (turn.current !== held || (action !== "stop" && !gate.current())) return;
      await perform(held.claim.lease_id);
    });
  }

  function record(action: "start" | "stop") {
    command(action, async (lease) => {
      const result = await captureActions(id, lease, action);
      if (turn.current?.claim.lease_id !== lease) return;
      if (result.state === "recording") setRecording(result);
      else {
        setRecording(undefined);
        onReview(result);
      }
      void query.invalidateQueries({ queryKey: ["recordings", id] });
    });
  }

  async function browserLease() {
    if (!turn.current && autoAvailable) await acquire();
    const held = turn.current;
    if (!held || !valid(held.claim) || !gate.current()) throw new Error("No active browser turn");
    await held.commands.idle();
    if (held !== turn.current) throw new Error("Browser turn changed");
    return held.claim.lease_id;
  }

  async function history() {
    return getBrowserHistory(id, await browserLease());
  }

  async function openPopup(extensionId: string) {
    return openExtensionPopup(id, await browserLease(), extensionId);
  }

  async function navigate(action: Navigation) {
    // A menu selection is valid only during the turn that read the entries.
    if (!turn.current && autoAvailable && surface.kind === "browser" &&
        !("operation" in action && action.operation === "traverse")) await acquire();
    command("navigate", async (lease) => {
      const result = await navigateBrowser(id, lease, action);
      if (turn.current?.claim.lease_id !== lease) return;
      query.setQueryData<Surface>(
        surfaceKey(id),
        (previous) => previous && { ...previous, url: displayOrigin(result.url), restore_failed: false },
      );
      viewer.refresh();
    });
  }

  function resize(size: Size) {
    command("viewport", async (lease) => {
      await resizeBrowser(id, lease, size);
      if (turn.current?.claim.lease_id === lease) viewer.refresh();
    });
  }

  const { painted } = viewer;
  const send = useCallback(
    (input: Input) => {
      const held = turn.current;
      if (!held) {
        const latest = latestSurface();
        const auto =
          surface.kind !== "desktop" &&
          latest.availability === "ready" &&
          latest.driver === "idle" &&
          latest.capabilities.includes("input") &&
          viewer.canAcquire &&
          !document.hidden &&
          (pending.current === undefined || pending.current === "acquire") &&
          queued.current.length < 16;
        if (!auto) return;
        queued.current.push(input);
        if (pending.current !== "acquire") acquire();
        return;
      }
      if (pending.current) return;
      if (!gate.current() || !valid(held.claim)) {
        lose(t(strings.live.inputPaused));
        return;
      }
      const prepared = prepareInput(input);
      if (prepared && !held.commands.push(prepared)) lose(t(strings.live.queueFull));
    },
    // prepareInput reads the current frame, routes and transport capability.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [lose, t, surface, viewer.canAcquire, painted, routes, available],
  );
  const latest = latestSurface();
  const autoAvailable =
    !mine &&
    surface.kind !== "desktop" &&
    latest.availability === "ready" &&
    latest.driver === "idle" &&
    latest.capabilities.includes("input") &&
    viewer.canAcquire &&
    !document.hidden &&
    (busy === undefined || busy === "acquire");
  return {
    acquire,
    finish,
    launch,
    resume,
    approveTurn,
    routes,
    available,
    chooseRoute,
    record,
    history,
    openPopup,
    navigate,
    resize,
    send,
    recording,
    busy,
    mine,
    error,
    ack,
    enabled: (mine && viewer.ready && !busy) || autoAvailable,
    dismiss: () => setError(undefined),
  };
}
export type Control = ReturnType<typeof useControl>;
