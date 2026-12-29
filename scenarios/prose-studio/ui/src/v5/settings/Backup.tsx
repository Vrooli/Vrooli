import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../../api/client";
import { Item, Jump } from "./Shared";

const url = (verb: string) =>
  buildApiUrl("/api/v1/settings/" + verb, { baseUrl: API_BASE });
async function download() {
  const res = await fetch(url("backup"), { cache: "no-store" });
  if (!res.ok) throw new Error(((await res.json()) as { error: string }).error);
  const file = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.download =
    "prose-library-" + new Date().toISOString().slice(0, 10) + ".json";
  a.href = file;
  a.click();
  setTimeout(() => URL.revokeObjectURL(file), 30000);
}
type Report = {
  digest: string;
  intake: boolean;
  summary: Record<string, number>;
};
async function preview(file: File) {
  if (file.size > 128 * 1024 * 1024)
    throw new Error("Choose a file smaller than 128 MiB.");
  const res = await fetch(url("restore-preview"), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: file,
  });
  if (!res.ok) throw new Error(((await res.json()) as { error: string }).error);
  const report = (await res.json()) as Partial<Report>;
  if (
    !report.digest ||
    !/^[0-9a-f]{64}$/.test(report.digest) ||
    !report.summary
  )
    throw new Error("Could not verify this copy.");
  return {
    ...report,
    summary: report.summary,
    digest: report.digest,
    file,
    key: crypto.randomUUID(),
  };
}
export function Backup() {
  const { t } = useTranslation();

  const client = useQueryClient();
  const file = useRef<HTMLInputElement>(null);
  const save = useMutation({ mutationFn: download });
  const check = useMutation({ mutationFn: preview });
  const [selected, setSelected] = useState<File>();
  const restore = useMutation({
    mutationFn: async (copy: Awaited<ReturnType<typeof preview>>) => {
      const res = await fetch(url("restore"), {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "Idempotency-Key": copy.key,
          "If-Match": JSON.stringify(copy.digest),
        },
        body: copy.file,
      });
      if (!res.ok)
        throw new Error(((await res.json()) as { error: string }).error);
    },
    onSuccess: () => void client.invalidateQueries(),
  });
  return (
    <>
      <p>
        {t(
          strings.studioSettings
            .yourLibraryLivesOnThisInstallationClearingBrowser,
        )}{" "}
      </p>
      <Item
        name={t(strings.studioSettings.libraryBackup)}
        hint={t(
          strings.studioSettings
            .includesDraftsVersionsFeedbackSourceNotesAndTrain,
        )}
      >
        <button
          className="outline"
          disabled={save.isPending}
          onClick={() => save.mutate()}
        >
          {t(strings.studioSettings.backUpLibrary)}{" "}
        </button>
      </Item>
      {save.error && <p role="alert">{save.error.message}</p>}
      {save.isSuccess && (
        <p role="status">{t(strings.studioSettings.downloadStarted)}</p>
      )}
      <h3>{t(strings.studioSettings.restoreALibrary)}</h3>
      <p className="quiet">
        {t(
          strings.studioSettings
            .addIndependentCopiesExistingProjectsStayInPlaceRe,
        )}{" "}
      </p>
      <label>
        {t(strings.studioSettings.chooseAJSONBackup)}{" "}
        <input
          ref={file}
          type="file"
          accept=".json,application/json"
          disabled={restore.isPending || check.isPending}
          onChange={(e) => {
            check.reset();
            restore.reset();
            setSelected(e.target.files?.[0]);
          }}
        />
      </label>
      {selected && !check.data && !restore.isSuccess && (
        <>
          <p className="quiet">{t(strings.studioSettings.previewPrivacy)}</p>
          <button
            className="outline"
            disabled={check.isPending}
            onClick={() => check.mutate(selected)}
          >
            {t(strings.studioSettings.reviewRestore)}
          </button>
        </>
      )}
      {check.error && <p role="alert">{check.error.message}</p>}
      {check.isPending && (
        <p role="status">{t(strings.studioSettings.readingBackup)}</p>
      )}
      {check.data && !restore.isSuccess && (
        <>
          <p>
            {t(strings.studioSettings.summary, check.data.summary)}
            {check.data.intake && (
              <> · {t(strings.studioSettings.unfinished)}</>
            )}
          </p>
          <p role="status">
            {t(strings.studioSettings.previewChecked, {
              count: check.data.summary.samples,
            })}
          </p>
          <div className="row">
            <button
              className="primary"
              disabled={restore.isPending}
              onClick={() => restore.mutate(check.data)}
            >
              {t(strings.studioSettings.addCopiesToLibrary)}{" "}
            </button>
            <button
              disabled={restore.isPending}
              onClick={() => {
                check.reset();
                restore.reset();
                setSelected(undefined);
                if (file.current) file.current.value = "";
              }}
            >
              {t(strings.studioSettings.cancel)}{" "}
            </button>
          </div>
          <p className="quiet">
            {t(
              strings.studioSettings
                .onlyRestoreCopiesFromATrustedSourcePendingWriting,
            )}{" "}
          </p>
        </>
      )}
      {restore.error && <p role="alert">{restore.error.message}</p>}
      {restore.isSuccess && (
        <p role="status">{t(strings.studioSettings.copiesAddedToTheLibrary)}</p>
      )}
      <Jump to="integrations">
        {t(strings.studioSettings.reviewIntegrations)}
      </Jump>
    </>
  );
}
