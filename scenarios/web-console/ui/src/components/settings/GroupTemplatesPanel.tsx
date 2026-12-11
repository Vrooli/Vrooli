import { useCallback, useState } from "react";
import { GripVertical, Plus, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import { Sortable } from "@vrooli/react-component-library/Sortable/1";

import {
  type GroupTemplateDTO,
  type StartMode,
  type TemplateRoleDTO,
} from "../../api/grouptemplates";
import { HEADER_COLORS } from "../../consts/config";
import { strings } from "../../consts/strings";
import { cn } from "../../lib/classnames";
import { toErrorInfo, type ErrorInfo } from "../../lib/errors";
import { useGroupTemplateMutations, useGroupTemplates } from "../../hooks/useGroupTemplates";
import { Button } from "@vrooli/react-component-library/Button/2.2.17";
import ErrorBanner from "../ErrorBanner";

import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { SettingsIntro } from "./primitives";

// [REQ:P0-014g] Group Templates

const emptyRole = (): TemplateRoleDTO => ({
  label: "",
  command: "",
  working_dir: "",
  incoming_prompt: "",
  backend: "",
  target_id: "",
  // A new role WAITS. Defaulting to eager would let adding a role to a
  // template quietly cost a process on the next use.
  start_mode: "waiting",
});

/**
 * The template manager.
 *
 * Every template here is an ordinary row, including the shipped example: the
 * delete control on it is the same control as on one the operator wrote, with
 * no guard and no warning that it is special, because it is not.
 */
export default function GroupTemplatesPanel() {
  const { t } = useTranslation();
  const { templates, status, failure: loadFailure, refresh } = useGroupTemplates();
  const mutations = useGroupTemplateMutations();
  const { mutateAsync: upsertTemplate } = mutations.upsert;
  const { mutateAsync: deleteTemplate } = mutations.remove;
  const [draft, setDraft] = useState<GroupTemplateDTO | null>(null);
  const [saving, setSaving] = useState(false);
  const [actionFailure, setActionFailure] = useState<ErrorInfo | null>(null);

  const save = useCallback(async (next: GroupTemplateDTO) => {
    if (!next.name.trim()) return;
    setSaving(true);
    try {
      // use_count is deliberately omitted: editing content must not reset how
      // often the template has been used.
      const saved = await upsertTemplate({
        id: next.id || undefined,
        name: next.name,
        color: next.color,
        roles: next.roles,
      });
      setActionFailure(null);
      setDraft((current) => (current === next ? saved : current));
    } catch (error) {
      setActionFailure(toErrorInfo(error));
    } finally {
      setSaving(false);
    }
  }, [upsertTemplate]);

  const remove = useCallback(async (id: string) => {
    try {
      await deleteTemplate(id);
      setActionFailure(null);
      setDraft((current) => (current?.id === id ? null : current));
    } catch (error) {
      setActionFailure(toErrorInfo(error));
    }
  }, [deleteTemplate]);

  const create = useCallback(() => {
    setDraft({ id: "", name: "", color: HEADER_COLORS[0], roles: [emptyRole()], use_count: 0 });
  }, []);

  const patchRole = (index: number, patch: Partial<TemplateRoleDTO>) => {
    setDraft((prev) => prev && ({
      ...prev,
      roles: prev.roles.map((role, i) => (i === index ? { ...role, ...patch } : role)),
    }));
  };

  const roleItems = (draft?.roles ?? []).map((role, index) => ({
    id: `role-${String(index)}`, value: role, label: role.label,
  }));
  const editor = draft && (
    <fieldset id="group-template-editor" disabled={saving} className="m-0 min-w-0 border-0 p-0">
      <SettingsList.Group>
        <div>
          <label htmlFor="template-name" className="text-xs font-medium text-wc-text-secondary">
            {t(strings.groupTemplates.name)}
          </label>
          <input
            id="template-name"
            data-testid="group-template-name"
            value={draft.name}
            onChange={(event) => { setDraft({ ...draft, name: event.target.value }); }}
            className="min-h-11 w-full rounded-lg border border-wc-default bg-wc-surface-input px-3 text-sm text-wc-text-primary outline-none focus:border-wc-accent"
          />
        </div>

        <div>
          <span className="text-xs font-medium text-wc-text-secondary">{t(strings.groupTemplates.color)}</span>
          <div className="flex flex-wrap gap-1.5">
            {HEADER_COLORS.map((color) => (
              <button
                key={color}
                type="button"
                data-testid={`group-template-color-${color}`}
                className={cn(
                  "h-5 w-5 rounded-full border border-wc-default transition hover:scale-110",
                  color === draft.color && "ring-2 ring-wc-accent",
                )}
                style={{ backgroundColor: color }}
                onClick={() => { setDraft({ ...draft, color }); }}
              />
            ))}
          </div>
        </div>

        <div data-testid="group-templates-role-list">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-wc-text-secondary">{t(strings.groupTemplates.roles)}</span>
            <button
              type="button"
              data-testid="group-templates-role-add"
              onClick={() => { setDraft({ ...draft, roles: [...draft.roles, emptyRole()] }); }}
              className="min-h-11 rounded-lg px-2 text-xs font-medium text-wc-accent transition hover:bg-wc-surface-input"
            >
              {t(strings.groupTemplates.addRole)}
            </button>
          </div>
          <p className="text-xs text-wc-text-muted">{t(strings.groupTemplates.reorderHint)}</p>

          {/* Order is content: it is the order roles appear in a new group. */}
          <Sortable
            label={t(strings.groupTemplates.roles)}
            items={roleItems}
            onReorder={(reordered) => { setDraft({ ...draft, roles: reordered.map(({ value }) => value) }); }}
            renderItem={(item, state) => {
              const index = state.index;
              const role = item.value;
              return (
                <div className="rounded-lg border border-wc-default bg-wc-surface-base/40 p-3">
                  <div className="flex items-center gap-2">
                    <GripVertical className="h-4 w-4 shrink-0 text-wc-text-faint" aria-hidden />
                    <input
                      data-testid={`group-template-role-label-${String(index)}`}
                      value={role.label}
                      placeholder={t(strings.roles.roleLabelPlaceholder)}
                      onChange={(event) => { patchRole(index, { label: event.target.value }); }}
                      className="min-h-11 min-w-0 flex-1 rounded-lg border border-wc-default bg-wc-surface-input px-3 text-sm text-wc-text-primary outline-none focus:border-wc-accent"
                    />
                    <select
                      data-testid={`group-template-role-mode-${String(index)}`}
                      aria-label={t(strings.groupTemplates.startMode)}
                      value={role.start_mode}
                      onChange={(event) => { patchRole(index, { start_mode: event.target.value as StartMode }); }}
                      className="min-h-11 shrink-0 rounded-lg border border-wc-default bg-wc-surface-input px-2 text-xs text-wc-text-secondary outline-none focus:border-wc-accent"
                    >
                      <option value="eager">{t(strings.groupTemplates.startModeEager)}</option>
                      <option value="waiting">{t(strings.groupTemplates.startModeWaiting)}</option>
                    </select>
                    <button
                      type="button"
                      data-testid={`group-template-role-remove-${String(index)}`}
                      aria-label={t(strings.groupTemplates.removeRole)}
                      onClick={() => {
                        setDraft({ ...draft, roles: draft.roles.filter((_, i) => i !== index) });
                      }}
                      className="shrink-0 rounded-full p-1.5 text-wc-text-muted transition hover:bg-wc-surface-input"
                    >
                      <Trash2 className="h-4 w-4" />
                    </button>
                  </div>

                  <input
                    data-testid={`group-template-role-command-${String(index)}`}
                    value={role.command}
                    placeholder={t(strings.roles.roleCommandPlaceholder)}
                    onChange={(event) => { patchRole(index, { command: event.target.value }); }}
                    className="min-h-11 w-full rounded-lg border border-wc-default bg-wc-surface-input px-3 font-mono text-xs text-wc-text-primary outline-none focus:border-wc-accent"
                  />

                  <div>
                    <textarea
                      data-testid={`group-template-role-prompt-${String(index)}`}
                      value={role.incoming_prompt}
                      rows={2}
                      placeholder={t(strings.roles.roleIncomingPrompt)}
                      onChange={(event) => { patchRole(index, { incoming_prompt: event.target.value }); }}
                      className="w-full rounded-lg border border-wc-default bg-wc-surface-input px-3 py-2 text-xs text-wc-text-primary outline-none focus:border-wc-accent"
                    />
                    <p className="text-[11px] text-wc-text-faint">
                      {t(strings.roles.roleIncomingPromptHint)}
                    </p>
                  </div>
                </div>
              );
            }}
          />
        </div>

        <div className="flex justify-end gap-2">
          <Button variant="secondary" size="sm" onClick={() => { setDraft(null); }}>
            {t(strings.roles.cancel)}
          </Button>
          <Button
            data-testid="group-template-save"
            size="sm"
            disabled={saving || !draft.name.trim()}
            onClick={() => { void save(draft); }}
          >
            {t(strings.roles.save)}
          </Button>
        </div>
      </SettingsList.Group>
    </fieldset>
  );

  return (
    <>
    <SettingsList variant="flush" density="compact" data-testid="group-templates-panel">
      <SettingsIntro
        eyebrow={t(strings.settings.tabTemplates)}
        title={t(strings.groupTemplates.title)}
      >
        <div className="mt-2">
          <Button data-testid="group-templates-create" variant="secondary" icon={<Plus aria-hidden />} size="sm" disabled={status !== "ready"} onClick={create}>
            {t(strings.groupTemplates.create)}
          </Button>
        </div>
      </SettingsIntro>
      {actionFailure && <ErrorBanner error={actionFailure} onDismiss={() => { setActionFailure(null); }} />}
      {loadFailure && <ErrorBanner error={loadFailure} onRetry={loadFailure.retry ? () => { void refresh(); } : undefined} />}
      {draft?.id === "" && editor}

      {templates.length === 0 && status === "ready" && !draft && (
        <p data-testid="group-templates-empty" className="py-6 text-center text-sm text-wc-text-muted">
          {t(strings.groupTemplates.empty)}
        </p>
      )}

      {status === "loading" && <p role="status">{t(strings.app.loading)}</p>}
      {status === "ready" && templates.length > 0 && (
        <SettingsList.Group>
          {templates.map((template) => (
            <div key={template.id} className="border-b border-wc-default" data-testid={`group-template-${template.id}`}>
              <SettingsList.Row
                label={
                  <button
                    type="button"
                    className="min-h-11 w-full break-words rounded text-start focus-visible:outline focus-visible:outline-2 focus-visible:outline-wc-accent"
                    aria-expanded={draft?.id === template.id}
                    aria-controls={draft?.id === template.id ? "group-template-editor" : undefined}
                    onClick={() => { setDraft(draft?.id === template.id ? null : template); }}
                  >
                    {template.name}
                  </button>
                }
                hint={`${t(strings.groupTemplates.roles)}: ${String(template.roles.length)}`}
              >
                <IconButton
                  data-testid={`group-template-delete-${template.id}`}
                  aria-label={t(strings.groupTemplates.delete)}
                  surface="danger"
                  onClick={() => { void remove(template.id); }}
                >
                  <Trash2 />
                </IconButton>
              </SettingsList.Row>
              {draft?.id === template.id && editor}
            </div>
          ))}
        </SettingsList.Group>
      )}


    </SettingsList>
    </>
  );
}
