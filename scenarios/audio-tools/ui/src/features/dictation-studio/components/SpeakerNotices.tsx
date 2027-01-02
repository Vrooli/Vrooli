import { useTranslation } from "../../../i18n";
import { speakerMessage, type SpeakerWarnings } from "../speakerWarnings";

// The same warning follows the recording into review and through undo.
export function SpeakerNotices({ warnings, inline = false }: { warnings: SpeakerWarnings; inline?: boolean }) {
  const { t } = useTranslation();
  const Notice = inline ? "span" : "p";
  return (["excluded", "unverified"] as const).map(kind => warnings[kind] && (
    <Notice key={kind} role="status" className={inline ? undefined : "text-sm text-app-warning"}
      data-speaker-policy={kind === "excluded" ? "rejected" : "degraded"} data-speaker-cause={warnings.speakerCause}>
      {t(speakerMessage(kind, warnings.speakerCause))}
    </Notice>
  ));
}
