import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { Check, Flag, Loader2, Quote, RefreshCw, Search, Send } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Slider } from "@vrooli/react-component-library/Slider/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";

import {
  REVIEW_ASPECTS,
  reviewApi,
  type FindingPart,
  type ReviewDetail,
  type ReviewEvent,
  type ReviewFinding,
  type ReviewItem,
  type ReviewList,
  type ReviewNumber,
  type ReviewOwner,
  type VerdictInput,
} from "../api/review";
import { selectors } from "../consts/selectors";
import { SurfaceFrame } from "./VariationPage";

const RESTING = 5;
const QUOTE_LIMIT = 400;

/** The decisions the operator may record, each with the effect it has on the loop. */
const DECISIONS: { value: string; label: string; description: string }[] = [
  { value: "rate_only", label: "Rate only", description: "Score the aspects you touched; leave the version open." },
  { value: "approve", label: "Keep this version", description: "This exact copy is good to send or publish as it stands." },
  { value: "revise", label: "Revise this version", description: "Register a new version; the loop routes the fix to the owner your note names." },
];

/** How a sensor reads: the operator's, an AI critic's, a check's, or nothing. */
function basisLabel(basis: string | null | undefined): string {
  if (basis === "operator") return "you";
  if (basis === "critic") return "AI critic";
  if (basis === "check") return "check";
  return "unscored";
}

/** A small glyph that says who produced a reading, so AI and operator numbers never blur. */
function basisGlyph(judge?: string, basis?: string | null): string {
  if (judge) {
    if (judge.startsWith("critic:check-")) return "⚙";
    if (judge.startsWith("critic:")) return "✦";
    return "★";
  }
  if (basis === "check") return "⚙";
  if (basis === "operator") return "★";
  if (basis === "critic") return "✦";
  return "•";
}

/** A short, stable, token-safe reference for a quoted passage. */
function quoteRef(quote: string): string {
  let hash = 5381;
  for (let index = 0; index < quote.length; index += 1) hash = ((hash << 5) + hash + quote.charCodeAt(index)) >>> 0;
  return `passage-${hash.toString(36)}`;
}

function NumberChip({ value }: { value: ReviewNumber | null }) {
  if (!value || value.n === null) {
    return <span className="rounded-control bg-app-surface-muted px-2 py-1 text-xs text-app-muted-foreground">Not scored</span>;
  }
  return (
    <span
      className="inline-flex items-center gap-1 rounded-control bg-app-surface-muted px-2 py-1 text-xs font-medium"
      data-basis={value.basis ?? "none"}
      data-confident={value.confident}
      title={`${basisLabel(value.basis)}${value.confident ? "" : " · provisional"}`}
    >
      {basisGlyph(undefined, value.basis)} {value.n}/10 · {basisLabel(value.basis)}
      {!value.confident && <span className="text-app-muted-foreground"> · provisional</span>}
    </span>
  );
}

function FindingRow({ row }: { row: ReviewFinding }) {
  return (
    <li className="rounded-control border border-app-border p-3 text-sm" data-severity={row.severity}>
      <span className="font-medium">{row.finding}</span>
      <span className="block text-xs text-app-muted-foreground">
        {row.severity} · owner {row.owner ?? "unrouted"} · {row.action}
      </span>
    </li>
  );
}

/** One reading in the thread: an operator verdict, a critic score, or an owner's reply. */
function ThreadEvent({ event }: { event: ReviewEvent }) {
  const glyph = basisGlyph(event.judge);
  const who = event.judge === "operator" || !event.judge
    ? "you"
    : event.judge.startsWith("critic:check-") ? "check" : event.judge.replace("critic:", "AI · ");
  const head = [
    event.aspect ?? "overall",
    typeof event.score === "number" ? `${String(event.score)}/10` : null,
    event.decision && event.decision !== "rate_only" ? event.decision : null,
  ].filter(Boolean).join(" · ");
  return (
    <li className="flex gap-3 border-l-2 border-app-border pl-3 text-sm" data-judge={event.judge ?? "owner"}>
      <span aria-hidden className="pt-0.5" title={who}>{glyph}</span>
      <div className="flex flex-col gap-1">
        <span className="text-xs text-app-muted-foreground">{who}{event.at ? ` · ${event.at}` : ""}</span>
        {head && <span className="font-medium">{head}</span>}
        {event.owner && <span className="text-xs">about <span className="font-medium">{event.owner}</span></span>}
        {event.parts?.length ? (
          <ul className="flex flex-col gap-1">
            {event.parts.map((part) => (
              <li key={`${part.kind}:${part.ref}`} className="text-xs italic text-app-muted-foreground">“{part.quote ?? part.ref}”</li>
            ))}
          </ul>
        ) : null}
        {event.note && <p className="whitespace-pre-wrap">{event.note}</p>}
      </div>
    </li>
  );
}

