import type { ParseKeys } from "i18next";
import { CircleCheck, CircleHelp } from "lucide-react";
import type { OnboardingReport } from "../api/deviceControl";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const { checks, connect, detail, inventory } = strings;

// Only translate identifiers. Device-specific observations come from the host
// and stay available verbatim in a separate technical disclosure.
const steps = new Map<string, [ParseKeys, ParseKeys]>([
  ["android-sdk", [checks.sdk, checks.sdkHint]],
  ["usb-bus", [checks.usb, checks.usbHint]],
  ["usb-debugging", [checks.debugging, connect.androidSteps]],
  ["wireless-adb", [checks.wireless, checks.wirelessHint]],
  ["unattended-unlock", [checks.unlock, checks.unlockHint]],
  ["lan-multicast", [checks.lan, checks.lanHint]],
  ["google-tv-discovery", [checks.tv, checks.tvHint]],
  ["remote-pairing", [checks.pair, checks.pairHint]],
  ["paired-transport", [checks.paired, checks.pairedHint]],
  ["ios-simctl", [checks.simulator, connect.simulatorSteps]],
  ["ios-xcuitest", [checks.apple, connect.iosSteps]],
]);

const statuses = new Map<string, ParseKeys>([
  ["available", detail.available],
  ["unavailable", checks.unavailable],
  ["degraded", checks.degraded],
  ["unreachable", checks.unreachable],
  ["offline", inventory.offline],
  ["connected", inventory.ready],
  ["online", inventory.ready],
]);

export function HostStatus({ value }: { value: string }) {
  const { t } = useTranslation();
  const label = statuses.get(value);
  return <>{label ? t(label) : value}</>;
}

export function HostChecks({
  report,
  collapsible = false,
}: {
  report: OnboardingReport;
  collapsible?: boolean;
}) {
  const { t } = useTranslation();
  if (!report.rungs?.length)
    return <p role="status">{report.first_next_action || t(strings.connect.noChecks)}</p>;
  const content = (
    <section data-testid={selectors.pages.onboardingReport}>
      {report.rungs.map((item) => {
        const entry = steps.get(item.id);
        const spec = item.action_spec;
        const available = item.status === "available";
        const optional = item.optional;
        const title = entry ? t(entry[0]) : spec?.title || item.id;
        const action = spec?.instructions || (entry ? t(entry[1]) : item.next_action || item.prerequisite);
        return (
          <div key={item.id} className="item row host-check">
            {available ? (
              <CircleCheck color="var(--accent)" size={18} aria-hidden />
            ) : (
              <CircleHelp color="var(--muted)" size={18} aria-hidden />
            )}
            <div className="grow">
              <strong>{title}</strong>
              <small>
                <HostStatus value={item.status} />
                {optional && " · " + t(checks.optional)}
              </small>
              {!available && action && <p>{action}</p>}
              {!available && spec?.verification && <small>{spec.verification}</small>}
              {!available && spec?.command && <code>{spec.command}</code>}
            </div>
          </div>
        );
      })}
      <details className="host-evidence">
        <summary>{t(checks.diagnostics)}</summary>
        {report.rungs.map((item) => (
          <div className="item" key={item.id} dir="auto">
            <strong>{item.id}</strong> · {item.status}
            {item.prerequisite && <p>{item.prerequisite}</p>}
            {item.next_action && <small>{item.next_action}</small>}
          </div>
        ))}
      </details>
    </section>
  );
  return collapsible ? (
    <details>
      <summary>{t(connect.checked)}</summary>
      {content}
    </details>
  ) : (
    <>
      <h3>{t(connect.checked)}</h3>
      {content}
    </>
  );
}
