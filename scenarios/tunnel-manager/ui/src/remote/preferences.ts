import { strings } from "../consts/strings";
import { i18n } from "../i18n";
import { useEffect } from "react";
import type { RemoteApp } from "./types";
const prefix = "tunnel-manager.remote.";
function read(key: string) {
  try {
    return localStorage.getItem(prefix + key);
  } catch {
    return null;
  }
}
function save(key: string, value: string) {
  try {
    localStorage.setItem(prefix + key, value);
    return true;
  } catch {
    return false;
  }
}
export function readDefaultHours() {
  const n = Number(read("hours"));
  return [1, 8, 24].includes(n) ? n : 1;
}
export const setDefaultHours = (n: number) => save("hours", String(n));
export function readActivityDays() {
  const n = Number(read("days"));
  return [7, 30, 90].includes(n) ? n : 30;
}
export const setActivityDays = (n: number) => save("days", String(n));
export const confirmPhone = (id: string) =>
  !!id && save("phone." + id, "confirmed");
export const phoneConfirmed = (id: string) =>
  !!id && read("phone." + id) === "confirmed";
export const remindersEnabled = () =>
  typeof Notification !== "undefined" &&
  Notification.permission === "granted" &&
  read("reminders") === "true";
export async function enableReminders(enabled: boolean) {
  if (
    enabled &&
    (typeof Notification === "undefined" ||
      (await Notification.requestPermission()) !== "granted")
  )
    return false;
  return save("reminders", String(enabled));
}
// Check again after sleep. An extension gets its own reminder.
export function useSessionReminders(apps: RemoteApp[]) {
  useEffect(() => {
    function check() {
      if (!remindersEnabled()) return;
      for (const { active, name, lease } of apps) {
        if (!active || !lease?.expiresAt) continue;
        const deadline = String(lease.expiresAt.seconds),
          left = Number(deadline) * 1000 - Date.now(),
          key = "reminded." + lease.id;
        if (left <= 0 || left > 300000 || read(key) === deadline) continue;
        try {
          new Notification(i18n.t(strings.remote.remoteAccessEndingSoon), {
            body:
              name +
              " · " +
              String(Math.ceil(left / 60000)) +
              i18n.t(strings.remote.minLeft),
            tag: key,
          });
          save(key, deadline);
        } catch {
          return;
        }
      }
    }
    check();
    const timer = window.setInterval(check, 30000);
    return () => window.clearInterval(timer);
  }, [apps]);
}
