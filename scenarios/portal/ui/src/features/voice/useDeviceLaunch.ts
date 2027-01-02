import { Code, ConnectError } from "@connectrpc/connect";
import { useCallback, useEffect, useRef, useState } from "react";
import type { ChatAccess } from "../../api/chat";
import { deviceApps as devices, deviceAgent } from "../../api/deviceApps";

const selectControl = /^select\s+(.+?)\s+on\s+(.+?)[.!?]?$/iu;
const confirmSelect = /^confirm selection[.!?]?$/i;
const confirm = /^confirm app launch[.!?]?$/i;
const open = /^(?:open|launch)\s+(.+?)\s+on\s+(.+?)[.!?]?$/iu;
export function deviceCommand(text: string) {
  return selectControl.test(text.trim()) || confirmSelect.test(text.trim()) || confirm.test(text.trim()) || open.test(text.trim());
}

const normalize = (name: string) => name.normalize("NFKC").toLowerCase().replace(/[\s_-]+/gu, "");
type Request = { selecting: boolean; app: string; label: string; id: string; speech: boolean; deadline: number };
type Status = "deviceSelected" | "selectionUnknown" | "devicePermission" | "deviceMissing" | "deviceUnknown" | "deviceOpened" | "deviceAbsent" | "deviceWorking";

export function useDeviceLaunch(scope: string, access: ChatAccess | undefined, enabled: boolean) {
  const [request, setRequest] = useState<Request>();
  const [status, setStatus] = useState<Status>();
  const recent = useRef<Request>();
  const pending = useRef<Request>();
  const active = useRef<AbortController>();
  const cancel = useCallback(() => {
    recent.current = undefined;
    active.current?.abort();
    active.current = undefined;
    pending.current = undefined;
    setRequest(undefined);
    setStatus(undefined);
  }, []);
  useEffect(() => {
    const hide = () => { if (document.hidden) cancel(); };
    document.addEventListener("visibilitychange", hide);
    access?.signal.addEventListener("abort", cancel);
    return () => {
      document.removeEventListener("visibilitychange", hide);
      access?.signal.removeEventListener("abort", cancel);
      cancel();
    };
  }, [scope, enabled, access, cancel]);
  useEffect(() => {
    if (!request) return;
    const timer = window.setTimeout(() => {
      if (pending.current === request) cancel();
    }, Math.max(0, request.deadline - Date.now()));
    return () => window.clearTimeout(timer);
  }, [request, cancel]);

  const route = useCallback(async (text: string, speech: boolean, following = false) => {
    if (active.current) return false;
    const previous = recent.current;
    const prior = pending.current;
    cancel();
    if (!enabled || document.hidden || access?.signal.aborted) return false;
    if (!access?.account || access.account.expires <= Date.now()) {
      setStatus("devicePermission");
      return false;
    }
    const controller = new AbortController();
    active.current = controller;
    const signal = controller.signal;
    const options = { signal, headers: { Authorization: `Bearer ${access.account.token}` }, timeoutMs: 45000 };
    const command = text.trim();
    try {
      if (prior) {
        if (prior !== request || prior.speech !== speech || (speech && !following) ||
            prior.deadline <= Date.now() || !(prior.selecting ? confirmSelect : confirm).test(command)) return false;
        setStatus("deviceWorking");
        if (prior.selecting) {
          const result = await deviceAgent.startAgent({ deviceId: prior.id, expectSelected: prior.app }, options);
          if (signal.aborted) return false;
          const verified = result.agent?.device_id === prior.id && result.agent?.goal_verified === true;
          if (verified) recent.current = { ...prior, deadline: Date.now() + 60000 };
          setStatus(verified ? "deviceSelected" : "selectionUnknown");
          return verified;
        }
        const result = await devices.launchApp({ device: `id:${prior.id}`, app: prior.app }, options);
        if (signal.aborted) return false;
        const same = result.deviceId === prior.id;
        const verified = same && result.status === "foreground_verified" && result.package && result.foregroundPackage === result.package;
        if (verified) recent.current = { ...prior, deadline: Date.now() + 60000 };
        setStatus(verified ? "deviceOpened" : same && result.status === "not_installed" ? "deviceAbsent" : "deviceUnknown");
        return Boolean(verified);
      }
      const selection = selectControl.exec(command);
      const match = selection ?? open.exec(command);
      const app = match?.[1]?.trim();
      const name = normalize(match?.[2] ?? "");
      if (!app || !name || app.length > 256) return false;
      setStatus("deviceWorking");
      const inventory = await devices.listDevices({}, options);
      if (signal.aborted) return false;
      const reuse = /^(?:it|that device)$/iu.test(match?.[2]?.trim() ?? "");
      const targets = inventory.devices.filter(device => reuse
        ? previous && previous.speech === speech && previous.deadline > Date.now() &&
          device.id === previous.id && device.name === previous.label
        : normalize(device.name) === name);
      const target = targets[0];
      if (targets.length !== 1 || !target?.id) {
        setStatus("deviceMissing");
        return false;
      }
      const next = { selecting: Boolean(selection), app, id: target.id, label: target.name, speech, deadline: Date.now() + 15000 };
      pending.current = next;
      setRequest(next);
      setStatus(undefined);
      return true;
    } catch (error) {
      const code = ConnectError.from(error).code;
      if (!signal.aborted) setStatus(code === Code.PermissionDenied || code === Code.Unauthenticated ? "devicePermission" : prior?.selecting ? "selectionUnknown" : prior ? "deviceUnknown" : "deviceMissing");
      return false;
    } finally {
      if (active.current === controller) active.current = undefined;
    }
  }, [access, enabled, cancel, request]);
  return { request, status, route, cancel };
}