function Thread({ detail }: { detail: ReviewDetail }) {
  const events = useMemo(() => {
    const rows: ReviewEvent[] = [
      ...detail.critiques.map((row) => ({ ...row, judge: row.judge ?? "critic:unstated" })),
      ...detail.verdicts.map((row) => ({ ...row, judge: row.judge ?? "operator" })),
      ...detail.dispositions,
    ];
    return rows.sort((a, b) => (a.at ?? "").localeCompare(b.at ?? ""));
  }, [detail]);
  if (events.length === 0) {
    return <p className="text-sm text-app-muted-foreground">No reviews yet.</p>;
  }
  return (
    <ul className="flex flex-col gap-3" data-testid="review-thread">
      {events.map((event, index) => <ThreadEvent key={`${event.judge ?? "owner"}-${String(index)}`} event={event} />)}
    </ul>
  );
}

/** The draft list: the sidebar rail. Filter by name; each row shows its number and open work. */
function Rail({
  list, filtered, query, onQuery, selectedId, onSelect,
}: {
  list: ReviewList;
  filtered: ReviewItem[];
  query: string;
  onQuery: (value: string) => void;
  selectedId?: string;
  onSelect: (id: string) => void;
}) {
  return (
    <Card className="lg:sticky lg:top-4 lg:max-h-[calc(100vh-2rem)] lg:overflow-hidden">
      <CardHeader>
        <CardTitle>Waiting for review</CardTitle>
        <CardDescription>{list.count} draft{list.count === 1 ? "" : "s"} · copy Prose Studio owns</CardDescription>
      </CardHeader>
      <CardContent className="flex min-h-0 flex-col gap-3">
        <label className="flex items-center gap-2 rounded-control border border-app-border px-2 py-1 text-sm">
          <Search className="h-4 w-4 text-app-muted-foreground" aria-hidden />
          <input
            type="search"
            className="min-w-0 flex-1 bg-transparent outline-none"
            placeholder="Filter drafts…"
            value={query}
            onChange={(event) => { onQuery(event.target.value); }}
            data-testid="review-rail-search"
            aria-label="Filter drafts"
          />
        </label>
        <ul className="flex min-h-0 flex-col gap-2 overflow-auto" data-testid="review-list">
          {filtered.map((item) => {
            const open = item.open.filter((row) => row.severity === "high").length;
            return (
              <li key={item.deliverable_id}>
                <button
                  type="button"
                  className="flex w-full flex-col items-start gap-1 rounded-control border border-app-border p-3 text-left hover:bg-app-surface-muted"
                  aria-current={item.deliverable_id === selectedId}
                  onClick={() => { onSelect(item.deliverable_id); }}
                  data-testid={`review-item-${item.deliverable_id}`}
                >
                  <span className="text-sm font-medium">{item.title}</span>
                  <span className="flex flex-wrap items-center gap-2">
                    <NumberChip value={item.number} />
                    {item.line && <span className="text-xs text-app-muted-foreground">{item.line}</span>}
                    {open > 0 && <span className="text-xs text-app-danger">{open} open</span>}
                  </span>
                </button>
              </li>
            );
          })}
          {filtered.length === 0 && (
            <li><p className="text-sm text-app-muted-foreground">No draft matches “{query}”.</p></li>
          )}
        </ul>
      </CardContent>
    </Card>
  );
}

