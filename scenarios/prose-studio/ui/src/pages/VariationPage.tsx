import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { useState } from "react";
import type { ReactNode } from "react";
import { Input } from "@vrooli/react-component-library/Input/1";
import { proseApi, type Candidate, type Generation } from "../api/prose";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { selectors } from "../consts/selectors";

// Early sessions stored measurements on each candidate, before the round
// carried separate semantic and lexical results. Keep the score and its
// basis together when falling back to those sessions.
function comparison(result?: Generation) {
  const round = result?.round;
  const metrics =
    round?.semantic_set_measurements ??
    round?.lexical_set_measurements ??
    result?.candidates?.[0]?.set_measurements;
  const unavailable =
    metrics?.diversity_available === false ||
    metrics?.pair_count === 0 ||
    (metrics?.candidate_count !== undefined && metrics.candidate_count < 2);
  return {
    basis: metrics?.basis ?? round?.measurement_basis,
    diversity: unavailable ? undefined : metrics?.diversity,
    pairCount: metrics?.pair_count,
  };
}

export function VariationPage() {
  const { t } = useTranslation();

  const [profile, setProfile] = useState("prose-studio/human-voice");
  const [query, setQuery] = useState("");
  const [result, setResult] = useState<Generation>();
  const [loading, setLoading] = useState(false);
  const [actingOn, setActingOn] = useState<string>();
  const [notice, setNotice] = useState<string>();
  const [error, setError] = useState<string>();
  const generateReason = loading
    ? t(strings.studioTools.generatingAMeasuredCandidateSet)
    : !profile.trim()
      ? t(strings.studioTools.enterProfileBeforeGenerating)
      : !query.trim()
        ? t(strings.studioTools.enterSubjectBeforeGenerating)
        : undefined;
  const generate = async () => {
    setLoading(true);
    setError(undefined);
    setNotice(undefined);
    try {
      setResult(await proseApi.generate(profile, query));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Generation failed");
    } finally {
      setLoading(false);
    }
  };
  const reroll = async () => {
    const session = result?.session;
    if (!session?.id) return;
    setLoading(true);
    setError(undefined);
    setNotice(undefined);
    try {
      const rejected = new Set(session.rejected ?? []);
      const pinned = new Set(session.pinned ?? []);
      for (const candidate of result?.candidates ?? []) {
        const id = typeof candidate === "string" ? candidate : candidate.id;
        if (rejected.has(id) || pinned.has(id)) continue;
        await proseApi.sessionAction("reject", session.id, id);
      }
      setResult(await proseApi.reroll(session.id));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Reroll failed");
    } finally {
      setLoading(false);
    }
  };
  const act = async (
    action: "pin" | "unpin" | "reject" | "commit",
    candidateId: string,
  ) => {
    if (!result?.session.id) return;
    setActingOn(candidateId);
    setError(undefined);
    setNotice(undefined);
    try {
      const session = await proseApi.sessionAction(
        action,
        result.session.id,
        candidateId,
      );
      setResult((current) => (current ? { ...current, session } : current));
      setNotice(
        action === "commit"
          ? "Choice saved to this session."
          : action === "reject"
            ? "Rejected for this session; future rerolls will avoid it."
            : action === "pin"
              ? "Kept for the next reroll."
              : "Removed from kept choices.",
      );
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : "Could not save this choice. Your draft is still here; try again.",
      );
    } finally {
      setActingOn(undefined);
    }
  };
  return (
    <SurfaceFrame
      eyebrow="Generation"
      title={t(strings.studioTools.variationBoard)}
      description="Review measured drafts, keep or reject each in one tap, and save a choice when it is ready. The board never orders prose by a taste score."
      testId={selectors.pages.variation}
      headingId="variation-heading"
    >
      <div className="grid gap-3 rounded-control border border-app-border p-4 md:grid-cols-[1fr_2fr_auto]">
        <label className="text-sm">
          {t(strings.studioTools.profile)}
          <Input
            value={profile}
            onChange={(event) => setProfile(event.target.value)}
          />
        </label>
        <label className="text-sm">
          {t(strings.studioTools.subject)}
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            data-testid={selectors.studio.subject}
            placeholder={t(strings.studioTools.describeTheShippedSubject)}
          />
        </label>
        <Button
          disabled={loading || !profile.trim() || !query.trim()}
          onClick={() => void generate()}
          title={generateReason}
        >
          {t(strings.studioTools.generate)}
        </Button>
      </div>
      {generateReason && (
        <p className="text-sm text-app-muted-foreground">{generateReason}</p>
      )}
      <VariationBoard
        candidates={result?.candidates}
        session={result?.session}
        {...comparison(result)}
        loading={loading || !!actingOn}
        error={error}
        notice={notice}
        onReroll={() => void reroll()}
        onAction={(action, id) => void act(action, id)}
      />
      {error && result?.candidates?.length ? (
        <Button
          className="min-h-11 self-start"
          onClick={() => {
            setError(undefined);
            void reroll();
          }}
        >
          {t(strings.studioTools.retryWithoutLosingThisSet)}
        </Button>
      ) : null}
    </SurfaceFrame>
  );
}

