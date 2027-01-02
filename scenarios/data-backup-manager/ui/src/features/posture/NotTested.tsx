import { useDestinations } from "../../hooks/useDestinations";
import { useDrills } from "../../hooks/useDrills";
import { usePlans } from "../../hooks/usePlans";
import { useTargets } from "../../hooks/useTargets";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { copiesNotTested } from "../drills/latest";

/**
 * Names every copy that could not be tested, with the reason. Without it such a
 * copy is only one more "unverified", which reads as a test still to come.
 */
export function NotTested() {
  const { t } = useTranslation();
  const plans = usePlans();
  const drills = useDrills();
  const targets = useTargets();
  const destinations = useDestinations();
  const copies = copiesNotTested(plans.data ?? [], drills.data ?? []);
  if (copies.length === 0) return null;

  return (
    <section
      data-testid={selectors.overview.notTested}
      aria-labelledby="not-tested-heading"
      className="rounded-panel border border-app-warning/40 bg-app-surface p-4"
    >
      <h2 id="not-tested-heading" className="text-sm font-semibold text-app-foreground">{t(strings.posture.notTested)}</h2>
      <ul className="mt-2 flex flex-col gap-2 text-sm">
        {copies.map((copy) => (
          <li key={copy.id} className="flex min-w-0 flex-col break-words">
            <span className="font-medium text-app-foreground">
              {targets.data?.find((target) => target.id === copy.targetId)?.name ?? copy.targetId}
              {" → "}
              {destinations.data?.find((destination) => destination.id === copy.destinationId)?.name ?? copy.destinationId}
            </span>
            <span className="text-app-muted-foreground">{copy.error}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}
