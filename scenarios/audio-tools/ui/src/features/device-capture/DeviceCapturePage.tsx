import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { DeviceCaptureRecorder } from "./DeviceCaptureRecorder";

/**
 * Minimal browser-capture surface for a remote device (Track 0).
 *
 * The page mounts the shared streaming provider for live text and retains the
 * complete turn audio as an Audio Tools corpus clip, so a later model upgrade
 * can re-transcribe the original recording. A phone opens this route through a
 * governed `reverse-tcp` tunnel, making `http://localhost:<ui-port>` a secure
 * context where getUserMedia is available without an APK.
 */
export function DeviceCapturePage() {
  const { t } = useTranslation();
  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold text-app-foreground md:text-2xl">
          {t(strings.diagnostics.transcribeTitle)}
        </h1>
        <p className="text-sm text-app-muted-foreground">
          {t(strings.diagnostics.tabLiveMic)}
        </p>
        <p className="text-xs text-app-muted-foreground">
          {t(strings.diagnostics.liveStart)}
        </p>
      </header>
      <div className="rounded-control border border-app-border bg-app-surface p-4">
        <DeviceCaptureRecorder />
      </div>
    </div>
  );
}