/**
 * Measured prose variation board: an embeddable set of candidates with set-level
 * diversity and explicit keep, reject, and commit actions.
 *
 * @vrooliWidget prose-studio-variation-board
 * @vrooliWidgetSlot full
 * @vrooliWidgetScope scenario
 * @vrooliWidgetExport VariationBoard
 * @vrooliWidgetDescription Measured prose variation board with set-level diversity and keep, reject, and commit actions.
 * @vrooliWidgetProps {"type":"object","additionalProperties":true}
 */
export function VariationBoard({
  candidates = [],
  diversity,
  pairCount,
  basis,
  loading = false,
  error,
  notice,
  session,
  onReroll,
  onAction,
}: {
  candidates?: readonly (Candidate | string)[];
  diversity?: number;
  pairCount?: number;
  basis?: string;
  loading?: boolean;
  error?: string;
  notice?: string;
  session?: {
    id: string;
    status?: string;
    pinned?: string[];
    rejected?: string[];
  };
  onReroll?: () => void;
  onAction?: (
    action: "pin" | "unpin" | "reject" | "commit",
    candidateId: string,
  ) => void;
}) {
  const { t } = useTranslation();

  const hasCandidates = candidates.length > 0;
  const size = candidates.length;
  const pairs = pairCount ?? (size * (size - 1)) / 2;
  // Older singleton rounds stored diversity=1 even though there was no pair.
  const score = size >= 2 && pairs > 0 ? diversity : undefined;
  const label = strings.studioTools;
  const missing = t(size === 1 ? label.needSecondDraft : label.noComparisonYet);
  const method =
    basis?.startsWith("lexical token 1-3 gram cosine/Jaccard blend") ||
    basis?.startsWith("lexical mean of word-frequency cosine similarity")
      ? t(label.lexicalComparison)
      : basis;
  const reroll = () => onReroll?.();
  const rerollReason = loading
    ? t(strings.studioTools.generatingAMeasuredCandidateSet)
    : !hasCandidates
      ? t(strings.studioTools.generateRoundBeforeRerolling)
      : undefined;
  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>{t(strings.studioTools.candidateSpread)}</CardTitle>
          <CardDescription>
            {t(
              strings.studioTools
                .setDiversityIsReportedOnceForTheSetIndividualCard,
            )}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className="flex items-center justify-between gap-4 rounded-control bg-app-surface-muted p-4">
            <div>
              <p className="text-sm text-app-muted-foreground">
                {t(strings.studioTools.diversityBasis)}
              </p>
              <p className="font-medium">
                {score === undefined ? missing : method}
              </p>
              {score !== undefined && (
                <p className="text-sm">{t(label.pairsCompared, { pairs })}</p>
              )}
            </div>
            <p
              className="text-2xl font-semibold"
              aria-label={
                score === undefined
                  ? missing
                  : t(label.setDiversityScore, { score })
              }
            >
              {score === undefined ? "—" : score.toFixed(2)}
            </p>
          </div>
        </CardContent>
      </Card>
      {loading && (
        <p
          role="status"
          className="rounded-control border border-app-border p-4"
        >
          {t(strings.studioTools.generatingAMeasuredCandidateSet)}
        </p>
      )}
      {error && (
        <p
          role="alert"
          className="rounded-control border border-app-danger p-4"
        >
          {error}
        </p>
      )}
      {notice && (
        <p
          role="status"
          className="rounded-control border border-app-border p-4"
        >
          {notice}
        </p>
      )}
      {!loading && !error && candidates.length === 0 && (
        <EmptyState
          title={t(strings.studioTools.noCandidateSetYet)}
          description="Choose a profile and query to create the first measured round. Candidates remain visible when they fail a hard constraint."
          action={
            <>
              <Button
                disabled
                title={t(strings.studioTools.generationHasNotStarted)}
              >
                {t(strings.studioTools.generateCandidates)}
              </Button>
              <p className="text-sm text-app-muted-foreground">
                {t(strings.studioTools.generationHasNotStarted)}
              </p>
            </>
          }
        />
      )}
      {candidates.map((candidate, index) => {
        const item =
          typeof candidate === "string"
            ? { id: candidate, text: candidate }
            : candidate;
        const pinned = session?.pinned?.includes(item.id) ?? false;
        const rejected = session?.rejected?.includes(item.id) ?? false;
        const busy = loading;
        const actionReason = busy
          ? t(strings.studioTools.actionInProgress)
          : session?.status === "committed"
            ? t(strings.studioTools.choiceSavedToThisSession)
            : rejected
              ? t(strings.studioTools.rejectedForThisSession)
              : undefined;
        return (
          <Card
            key={`${item.id}-${index}`}
            tabIndex={0}
            aria-label={`Candidate ${index + 1}`}
          >
            <CardContent>
              <p className="whitespace-pre-wrap">{item.text}</p>
              <p className="mt-3 text-sm text-app-muted-foreground">
                {item.eligibility?.eligible === false
                  ? `Retained but ineligible: ${item.eligibility.reason ?? "constraint"}`
                  : "Measured draft; review the content and its supporting facts."}
              </p>
              {session && (
                <div className="mt-4 flex flex-wrap gap-2 border-t border-app-border pt-3">
                  <Button
                    type="button"
                    className="min-h-11"
                    disabled={
                      busy || rejected || session.status === "committed"
                    }
                    title={actionReason}
                    onClick={() =>
                      onAction?.(pinned ? "unpin" : "pin", item.id)
                    }
                  >
                    {pinned ? "Unkeep" : "Keep"}
                  </Button>
                  <Button
                    type="button"
                    className="min-h-11"
                    disabled={
                      busy || rejected || session.status === "committed"
                    }
                    title={actionReason}
                    onClick={() => onAction?.("reject", item.id)}
                  >
                    {rejected ? "Rejected" : "Reject"}
                  </Button>
                  <Button
                    type="button"
                    className="min-h-11"
                    disabled={
                      busy || rejected || session.status === "committed"
                    }
                    title={actionReason}
                    onClick={() => onAction?.("commit", item.id)}
                  >
                    {session.status === "committed"
                      ? "Choice saved"
                      : "Save this choice"}
                  </Button>
                  {(pinned ||
                    rejected ||
                    actionReason ||
                    session.status === "committed") && (
                    <span className="self-center text-sm" role="status">
                      {actionReason ??
                        (rejected
                          ? t(strings.studioTools.rejectedForThisSession)
                          : t(strings.studioTools.keptForRerolls))}
                    </span>
                  )}
                </div>
              )}
            </CardContent>
          </Card>
        );
      })}
      <div className="flex flex-wrap gap-3">
        <Button
          type="button"
          className="min-h-11"
          disabled={!hasCandidates || loading}
          onClick={reroll}
          title={rerollReason}
        >
          {t(strings.studioTools.noneOfTheseReroll)}
        </Button>
        {rerollReason && (
          <span className="self-center text-sm text-app-muted-foreground">
            {!hasCandidates && !loading
              ? t(strings.studioTools.disabledUntilACandidateSetExists)
              : rerollReason}
          </span>
        )}
      </div>
    </div>
  );
}

function SurfaceFrame({
  eyebrow,
  title,
  description,
  testId,
  headingId,
  headingTestId,
  children,
}: {
  eyebrow: string;
  title: string;
  description: string;
  testId: string;
  headingId: string;
  headingTestId?: string;
  children: ReactNode;
}) {
  return (
    <section
      data-testid={testId}
      className="flex flex-col gap-6"
      aria-labelledby={headingId}
    >
      <div className="flex flex-col gap-2">
        <p className="text-xs font-semibold uppercase tracking-[0.18em] text-app-primary">
          {eyebrow}
        </p>
        <h2
          data-testid={headingTestId}
          id={headingId}
          className="text-2xl font-semibold"
        >
          {title}
        </h2>
        <p className="max-w-2xl text-app-muted-foreground">{description}</p>
      </div>
      {children}
    </section>
  );
}

export { SurfaceFrame };