/** The draft itself, big and readable: what the operator is judging. */
function CopyPane({ detail, copyRef }: { detail?: ReviewDetail; copyRef: RefObject<HTMLPreElement> }) {
  if (!detail) {
    return (
      <Card className="flex items-center justify-center">
        <CardContent><p className="py-16 text-center text-app-muted-foreground">Choose a draft to review.</p></CardContent>
      </Card>
    );
  }
  return (
    <Card className="min-w-0">
      <CardHeader>
        <div className="flex flex-wrap items-center gap-2">
          <NumberChip value={detail.number} />
          {detail.line && <span className="text-xs text-app-muted-foreground">Line {detail.line}</span>}
          <span className="text-xs text-app-muted-foreground">{detail.deliverable_id} · {detail.version}</span>
        </div>
        <CardTitle className="text-xl">{detail.title}</CardTitle>
        <CardDescription>{detail.summary}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {detail.review_prompt && <p className="text-sm italic text-app-muted-foreground">{detail.review_prompt}</p>}
        <pre ref={copyRef} className="whitespace-pre-wrap rounded-control border border-app-border bg-app-surface-muted p-5 text-base leading-relaxed" data-testid="review-copy">{detail.copy}</pre>
        {detail.source && <p className="text-xs text-app-muted-foreground">Source: {detail.source}</p>}
      </CardContent>
    </Card>
  );
}

interface ComposerProps {
  detail: ReviewDetail;
  others: ReviewItem[];
  owners: ReviewOwner[];
  copyRef: RefObject<HTMLPreElement>;
  onSent: (message: string) => void;
}

