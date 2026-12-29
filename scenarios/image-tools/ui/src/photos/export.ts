import { useQuery } from "@tanstack/react-query";
import { decodeApiError, restApiUrl } from "../api/client";
import type { SendSource } from "../app/workspace";
import { jsonRequest } from "./data";

interface Answer {
  id: string;
  verdict: "allow" | "ask" | "refuse";
  because?: { id: string; why: string; ways: string[]; level: number }[];
  must?: string[];
  confirmations?: string[];
  origin: { steps?: string[]; models?: string[]; sell: string; made: string };
}

export type Size = "web" | "full" | "print" | "square" | "clear" | "custom";
export function dimensions(
  source: Pick<SendSource, "width" | "height">,
  size: Size,
  printWidth: number,
  printHeight: number,
  longEdge = 2048,
) {
  if (size === "square") return { width: 1080, height: 1080, fit: "cover" };
  if (size === "print" && printWidth && printHeight)
    return { width: Math.round(printWidth * 300), height: Math.round(printHeight * 300), fit: "cover" };
  const limit = size === "custom" ? longEdge : size === "web" ? 2048 : Infinity;
  const ratio = Math.min(1, limit / Math.max(1, source.width, source.height));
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
    queryFn: async ({ signal }) => {
      const answer = await jsonRequest<Answer | null>("/safety/send/check", "POST", input, signal);
      if (
        typeof answer?.id !== "string" ||
        !answer.id.trim() ||
        !["allow", "ask", "refuse"].includes(answer.verdict) ||
        (answer.because != null &&
          (!Array.isArray(answer.because) ||
            !answer.because.every(
              (reason: NonNullable<Answer["because"]>[number] | null) =>
                typeof reason?.id === "string" &&
                typeof reason.why === "string" &&
                Number.isFinite(reason.level),
            ))) ||
        (answer.confirmations != null &&
          (!Array.isArray(answer.confirmations) ||
            !answer.confirmations.every((key) => key === "terms" || key === "likeness"))) ||
        (answer.must != null && !Array.isArray(answer.must)) ||
        (answer.verdict !== "allow" && !answer.because?.some((reason) => reason.why))
      ) {
        throw new Error("Couldn’t verify this export.");
      }
      return answer;
    },
    retry: false,
    gcTime: 0,
  });
}

function isRule(value: unknown): value is { id: string; when: Record<string, unknown> } {
  return (
    !!value &&
    typeof value === "object" &&
    "id" in value &&
    typeof value.id === "string" &&
    "when" in value &&
    !!value.when &&
    typeof value.when === "object" &&
    !Array.isArray(value.when)
  );
}

// Current servers return the confirmations alongside the decision. Only
// older hosts need a separate rules request to identify the question.
export function useExportQuestions(decision?: Answer) {
  const needs = decision?.verdict === "ask";
  const legacy = needs && !decision.confirmations;
  const rules = useQuery({
    queryKey: ["send-questions"],
    enabled: legacy,
    retry: false,
    queryFn: async ({ signal }) => {
      const response = await jsonRequest<{ rules: unknown[] } | null>(
        "/safety/rules",
        "GET",
        undefined,
        signal,
      );
      if (!Array.isArray(response?.rules) || !response.rules.every(isRule))
        throw new Error("Couldn’t verify this export.");
      return response.rules;
    },
  });
  if (!legacy) return { questions: needs ? (decision.confirmations ?? []) : [] };
  const pending = new Set(decision.because?.map((reason) => reason.id));
  const questions =
    rules.data
      ?.filter((r) => pending.has(r.id))
      .flatMap((r) =>
        Object.keys(r.when)
          .filter((k) => k === "ok.terms" || k === "ok.likeness")
          .map((k) => k.slice(3)),
      ) ?? [];
  return { questions, lookup: rules };
}

export async function exportFile(
  request: { ref: string; format: string },
  { signal }: { signal?: AbortSignal } = {},
) {
  const res = await fetch(restApiUrl("/safety/send"), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(request),
    cache: "no-store",
    signal,
  });
  if (res.status === 409) {
    const answer = (await res.json().catch(() => null)) as {
      because?: { why: string }[];
      message?: string;
    } | null;
    throw new Error(answer?.because?.[0]?.why || answer?.message || res.statusText);
  }
  if (!res.ok) throw await decodeApiError(res);
  if (
    !res.headers.get("X-Decision-ID")?.trim() ||
    res.headers.get("Content-Type")?.split(";")[0] !== "image/" + request.format
  )
    throw new Error("The export has no release receipt.");
  const blob = await res.blob();
  signal?.throwIfAborted();
  if (!blob.size) throw new Error("The exported file is empty.");
  // The local title can be a prompt or private camera filename. Deliver the
  // same neutral name as the server on disk, the clipboard and the share sheet.
  return new File([blob], "picture." + (request.format === "jpeg" ? "jpg" : request.format), {
    type: blob.type,
  });
}
