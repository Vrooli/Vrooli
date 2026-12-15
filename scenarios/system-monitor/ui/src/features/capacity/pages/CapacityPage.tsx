import type { ReactNode } from 'react';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { PageHeader } from '@vrooli/react-component-library/PageHeader/2';
import { useCapacity } from '../hooks/useCapacity';
import { useCapacityInsights } from '../hooks/useCapacityInsights';
import { PoolNowList } from '../components/PoolNowList';
import { ConsumersPanel } from '../components/ConsumersPanel';
import { UsageHeatmap } from '../components/UsageHeatmap';
import { DeferredQueuePanel } from '../components/DeferredQueuePanel';
import { AdmissionsPanel } from '../components/AdmissionsPanel';
import { ClaimsTable } from '../components/ClaimsTable';
import { FootprintEvidence } from '../components/FootprintEvidence';
import { FindingsPanel } from '../components/FindingsPanel';
import { PolicyPanel } from '../components/PolicyPanel';
import { ActionButton } from '../../../shared/components/ActionButton';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import { formatClock, hostClockNote, hostClockOf, orderPools, parseInstant } from '../capacityFormat';
import './CapacityPage.css';

const Section = ({ id, title, children }: { id: string; title: string; children: ReactNode }) => (
  <section className="capacity-page__section" aria-labelledby={`capacity-${id}`}>
    <h3 id={`capacity-${id}`} className="capacity-page__section-heading">{title}</h3>
    {children}
  </section>
);

/**
 * The Capacity page, read top to bottom on a phone: how full the machine is
 * now, who is using it, when it is busy, what work is waiting and why, how requests were
 * answered, whether the claims are right, then the policy levers. Every
 * figure is the platform capacity engine's; this page only arranges them.
 */
