import { useCallback, useEffect, useRef, useState } from "react";
import { useOutletContext } from "react-router-dom";
import { buildApiUrl } from "@vrooli/api-base";
import { REST_API_BASE } from "../../api/base";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Panel } from "../../components/ui/panel";
import type { AppNavigationGuard } from "../../components/AppShell";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const route = buildApiUrl("/tts/voice-clone", { baseUrl: REST_API_BASE });
const options = { cache: "no-store", credentials: "same-origin", redirect: "error" } as const;
type Approval = { receipt: string; referenceId: string; expiresAt: string };
type PendingRequest = { controller: AbortController; attempt?: string };
function isApproval(value: unknown): value is Approval {
  return typeof value === "object" && value !== null &&
    "receipt" in value && typeof value.receipt === "string" && value.receipt.length === 43 &&
    "referenceId" in value && typeof value.referenceId === "string" &&
    "expiresAt" in value && typeof value.expiresAt === "string";
}

type StatusKey = (typeof strings.cloneAudition)[keyof typeof strings.cloneAudition];

function revoke(headers: Record<string, string>) {
  return fetch(`${route}/approval`, {
    ...options, method: "DELETE", keepalive: true,
    headers,
  });
}

function revokeReceipt(approval: Approval) {
  return revoke({ "X-Vrooli-Clone-Receipt": approval.receipt });
}

function useAuditionPlayer() {
  const [url, setURL] = useState<string>();
  const activeURL = useRef<string>();
  const player = useRef<HTMLAudioElement>(null);
  const release = useCallback(() => {
    const local = activeURL.current;
    activeURL.current = undefined;
    if (!local) return;
    if (player.current) {
      player.current.pause();
      player.current.removeAttribute("src");
      player.current.load();
    }
    URL.revokeObjectURL(local);
    setURL(undefined);
  }, []);
  const playSource = (blob: Blob) => {
    release();
    const local = URL.createObjectURL(blob);
    activeURL.current = local;
    setURL(local);
  };
  return { url, player, release, playSource };
}

