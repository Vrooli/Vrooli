import type { Ask } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import { Link } from "react-router-dom";

import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

export function DecisionPushStatus({ ask }: { ask: Ask }) {
  const { t } = useTranslation();
  if (ask.kind === "status" || (ask.state !== "pending" && ask.state !== "escalated") || !ask.notificationId || ask.firstDeliveredAt) {
    return null;
  }
  return (
    <p className="flex flex-wrap items-center gap-x-2 text-sm text-app-muted-foreground">
      <span>{t(strings.packet.cover.deliveryUnconfirmed)}</span>
      <Link className="inline-flex min-h-11 items-center text-app-primary underline" to={`/delivery/${encodeURIComponent(ask.notificationId)}`}>
        {t(strings.pages.dashboard.deliveryDetails)}
      </Link>
    </p>
  );
}
