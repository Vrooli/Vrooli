import { useState } from "react";
import { Pin, PinOff, Plus, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";

import type { SnippetDTO } from "../../api/snippets";
import { HEADER_COLORS } from "../../consts/config";
import { strings } from "../../consts/strings";
import { useSnippets } from "../../hooks/useSnippets";
import { cn } from "../../lib/classnames";
import { SnippetBodyEditor } from "../snippets/SnippetBodyEditor";
import { SnippetSaveSheet } from "../snippets/SnippetSaveSheet";
import { Button } from "@vrooli/react-component-library/Button/2.2.17";

import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { SettingsIntro } from "./primitives";
import ErrorBanner from "../ErrorBanner";
import { logActionFailure, type ErrorInfo } from "../../lib/errors";

interface ActionFailure { error: ErrorInfo; retry: () => void; }

// [REQ:P0-015g] Personal snippet management

export default function SnippetsPanel() {
  const { t } = useTranslation();
  const { snippets, status, loadError, reload, save, remove, promote } = useSnippets();
  const [draft, setDraft] = useState<SnippetDTO | null>(null);
  const [creating, setCreating] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<ActionFailure | null>(null);
  const [promoteOpen, setPromoteOpen] = useState(false);
  const [promoting, setPromoting] = useState(false);
  const [promotionResult, setPromotionResult] = useState("");
  const [promotionError, setPromotionError] = useState<ActionFailure | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<SnippetDTO | null>(null);

  const saveDraft = async () => {
    if (!draft || saving || !draft.name.trim()) return;
    setSaving(true);
    setError(null);
    try {
      const saved = await save({
        id: draft.id,
        name: draft.name,
        body: draft.body,
        color: draft.color,
        sort_order: snippets.find((snippet) => snippet.id === draft.id)?.sort_order ?? draft.sort_order,
      });
      setDraft((current) => (current === draft ? saved : current));
    } catch (failure) {
      setError({ error: logActionFailure("snippets.save", failure, { snippet_id: draft.id }), retry: () => { void saveDraft(); } });
    } finally {
      setSaving(false);
    }
  };

  const togglePin = async (snippet: SnippetDTO) => {
    setError(null);
    try {
      await save({
        id: snippet.id,
        name: snippet.name,
        body: snippet.body,
        color: snippet.color,
        pinned: !snippet.pinned,
        sort_order: snippet.sort_order,
      });
    } catch (failure) {
      setError({ error: logActionFailure("snippets.pin", failure, { snippet_id: snippet.id }), retry: () => { void togglePin(snippet); } });
    }
  };

  // A browser confirmation blocks the whole page, cannot be styled, and on a
  // touch device is dismissed by gestures this app also uses. Deletion is the
  // one irreversible action here, so it gets the same governed confirmation
  // every other destructive path in the console uses.
  const deleteSnippetAction = async (snippet: SnippetDTO) => {
    setError(null);
    try {
      if (await remove(snippet.id)) {
        setDraft((current) => (current?.id === snippet.id ? null : current));
      }
    } catch (failure) {
      setError({ error: logActionFailure("snippets.delete", failure, { snippet_id: snippet.id }), retry: () => { void deleteSnippetAction(snippet); } });
    } finally {
      setDeleteTarget(null);
    }
  };

  const confirmDelete = () => {
    if (deleteTarget) void deleteSnippetAction(deleteTarget);
  };

  const promoteDraft = async () => {
    if (!draft || promoting) return;
    setPromoting(true);
    setPromotionError(null);
    try {
      const identifier = await promote(draft.id);
      setPromotionResult(identifier);
    } catch (promotionFailure) {
      const error = logActionFailure("snippets.promote", promotionFailure, { snippet_id: draft.id });
      setPromotionError({
        error: error.code === "dependency_unavailable" ? { ...error, message: t(strings.snippets.settings.promptManagerUnavailable) } : error,
        retry: () => { void promoteDraft(); },
      });
    } finally {
      setPromoting(false);
    }
  };

  const editor = draft && (
    <div id="snippet-settings-detail" data-testid="snippet-settings-detail">
      <SettingsList.Group>
        <label className="block space-y-1.5 text-xs font-medium text-wc-text-secondary">
          <span>{t(strings.snippets.name)}</span>
          <input
            data-testid="snippet-settings-name"
            value={draft.name}
            onChange={(event) => { setDraft({ ...draft, name: event.target.value }); }}
            className="min-h-11 w-full rounded-lg border border-wc-default bg-wc-surface-input px-3 text-sm text-wc-text-primary outline-none focus:border-wc-accent"
          />
        </label>

        <div>
          <span className="text-xs font-medium text-wc-text-secondary">{t(strings.snippets.color)}</span>
          <div className="flex flex-wrap gap-1.5">
            {HEADER_COLORS.map((color) => (
              <button
                key={color}
                type="button"
                data-testid={`snippet-settings-color-${color}`}
                aria-label={t(strings.snippets.chooseColor, { color })}
                aria-pressed={draft.color === color}
                className={cn(
                  "h-11 w-11 rounded-full border border-wc-default transition hover:scale-105",
                  draft.color === color && "ring-2 ring-wc-accent",
                )}
                style={{ backgroundColor: color }}
                onClick={() => { setDraft({ ...draft, color }); }}
              />
            ))}
          </div>
        </div>

        <label className="block space-y-1.5 text-xs font-medium text-wc-text-secondary">
          <span>{t(strings.snippets.body)}</span>
          <SnippetBodyEditor
            body={draft.body}
            onChange={(body) => { setDraft({ ...draft, body }); }}
            bodyTestId="snippet-settings-body"
            countTestId="snippet-settings-variable-count"
          />
        </label>

        <div className="flex justify-end gap-2">
          <Button
            data-testid="snippet-settings-promote"
            variant="secondary"
            size="sm"
            onClick={() => {
              setPromotionResult("");
              setPromotionError(null);
              setPromoteOpen(true);
            }}
          >
            {t(strings.snippets.settings.promoteTitle)}
          </Button>
          <Button data-testid="snippet-settings-save" size="sm" disabled={saving || !draft.name.trim()} onClick={() => void saveDraft()}>
            {t(saving ? strings.snippets.save.saving : strings.snippets.save.save)}
          </Button>
        </div>
      </SettingsList.Group>
    </div>
  );

  return (
    <>
    <SettingsList variant="flush" density="compact" data-testid="snippets-panel">
      <SettingsIntro
        eyebrow={t(strings.snippets.settings.eyebrow)}
        title={t(strings.snippets.settings.title)}
        description={t(strings.snippets.settings.description)}
      >
        <div className="mt-2">
          <Button data-testid="snippets-create" variant="secondary" icon={<Plus aria-hidden />} size="sm" onClick={() => { setCreating(true); }}>
            {t(strings.snippets.settings.new)}
          </Button>
        </div>
      </SettingsIntro>
      {error && <div data-testid="snippet-settings-error"><ErrorBanner error={error.error} onDismiss={() => { setError(null); }} onRetry={error.error.retry ? error.retry : undefined} /></div>}

      {snippets.length === 0 && status === "ready" && (
        <p data-testid="snippets-empty" className="py-6 text-center text-sm text-wc-text-muted">
          {t(strings.snippets.settings.empty)}
        </p>
      )}

      {status === "loading" && <p role="status">{t(strings.snippets.picker.loading)}</p>}
      {status === "request-error" && <ErrorBanner
        error={loadError}
        onRetry={loadError.retry ? () => { void reload(); } : undefined}
      />}
      {status === "ready" && snippets.length > 0 && (
        <SettingsList.Group>
          {snippets.map((snippet) => (
            <div key={snippet.id} className="border-b border-wc-default" data-testid={`snippet-settings-row-${snippet.id}`}>
              <SettingsList.Row
                leading={<span className="block h-3 w-3 rounded-full" style={{ backgroundColor: snippet.color }} aria-hidden />}
                label={
                  <button
                    type="button"
                    className="min-h-11 w-full break-words rounded text-start focus-visible:outline focus-visible:outline-2 focus-visible:outline-wc-accent"
                    aria-expanded={draft?.id === snippet.id}
                    aria-controls={draft?.id === snippet.id ? "snippet-settings-detail" : undefined}
                    onClick={() => { setDraft(draft?.id === snippet.id ? null : snippet); }}
                  >
                    {snippet.name}
                  </button>
                }
                hint={t(strings.snippets.settings.usedCount, { count: snippet.use_count })}
              >
                <IconButton
                  data-testid={`snippet-settings-pin-${snippet.id}`}
                  aria-label={t(snippet.pinned ? strings.snippets.settings.unpin : strings.snippets.settings.pin)}
                  aria-pressed={snippet.pinned}
                  onClick={() => { void togglePin(snippet); }}
                >
                  {snippet.pinned ? <PinOff /> : <Pin />}
                </IconButton>
                <IconButton
                  data-testid={`snippet-settings-delete-${snippet.id}`}
                  aria-label={t(strings.snippets.settings.delete)}
                  surface="danger"
                  onClick={() => { setDeleteTarget(snippet); }}
                >
                  <Trash2 />
                </IconButton>
              </SettingsList.Row>
              {draft?.id === snippet.id && editor}
            </div>
          ))}
        </SettingsList.Group>
      )}
    </SettingsList>

      <SnippetSaveSheet
        open={creating}
        onClose={() => { setCreating(false); }}
        mode="create"
        initialBody=""
        sourceLabel={t(strings.snippets.save.createdInSettings)}
        onSaved={setDraft}
      />

      <ResponsiveDialog
        open={promoteOpen}
        onClose={() => { setPromoteOpen(false); }}
        size="sm"
        title={t(strings.snippets.settings.promoteTitle)}
        closeLabel={t(strings.snippets.close)}
        testId="snippet-promote-dialog"
        avoidKeyboard
      >
        <div className="p-4">
          <p>{t(strings.snippets.settings.promoteFactGoverned)}</p>
          <p>{t(strings.snippets.settings.promoteFactSnippetStays)}</p>
          <p>{t(strings.snippets.settings.promoteFactNoSync)}</p>
          {promotionResult && (
            <p data-testid="snippet-promote-success" className="text-sm text-emerald-400">
              {t(strings.snippets.settings.promoteSuccess, { identifier: promotionResult })}
            </p>
          )}
          {promotionError && <div data-testid="snippet-promote-error"><ErrorBanner error={promotionError.error} onDismiss={() => { setPromotionError(null); }} onRetry={promotionError.error.retry ? promotionError.retry : undefined} /></div>}
          <div className="flex justify-end gap-2">
            <Button data-testid="snippet-promote-cancel" variant="secondary" size="sm" onClick={() => { setPromoteOpen(false); }}>
              {t(promotionResult ? strings.snippets.close : strings.snippets.cancel)}
            </Button>
            {!promotionResult && (
              <Button data-testid="snippet-promote-confirm" size="sm" disabled={promoting} onClick={() => void promoteDraft()}>
                {t(promoting ? strings.snippets.settings.promotePending : strings.snippets.settings.promote)}
              </Button>
            )}
          </div>
        </div>
      </ResponsiveDialog>

      {deleteTarget && (
        <AlertDialog
          open
          destructive
          title={t(strings.snippets.settings.delete)}
          description={t(strings.snippets.settings.deleteConfirm, { name: deleteTarget.name })}
          cancelLabel={t(strings.snippets.cancel)}
          confirmLabel={t(strings.snippets.settings.delete)}
          onCancel={() => { setDeleteTarget(null); }}
          onConfirm={confirmDelete}
          testIdPrefix="snippet-delete"
        />
      )}
    </>
  );
}
