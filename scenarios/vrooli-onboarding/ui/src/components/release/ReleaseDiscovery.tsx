import type { CheckReleaseResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { useEffect, useId, useRef, useState } from "react";
import { t } from "../../i18n";
import { readReleaseCheck, releaseCheckError } from "../../lib/releaseDiscovery";
import { Press } from "../pieces/controls";
import { Note } from "../pieces/words";

export interface ReleaseDiscoveryProps {
  sourceId: string;
  sourceName: string;
  profile: string;
  /** Changes whenever the person's source, profile, tag or custom intent changes. */
  resetKey?: string;
  /** A custom exact tag to pin, when one is already entered. */
  pinVersion?: string;
  /** The exact version currently selected for review, if any. */
  selectedVersion?: string;
  /** The review or confirmation is busy, so a check waits its turn. */
  disabled?: boolean;
  /** No other primary action is available yet, so the check/found decision is the primary CTA. */
  prominent?: boolean;
  /** Only the local release service may be asked. */
  enabled?: boolean;
  onUse: (version: string, sourceId: string) => void;
  check: (sourceId: string, profile: string, version: string, signal: AbortSignal) => Promise<CheckReleaseResponse>;
}

/**
 * One explicit human-initiated release check, shared by managed and full setup.
 * It never queries on mount, never installs, confirms or changes consent, and
 * ignores responses from an older source, profile, tag or custom intent.
 */
export function ReleaseDiscovery({
  sourceId,
  sourceName,
  profile,
  resetKey = "",
  pinVersion = "",
  selectedVersion = "",
  disabled = false,
  prominent = false,
  enabled = true,
  onUse,
  check,
}: ReleaseDiscoveryProps) {
  const labelId = useId();
  const [checking, setChecking] = useState(false);
  const [found, setFound] = useState<{ version: string; sourceId: string }>();
  const [failure, setFailure] = useState("");
  const requestId = useRef(0);
  const controller = useRef<AbortController | null>(null);
  const resultRef = useRef<HTMLDivElement>(null);
  const failureRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    requestId.current += 1;
    controller.current?.abort();
    controller.current = null;
    setChecking(false);
    setFound(undefined);
    setFailure("");
    return () => {
      requestId.current += 1;
      controller.current?.abort();
    };
  }, [sourceId, profile, resetKey, pinVersion]);

  useEffect(() => {
    if (found) resultRef.current?.scrollIntoView({ block: "nearest" });
  }, [found]);

  useEffect(() => {
    if (failure) failureRef.current?.scrollIntoView({ block: "nearest" });
  }, [failure]);

  if (!enabled || !sourceId) return null;

  const run = async (): Promise<void> => {
    if (checking || disabled || !sourceId || !profile) return;
    const id = ++requestId.current;
    controller.current?.abort();
    const abort = new AbortController();
    controller.current = abort;
    setChecking(true);
    setFound(undefined);
    setFailure("");
    try {
      const answer = await check(sourceId, profile, pinVersion.trim(), abort.signal);
      if (id !== requestId.current || abort.signal.aborted) return;
      const result = readReleaseCheck(answer, sourceId, profile);
      if (result.kind === "found") setFound({ version: result.version, sourceId: result.sourceId });
      else setFailure(result.detail);
    } catch (error) {
      if (id !== requestId.current || abort.signal.aborted) return;
      setFailure(releaseCheckError(error));
    } finally {
      if (id === requestId.current) {
        setChecking(false);
        controller.current = null;
      }
    }
  };

  const selected = Boolean(found && selectedVersion === found.version && found.sourceId === sourceId);

  return (
    <section className="release-check" aria-labelledby={labelId} aria-busy={checking || undefined}>
      <p id={labelId} className="fine">{t("releaseDiscovery.hint", { source: sourceName })}</p>
      <div className="acts release-check-actions">
        <Press type="button" look={prominent && !found && !checking ? "main" : "plain"} disabled={disabled || checking} onClick={() => { void run(); }}>
          {t(checking ? "releaseDiscovery.checking" : "releaseDiscovery.check")}
        </Press>
      </div>
      {checking ? <p className="fine" role="status">{t("releaseDiscovery.checkingNetwork", { source: sourceName })}</p> : null}
      {found ? (
        <div className="release-result" ref={resultRef}>
          <p role="status">{t("releaseDiscovery.found", { version: found.version, source: sourceName })}</p>
          {selected ? (
            <p className="fine" role="status">{t("releaseDiscovery.selected", { version: found.version, source: sourceName })}</p>
          ) : (
            <Press
              type="button"
              look={prominent ? "main" : "plain"}
              small={!prominent}
              disabled={disabled || checking}
              onClick={() => { onUse(found.version, found.sourceId); }}
            >
              {t("releaseDiscovery.use", { version: found.version })}
            </Press>
          )}
        </div>
      ) : null}
      {failure ? <div ref={failureRef}><Note tone="bad" icon="mind">{failure}</Note></div> : null}
    </section>
  );
}
