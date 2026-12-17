import { useSyncExternalStore } from "react";

// The server-provided marker is an audience identifier. It carries no
// admission and must never be persisted or sent as a credential.
let audience = "";
let scope = "";
let generation = 0;
const observers = new Set<() => void>();

export const operatorScope = () => scope;
export const operatorGeneration = () => generation;

// A missing marker on an unrelated denial invalidates previews and grant
// proof. Only a response from the surfaces owner can establish an audience.
export function forgetOperatorProof() {
  if (!scope) return;
  scope = "";
  observers.forEach((notify) => notify());
}

export function setOperatorScope(value: string | null) {
  const next = value ?? "";
  if (scope === next && audience === next) return;
  if (audience && audience !== next) generation++;
  audience = next;
  scope = next;
  observers.forEach((notify) => notify());
}

export function onOperatorChange(notify: () => void) {
  observers.add(notify);
  return () => {
    observers.delete(notify);
  };
}

export function useOperatorScope() {
  return useSyncExternalStore(onOperatorChange, operatorScope);
}

export function useOperatorGeneration() {
  return useSyncExternalStore(onOperatorChange, operatorGeneration);
}
