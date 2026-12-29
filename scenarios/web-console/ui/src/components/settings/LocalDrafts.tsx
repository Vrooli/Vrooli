import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { strings } from "../../consts/strings";
import type { ComposerDraft } from "../../hooks/useComposerDraft";
import { copyText } from "../../lib/clipboard";
import { listLocalDrafts } from "../../lib/localDrafts";

export interface DraftControls {
  composerDraft?: ComposerDraft;
  onOpenComposer?: () => void;
}

export function LocalDrafts({ composerDraft, onOpenComposer, panes, onRequestClose }: DraftControls & {
  panes: { sessionId: string; name: string }[];
  onRequestClose: () => void;
}) {
  const { t } = useTranslation();
  const labels = strings.settings.sessionsSection;
  const [drafts, setDrafts] = useState(listLocalDrafts);
  const [feedback, setFeedback] = useState("");
  const active = panes.find(p => p.sessionId === composerDraft?.getSessionId());

  return (
    <SettingsList.Group>
      <details className="min-w-0" onToggle={event => {
        if (event.currentTarget.open) {
          setDrafts(listLocalDrafts());
          setFeedback("");
        }
      }}>
        <summary className="cursor-pointer py-2 text-sm font-medium text-wc-text-secondary">
          {t(labels.draftsTitle)}
        </summary>
        <p className="mb-2 text-xs text-wc-text-muted">
          {t(!drafts ? labels.draftsUnavailable : !drafts.length ? labels.draftsEmpty : labels.draftsHint)}
        </p>
        {drafts?.map(({ sessionId, text }) => (
          <div key={sessionId ?? ""} className="flex min-w-0 flex-col gap-2 border-t border-wc-default py-3">
            <span className="break-all text-xs text-wc-text-muted">
              {panes.find(p => p.sessionId === sessionId)?.name ?? [t(labels.draftsDetached), sessionId].filter(Boolean).join(" · ")}
            </span>
            <pre dir="auto" className="max-h-44 select-text overflow-auto whitespace-pre-wrap break-words rounded-lg bg-wc-surface-input p-2 text-sm">{text}</pre>
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" variant="ghost" onClick={async () => {
                setFeedback(t(await copyText(text) ? labels.draftsCopied : labels.draftsCopyFailed));
              }}>{t(labels.draftsCopy)}</Button>
              {active && composerDraft && onOpenComposer && active.sessionId !== sessionId && (
                <Button size="sm" variant="outline" onClick={() => {
                  if (composerDraft.getSessionId() !== active.sessionId) return;
                  const current = composerDraft.getValue();
                  composerDraft.setValue(current ? current + "\n" + text : text);
                  onRequestClose();
                  onOpenComposer();
                }}>{t(labels.draftsAppend, { name: active.name })}</Button>
              )}
            </div>
          </div>
        ))}
        <span role="status" className="text-xs text-wc-text-secondary">{feedback}</span>
      </details>
    </SettingsList.Group>
  );
}
