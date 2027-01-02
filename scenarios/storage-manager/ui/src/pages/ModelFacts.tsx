import type { ReactNode } from "react";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";

import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function ModelBadge({ tone, children }: { tone: StatusTone; children: ReactNode }) {
  return <StatusBadge tone={tone}><span className="text-app-foreground">{children}</span></StatusBadge>;
}

export function Fact({ label, value }: { label: string; value?: ReactNode }) {
  const { t } = useTranslation();
  return (
    <div className="min-w-0">
      <dt className="text-app-muted-foreground">{label}</dt>
      <dd className="mt-1 break-words font-medium tabular-nums">{value ?? t(strings.models.unknown)}</dd>
    </div>
  );
}

export function ReacquireFact({ command, exact }: { command?: string[] | null; exact?: boolean }) {
  const { t } = useTranslation();
  if (!command?.length) return null;
  return <Fact label={t(exact ? strings.models.reacquireExact : strings.models.reacquireTag)} value={<code>{JSON.stringify(command)}</code>} />;
}
