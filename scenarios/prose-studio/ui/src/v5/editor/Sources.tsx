import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { studioApi, type Run } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { draftLinks } from "./links";

export function LinksInDraft({ text }: { text: string }) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState("");
  const links = draftLinks(text);
  function copy(url: string) {
    const clipboard = navigator.clipboard as Clipboard | undefined;
    if (!clipboard) return;
    setCopied(url);
    try {
      void Promise.resolve(clipboard.writeText(url)).catch(() =>
        setCopied((current) => (current === url ? "" : current)),
      );
    } catch {
      setCopied("");
    }
  }
  return (
    <section
      className="edSource edDraftLinks"
      aria-labelledby="edDraftLinksTitle"
    >
      <h3 id="edDraftLinksTitle">{t(strings.studioEditor.draftLinks)}</h3>
      <p className="quiet">{t(strings.studioEditor.draftLinksHint)}</p>
      {links.length ? (
        <ul className="edLinkList">
          {links.map((link) => (
            <li className="edLinkItem" key={link.href}>
              <a
                className="edLinkMain"
                href={link.href}
                target="_blank"
                rel="noopener noreferrer"
              >
                <span className="edLinkTitle">{link.title}</span>
                <span className="edLinkHost">{link.host}</span>
              </a>
              <div className="edLinkUrlRow">
                <code className="edLinkUrl">{link.url}</code>
                <button
                  type="button"
                  className="outline edLinkCopy"
                  aria-label={t(strings.studioEditor.copyLinkLabel, {
                    title: link.title,
                  })}
                  onClick={() => copy(link.url)}
                >
                  {copied === link.url
                    ? t(strings.studioEditor.copied)
                    : t(strings.studioEditor.copyLink)}
                </button>
              </div>
            </li>
          ))}
        </ul>
      ) : (
        <p className="quiet">{t(strings.studioEditor.noDraftLinks)}</p>
      )}
    </section>
  );
}

function webLink(value: string) {
  try {
    const url = new URL(value);
    if (/^https?:$/.test(url.protocol) && !url.username && !url.password)
      return url.href;
  } catch {
    // A source may be a local record or an incomplete address.
  }
}

export function SourceText({ text }: { text: string }) {
  return (
    <div style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
      {text.split(/(https?:\/\/[^\s<>"']+)/giu).map((part, i) => {
        if (i % 2 === 0) return part;
        const link = part
          .replace(/[.,!?;]+$/u, "")
          .replace(/(?<!\([^()]*)\)$/u, "");
        const href = webLink(link);
        return href ? (
          <span key={i}>
            <a href={href} target="_blank" rel="noopener noreferrer">
              {link}
            </a>
            {part.slice(link.length)}
          </span>
        ) : (
          part
        );
      })}
    </div>
  );
}

export function OriginalEvidence({ runId }: { runId: string }) {
  const { t } = useTranslation();
  const run = useQuery({
    queryKey: ["studio", "run", runId],
    queryFn: () => studioApi.run(runId),
    enabled: !!runId,
  });
  if (run.error) return <p role="alert">{run.error.message}</p>;
  if (!run.data) return null;
  const { request, evidence } = run.data;
  return (
    <details>
      <summary>{t(strings.studioEditor.originalEvidence)}</summary>
      <Attribution findings={run.data.grounding} />
      {request.context && <SourceText text={request.context} />}
      {evidence?.citations?.map((c, i) => (
        <div className="edSource" key={i}>
          <strong>
            [{i + 1}] {c.title}
          </strong>
          <SourceText text={c.url} />
          {c.retrievedAt && (
            <time dateTime={c.retrievedAt}>{c.retrievedAt}</time>
          )}
          <div className="quote">{c.excerpt}</div>
        </div>
      ))}
      <p>{evidence?.gaps?.join(" · ")}</p>
    </details>
  );
}

export function Attribution({ findings }: { findings: Run["grounding"] }) {
  const { t } = useTranslation();
  const drafts = findings?.map((rows) => rows?.filter((r) => !r.supported));
  if (!drafts?.some((rows) => rows?.length)) return null;
  return (
    <section className="edSource">
      <strong>{t(strings.attribution.title)}</strong>
      <p className="quiet">{t(strings.attribution.limits)}</p>
      {drafts.map((rows, i) =>
        rows?.length ? (
          <details key={i}>
            <summary>
              {t(strings.attribution.draft, { number: i + 1, total: rows.length })}
            </summary>
            {rows.map((row, j) => (
              <div key={j}>
                <div className="quote">{row.text}</div>
                {row.reason && <p className="quiet">{row.reason}</p>}
              </div>
            ))}
          </details>
        ) : null,
      )}
    </section>
  );
}
