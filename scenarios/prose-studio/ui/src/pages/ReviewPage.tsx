import { Check, RefreshCw } from "lucide-react";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from "react";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";

import {
  REVIEW_ASPECTS,
  reviewApi,
  type ReviewDetail,
  type ReviewItem,
  type ReviewList,
  type ReviewOwner,
} from "../api/review";
import { selectors } from "../consts/selectors";
import { SurfaceFrame } from "./VariationPage";

import { ReviewComposer } from "./ReviewComposer";
import { NumberChip } from "./ReviewNumberChip";
import { FindingRow, Thread } from "./ReviewThread";
import { ReviewRail } from "./ReviewRail";

/** The draft itself, big and readable: what the operator is judging. */
function CopyPane({
  detail,
  copyRef,
}: {
  detail?: ReviewDetail;
  copyRef: RefObject<HTMLPreElement>;
}) {
  const { t } = useTranslation();

  if (!detail) {
    return (
      <Card className="flex items-center justify-center">
        <CardContent>
          <p className="py-16 text-center text-app-muted-foreground">
            {t(strings.reviewLedger.chooseADraftToReview)}
          </p>
        </CardContent>
      </Card>
    );
  }
  return (
    <Card className="min-w-0">
      <CardHeader>
        <div className="flex flex-wrap items-center gap-2">
          <NumberChip value={detail.number} />
          {detail.line && (
            <span className="text-xs text-app-muted-foreground">
              {t(strings.reviewLedger.line)} {detail.line}
            </span>
          )}
          <span className="text-xs text-app-muted-foreground">
            {detail.deliverable_id} · {detail.version}
          </span>
        </div>
        <CardTitle className="text-xl">{detail.title}</CardTitle>
        <CardDescription>{detail.summary}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {detail.review_prompt && (
          <p className="text-sm italic text-app-muted-foreground">
            {detail.review_prompt}
          </p>
        )}
        <pre
          ref={copyRef}
          className="whitespace-pre-wrap rounded-control border border-app-border bg-app-surface-muted p-5 text-base leading-relaxed"
          data-testid="review-copy"
        >
          {detail.copy}
        </pre>
        {detail.source && (
          <p className="text-xs text-app-muted-foreground">
            {t(strings.reviewLedger.source)} {detail.source}
          </p>
        )}
      </CardContent>
    </Card>
  );
}

