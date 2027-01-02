import { Check, Copy } from "lucide-react";
import { useState, useId } from "react";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function AgentInstructions({ instructions }: { instructions: string }) {
  const { t } = useTranslation();
  const { settings } = strings;
  const id = useId();
  const [preview, setPreview] = useState(false);
  const [copied, setCopied] = useState<boolean>();
  async function copy() {
    try {
      await navigator.clipboard.writeText(instructions);
      setCopied(true);
    } catch {
      setCopied(false);
      setPreview(true);
    }
  }
  const Icon = copied ? Check : Copy;
  return (
    <div className="stack tight">
      <div className="row wrap">
        <button type="button" onClick={() => void copy()}>
          <Icon size={17} aria-hidden />
          <span aria-live="polite">{t(copied ? strings.access.copied : settings.prompt)}</span>
        </button>
        <button
          type="button"
          className="ghost"
          aria-expanded={preview}
          aria-controls={id}
          onClick={() => setPreview(!preview)}
        >
          {t(preview ? settings.collapse : settings.inspect)}
        </button>
      </div>
      <div hidden={!preview} id={id}>
        {preview && (
          <label className="field">
            {t(settings.selectPrompt)}
            <textarea rows={5} readOnly value={instructions} onFocus={(event) => event.target.select()} />
          </label>
        )}
      </div>
    </div>
  );
}

export function BrowserInstructions() {
  const { t } = useTranslation();
  const { settings, live } = strings;
  return (
    <div className="stack tight">
      <p>{t(live.agentAccess)}</p>
      <details className="tab-guide">
        <summary>{t(settings.oneTab)}</summary>
        <ol>
          <li>{t(settings.setupChrome)}</li>
          <li>{t(settings.approveTab)}</li>
          <li>{t(settings.chooseTab)}</li>
        </ol>
        <p>{t(settings.keepPrivate)}</p>
      </details>
      <AgentInstructions instructions={t(settings.guide)} />
    </div>
  );
}