/** One exact version: rate it, quote a passage, name a process owner, keep or revise it, say why. */
function ReviewComposer({ detail, others, owners, copyRef, onSent }: ComposerProps) {
  const [ratings, setRatings] = useState<Record<string, number>>({});
  const [decision, setDecision] = useState("rate_only");
  const [comment, setComment] = useState("");
  const [quotes, setQuotes] = useState<FindingPart[]>([]);
  const [owner, setOwner] = useState("");
  const [flagTargets, setFlagTargets] = useState<string[]>([]);
  const [flagAspect, setFlagAspect] = useState("overall");
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    setRatings({}); setDecision("rate_only"); setComment(""); setQuotes([]); setOwner("");
    setFlagTargets([]); setFlagAspect("overall"); setFailure("");
  }, [detail.deliverable_id, detail.version]);

  const ratedCount = Object.keys(ratings).length;
  const mustQuote = detail.copy.trim().length > 0;
  const hasContent = ratedCount > 0 || comment.trim().length > 0 || quotes.length > 0 || decision !== "rate_only";

  const decisionHelp = DECISIONS.find((row) => row.value === decision)?.description ?? "";

  /** Add the browser's current selection inside the copy as a passage finding. */
  function quoteSelection() {
    const selection = window.getSelection();
    const text = (selection?.toString() ?? "").trim().replace(/\s+/g, " ").slice(0, QUOTE_LIMIT);
    if (!text || !copyRef.current || !selection?.anchorNode || !copyRef.current.contains(selection.anchorNode)) return;
    setQuotes((current) => (current.some((part) => part.ref === quoteRef(text)) ? current : [...current, { kind: "passage", ref: quoteRef(text), quote: text }]));
  }

  const verdicts = useMemo<VerdictInput[]>(() => {
    if (!hasContent) return [];
    const stamp = new Date().toISOString();
    const base = { deliverable_id: detail.deliverable_id, version: detail.version, sha256: detail.sha256 ?? "", source: "hub" as const, judge: "operator" as const, at: stamp };
    const rows: VerdictInput[] = [];
    for (const [aspect, score] of Object.entries(ratings)) {
      rows.push({ ...base, decision: "rate_only", aspect, score, ref: `${detail.deliverable_id}:${detail.version}:${aspect}:${stamp}` });
    }
    const note = comment.trim();
    if (decision !== "rate_only" || note || quotes.length > 0 || owner) {
      rows.push({
        ...base,
        decision: decision === "rate_only" ? "feedback_only" : (decision as VerdictInput["decision"]),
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
      for (const verdict of verdicts) await reviewApi.verdict(detail.deliverable_id, verdict);
      if (flagTargets.length > 0) {
        await reviewApi.flag(detail.deliverable_id, { aspect: flagAspect, targets: flagTargets });
      }
      setRatings({}); setDecision("rate_only"); setComment(""); setQuotes([]); setOwner(""); setFlagTargets([]);
      const flagged = flagTargets.length > 0 ? ` · flagged ${String(flagTargets.length)} related` : "";
      onSent((decision === "approve" ? "Kept" : decision === "revise" ? "Marked for revision" : "Saved") + flagged);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : "Could not save the verdict");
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
                value={value ?? (known?.n ?? RESTING)}
                defaultMarker={known?.n ?? undefined}
                formatValue={(score) => `${String(score)}/10`}
                onChange={(score) => { setRatings((current) => ({ ...current, [aspect.id]: score })); }}
                onChangeCommit={(score) => { setRatings((current) => ({ ...current, [aspect.id]: score })); }}
                testId={`review-rating-${aspect.id}`}
              />
              {known && <NumberChip value={known} />}
            </li>
          );
        })}
      </ul>

      <div className="flex flex-wrap items-center gap-3">
        <Button variant="outline" onClick={quoteSelection} disabled={!mustQuote} data-testid="review-quote">
          <Quote className="h-4 w-4" aria-hidden /> Quote selection
        </Button>
        <span className="text-xs text-app-muted-foreground">Select words in the copy to attach them.</span>
      </div>
      {quotes.length > 0 && (
        <ul className="flex flex-col gap-1" data-testid="review-quotes">
          {quotes.map((part) => (
            <li key={part.ref} className="flex items-start gap-2 rounded-control border border-app-border p-2 text-xs">
              <span className="flex-1 italic">“{part.quote}”</span>
              <button type="button" className="text-app-muted-foreground hover:text-app-danger"
                onClick={() => { setQuotes((current) => current.filter((row) => row.ref !== part.ref)); }}>Remove</button>
            </li>
          ))}
        </ul>
      )}

      <div className="flex flex-col gap-1">
        <label className="flex flex-wrap items-end gap-3 text-sm">
          Decision
          <Select
            value={decision}
            onValueChange={setDecision}
            options={DECISIONS.map((row) => ({ value: row.value, label: row.label }))}
            testId="review-decision"
          />
        </label>
        <span className="text-xs text-app-muted-foreground">{decisionHelp}</span>
      </div>

      <div className="flex flex-col gap-1 border-t border-app-border pt-3">
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={owner === "" ? false : true}
            onChange={(event) => { setOwner(event.target.checked ? "prose-studio" : ""); }}
            data-testid="review-owner-toggle"
          />
          About the process, not just this draft
        </label>
        {owner !== "" && (
          <label className="flex flex-col gap-1 text-sm">
            Owner to improve
            <Select
              value={owner}
              onValueChange={setOwner}
              options={owners.map((row) => ({ value: row.id, label: `${row.id} · ${row.kind}` }))}
              testId="review-owner"
            />
            <span className="text-xs text-app-muted-foreground">
              {owners.find((row) => row.id === owner)?.description ?? "The fix is routed to this owner's own home."}
            </span>
          </label>
        )}
      </div>

      <label className="flex flex-col gap-1 text-sm">
        What is wrong, or what to keep
        <Textarea
          rows={4}
          value={comment}
          maxLength={6000}
          placeholder="Say what should change, or what makes it work. The loop routes the fix to the owner it names."
          onChange={(event) => { setComment(event.target.value); }}
          data-testid="review-comment"
        />
      </label>

      {others.length > 0 && (
        <details className="rounded-control border border-app-border p-3">
          <summary className="flex cursor-pointer items-center gap-2 text-sm font-medium">
            <Flag className="h-4 w-4" aria-hidden /> Flag related drafts
          </summary>
          <div className="mt-3 flex flex-col gap-3">
            <p className="text-xs text-app-muted-foreground">
              A finding on this draft often concerns others that share a style or situation. Flagging opens work on them,
              for one aspect, until each is independently assessed. It carries no score.
            </p>
            <label className="flex flex-col gap-1 text-sm">
              Aspect
              <Select value={flagAspect} onValueChange={setFlagAspect}
                options={REVIEW_ASPECTS.map((row) => ({ value: row.id, label: row.label }))} testId="review-flag-aspect" />
            </label>
            <ul className="flex max-h-48 flex-col gap-1 overflow-auto" data-testid="review-flag-targets">
              {others.map((item) => (
                <li key={item.deliverable_id}>
                  <label className="flex items-center gap-2 text-xs">
                    <input
                      type="checkbox"
                      checked={flagTargets.includes(item.deliverable_id)}
                      onChange={(event) => {
                        setFlagTargets((current) => event.target.checked
                          ? [...current, item.deliverable_id]
                          : current.filter((id) => id !== item.deliverable_id));
                      }}
                    />
                    {item.title}
                  </label>
                </li>
              ))}
            </ul>
          </div>
        </details>
      )}

      <div className="flex items-center gap-3">
        <Button onClick={() => { void send(); }} disabled={!hasContent || sending} data-testid="review-send">
          {sending ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden /> : <Send className="h-4 w-4" aria-hidden />}
          {sending ? "Saving…" : "Send review"}
        </Button>
        {ratedCount > 0 && <span className="text-sm text-app-muted-foreground">{ratedCount} rated</span>}
        {failure && <p role="alert" className="text-sm text-app-danger">{failure}</p>}
      </div>
    </div>
  );
}