/** The right side panel: answer the feedback, or switch to the inputs behind the draft. */
function Panel({
  detail,
  others,
  owners,
  copyRef,
  tab,
  onTab,
  notice,
  onSent,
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
  const { t } = useTranslation();

  if (!detail) return null;
  const tabButton = (id: "feedback" | "inputs", label: string) => (
    <button
      type="button"
      role="tab"
      aria-selected={tab === id}
      className={`touch-target flex-1 rounded-control px-3 py-2 text-sm font-medium ${tab === id ? "bg-app-surface-muted" : "text-app-muted-foreground hover:bg-app-surface-muted"}`}
      onClick={() => {
        onTab(id);
      }}
      data-testid={`review-tab-${id}`}
    >
      {label}
    </button>
  );
  return (
    <Card className="lg:sticky lg:top-4 lg:max-h-[calc(100dvh-2rem)] lg:overflow-auto">
      <CardContent className="flex flex-col gap-4">
        <div
          className="flex gap-1 rounded-control border border-app-border p-1"
          role="tablist"
          aria-label={t(strings.reviewLedger.draftPanel)}
        >
          {tabButton("feedback", "Feedback")}
          {tabButton("inputs", "Inputs")}
        </div>

        {tab === "feedback" ? (
          <>
            {notice && (
              <p
                role="status"
                className="flex items-center gap-2 rounded-control border border-app-border bg-app-surface-muted p-3 text-sm"
              >
                <Check className="h-4 w-4" aria-hidden /> {notice}
              </p>
            )}

            <section className="flex flex-col gap-2">
              <h3 className="text-sm font-medium">
                {t(strings.reviewLedger.whatIsOpen)}
              </h3>
              {detail.open.length === 0 ? (
                <p className="text-sm text-app-muted-foreground">
                  {t(strings.reviewLedger.nothingOpenOnThisVersion)}
                </p>
              ) : (
                <ul className="flex flex-col gap-2" data-testid="review-open">
                  {detail.open.map((row, index) => (
                    <FindingRow
                      key={`${row.finding}-${String(index)}`}
                      row={row}
                    />
                  ))}
                </ul>
              )}
            </section>

            <section className="flex flex-col gap-2 border-t border-app-border pt-3">
              <h3 className="text-sm font-medium">
                {t(strings.reviewLedger.thread)}
              </h3>
              <Thread detail={detail} />
            </section>

            <section className="flex flex-col gap-3 border-t border-app-border pt-3">
              <h3 className="text-sm font-medium">
                {t(strings.reviewLedger.yourReview)}
              </h3>
              <ReviewComposer
                detail={detail}
                others={others}
                owners={owners}
                copyRef={copyRef}
                onSent={onSent}
              />
            </section>
          </>
        ) : (
          <section className="flex flex-col gap-3" data-testid="review-inputs">
            <div className="flex flex-wrap items-center gap-2">
              <NumberChip value={detail.number} />
              <span className="text-xs text-app-muted-foreground">
                {detail.kind} · {detail.version}
              </span>
            </div>
            <dl className="flex flex-col gap-2 text-sm">
              <div>
                <dt className="text-xs text-app-muted-foreground">
                  {t(strings.reviewLedger.reviewQuestion)}
                </dt>
                <dd>{detail.review_prompt ?? "—"}</dd>
              </div>
              <div>
                <dt className="text-xs text-app-muted-foreground">
                  {t(strings.reviewLedger.summary)}
                </dt>
                <dd>{detail.summary ?? "—"}</dd>
              </div>
              <div>
                <dt className="text-xs text-app-muted-foreground">
                  {t(strings.reviewLedger.source2)}
                </dt>
                <dd className="break-all">{detail.source ?? "—"}</dd>
              </div>
              {detail.parts.length > 0 && (
                <div>
                  <dt className="text-xs text-app-muted-foreground">
                    {t(strings.reviewLedger.attached)}
                  </dt>
                  <dd>{detail.parts.map((part) => part.role).join(", ")}</dd>
                </div>
              )}
            </dl>
            <div className="flex flex-col gap-2">
              <h3 className="text-sm font-medium">
                {t(strings.reviewLedger.aspectScores)}
              </h3>
              <ul className="flex flex-col gap-2">
                {REVIEW_ASPECTS.map((aspect) => (
                  <li
                    key={aspect.id}
                    className="flex items-center justify-between gap-2 text-sm"
                  >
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
  const { t } = useTranslation();

  const [list, setList] = useState<ReviewList>();
  const [owners, setOwners] = useState<ReviewOwner[]>([]);
  const [selectedId, setSelectedId] = useState<string | undefined>(
    () =>
      new URLSearchParams(window.location.search).get("deliverable_id") ??
      undefined,
  );
  const [selectedVersion, setSelectedVersion] = useState<string | undefined>(
    () =>
      new URLSearchParams(window.location.search).get("version") ?? undefined,
  );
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
      const items = [...next.items].sort(
        (a, b) => Number(a.can_close) - Number(b.can_close),
      );
      setList({ ...next, items });
      setSelectedId((current) => keepId || current || items[0]?.deliverable_id);
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : "The review ledger could not be read",
      );
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);
  useEffect(() => {
    reviewApi
      .owners()
      .then(setOwners)
      .catch(() => {
        setOwners([]);
      });
  }, []);

  useEffect(() => {
    if (!selectedId) return undefined;
    let active = true;
    setDetailLoading(true);
    setDetail(undefined);
    reviewApi
      .show(selectedId, selectedVersion)
      .then((next) => {
        if (active) setDetail(next);
      })
      .catch((err: unknown) => {
        if (active)
          setError(
            err instanceof Error ? err.message : "Could not read the draft",
          );
      })
      .finally(() => {
        if (active) setDetailLoading(false);
      });
    return () => {
      active = false;
    };
  }, [selectedId, selectedVersion, list]);

  const sent = useCallback(
    (message: string) => {
      setNotice(message);
      void refresh(selectedId);
    },
    [refresh, selectedId],
  );

  const others = useMemo(
    () =>
      (list?.items ?? []).filter((item) => item.deliverable_id !== selectedId),
    [list, selectedId],
  );
  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const items = list?.items ?? [];
    if (!needle) return items;
    return items.filter((item) =>
      `${item.title} ${item.summary ?? ""} ${item.deliverable_id}`
        .toLowerCase()
        .includes(needle),
    );
  }, [list, query]);

  return (
    <SurfaceFrame
      eyebrow="Prose Studio"
      title={t(strings.reviewLedger.review)}
      description="Every draft Vrooli has written for you to send or publish. Read it large, answer in the side panel, and switch to Inputs to see how it was made — the loop routes each fix to the owner it names, so it improves without you in the loop."
      testId={selectors.pages.review}
      headingId="review-heading"
    >
      {error && (
        <p
          role="alert"
          className="rounded-control border border-app-danger p-4"
        >
          {error}
        </p>
      )}
      {loading && !list ? (
        <p
          role="status"
          className="flex items-center gap-2 text-app-muted-foreground"
        >
          <RefreshCw className="h-4 w-4 animate-spin" aria-hidden />{" "}
          {t(strings.reviewLedger.loadingTheReviewLedger)}
        </p>
      ) : list && list.count === 0 ? (
        <Card>
          <CardContent>
            <p className="text-app-muted-foreground">
              {t(strings.reviewLedger.noCopyIsWaitingForReview)}
            </p>
          </CardContent>
        </Card>
      ) : list ? (
        <div className="grid gap-4 lg:grid-cols-[19rem_minmax(0,1fr)_24rem]">
          <ReviewRail
            list={list}
            filtered={filtered}
            query={query}
            onQuery={setQuery}
            selectedId={selectedId}
            selectedVersion={selectedVersion}
            onSelect={(id, version) => {
              setSelectedId(id);
              setSelectedVersion(version);
            }}
          />
          {detailLoading && !detail ? (
            <Card>
              <CardContent>
                <p
                  role="status"
                  className="flex items-center gap-2 text-app-muted-foreground"
                >
                  <RefreshCw className="h-4 w-4 animate-spin" aria-hidden />{" "}
                  {t(strings.reviewLedger.loadingTheDraft)}
                </p>
              </CardContent>
            </Card>
          ) : (
            <CopyPane detail={detail} copyRef={copyRef} />
          )}
          <Panel
            detail={detail}
            others={others}
            owners={owners}
            copyRef={copyRef}
            tab={tab}
            onTab={setTab}
            notice={notice}
            onSent={sent}
          />
        </div>
      ) : null}
    </SurfaceFrame>
  );
}
