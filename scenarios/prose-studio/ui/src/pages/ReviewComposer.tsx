import { Flag, Loader2, Quote, Send } from "lucide-react";
import { useEffect, useMemo, useState, type RefObject } from "react";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Slider } from "@vrooli/react-component-library/Slider/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";

import {
  REVIEW_ASPECTS,
  reviewApi,
  type FindingPart,
  type ReviewDetail,
  type ReviewItem,
  type ReviewOwner,
  type VerdictInput,
} from "../api/review";

import { NumberChip } from "./ReviewNumberChip";
const RESTING = 5;
const QUOTE_LIMIT = 400;

/** The decisions the operator may record, each with the effect it has on the loop. */
const DECISIONS: { value: string; label: string; description: string }[] = [
  {
    value: "rate_only",
    label: "Rate only",
    description: "Score the aspects you touched; leave the version open.",
  },
  {
    value: "approve",
    label: "Keep this version",
    description: "This exact copy is good to send or publish as it stands.",
  },
  {
    value: "revise",
    label: "Revise this version",
    description:
      "Register a new version; the loop routes the fix to the owner your note names.",
  },
];

/** A short, stable, token-safe reference for a quoted passage. */
function quoteRef(quote: string): string {
  let hash = 5381;
  for (let index = 0; index < quote.length; index += 1)
    hash = ((hash << 5) + hash + quote.charCodeAt(index)) >>> 0;
  return `passage-${hash.toString(36)}`;
}

interface ComposerProps {
  detail: ReviewDetail;
  others: ReviewItem[];
  owners: ReviewOwner[];
  copyRef: RefObject<HTMLPreElement>;
  onSent: (message: string) => void;
}

