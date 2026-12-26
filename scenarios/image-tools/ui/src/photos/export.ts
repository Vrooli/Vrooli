import { useQuery } from "@tanstack/react-query";
import { restApiUrl } from "../api/client";
import type { SendSource } from "../app/workspace";
import { jsonRequest } from "./data";

interface Answer {
  id: string;
  verdict: "allow" | "ask" | "refuse";
  because?: { id: string; why: string; ways: string[]; level: number }[];
  must?: string[];
  origin: { steps?: string[]; models?: string[]; sell: string; made: string };
}

export type Size = "web" | "full" | "print" | "square" | "clear";
export function dimensions(
  source: Pick<SendSource, "width" | "height">,
  size: Size,
  printWidth: number,
  printHeight: number,
) {
  if (size === "square") return { width: 1080, height: 1080, fit: "cover" };
  if (size === "print" && printWidth && printHeight)
    return { width: Math.round(printWidth * 300), height: Math.round(printHeight * 300), fit: "cover" };
  const ratio = size === "web" ? Math.min(1, 2048 / Math.max(1, source.width, source.height)) : 1;
  return {
    width: Math.max(1, Math.round(source.width * ratio)),
    height: Math.max(1, Math.round(source.height * ratio)),
    fit: "contain",
  };
}

export function useDecision(input: { ref: string; sell?: boolean }, enabled = true) {
  return useQuery({
    queryKey: ["send", input],
    enabled,
    queryFn: ({ signal }) => jsonRequest<Answer>("/safety/send/check", "POST", input, signal),
    retry: false,
    gcTime: 0,
  });
}

export async function exportFile(request: { ref: string; format: string }, name: string) {
  const res = await fetch(restApiUrl("/safety/send"), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(request),
    cache: "no-store",
  });
  if (!res.ok) {
    const answer = (await res.json().catch(() => null)) as { because?: { why: string }[]; message?: string } | null;
    throw new Error(answer?.because?.[0]?.why || answer?.message || res.statusText);
  }
  if (!res.headers.get("X-Decision-ID") || !res.headers.get("Content-Type")?.startsWith("image/"))
    throw new Error("The export has no release receipt.");
  const blob = await res.blob();
  const base = name.replace(/\.[A-Za-z0-9]{2,5}$/, "").replace(/[/\\]/g, "-") || "photo";
  return new File([blob], base + "." + (request.format === "jpeg" ? "jpg" : request.format), { type: blob.type });
}
