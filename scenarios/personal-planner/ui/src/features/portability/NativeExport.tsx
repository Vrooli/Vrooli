import { useRef } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";

import { ApiError } from "../../api/client";
import { discardNativeExport, getLatestNativeExport, nativeExportDownloadURL, prepareNativeExport, type ExportJob } from "../../api/portability";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";
import { nativeJobKey } from "./nativeJobKey";
import "./native-export.css";

const copy = strings.pages.portability.nativeExport;

type PrepareCommand = { key: string; previousId?: string };
type ExportCommand = PrepareCommand | { id: string };

function isPreparing(job: ExportJob | null | undefined) {
  return job?.state === "queued" || job?.state === "running";
}

export function NativeExport() {
  const { t } = useTranslation();
  const pendingStart = useRef<PrepareCommand>();
  const latest = useQuery({
    queryKey: ["native-export"],
    queryFn: ({ signal }) => getLatestNativeExport(signal),
    refetchInterval: ({ state: { data } }) => {
      if (isPreparing(data)) return 2_000;
      if (data?.state === "ready") return Math.max(1_000, Math.min(30_000, Date.parse(data.expires_at) - Date.now()));
      return false;
    },
  });
  const change = useMutation({
    mutationFn: (command: ExportCommand) => "key" in command ? prepareNativeExport(command.key) : discardNativeExport(command.id),
    onSuccess: async () => {
      pendingStart.current = undefined;
      await latest.refetch();
    },
    onError: async (error) => {
      if (error instanceof ApiError && error.status >= 400 && error.status < 500) pendingStart.current = undefined;
      await latest.refetch();
    },
  });

  const job = latest.isSuccess ? latest.data : null;
  const expiresAt = job?.state === "ready" ? new Date(job.expires_at) : null;
  const expired = expiresAt !== null && expiresAt.getTime() <= Date.now();
  const canDownload = job?.state === "ready" && !expired;
  const preparing = isPreparing(job);
  const removable = job && (preparing || canDownload) ? job : null;

  return <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.title)} hint={t(copy.hint)}>
    <div className="native-export">
      {latest.isLoading && <p role="status">{t(copy.checking)}</p>}
      {latest.isError && <p role="alert">{t(copy.statusError)}</p>}
      {job && <div role="status">
        <p>{t(expired ? copy.expired : copy.state[job.state])}</p>
        {(preparing || canDownload) && <p>{t(copy.records, { records: formatNumber(job.records) })}</p>}
        {canDownload && expiresAt && <p>{t(copy.expires, { time: formatDate(expiresAt, { dateStyle: "medium", timeStyle: "short" }) })}</p>}
      </div>}
      {change.isError && <p role="alert">{t(copy.commandError)}</p>}
      <div className="integration-actions">
        {latest.isSuccess && !removable && <Button type="button" variant="secondary" disabled={change.isPending} pending={change.isPending} onClick={() => {
          let command = pendingStart.current;
          if (!command || command.previousId !== job?.id) {
            command = { key: nativeJobKey(), previousId: job?.id };
            pendingStart.current = command;
          }
          change.mutate(command);
        }}>{t(copy.prepare)}</Button>}
        {canDownload && !change.isPending && <a className="native-export-download" href={nativeExportDownloadURL(job.id)} download>{t(copy.download)}</a>}
        {removable && <Button type="button" variant="secondary" disabled={change.isPending} pending={change.isPending} onClick={() => change.mutate({ id: removable.id })}>
          {t(preparing ? copy.cancel : copy.discard)}
        </Button>}
        {latest.isError && <Button type="button" variant="secondary" disabled={latest.isFetching} onClick={() => { change.reset(); void latest.refetch(); }}>{t(copy.retryStatus)}</Button>}
      </div>
    </div>
  </SettingsList.Row>;
}
