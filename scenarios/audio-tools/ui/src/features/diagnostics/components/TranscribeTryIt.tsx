import { Panel } from "../../../components/ui/panel";
import { useSearchParams } from "react-router-dom";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import type { ProviderTrace } from "../../../services/diagnostics";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { LiveTry } from "../LiveTry";
import { OneshotTry } from "../OneshotTry";
import { FileTry } from "../FileTry";

interface Props {
  onTrace: (t: ProviderTrace) => void;
}

// TranscribeTryIt is the per-capability "try it" card. Three modes live
// inside a Panel-scoped Tabs strip (modes are sub-features of one
// capability, not top-level navigation). Each mode is its own file so
// the live/oneshot/file paths can be tested in isolation.
export function TranscribeTryIt({ onTrace }: Props) {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const mode = params.get("transcribe");
  const activeMode = mode === "file" || mode === "oneshot" ? mode : "live";
  return (
    <Panel
      title={t(strings.diagnostics.transcribeTitle)}
      description={t(strings.diagnostics.transcribeDescription)}
    >
      <Tabs
        ariaLabel={t(strings.diagnostics.tablistTranscribeMode)}
        items={[
          { id: "live", label: t(strings.diagnostics.tabLiveMic) },
          { id: "oneshot", label: t(strings.diagnostics.tabOneshot) },
          { id: "file", label: t(strings.diagnostics.tabFile) },
        ]}
        active={activeMode}
        onChange={(next) => {
          const updated = new URLSearchParams(params);
          if (next === "live") updated.delete("transcribe");
          else updated.set("transcribe", next);
          setParams(updated, { replace: true });
        }}
        panels={{
          live: <LiveTry onTrace={onTrace} />,
          oneshot: <OneshotTry onTrace={onTrace} />,
          file: <FileTry onTrace={onTrace} />,
        }}
        className="flex flex-col gap-3"
      />
    </Panel>
  );
}

export { LiveTry, OneshotTry, FileTry };
