import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";

import { ApiError } from "../../api/client";
import {
  archiveTask, findLifecycleTasks, permanentlyDeleteTask, previewTaskDeletion, undoTaskArchive,
  type ArchiveTask, type WorkDeletionPreview,
} from "../../api/workLifecycle";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const copy = strings.pages.workLifecycle;
type Command = { action: "archive" | "undo"; task: ArchiveTask } | { action: "delete"; preview: WorkDeletionPreview };

export function WorkLifecycle() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [archived, setArchived] = useState(false);
  const [draft, setDraft] = useState("");
  const [search, setSearch] = useState("");
  const [lastArchive, setLastArchive] = useState<ArchiveTask>();
  const [notice, setNotice] = useState("");
  const list = useQuery({
    queryKey: ["work-lifecycle", archived, search], queryFn: () => findLifecycleTasks(archived, search), enabled: open,
  });
  const preview = useMutation({ mutationFn: previewTaskDeletion });
  const change = useMutation({
    mutationFn: async (cmd: Command) => {
      switch (cmd.action) {
        case "archive": return archiveTask(cmd.task.id);
        case "undo": return undoTaskArchive(cmd.task);
        case "delete": return permanentlyDeleteTask(cmd.preview);
      }
    },
    onSuccess: (result, cmd) => {
      setLastArchive(cmd.action === "archive" && result ? result : undefined);
      setNotice(t(cmd.action === "archive" ? copy.archived : cmd.action === "undo" ? copy.restored : copy.deleted));
      preview.reset();
      void queryClient.invalidateQueries();
    },
  });
  const busy = change.isPending || preview.isPending;
  const failure = change.error ?? preview.error;
  const message = failure instanceof ApiError ? failure.message.replace(/^[^:]+: /, "") : t(copy.error);

  return (
    <SettingsList.Row className="settings-form-row" control="wide" label={t(copy.title)} hint={t(copy.hint)}>
      <Button type="button" variant="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>{t(copy.manage)}</Button>
      {open && <div className="settings-profile-form">
        <Switch label={t(copy.showArchived)} checked={archived} disabled={busy} onCheckedChange={(value) => {
          setArchived(value);
          setLastArchive(undefined);
          preview.reset();
          change.reset();
          setNotice("");
        }} />
        <form className="integration-actions" onSubmit={(event) => { event.preventDefault(); setSearch(draft.trim()); preview.reset(); }}>
          <FormField label={t(copy.find)} control={<Input type="search" value={draft} maxLength={50} onChange={(event) => setDraft(event.target.value)} />} />
          <Button type="submit" variant="secondary" disabled={busy}>{t(copy.search)}</Button>
        </form>
        {list.isLoading && <p role="status">{t(copy.loading)}</p>}
        {list.isSuccess && list.data.length === 0 && <p role="status">{t(copy.empty)}</p>}
        {list.isError && <p role="alert">{t(copy.error)}</p>}
        {list.data?.map((task) => <article key={task.id} className="integration-connection">
          <div><strong>{task.title}</strong></div>
          <div className="integration-actions">
            {archived ? <>
              <Button type="button" variant="secondary" disabled={busy} aria-label={t(copy.restoreTask, { title: task.title })}
                onClick={() => change.mutate({ action: "undo", task })}>{t(copy.restore)}</Button>
              <Button type="button" variant="ghost" disabled={busy} aria-label={t(copy.reviewDeletion, { title: task.title })}
                onClick={() => { change.reset(); setNotice(""); preview.mutate(task.id); }}>{t(copy.remove)}</Button>
            </> : <Button type="button" variant="secondary" disabled={busy} aria-label={t(copy.archiveTask, { title: task.title })}
              onClick={() => change.mutate({ action: "archive", task })}>{t(copy.archive)}</Button>}
          </div>
        </article>)}
        {notice && <p role="status">{notice}</p>}
        {lastArchive && <Button type="button" variant="ghost" disabled={busy} onClick={() => change.mutate({ action: "undo", task: lastArchive })}>{t(copy.undo)}</Button>}
        {failure && <p role="alert">{message}</p>}
        {preview.data && <section className="settings-profile-form" aria-label={t(copy.confirm, { title: preview.data.task.title })}>
          <strong>{t(copy.confirm, { title: preview.data.task.title })}</strong>
          <p>{t(copy.consequences, {
            allocations: preview.data.allocations, actuals: preview.data.actuals,
            focus: preview.data.focus_sessions, milestones: preview.data.milestone_links,
          })}</p>
          <div className="integration-actions">
            <Button type="button" variant="destructive" disabled={busy} onClick={() => {
              if (preview.data) change.mutate({ action: "delete", preview: preview.data });
            }}>{t(copy.permanent)}</Button>
            <Button type="button" variant="secondary" disabled={busy} onClick={() => { preview.reset(); change.reset(); }}>{t(copy.cancel)}</Button>
          </div>
        </section>}
      </div>}
    </SettingsList.Row>
  );
}
