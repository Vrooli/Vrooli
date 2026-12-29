import type { Transport } from "@connectrpc/connect";
import { createScenarioConnectTransport, resolveApiBase } from "@vrooli/api-base";

declare global {
  interface Window {
    desktop?: {
      openInstalledApp?: (id: string) => Promise<void>;
      close?: () => Promise<void>;
      getInfo?: () => Promise<{ platform: string; arch: string; version: string }>;
      save?: (content: string, defaultName: string) => Promise<unknown>;
      auth?: {
        getLocalSessionToken?: () => Promise<string | null>;
      };
    };
  }
}

/** One deployment-aware API base for every client. */
export const API_BASE = resolveApiBase();

async function fetchWithSession(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const token = await window.desktop?.auth?.getLocalSessionToken?.();
  const request: RequestInit = { ...init, credentials: init?.credentials ?? "include" };
  if (!token) return fetch(input, request);
  const headers = new Headers(request.headers);
  if (!headers.has("Authorization")) headers.set("Authorization", `LocalSession ${token}`);
  return fetch(input, { ...request, headers });
}

export const onboardingTransport = (): Transport =>
  createScenarioConnectTransport({ baseUrl: API_BASE, fetch: fetchWithSession });