/** The right side panel: answer the feedback, or switch to the inputs behind the draft. */
function Panel({
  detail, others, owners, copyRef, tab, onTab, notice, onSent,
}: {
  detail?: ReviewDetail;
  others: ReviewItem[];
  owners: ReviewOwner[];
  copyRef: RefObject<HTMLPreElement>;
  tab: "feedback" | "inputs";
  onTab: (tab: "feedback" | "inputs") => void;
  notice?: string;
  onSent: (message: string) => void;
}) {
  if (!detail) return null;
  const tabButton = (id: "feedback" | "inputs", label: string) => (
    <button
      type="button"
      role="tab"
      aria-selected={tab === id}
      className={`flex-1 rounded-control px-3 py-2 text-sm font-medium ${tab === id ? "bg-app-surface-muted" : "text-app-muted-foreground hover:bg-app-surface-muted"}`}
      onClick={() => { onTab(id); }}
      data-testid={`review-tab-${id}`}
    >
      {label}
    </button>
  );
  return (
    <Card className="lg:sticky lg:top-4 lg:max-h-[calc(100vh-2rem)] lg:overflow-auto">
      <CardContent className="flex flex-col gap-4">
        <div className="flex gap-1 rounded-control border border-app-border p-1" role="tablist" aria-label="Draft panel">
          {tabButton("feedback", "Feedback")}
          {tabButton("inputs", "Inputs")}
        </div>

        {tab === "feedback" ? (
          <>
            {notice && <p role="status" className="flex items-center gap-2 rounded-control border border-app-border bg-app-surface-muted p-3 text-sm"><Check className="h-4 w-4" aria-hidden /> {notice}</p>}

            <section className="flex flex-col gap-2">
              <h3 className="text-sm font-medium">What is open</h3>
              {detail.open.length === 0 ? (
                <p className="text-sm text-app-muted-foreground">Nothing open on this version.</p>
              ) : (
                <ul className="flex flex-col gap-2" data-testid="review-open">
                  {detail.open.map((row, index) => <FindingRow key={`${row.finding}-${String(index)}`} row={row} />)}
                </ul>
              )}
            </section>

            <section className="flex flex-col gap-2 border-t border-app-border pt-3">
              <h3 className="text-sm font-medium">Thread</h3>
              <Thread detail={detail} />
            </section>

            <section className="flex flex-col gap-3 border-t border-app-border pt-3">
              <h3 className="text-sm font-medium">Your review</h3>
              <ReviewComposer detail={detail} others={others} owners={owners} copyRef={copyRef} onSent={onSent} />
            </section>
          </>
        ) : (
          <section className="flex flex-col gap-3" data-testid="review-inputs">
            <div className="flex flex-wrap items-center gap-2">
              <NumberChip value={detail.number} />
              <span className="text-xs text-app-muted-foreground">{detail.kind} · {detail.version}</span>
            </div>
            <dl className="flex flex-col gap-2 text-sm">
              <div><dt className="text-xs text-app-muted-foreground">Review question</dt><dd>{detail.review_prompt ?? "—"}</dd></div>
              <div><dt className="text-xs text-app-muted-foreground">Summary</dt><dd>{detail.summary ?? "—"}</dd></div>
              <div><dt className="text-xs text-app-muted-foreground">Source</dt><dd className="break-all">{detail.source ?? "—"}</dd></div>
              {detail.parts.length > 0 && (
                <div><dt className="text-xs text-app-muted-foreground">Attached</dt><dd>{detail.parts.map((part) => part.role).join(", ")}</dd></div>
              )}
            </dl>
            <div className="flex flex-col gap-2">
              <h3 className="text-sm font-medium">Aspect scores</h3>
              <ul className="flex flex-col gap-2">
                {REVIEW_ASPECTS.map((aspect) => (
                  <li key={aspect.id} className="flex items-center justify-between gap-2 text-sm">
                    <span>{aspect.label}</span>
                    <NumberChip value={detail.aspects[aspect.id] ?? null} />
                  </li>
                ))}
              </ul>
            </div>
          </section>
        )}
      </CardContent>
    </Card>
  );
}