export const CapacityPage = () => {
  const {
    overview,
    reconciliation,
    policy,
    isLoading,
    isPolicyLoading,
    error,
    reconciliationError,
    policyLoadError,
    policyError,
    policyOutcomeUnknown,
    isSavingPolicy,
    refresh,
    refreshPolicy,
    savePolicy,
    acknowledgePolicyReadback,
  } = useCapacity();
  const insights = useCapacityInsights();

  const sensingAvailable = overview?.sensingAvailable ?? false;
  const usage = insights.usage;
  const pools = usage ? orderPools(usage.pools) : [];
  const busy = isLoading || isPolicyLoading || insights.isLoading;
  // Every time on the page is the machine's: the week grid and quiet hours
  // are its local hours, so the queue and the readings follow the same clock.
  const clock = hostClockOf(usage);
  const readAt = usage?.observedAt ? formatClock(usage.observedAt, clock) : '';
  const clockNote = hostClockNote(clock, (usage && parseInstant(usage.observedAt)) ?? new Date());

  return (
    <section className="capacity-page">
      <PageHeader title="Capacity" titleTestId="system-monitor-capacity" actions={(
        <ActionButton
          type="button"
          onClick={() => { void refresh(); void refreshPolicy(); void insights.refresh(); }}
          disabled={busy}
          variant="secondary"
        >
          {busy ? 'Refreshing…' : 'Refresh'}
        </ActionButton>
      )} />

      {(readAt || clockNote) && <p className="text-xs text-muted page-context">
        {readAt && <>Usage snapshot · {readAt}</>}
        {clockNote && <> <span className="capacity-page__clock-note">{clockNote}</span></>}
      </p>}

      {error && (
        <Alert
          tone="danger"
          title="Capacity request failed"
          description={`${error} ${overview ? 'The last successful capacity snapshot remains visible; this refresh did not replace it.' : 'No successful capacity snapshot is available yet.'}`}
        />
      )}
      {policyLoadError && !policyOutcomeUnknown && (
        <Alert
          tone="danger"
          title="Policy refresh failed"
          description={`${policyLoadError}${policy ? ' The last received policy values remain visible.' : ' No successful policy read is available.'}`}
          actions={<ActionButton type="button" onClick={() => { void refreshPolicy(); }} disabled={isPolicyLoading}>Retry policy read</ActionButton>}
        />
      )}

      {/*
        * Rendered only when sensing DID work. When it did not, the same
        * warnings are the reason text inside the blind panel below, and
        * showing them twice would read as two separate problems.
        */}
      {overview && sensingAvailable && overview.warnings.length > 0 && (
        <Alert tone="warning" title="Sensing warnings" descriptionAs="div" description={(
          <ul className="capacity-page__warning-list">
            {overview.warnings.map((warning) => (
              <li key={warning}>{warning}</li>
            ))}
          </ul>
        )} />
      )}

      <Section id="now" title="Right now">
        {insights.usageError && (
          <Alert
            tone="danger"
            title="Usage record unavailable"
            description={`${insights.usageError} ${usage ? 'The last successful reading remains visible.' : 'Showing what the GPU itself reports where it can.'}`}
          />
        )}
        {!usage && insights.isLoading && <LoadingSkeleton variant="list" count={1} label="Loading GPU usage" />}
        {(pools.length > 0 || (overview?.gpus.length ?? 0) > 0) && (
          <PoolNowList pools={pools} gpus={overview?.gpus ?? []} />
        )}
        {overview && overview.gpus.length === 0 && (
          /*
           * An empty GPU list has two completely different causes and they
           * must never share a message. If sensing was available and returned
           * nothing, the host genuinely has no GPU. If sensing was NOT
           * available, we did not look — and "No GPUs detected on this host"
           * would be an assertion about the machine that this page has no
           * evidence for. The unavailable branch reports the blindness and
           * the reason for it, and never a count.
           */
          sensingAvailable ? (
            <SurfaceCard className="capacity-empty capacity-page__empty-card">
              No GPUs detected on this host.
            </SurfaceCard>
          ) : (
            <Alert tone="info" title="GPU contention unreadable" descriptionAs="div" description={(
              <>
                <p>
                  No GPU probe answered on this host, so this page cannot say whether a
                  GPU is present. This is a gap in what can be measured here — not a
                  report that the machine has none.
                </p>
                {overview.warnings.length > 0 && (
                  <ul className="capacity-page__warning-list">
                    {overview.warnings.map((warning) => (
                      <li key={warning}>{warning}</li>
                    ))}
                  </ul>
                )}
              </>
            )} />
          )
        )}
      </Section>

      <Section id="consumers" title="Who is using it">
        {insights.consumersError && (
          <Alert
            tone="danger"
            title="Who is using the machine could not be read"
            description={`${insights.consumersError} ${insights.consumers ? 'The last successful reading remains visible.' : 'This page cannot say who is using the machine.'}`}
          />
        )}
        {insights.consumers && (
          <ConsumersPanel
            consumers={insights.consumers}
            order={insights.consumersOrder}
            onOrderChange={insights.chooseConsumersOrder}
            isLoading={insights.isConsumersLoading}
          />
        )}
        {!insights.consumers && insights.isConsumersLoading && <LoadingSkeleton variant="list" count={1} label="Loading machine users" />}
      </Section>

      {usage && (
        <Section id="busy" title="When it is busy">
          <UsageHeatmap pools={pools} quietHours={usage.quietHours} observedAt={usage.observedAt} clock={{ zone: usage.zone, offsetSeconds: usage.utcOffsetSeconds }} />
        </Section>
      )}

      <Section id="waiting" title="Waiting work">
        {insights.queueError && (
          <Alert
            tone="danger"
            title="Queue unavailable"
            description={`${insights.queueError} ${insights.queue ? 'The last successful read remains visible.' : 'This page cannot say what is waiting.'}`}
          />
        )}
        {insights.queue && <DeferredQueuePanel queue={insights.queue} clock={clock} />}
        {!insights.queue && insights.isLoading && <LoadingSkeleton variant="list" count={1} label="Loading waiting work" />}
      </Section>

      {usage && (
        <Section id="answers" title="Requests answered">
          <AdmissionsPanel admissions={usage.admissions} since={usage.since} clock={clock} />
        </Section>
      )}

      {!overview && isLoading && (
        <LoadingSkeleton variant="list" count={2} label="Loading capacity claims" />
      )}
      {overview && (
        <>
          <Section id="claims" title="Claims">
            <ClaimsTable claims={overview.claims} />
            {insights.footprintsError && (
              <Alert
                tone="danger"
                title="Sizing evidence unavailable"
                description={`${insights.footprintsError} ${insights.footprints ? 'The last successful read remains visible.' : 'The claims above still show how each was sized.'}`}
              />
            )}
            {insights.footprints && <FootprintEvidence footprints={insights.footprints} clock={clock} />}
          </Section>

          <Section id="unclaimed" title="GPU use against claims">
            <FindingsPanel
              findings={reconciliation?.findings ?? []}
              available={sensingAvailable}
              error={reconciliationError}
              hasPreviousRead={reconciliation !== null}
              onRetry={() => { void refresh(); }}
            />
          </Section>
        </>
      )}

      {!policy && isPolicyLoading && (
        <LoadingSkeleton variant="list" count={1} label="Loading capacity policy" />
      )}
      {policy && (
        <Section id="policy" title="Policy levers">
          <PolicyPanel
            levers={policy}
            isSaving={isSavingPolicy || isPolicyLoading}
            error={policyError}
            outcomeUnknown={policyOutcomeUnknown}
            onSave={(key, value) => { void savePolicy(key, value); }}
            onRefresh={() => { void refresh(); }}
            onAcknowledgeReadback={acknowledgePolicyReadback}
          />
        </Section>
      )}
    </section>
  );
};
