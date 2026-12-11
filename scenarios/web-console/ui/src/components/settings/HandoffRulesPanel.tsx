import { useCallback, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { useTranslation } from "react-i18next";

import {
  type HandoffRuleDTO,
  type RuleSource,
} from "../../api/handoffrules";
import { strings } from "../../consts/strings";
import { toErrorInfo, type ErrorInfo } from "../../lib/errors";
import { useHandoffRuleMutations, useHandoffRules } from "../../hooks/useHandoffRules";
import { Button } from "@vrooli/react-component-library/Button/2.2.17";
import ErrorBanner from "../ErrorBanner";

import { IconButton } from "@vrooli/react-component-library/IconButton";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { SettingsIntro } from "./primitives";

// [REQ:P0-014h] Handoff Capture Rules

/**
 * The rules editor.
 *
 * The footer states the safety property in plain words, because an operator
 * writing a pattern needs to know the worst case: a wrong rule costs a
 * dismissed chip, never a message delivered to an agent. Without that line
 * the natural fear — "will this send something on its own?" — has no answer
 * on screen, and a cautious operator writes no rules at all.
 */
export default function HandoffRulesPanel() {
  const { t } = useTranslation();
  const { rules, status: loadStatus, failure: loadFailure, refresh } = useHandoffRules();
  const mutations = useHandoffRuleMutations();
  const { mutateAsync: upsertRule } = mutations.upsert;
  const { mutateAsync: deleteRule } = mutations.remove;
  const [drafts, setDrafts] = useState<Record<string, HandoffRuleDTO>>({});
  const [actionFailure, setActionFailure] = useState<ErrorInfo | null>(null);
  const [saving, setSaving] = useState(false);

  const edit = useCallback((rule: HandoffRuleDTO, update: Partial<HandoffRuleDTO>) => {
    setDrafts((current) => ({ ...current, [rule.id]: { ...(current[rule.id] ?? rule), ...update } }));
  }, []);

  const saveRule = useCallback(async (next: HandoffRuleDTO) => {
    if (!next.name.trim() || !next.pattern.trim()) return;
    try {
      const saved = await upsertRule(next);
      setActionFailure(null);
      setDrafts((current) => {
        if (current[saved.id] !== next) return current;
        const { [saved.id]: _saved, ...rest } = current;
        return rest;
      });
    } catch (error) {
      setActionFailure(toErrorInfo(error));
    }
  }, [upsertRule]);

  const create = useCallback(async () => {
    setSaving(true);
    try {
      await upsertRule({
        name: "New rule",
        // A new rule starts OFF. An enabled rule with a pattern the operator
        // has not finished writing would put a suggestion under every message.
        enabled: false,
        source: "file_path",
        pattern: "**/*.md",
        surfaces: ["messages"],
        sort_order: rules.length,
      });
      setActionFailure(null);
    } catch (error) {
      setActionFailure(toErrorInfo(error));
    } finally {
      setSaving(false);
    }
  }, [upsertRule, rules.length]);

  const remove = useCallback(async (id: string) => {
    try {
      await deleteRule(id);
      setDrafts((current) => {
        const { [id]: _deleted, ...rest } = current;
        return rest;
      });
      setActionFailure(null);
    } catch (error) {
      setActionFailure(toErrorInfo(error));
    }
  }, [deleteRule]);

  return (
    <SettingsList layout="aligned" variant="flush" data-testid="handoff-rules-panel">
      <SettingsIntro
        eyebrow={t(strings.settings.tabHandoffRules)}
        title={t(strings.handoffRules.title)}
        description={t(strings.handoffRules.footer)}
      />

      {actionFailure && <ErrorBanner error={actionFailure} onDismiss={() => { setActionFailure(null); }} />}
      {loadFailure && <ErrorBanner error={loadFailure} onRetry={loadFailure.retry ? () => { void refresh(); } : undefined} />}
      {loadStatus === "loading" && <p role="status">{t(strings.app.loading)}</p>}
      <div className="flex justify-end">
        <Button
          data-testid="handoff-rules-create"
          variant="secondary"
          size="sm"
          disabled={saving || loadStatus !== "ready"}
          onClick={() => { void create(); }}
        >
          <Plus className="me-1.5 h-4 w-4" aria-hidden />
          {t(strings.handoffRules.create)}
        </Button>
      </div>

      {loadStatus === "ready" && rules.length === 0 ? (
        <p data-testid="handoff-rules-empty" className="py-6 text-center text-sm text-wc-text-muted">
          {t(strings.handoffRules.empty)}
        </p>
      ) : loadStatus === "ready" ? (
        <div>
          {rules.map((rule) => (
            <SettingsList.Group key={rule.id}>
              <div data-testid={`handoff-rule-${rule.id}`} className="flex items-center gap-2">
                <input
                  type="checkbox"
                  data-testid={`handoff-rule-toggle-${rule.id}`}
                  aria-label={t(strings.handoffRules.enabled)}
                  checked={drafts[rule.id]?.enabled ?? rule.enabled}
                  onChange={(event) => {
                    const next = { ...(drafts[rule.id] ?? rule), enabled: event.target.checked };
                    setDrafts((current) => ({ ...current, [rule.id]: next }));
                    void saveRule(next);
                  }}
                  className="h-4 w-4 shrink-0 accent-[rgb(var(--wc-accent))]"
                />
                <input
                  data-testid={`handoff-rule-name-${rule.id}`}
                  aria-label={t(strings.handoffRules.name)}
                  value={drafts[rule.id]?.name ?? rule.name}
                  onChange={(event) => { edit(rule, { name: event.target.value }); }}
                  onBlur={() => { void saveRule(drafts[rule.id] ?? rule); }}
                  className="min-h-11 min-w-0 flex-1 rounded-lg border border-wc-default bg-wc-surface-input px-3 text-sm text-wc-text-primary outline-none focus:border-wc-accent"
                />
                <IconButton
                  data-testid={`handoff-rule-delete-${rule.id}`}
                  aria-label={t(strings.handoffRules.delete)}
                  surface="danger"
                  className="shrink-0"
                  onClick={() => { void remove(rule.id); }}
                >
                  <Trash2 />
                </IconButton>
              </div>

              <div className="flex flex-col gap-2 sm:flex-row">
                <select
                  data-testid={`handoff-rule-source-${rule.id}`}
                  aria-label={t(strings.handoffRules.source)}
                  value={drafts[rule.id]?.source ?? rule.source}
                  onChange={(event) => {
                    const next = { ...(drafts[rule.id] ?? rule), source: event.target.value as RuleSource };
                    setDrafts((current) => ({ ...current, [rule.id]: next }));
                    void saveRule(next);
                  }}
                  className="min-h-11 shrink-0 rounded-lg border border-wc-default bg-wc-surface-input px-2 text-xs text-wc-text-secondary outline-none focus:border-wc-accent"
                >
                  <option value="file_path">{t(strings.handoffRules.sourceFilePath)}</option>
                  <option value="message_text">{t(strings.handoffRules.sourceMessageText)}</option>
                </select>
                <input
                  data-testid={`handoff-rule-pattern-${rule.id}`}
                  aria-label={t(strings.handoffRules.pattern)}
                  value={drafts[rule.id]?.pattern ?? rule.pattern}
                  onChange={(event) => { edit(rule, { pattern: event.target.value }); }}
                  onBlur={() => { void saveRule(drafts[rule.id] ?? rule); }}
                  className="min-h-11 min-w-0 flex-1 rounded-lg border border-wc-default bg-wc-surface-input px-3 font-mono text-xs text-wc-text-primary outline-none focus:border-wc-accent"
                />
              </div>

              <p className="text-[11px] text-wc-text-faint">
                {(drafts[rule.id]?.source ?? rule.source) === "file_path"
                  ? t(strings.handoffRules.patternGlobHint)
                  : t(strings.handoffRules.patternRegexHint)}
              </p>
            </SettingsList.Group>
          ))}
        </div>
      ) : null}

      <p data-testid="handoff-rules-footer" className="rounded-lg border border-wc-default bg-wc-surface-base/40 px-3 py-2 text-xs text-wc-text-secondary">
        {t(strings.handoffRules.footer)}
      </p>
    </SettingsList>
  );
}
