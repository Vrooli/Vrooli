import type { Ask } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import { Check } from "lucide-react";

import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { optionLabel } from "../asks/askView";
import { DecisionText } from "./DecisionText";
import type { TextLinks } from "./decisionLinks";

/** What the requester recommends and why, so a cold reader gets the answer in one glance. */
export function Recommendation({ ask, links }: { ask: Ask; links: TextLinks }) {
  const { t } = useTranslation();
  if (!ask.recommended || !ask.options.some((option) => option.key === ask.recommended)) return null;
  return (
    <section aria-labelledby="recommendation-heading" className="rounded-panel border border-app-primary/30 bg-app-primary/5 p-4 sm:p-5">
      <h2 id="recommendation-heading" className="flex items-center gap-2 text-xs font-semibold uppercase tracking-[0.12em] text-app-primary">
        <Check size={12} aria-hidden="true" />
        {t(strings.packet.cover.recommended)}
      </h2>
      <p dir="auto" className="mt-2 break-words text-lg font-semibold leading-snug">{optionLabel(ask, ask.recommended)}</p>
      {ask.recommendationReason && <DecisionText value={ask.recommendationReason} links={links} className="mt-2 block leading-relaxed text-app-muted-foreground" />}
    </section>
  );
}
