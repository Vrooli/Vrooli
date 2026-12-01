import { useEffect, useRef, useState } from "react";
import { buildApiUrl } from "@vrooli/api-base";
import { REST_API_BASE } from "../../api/base";
import { Button } from "../../components/ui/button";
import { Panel } from "../../components/ui/panel";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const route = buildApiUrl("/tts/voice-clone", { baseUrl: REST_API_BASE });
const options = { cache: "no-store", credentials: "same-origin", redirect: "error" } as const;
type Approval = { receipt: string; referenceId: string; expiresAt: string };
function isApproval(value: unknown): value is Approval {
  return typeof value === "object" && value !== null &&
    "receipt" in value && typeof value.receipt === "string" && value.receipt.length === 43 &&
    "referenceId" in value && typeof value.referenceId === "string" &&
    "expiresAt" in value && typeof value.expiresAt === "string";
}

type StatusKey = (typeof strings.cloneAudition)[keyof typeof strings.cloneAudition];

async function revoke(approval: Approval) {
  return fetch(`${route}/approval`, {
    ...options, method: "DELETE", keepalive: true,
    headers: { "X-Vrooli-Clone-Receipt": approval.receipt },
  });
}

function useObjectURL(blob: Blob | null) {
  const [url, setURL] = useState<string>();
  useEffect(() => {
    if (!blob) {
      setURL(undefined);
      return;
    }
    const local = URL.createObjectURL(blob);
    setURL(local);
    return () => URL.revokeObjectURL(local);
  }, [blob]);
  return url;
}

export function CloneAudition() {
  const { t } = useTranslation();
  const [available, setAvailable] = useState(false);
  const [reference, setReference] = useState<File | null>(null);
  const [output, setOutput] = useState<{ audio: Blob; script: string } | null>(null);
  const [text, setText] = useState("");
  const [phase, setPhase] = useState<"idle" | "approving" | "approved" | "synthesizing" | "revoking">("idle");
  const [status, setStatus] = useState<StatusKey>();
  const approval = useRef<Approval | null>(null);
  const pending = useRef<AbortController | null>(null);
  const picker = useRef<HTMLInputElement>(null);
  const referenceURL = useObjectURL(reference);
  const outputURL = useObjectURL(output?.audio ?? null);

  useEffect(() => {
    const check = new AbortController();
    void fetch(route, { ...options, signal: check.signal })
      .then((result) => setAvailable(result.status === 204))
      .catch(() => {});
    return () => {
      check.abort();
      pending.current?.abort();
      if (approval.current) void revoke(approval.current).catch(() => {});
    };
  }, []);

  const dropReference = () => {
    setReference(null);
    if (picker.current) picker.current.value = "";
  };

  const authorize = async () => {
    if (!reference || pending.current || approval.current) return;
    const request = new AbortController();
    pending.current = request;
    setPhase("approving");
    setStatus(undefined);
    setOutput(null);
    try {
      const reply = await fetch(`${route}/approval`, {
        ...options, method: "POST", body: reference, signal: request.signal,
        headers: { "Content-Type": "audio/wav", "X-Vrooli-Clone-Intent": "self-voice-once" },
      });
      if (reply.status !== 201) throw new Error();
      const grant: unknown = await reply.json();
      if (!isApproval(grant)) throw new Error();
      if (request.signal.aborted) {
        void revoke(grant).catch(() => {});
        return;
      }
      approval.current = grant;
      setPhase("approved");
      setStatus(strings.cloneAudition.approved);
    } catch {
      if (!request.signal.aborted) {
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
    const request = new AbortController();
    pending.current = request;
    setPhase("synthesizing");
    setStatus(strings.cloneAudition.rendering);
    try {
      const reply = await fetch(route, {
        ...options, method: "POST", body: reference, signal: request.signal,
        headers: {
          "Content-Type": "audio/wav", "X-Vrooli-Clone-Receipt": grant.receipt,
          "X-Vrooli-Clone-Reference": grant.referenceId, "X-Vrooli-Clone-Text": encodeURIComponent(text),
        },
      });
      if (!reply.ok || reply.headers.get("Content-Type") !== "audio/wav") throw new Error();
      const audio = await reply.blob();
      if (request.signal.aborted) return;
      setOutput({ audio, script: text });
      setStatus(strings.cloneAudition.complete);
    } catch {
      if (!request.signal.aborted) setStatus(strings.cloneAudition.renderFailed);
    } finally {
      if (pending.current === request) {
        pending.current = null;
        approval.current = null;
        setPhase("idle");
        dropReference();
        // Handles refusal before consumption; a spent approval is already gone.
        void revoke(grant).catch(() => {});
      }
    }
  };

  const clear = async () => {
    const grant = approval.current;
    approval.current = null;
    pending.current?.abort();
    pending.current = null;
    dropReference();
    setOutput(null);
    setText("");
    setStatus(undefined);
    if (!grant) {
      setPhase("idle");
      return;
    }
    setPhase("revoking");
    try {
      const reply = await revoke(grant);
      if (reply.status !== 204 && reply.status !== 403) throw new Error();
      setStatus(strings.cloneAudition.revoked);
    } catch {
      setStatus(strings.cloneAudition.revokeFailed);
    } finally {
      setPhase("idle");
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
              setOutput(null);
              if (file && (file.size < 240_044 || file.size > 960_044)) {
                dropReference();
                setStatus(strings.cloneAudition.approvalFailed);
                return;
              }
              setReference(file);
              setStatus(undefined);
            }} />
        </label>
        {/* A user-selected raw recording does not have a supplied caption track. */}
        {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
        {referenceURL && <audio aria-label={t(strings.cloneAudition.preview)} src={referenceURL} controls />}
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
          <Button type="button" variant="outline" onClick={() => void clear()}
            disabled={phase === "revoking" || (!reference && !output && !text)}>
            {t(strings.cloneAudition.clear)}
          </Button>
        </div>
        {status && <p role="status" className="text-sm">{t(status)}</p>}
        {outputURL && output && (
          <audio aria-label={t(strings.cloneAudition.previewOutput)} src={outputURL} controls>
            <track kind="captions" srcLang="en" label={t(strings.cloneAudition.text)}
              src={scriptTrack(output.script)} />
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
