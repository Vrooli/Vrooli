import { useCallback, useEffect, useState } from "react";

import type {
  OutreachCampaign,
  OutreachExperiment,
  OutreachOverview,
  OutreachPacket,
  OutreachProofAsset,
} from "@vrooli/proto-types/content-desk/v1/outreach/outreach_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";

import { outreachClient } from "../api/outreach";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type OutreachState = {
  overview: OutreachOverview | null;
  campaigns: OutreachCampaign[];
  packets: OutreachPacket[];
  proofAssets: OutreachProofAsset[];
  experiments: OutreachExperiment[];
};

const EMPTY_STATE: OutreachState = {
  overview: null,
  campaigns: [],
  packets: [],
  proofAssets: [],
  experiments: [],
};

function Stat({ label, value }: { label: string; value: number }) {
  return (
    <div className="rounded-control border border-app-border bg-app-surface p-3">
      <p className="text-xs uppercase tracking-[0.08em] text-app-muted-foreground">{label}</p>
      <p className="mt-1 font-serif text-2xl font-medium">{value}</p>
    </div>
  );
}

export function OutreachPage() {
  const { t } = useTranslation();
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [data, setData] = useState<OutreachState>(EMPTY_STATE);

  const refresh = useCallback(async () => {
    setState("loading");
    try {
      const [overviewResponse, campaignsResponse, packetsResponse, proofResponse, experimentsResponse] = await Promise.all([
        outreachClient.getOutreachOverview({}),
        outreachClient.listOutreachCampaigns({}),
        outreachClient.listOutreachPackets({}),
        outreachClient.listOutreachProofAssets({}),
        outreachClient.listOutreachExperiments({}),
      ]);
      setData({
        overview: overviewResponse.overview ?? null,
        campaigns: campaignsResponse.campaigns,
        packets: packetsResponse.packets,
        proofAssets: proofResponse.proofAssets,
        experiments: experimentsResponse.experiments,
      });
      setError("");
      setState("ready");
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : t(strings.pages.outreach.loadError));
      setState("error");
    }
  }, [t]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const overview = data.overview;
  const copy = strings.pages.outreach;

  return (
    <section
      className="mx-auto w-full max-w-6xl space-y-6 px-4 py-6 sm:px-6 lg:px-8"
      data-experience-surface="outreach"
      data-testid="page-outreach"
    >
      <header>
        <p className="text-sm font-semibold uppercase tracking-[0.1em] text-app-primary">{t(copy.eyebrow)}</p>
        <h1 className="mt-1 font-serif text-4xl font-medium tracking-tight">{t(copy.title)}</h1>
        <p className="mt-2 max-w-3xl text-sm text-app-muted-foreground">{t(copy.description)}</p>
      </header>

      <section className="rounded-panel border border-app-border bg-app-surface p-4" aria-labelledby="outreach-boundary-title">
        <h2 id="outreach-boundary-title" className="font-semibold">{t(copy.boundaryTitle)}</h2>
        <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.boundaryNote)}</p>
        {overview ? (
          <p className="mt-2 break-words text-xs text-app-muted-foreground">
            {overview.approvalBoundary} · {overview.storeStatus} · {t(copy.rulesMeta, {
              updated: overview.rulesUpdated || "unknown",
              review: overview.rulesReviewStatus || "unknown",
            })}
          </p>
        ) : null}
      </section>

      {state === "loading" ? <p aria-live="polite">{t(copy.loading)}</p> : null}
      {state === "error" ? (
        <section role="alert" className="rounded-control border border-app-danger/40 p-4">
          <p>{error}</p>
          <Button className="mt-3" variant="secondary" onClick={() => void refresh()}>{t(copy.retry)}</Button>
        </section>
      ) : null}

      {state === "ready" && overview ? (
        <>
          <Card>
            <CardHeader><CardTitle as="h2">{t(copy.overviewTitle)}</CardTitle></CardHeader>
            <CardContent className="space-y-4">
              <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-5">
                <Stat label={t(copy.statCampaigns)} value={overview.campaignCount} />
                <Stat label={t(copy.statLeads)} value={overview.leadCount} />
                <Stat label={t(copy.statQualified)} value={overview.qualifiedLeadCount} />
                <Stat label={t(copy.statHeld)} value={overview.heldLeadCount} />
                <Stat label={t(copy.statFailed)} value={overview.failedLeadCount} />
                <Stat label={t(copy.statPackets)} value={overview.preparedPacketCount} />
                <Stat label={t(copy.statApproved)} value={overview.approvedCount} />
                <Stat label={t(copy.statDelivered)} value={overview.deliveredCount} />
                <Stat label={t(copy.statProof)} value={overview.proofAssetCount} />
                <Stat label={t(copy.statExperiments)} value={overview.experimentCount} />
              </div>
              <section aria-labelledby="outreach-next-actions">
                <h3 id="outreach-next-actions" className="font-medium">{t(copy.nextActionsTitle)}</h3>
                <ul className="mt-2 list-disc space-y-1 pl-5 text-sm text-app-muted-foreground">
                  {overview.nextActions.map((action) => <li key={action}>{action}</li>)}
                </ul>
              </section>
            </CardContent>
          </Card>

          <Card>
            <CardHeader><CardTitle as="h2">{t(copy.campaignsTitle)}</CardTitle></CardHeader>
            <CardContent>
              {data.campaigns.length === 0 ? <p className="text-sm text-app-muted-foreground">{t(copy.campaignsEmpty)}</p> : (
                <ul className="grid gap-4">
                  {data.campaigns.map((campaign) => (
                    <li key={campaign.id}>
                      <article className="rounded-panel border border-app-border p-4">
                        <div className="flex flex-wrap items-baseline justify-between gap-2">
                          <h3 className="font-medium">{campaign.title || campaign.id}</h3>
                          <p className="text-xs text-app-muted-foreground">{campaign.line} · {campaign.project} · {campaign.status}</p>
                        </div>
                        <p className="mt-1 break-all text-xs text-app-muted-foreground">{campaign.id} · {campaign.offerName} · {campaign.priceState}</p>
                        <p className="mt-2 text-sm">
                          {t(copy.leadStats, {
                            qualified: campaign.qualifiedLeadCount,
                            held: campaign.heldLeadCount,
                            failed: campaign.failedLeadCount,
                          })}
                        </p>
                        <p className="mt-1 text-xs text-app-muted-foreground">
                          {t(copy.gatesLabel)}: {campaign.requiredGates.join(", ") || "—"}
                        </p>
                        <p className="mt-1 text-xs text-app-muted-foreground">
                          {t(copy.packetStats, {
                            prepared: campaign.packetCount,
                            submitted: campaign.submittedCount,
                            approved: campaign.approvedCount,
                          })}
                        </p>
                      </article>
                    </li>
                  ))}
                </ul>
              )}
            </CardContent>
          </Card>

          <div className="grid gap-6 lg:grid-cols-2">
            <Card>
              <CardHeader><CardTitle as="h2">{t(copy.packetsTitle)}</CardTitle></CardHeader>
              <CardContent>
                {data.packets.length === 0 ? <p className="text-sm text-app-muted-foreground">{t(copy.packetsEmpty)}</p> : (
                  <ul className="space-y-2 text-sm">
                    {data.packets.map((packet) => (
                      <li key={packet.proposalId} className="break-words">
                        <span className="font-medium">{packet.campaignId}</span> / {packet.leadId} — {packet.state}
                      </li>
                    ))}
                  </ul>
                )}
              </CardContent>
            </Card>

            <Card>
              <CardHeader><CardTitle as="h2">{t(copy.proofTitle)}</CardTitle></CardHeader>
              <CardContent>
                {data.proofAssets.length === 0 ? <p className="text-sm text-app-muted-foreground">{t(copy.proofEmpty)}</p> : (
                  <ul className="space-y-2 text-sm">
                    {data.proofAssets.map((asset) => (
                      <li key={asset.path} className="break-words">
                        <span className="font-medium">{asset.name}</span>
                        <p className="break-all text-xs text-app-muted-foreground">{asset.path} — {asset.status}</p>
                      </li>
                    ))}
                  </ul>
                )}
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardHeader><CardTitle as="h2">{t(copy.experimentsTitle)}</CardTitle></CardHeader>
            <CardContent>
              {data.experiments.length === 0 ? <p className="text-sm text-app-muted-foreground">{t(copy.experimentsEmpty)}</p> : (
                <ul className="grid gap-3">
                  {data.experiments.map((experiment) => (
                    <li key={experiment.id} className="rounded-control border border-app-border p-3">
                      <h3 className="font-medium">{experiment.name || experiment.id}</h3>
                      <p className="mt-1 text-xs text-app-muted-foreground">
                        {experiment.mode} · {experiment.status} · {t(copy.experimentAssignments, { count: experiment.assignmentCount })}
                      </p>
                      <ul className="mt-2 flex flex-wrap gap-2 text-xs">
                        {experiment.arms.map((arm) => (
                          <li key={arm.arm} className="rounded-control border border-app-border px-2 py-1">
                            {arm.arm}: {arm.strategy} ({arm.leadCount})
                          </li>
                        ))}
                      </ul>
                    </li>
                  ))}
                </ul>
              )}
            </CardContent>
          </Card>
        </>
      ) : null}
    </section>
  );
}