/** The review workflow: the draft list, the exact copy large, and a panel to answer or inspect inputs. */
export function ReviewPage() {
  const [list, setList] = useState<ReviewList>();
  const [owners, setOwners] = useState<ReviewOwner[]>([]);
  const [selectedId, setSelectedId] = useState<string>();
  const [detail, setDetail] = useState<ReviewDetail>();
  const [loading, setLoading] = useState(true);
  const [detailLoading, setDetailLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [query, setQuery] = useState("");
  const [tab, setTab] = useState<"feedback" | "inputs">("feedback");
  const copyRef = useRef<HTMLPreElement>(null);

  const refresh = useCallback(async (keepId?: string) => {
    setLoading(true);
    setError("");
    try {
      const next = await reviewApi.list();
      // Keep open copies first so review reminders land on actionable work.
      const items = [...next.items].sort((a, b) => Number(a.can_close) - Number(b.can_close));
      setList({ ...next, items });
      setSelectedId((current) => keepId ?? current ?? items[0]?.deliverable_id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "The review ledger could not be read");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void refresh(); }, [refresh]);
  useEffect(() => { reviewApi.owners().then(setOwners).catch(() => { setOwners([]); }); }, []);

  useEffect(() => {
    if (!selectedId) return undefined;
    let active = true;
    setDetailLoading(true);
    reviewApi.show(selectedId)
      .then((next) => { if (active) setDetail(next); })
      .catch((err: unknown) => { if (active) setError(err instanceof Error ? err.message : "Could not read the draft"); })
      .finally(() => { if (active) setDetailLoading(false); });
    return () => { active = false; };
  }, [selectedId]);

  const sent = useCallback((message: string) => {
    setNotice(message);
    void refresh(selectedId);
  }, [refresh, selectedId]);

  const others = useMemo(
    () => (list?.items ?? []).filter((item) => item.deliverable_id !== selectedId),
    [list, selectedId],
  );
  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const items = list?.items ?? [];
    if (!needle) return items;
    return items.filter((item) => `${item.title} ${item.summary ?? ""} ${item.deliverable_id}`.toLowerCase().includes(needle));
  }, [list, query]);

  return (
    <SurfaceFrame
      eyebrow="Prose Studio"
      title="Review"
      description="Every draft Vrooli has written for you to send or publish. Read it large, answer in the side panel, and switch to Inputs to see how it was made — the loop routes each fix to the owner it names, so it improves without you in the loop."
      testId={selectors.pages.review}
      headingId="review-heading"
    >
      {error && <p role="alert" className="rounded-control border border-app-danger p-4">{error}</p>}
      {loading && !list ? (
        <p role="status" className="flex items-center gap-2 text-app-muted-foreground"><RefreshCw className="h-4 w-4 animate-spin" aria-hidden /> Loading the review ledger…</p>
      ) : list && list.count === 0 ? (
        <Card><CardContent><p className="text-app-muted-foreground">No copy is waiting for review.</p></CardContent></Card>
      ) : list ? (
        <div className="grid gap-4 lg:grid-cols-[19rem_minmax(0,1fr)_24rem]">
          <Rail list={list} filtered={filtered} query={query} onQuery={setQuery} selectedId={selectedId} onSelect={setSelectedId} />
          {detailLoading && !detail
            ? <Card><CardContent><p role="status" className="flex items-center gap-2 text-app-muted-foreground"><RefreshCw className="h-4 w-4 animate-spin" aria-hidden /> Loading the draft…</p></CardContent></Card>
            : <CopyPane detail={detail} copyRef={copyRef} />}
          <Panel detail={detail} others={others} owners={owners} copyRef={copyRef} tab={tab} onTab={setTab} notice={notice} onSent={sent} />
        </div>
      ) : null}
    </SurfaceFrame>
  );
}