/** One exact version: rate it, quote a passage, name a process owner, keep or revise it, say why. */
export function ReviewComposer({
  detail,
  others,
  owners,
  copyRef,
  onSent,
}: ComposerProps) {
  const { t } = useTranslation();

  const [ratings, setRatings] = useState<Record<string, number>>({});
  const [decision, setDecision] = useState("rate_only");
  const [comment, setComment] = useState("");
  const [quotes, setQuotes] = useState<FindingPart[]>([]);
  const [owner, setOwner] = useState("");
  const [targetVersions, setTargetVersions] = useState<Record<string, string>>(
    {},
  );
  const flagTargets = Object.keys(targetVersions);
  const [flagAspect, setFlagAspect] = useState("overall");
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    setRatings({});
    setDecision("rate_only");
    setComment("");
    setQuotes([]);
    setOwner("");
    setTargetVersions({});
    setFlagAspect("overall");
    setFailure("");
  }, [detail.deliverable_id, detail.version]);

  const ratedCount = Object.keys(ratings).length;
  const mustQuote = detail.copy.trim().length > 0;
  const hasContent =
    ratedCount > 0 ||
    comment.trim().length > 0 ||
    quotes.length > 0 ||
    decision !== "rate_only";

  const decisionHelp =
    DECISIONS.find((row) => row.value === decision)?.description ?? "";

  /** Add the browser's current selection inside the copy as a passage finding. */
  function quoteSelection() {
    const selection = window.getSelection();
    const text = (selection?.toString() ?? "")
      .trim()
      .replace(/\s+/g, " ")
      .slice(0, QUOTE_LIMIT);
    if (
      !text ||
      !copyRef.current ||
      !selection?.anchorNode ||
      !copyRef.current.contains(selection.anchorNode)
    )
      return;
    setQuotes((current) =>
      current.some((part) => part.ref === quoteRef(text))
        ? current
        : [...current, { kind: "passage", ref: quoteRef(text), quote: text }],
    );
  }

  const verdicts = useMemo<VerdictInput[]>(() => {
    if (!hasContent) return [];
    const stamp = new Date().toISOString();
    const base = {
      deliverable_id: detail.deliverable_id,
      version: detail.version,
      sha256: detail.sha256 ?? "",
      review_binding: detail.review_binding,
      source: "hub" as const,
      judge: "operator" as const,
      at: stamp,
    };
    const rows: VerdictInput[] = [];
    for (const [aspect, score] of Object.entries(ratings)) {
      rows.push({
        ...base,
        decision: "rate_only",
        aspect,
        score,
        ref: `${detail.deliverable_id}:${detail.version}:${aspect}:${stamp}`,
      });
    }
    const note = comment.trim();
    if (decision !== "rate_only" || note || quotes.length > 0 || owner) {
      rows.push({
        ...base,
        decision:
          decision === "rate_only"
            ? "feedback_only"
            : (decision as VerdictInput["decision"]),
        ref: `${detail.deliverable_id}:${detail.version}:decision:${stamp}`,
        ...(note ? { note } : {}),
        ...(owner ? { owner } : {}),
        ...(quotes.length ? { parts: quotes } : {}),
      });
    }
    return rows;
  }, [detail, ratings, decision, comment, quotes, owner, hasContent]);

  async function send() {
    if (!hasContent || sending) return;
    setSending(true);
    setFailure("");
    try {
      for (const verdict of verdicts)
        await reviewApi.verdict(detail.deliverable_id, verdict);
      if (flagTargets.length > 0) {
        await reviewApi.flag(detail.deliverable_id, {
          aspect: flagAspect,
          targets: flagTargets,
          sourceVersion: detail.version,
          targetVersions,
        });
      }
      setRatings({});
      setDecision("rate_only");
      setComment("");
      setQuotes([]);
      setOwner("");
      setTargetVersions({});
      const flagged =
        flagTargets.length > 0
          ? ` · flagged ${String(flagTargets.length)} related`
          : "";
      onSent(
        (decision === "approve"
          ? "Kept"
          : decision === "revise"
            ? "Marked for revision"
            : "Saved") + flagged,
      );
    } catch (error) {
      setFailure(
        error instanceof Error ? error.message : "Could not save the verdict",
      );
    } finally {
      setSending(false);
    }
  }

  return (
    <div className="flex flex-col gap-4" data-testid="review-composer">
      <ul className="flex flex-col gap-3" data-testid="review-ratings">
        {REVIEW_ASPECTS.map((aspect) => {
          const value = ratings[aspect.id];
          const known = detail.aspects[aspect.id];
          return (
            <li key={aspect.id} className="flex items-center gap-3">
              <span className="w-20 text-sm">{aspect.label}</span>
              <Slider
                className="flex-1"
                aria-label={aspect.label}
                min={1}
                max={10}
                step={1}
                showValue="inline"
                value={value ?? known?.n ?? RESTING}
                defaultMarker={known?.n ?? undefined}
                formatValue={(score) => `${String(score)}/10`}
                onChange={(score) => {
                  setRatings((current) => ({ ...current, [aspect.id]: score }));
                }}
                onChangeCommit={(score) => {
                  setRatings((current) => ({ ...current, [aspect.id]: score }));
                }}
                testId={`review-rating-${aspect.id}`}
              />
              {known && <NumberChip value={known} />}
            </li>
          );
        })}
      </ul>

      <div className="flex flex-wrap items-center gap-3">
        <Button
          variant="outline"
          onClick={quoteSelection}
          disabled={!mustQuote}
          data-testid="review-quote"
        >
          <Quote className="h-4 w-4" aria-hidden />{" "}
          {t(strings.reviewLedger.quoteSelection)}{" "}
        </Button>
        <span className="text-xs text-app-muted-foreground">
          {t(strings.reviewLedger.selectWordsInTheCopyToAttachThem)}
        </span>
      </div>
      {quotes.length > 0 && (
        <ul className="flex flex-col gap-1" data-testid="review-quotes">
          {quotes.map((part) => (
            <li
              key={part.ref}
              className="flex items-start gap-2 rounded-control border border-app-border p-2 text-xs"
            >
              <span className="flex-1 italic">“{part.quote}”</span>
              <button
                type="button"
                className="text-app-muted-foreground hover:text-app-danger"
                onClick={() => {
                  setQuotes((current) =>
                    current.filter((row) => row.ref !== part.ref),
                  );
                }}
              >
                {t(strings.reviewLedger.remove)}
              </button>
            </li>
          ))}
        </ul>
      )}

      <div className="flex flex-col gap-1">
        <label
          htmlFor="review-decision"
          className="flex flex-wrap items-end gap-3 text-sm"
        >
          {t(strings.reviewLedger.decision)}{" "}
          <Select
            value={decision}
            onValueChange={setDecision}
            options={DECISIONS.map((row) => ({
              value: row.value,
              label: row.label,
            }))}
            id="review-decision"
            testId="review-decision"
          />
        </label>
        <span className="text-xs text-app-muted-foreground">
          {decisionHelp}
        </span>
      </div>

      <div className="flex flex-col gap-1 border-t border-app-border pt-3">
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={owner === "" ? false : true}
            onChange={(event) => {
              setOwner(event.target.checked ? "prose-studio" : "");
            }}
            data-testid="review-owner-toggle"
          />
          {t(strings.reviewLedger.aboutTheProcessNotJustThisDraft)}{" "}
        </label>
        {owner !== "" && (
          <label htmlFor="review-owner" className="flex flex-col gap-1 text-sm">
            {t(strings.reviewLedger.ownerToImprove)}{" "}
            <Select
              value={owner}
              onValueChange={setOwner}
              options={owners.map((row) => ({
                value: row.id,
                label: `${row.id} · ${row.kind}`,
              }))}
              id="review-owner"
              testId="review-owner"
            />
            <span className="text-xs text-app-muted-foreground">
              {owners.find((row) => row.id === owner)?.description ??
                "The fix is routed to this owner's own home."}
            </span>
          </label>
        )}
      </div>

      <label htmlFor="review-comment" className="flex flex-col gap-1 text-sm">
        {t(strings.reviewLedger.whatIsWrongOrWhatToKeep)}{" "}
        <Textarea
          rows={4}
          value={comment}
          maxLength={6000}
          placeholder={t(
            strings.reviewLedger
              .sayWhatShouldChangeOrWhatMakesItWorkTheLoopRoutes,
          )}
          onChange={(event) => {
            setComment(event.target.value);
          }}
          id="review-comment"
          data-testid="review-comment"
        />
      </label>

      {others.length > 0 && (
        <details className="rounded-control border border-app-border p-3">
          <summary className="flex cursor-pointer items-center gap-2 text-sm font-medium">
            <Flag className="h-4 w-4" aria-hidden />{" "}
            {t(strings.reviewLedger.flagRelatedDrafts)}{" "}
          </summary>
          <div className="mt-3 flex flex-col gap-3">
            <p className="text-xs text-app-muted-foreground">
              {t(
                strings.reviewLedger
                  .aFindingOnThisDraftOftenConcernsOthersThatShareAS,
              )}{" "}
            </p>
            <label
              htmlFor="review-flag-aspect"
              className="flex flex-col gap-1 text-sm"
            >
              {t(strings.reviewLedger.aspect)}{" "}
              <Select
                value={flagAspect}
                onValueChange={setFlagAspect}
                options={REVIEW_ASPECTS.map((row) => ({
                  value: row.id,
                  label: row.label,
                }))}
                id="review-flag-aspect"
                testId="review-flag-aspect"
              />
            </label>
            <ul
              className="flex max-h-48 flex-col gap-1 overflow-auto"
              data-testid="review-flag-targets"
            >
              {others.map((item) => (
                <li key={item.deliverable_id + ":" + item.version}>
                  <label className="flex items-center gap-2 text-xs">
                    <input
                      type="checkbox"
                      checked={
                        targetVersions[item.deliverable_id] === item.version
                      }
                      onChange={(event) => {
                        setTargetVersions(
                          event.target.checked
                            ? {
                                ...targetVersions,
                                [item.deliverable_id]: item.version,
                              }
                            : Object.fromEntries(
                                Object.entries(targetVersions).filter(
                                  ([id]) => id !== item.deliverable_id,
                                ),
                              ),
                        );
                      }}
                    />
                    {item.title} · {item.version}
                  </label>
                </li>
              ))}
            </ul>
          </div>
        </details>
      )}

      <div className="flex items-center gap-3">
        <Button
          onClick={() => {
            void send();
          }}
          disabled={!hasContent || sending}
          data-testid="review-send"
        >
          {sending ? (
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden />
          ) : (
            <Send className="h-4 w-4" aria-hidden />
          )}
          {sending ? "Saving…" : "Send review"}
        </Button>
        {ratedCount > 0 && (
          <span className="text-sm text-app-muted-foreground">
            {ratedCount} {t(strings.reviewLedger.rated)}
          </span>
        )}
        {failure && (
          <p role="alert" className="text-sm text-app-danger">
            {failure}
          </p>
        )}
      </div>
    </div>
  );
}