export function CloneAudition() {
  const { t } = useTranslation();
  const [available, setAvailable] = useState(false);
  const [reference, setReference] = useState<File | null>(null);
  const [outputScript, setOutputScript] = useState("");
  const [text, setText] = useState("");
  const [phase, setPhase] = useState<"idle" | "approving" | "approved" | "synthesizing" | "revoking">("idle");
  const [status, setStatus] = useState<StatusKey>();
  const navigationGuard = useOutletContext<AppNavigationGuard | null>();
  const approval = useRef<Approval | null>(null);
  const pending = useRef<PendingRequest | null>(null);
  const cycle = useRef(0);
  const picker = useRef<HTMLInputElement>(null);
  const { url: referenceURL, player: referencePlayer, release: releaseReference, playSource: previewReference } = useAuditionPlayer();
  const { url: outputURL, player: outputPlayer, release: releaseOutput, playSource: previewOutput } = useAuditionPlayer();

  const retire = useCallback(() => {
    cycle.current++;
    const active = pending.current;
    const grant = approval.current;
    pending.current = null;
    approval.current = null;
    active?.controller.abort();
    releaseReference();
    releaseOutput();
    if (grant) return revokeReceipt(grant);
    if (active?.attempt) return revoke({ "X-Vrooli-Clone-Attempt": active.attempt });
    return undefined;
  }, [releaseReference, releaseOutput]);

  const reset = useCallback(() => {
    setReference(null);
    if (picker.current) picker.current.value = "";
    setOutputScript("");
    setText("");
    setStatus(undefined);
    setPhase("idle");
  }, []);

  useEffect(() => {
    const initialPath = window.location.pathname;
    const leave = () => {
      void retire()?.catch(() => {});
      reset();
    };
    const retireOnHistory = () => {
      if (window.location.pathname !== initialPath) leave();
    };
    const unregister = navigationGuard?.registerBeforePageChange(() => { leave(); return false; });
    window.addEventListener("popstate", retireOnHistory);
    window.addEventListener("pagehide", leave);
    return () => {
      unregister?.();
      window.removeEventListener("popstate", retireOnHistory);
      window.removeEventListener("pagehide", leave);
      void retire()?.catch(() => {});
    };
  }, [navigationGuard, reset, retire]);

  useEffect(() => {
    const check = new AbortController();
    void fetch(route, { ...options, signal: check.signal })
      .then((result) => { if (!check.signal.aborted) setAvailable(result.status === 204); })
      .catch(() => {});
    return () => check.abort();
  }, []);

  const dropReference = () => {
    releaseReference();
    setReference(null);
    if (picker.current) picker.current.value = "";
  };

  const authorize = async () => {
    if (!reference || pending.current || approval.current) return;
    const request = { controller: new AbortController(), attempt: crypto.randomUUID() };
    pending.current = request;
    setPhase("approving");
    setStatus(undefined);
    releaseOutput();
    setOutputScript("");
    try {
      const reply = await fetch(`${route}/approval`, {
        ...options, method: "POST", body: reference, signal: request.controller.signal,
        headers: { "Content-Type": "audio/wav", "X-Vrooli-Clone-Intent": "self-voice-once",
          "X-Vrooli-Clone-Attempt": request.attempt },
      });
      if (reply.status !== 201) throw new Error();
      const grant: unknown = await reply.json();
      if (!isApproval(grant)) throw new Error();
      if (pending.current !== request) {
        void revokeReceipt(grant).catch(() => {});
        return;
      }
      approval.current = grant;
      setPhase("approved");
      setStatus(strings.cloneAudition.approved);
    } catch {
      if (pending.current === request) {
        void revoke({ "X-Vrooli-Clone-Attempt": request.attempt }).catch(() => {});
        setPhase("idle");
        setStatus(strings.cloneAudition.approvalFailed);
      }
    } finally {
      if (pending.current === request) pending.current = null;
    }
  };

  const audition = async () => {
    const grant = approval.current;
    if (!grant || !reference || pending.current || !text.trim()) return;
    const request = { controller: new AbortController() };
    pending.current = request;
    setPhase("synthesizing");
    setStatus(strings.cloneAudition.rendering);
    try {
      const reply = await fetch(route, {
        ...options, method: "POST", body: reference, signal: request.controller.signal,
        headers: {
          "Content-Type": "audio/wav", "X-Vrooli-Clone-Receipt": grant.receipt,
          "X-Vrooli-Clone-Reference": grant.referenceId, "X-Vrooli-Clone-Text": encodeURIComponent(text),
        },
      });
      if (!reply.ok || reply.headers.get("Content-Type") !== "audio/wav") throw new Error();
      const audio = await reply.blob();
      if (pending.current !== request) return;
      previewOutput(audio);
      setOutputScript(text);
      setStatus(strings.cloneAudition.complete);
    } catch {
      if (pending.current === request) setStatus(strings.cloneAudition.renderFailed);
    } finally {
      if (pending.current === request) {
        pending.current = null;
        approval.current = null;
        setPhase("idle");
        dropReference();
        // Handles refusal before consumption; a spent approval is already gone.
        void revokeReceipt(grant).catch(() => {});
      }
    }
  };

  const clear = async () => {
    const revocation = retire();
    const clearing = cycle.current;
    reset();
    if (!revocation) return;
    setPhase("revoking");
    try {
      const reply = await revocation;
      if (reply.status !== 204 && reply.status !== 403) throw new Error();
      if (cycle.current === clearing) setStatus(strings.cloneAudition.revoked);
    } catch {
      if (cycle.current === clearing) setStatus(strings.cloneAudition.revokeFailed);
    } finally {
      if (cycle.current === clearing) setPhase("idle");
    }
  };

  if (!available) return null;
  return (
    <Panel title={t(strings.cloneAudition.title)}>
      <div className="flex max-w-2xl flex-col gap-3">
        <p className="text-sm text-muted-foreground">{t(strings.cloneAudition.instructions)}</p>
        <label className="flex flex-col gap-2 text-sm">
          {t(strings.cloneAudition.reference)}
          <input ref={picker} type="file" accept=".wav,audio/wav" disabled={phase !== "idle"}
            onChange={(event) => {
              const file = event.currentTarget.files?.[0] ?? null;
              releaseOutput();
              setOutputScript("");
              if (file && (file.size < 240_044 || file.size > 960_044)) {
                dropReference();
                setStatus(strings.cloneAudition.approvalFailed);
                return;
              }
              setReference(file);
              if (file) previewReference(file);
              else releaseReference();
              setStatus(undefined);
            }} />
        </label>
        {/* A user-selected raw recording does not have a supplied caption track. */}
        {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
        {referenceURL && <audio ref={referencePlayer} aria-label={t(strings.cloneAudition.preview)} src={referenceURL} controls />}
        <label className="flex flex-col gap-2 text-sm">
          {t(strings.cloneAudition.text)}
          <textarea className="min-h-20 rounded border border-input bg-background p-2" value={text}
            maxLength={512} onChange={(event) => setText(event.target.value)} disabled={phase === "synthesizing" || phase === "revoking"} />
        </label>
        <div className="flex flex-wrap gap-2">
          <Button type="button" onClick={() => void authorize()} disabled={!reference || phase !== "idle"}>
            {t(strings.cloneAudition.authorize)}
          </Button>
          <Button type="button" onClick={() => void audition()} disabled={phase !== "approved" || !text.trim()}>
            {t(strings.cloneAudition.run)}
          </Button>
          <Button type="button" variant="secondary" onClick={() => void clear()}
            disabled={phase === "revoking" || (!reference && !outputURL && !text)}>
            {t(strings.cloneAudition.clear)}
          </Button>
        </div>
        {status && <p role="status" className="text-sm">{t(status)}</p>}
        {outputURL && (
          <audio ref={outputPlayer} aria-label={t(strings.cloneAudition.previewOutput)} src={outputURL} controls>
            <track kind="captions" srcLang="en" label={t(strings.cloneAudition.text)}
              src={scriptTrack(outputScript)} />
          </audio>
        )}
      </div>
    </Panel>
  );
}

function scriptTrack(text: string) {
  const escaped = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return `data:text/vtt;charset=utf-8,${encodeURIComponent(`WEBVTT\n\n00:00:00.000 --> 00:00:07.000\n${escaped}`)}`;
}
