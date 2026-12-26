import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Check, ChevronRight, Layers, Plus, Trash2, Terminal, Bot, ArrowRight } from "lucide-react";
import { useTranslation } from "react-i18next";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";

import type { GroupTemplateDTO, TemplateRoleDTO } from "../../api/grouptemplates";
import { strings } from "../../consts/strings";
import { cn } from "../../lib/classnames";
import { useGroupTemplates } from "../../hooks/useGroupTemplates";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import ErrorBanner from "../ErrorBanner";


// [REQ:P0-014g] Group Templates

/** What the launcher hands back when the operator creates a group. */
export interface GroupCreationRequest {
  name: string;
  color: string;
  roles: TemplateRoleDTO[];
  /** The template this came from, so its use count can move. */
  templateId?: string;
}

interface GroupModePanelProps {
  open: boolean;
  onCreate: (request: GroupCreationRequest) => void;
  isCreating: boolean;
  disabled: boolean;
  /** Where the drawer's footer lives, so this panel's launch sits with the others. */
  footerHost?: HTMLElement | null;
  /** The machine, named in the footer's one-line summary. */
  machineLabel?: string;
  targetId?: string;
  machine?: React.ReactNode;
  agents?: readonly {label:string;command:string}[];
  /** Opens the template editor, which owns the saved recipe. */
  onEditTemplates?: () => void;
}

const blankRole = (): TemplateRoleDTO => ({
  label: "",
  command: "",
  working_dir: "",
  incoming_prompt: "",
  backend: "",
  target_id: "",
  start_mode: "waiting",
});

/** The template chooser: a trigger and a menu, matching the machine picker. */
function TemplatePicker({
  templates,
  templateId,
  onSelect,
}: {
  templates: GroupTemplateDTO[];
  templateId: string;
  onSelect: (id: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const selected = templates.find((tpl) => tpl.id === templateId) ?? null;

  return (
    <>
      <button type="button" data-testid="launcher-template-picker" aria-haspopup="dialog" aria-expanded={open}
        onClick={() => setOpen(true)} className="flex min-h-12 w-full items-center gap-3 text-sm">
        <Layers className="size-5 text-wc-text-muted" />
        {t(strings.launcher.template)}
        <span className="ms-auto min-w-0 truncate font-semibold">{selected?.name ?? "Start from scratch"}</span>
        <ChevronRight className="size-4 shrink-0" />
      </button>
      {open && <ResponsiveDialog avoidKeyboard open onClose={() => setOpen(false)} title={t(strings.launcher.template)}
        testId="launcher-template-menu" closeLabel={t(strings.terminalLauncher.closeAriaLabel)} panelClassName="wc-rcl-theme">
        <div className="space-y-2 p-4">
          {[null, ...templates].map((tpl) => {
            const id = tpl?.id ?? "";
            const isSelected = id === templateId;
            return (
              <button
                key={id || "none"}
                type="button"
                aria-pressed={isSelected}
                data-testid={`launcher-template-option-${id || "none"}`}
                onClick={() => { onSelect(id); setOpen(false); }}
                className={cn(
                  "flex min-h-11 w-full items-center gap-2.5 px-3 py-2 text-start transition focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-wc-accent",
                  isSelected ? "bg-wc-accent/10" : "hover:bg-wc-surface-input",
                )}
              >
                <span
                  className="h-3 w-3 shrink-0 rounded-full border border-wc-default"
                  style={{ backgroundColor: tpl?.color ?? "transparent" }}
                  aria-hidden
                />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm text-wc-text-primary">{tpl ? tpl.name : "Start from scratch"}</span>
                  {tpl && (
                    <span className="block truncate text-[11px] text-wc-text-faint">
                      {tpl.roles.map(role => role.label || role.command || "Shell").join(" · ")}
                    </span>
                  )}
                </span>
                {isSelected && <Check className="h-4 w-4 shrink-0 text-wc-accent" aria-hidden />}
              </button>
            );
          })}
        </div>
      </ResponsiveDialog>}
    </>
  );
}

/**
 * Create a whole group in one action.
 *
 * The role list here is a working copy. Editing it changes THIS group and
 * never the stored template — a template is a starting point, and an operator
 * who drops a role for one piece of work has not asked to change the recipe.
 * The panel says so on screen rather than leaving it to be discovered.
 */
export default function GroupModePanel({
  open,
  onCreate,
  isCreating,
  disabled,
  footerHost,
  machineLabel, machine, targetId, agents = [],
  onEditTemplates,
}: GroupModePanelProps) {
  const { t } = useTranslation();
  const { templates, status, failure, refresh } = useGroupTemplates(open);
  const [templateId, setTemplateId] = useState<string>("");
  const [name, setName] = useState("");
  const [roles, setRoles] = useState<TemplateRoleDTO[]>([]);
  const lastGroupTemplateId = useWorkspaceStore((s) => s.lastGroupTemplateId);
  const setLastGroupTemplateId = useWorkspaceStore((s) => s.setLastGroupTemplateId);
  // Restoring is a one-shot: an operator who then picks "No template" has
  // made a choice, and re-applying the remembered id would undo it.
  const restoredRef = useRef(false);

  useEffect(() => {
    if (!open || status !== "ready" || restoredRef.current) return;
    // Offer the template chosen last, but only if it still exists — a deleted
    // template must not preselect a name that resolves to nothing.
    restoredRef.current = true;
    if (lastGroupTemplateId && templates.some((tpl) => tpl.id === lastGroupTemplateId)) {
      setTemplateId(lastGroupTemplateId);
    }
  }, [lastGroupTemplateId, open, status, templates]);

  const chooseTemplate = (id: string) => {
    restoredRef.current = true;
    setTemplateId(id);
    setLastGroupTemplateId(id || null);
  };

  const template = useMemo(
    () => templates.find((tpl) => tpl.id === templateId) ?? null,
    [templateId, templates],
  );

  useEffect(() => {
    // Selecting a template seeds the working copy. It does not bind to it.
    setRoles(template ? template.roles.map((role) => ({ ...role })) : []);
  }, [template]);

  const patchRole = (index: number, patch: Partial<TemplateRoleDTO>) => {
    setRoles((prev) => prev.map((role, i) => (i === index ? { ...role, ...patch } : role)));
  };

  const [adding, setAdding] = useState(false);
  const starting = roles.filter(role => role.start_mode === "eager").length;
  const add = (label = "", command = "") => {
    restoredRef.current = true;
    setAdding(false);
    setRoles(previous => [...previous, {...blankRole(), label, command}]);
  };
  const footer = (
    <div className="grid gap-2" data-testid="launcher-footer">
      <p data-testid="launcher-summary" className="text-center text-xs text-wc-text-muted">
        {machineLabel && machineLabel + " · "}
        {roles.length ? `Start now: ${starting} · Waiting: ${roles.length - starting}` : "Add sessions now or later"}
      </p>
      <Button data-testid="launcher-create-group" size="lg" className="min-h-12 w-full"
        disabled={!name.trim() || disabled || isCreating}
        onClick={() => onCreate({
          name: name.trim(), color: template?.color ?? "", templateId: template?.id,
          roles: roles.map(role => role.target_id || !targetId ? role : {...role,target_id:targetId}),
        })}>
        <span className="inline-flex items-center gap-2">
          {t(isCreating ? strings.launcher.creatingGroup : strings.launcher.startGroup)}
          <ArrowRight className="size-4" aria-hidden />
        </span>
      </Button>
    </div>
  );

  return (
    <div className="space-y-6 py-5">
      <div className="grid gap-2">
        <label htmlFor="launcher-group-name" className="font-semibold">Group name</label>
        <Input id="launcher-group-name" data-testid="launcher-group-name" value={name}
          onChange={event => setName(event.target.value)} placeholder="e.g. Website redesign" />
        <p className="text-sm leading-5 text-wc-text-muted">Keep related sessions together in your sidebar.</p>
      </div>
      {failure && <div><ErrorBanner error={failure} /><Button variant="ghost" onClick={() => void refresh()}>Retry</Button></div>}
      <div className="grid gap-1">
        <div className="flex items-center justify-between gap-3 text-sm"><span>Default machine</span>{machine}</div>
        <TemplatePicker templates={templates} templateId={templateId} onSelect={chooseTemplate} />
        {template && <p className="text-xs text-wc-text-muted">{t(strings.launcher.editsNotSaved)}</p>}
      </div>
      <section data-testid="launcher-group-role-list" className="grid gap-3">
        <div>
          <h2 className="font-semibold">Sessions</h2>
          <p data-testid={!roles.length ? "launcher-group-role-empty" : undefined} className="mt-1 text-sm leading-5 text-wc-text-muted">
            Add agents or shells. Choose which start now and which wait for you.
          </p>
        </div>
        <Button variant="secondary" className="min-h-12 w-full" data-testid="launcher-add-session" onClick={() => setAdding(true)}>
          <span className="inline-flex items-center gap-2"><Plus className="size-4" />Add session</span>
        </Button>
        {adding && <ResponsiveDialog avoidKeyboard open title="Add session" onClose={() => setAdding(false)} closeLabel="Close" panelClassName="wc-rcl-theme">
          <div className="grid gap-2 p-4">
            {agents.map(agent => <Button key={agent.command} variant="secondary" onClick={() => add(agent.label, agent.command)}>
              <span className="inline-flex items-center gap-2"><Bot className="size-4" />{agent.label}</span>
            </Button>)}
            <Button variant="secondary" onClick={() => add("Shell")}><span className="inline-flex items-center gap-2"><Terminal className="size-4" />Shell</span></Button>
            <Button variant="ghost" data-testid="launcher-group-role-add" onClick={() => add()}>
              <span className="inline-flex items-center gap-1"><Plus className="size-4" />Custom command</span>
            </Button>
          </div>
        </ResponsiveDialog>}
        {roles.map((role,index) => {
          const waiting = role.start_mode !== "eager";
          return <article key={index} data-testid={`launcher-group-role-${index}`} className="grid min-w-0 gap-3 rounded-2xl border border-wc-default p-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold">Session {index+1}</h3>
              <button type="button" data-testid={`launcher-group-role-remove-${index}`}
                aria-label={t(strings.launcher.removeRole, { label: role.label || String(index+1) })}
                onClick={() => setRoles(prev => prev.filter((_,i) => i!==index))}
                className="grid size-11 place-items-center rounded-lg text-wc-text-muted hover:bg-wc-surface-input"><Trash2 className="size-4" /></button>
            </div>
            <Input data-testid={`launcher-group-role-label-${index}`} aria-label="Session name" placeholder="Session name, e.g. Reviewer"
              value={role.label} onChange={event => patchRole(index,{label:event.target.value})} />
            <Input data-testid={`launcher-group-role-command-${index}`} aria-label="Command" placeholder="Command (default shell if empty)"
              value={role.command} onChange={event => patchRole(index,{command:event.target.value})} />
            {(role.target_id || role.working_dir) && <p className="break-all text-sm text-wc-text-muted">{[role.target_id, role.working_dir].filter(Boolean).join(" · ")}</p>}
            <button type="button" data-testid={`launcher-group-role-mode-${index}`} role="switch" aria-checked={!waiting}
              onClick={() => patchRole(index,{start_mode: waiting ? "eager" : "waiting"})}
              className="flex min-h-11 items-center justify-between text-sm">Start now
              <span aria-hidden className={cn("flex w-11 rounded-full p-1",waiting ? "bg-wc-surface-input" : "justify-end bg-wc-accent")}>
                <span className={cn("size-4 rounded-full",waiting ? "bg-wc-text-muted" : "bg-wc-accent-fg")} />
              </span>
            </button>
            {waiting && <Input data-testid={`launcher-group-role-prompt-${index}`} aria-label={t(strings.roles.roleIncomingPrompt)}
              placeholder="Optional handoff message" value={role.incoming_prompt} onChange={event => patchRole(index,{incoming_prompt:event.target.value})} />}
          </article>;
        })}
      </section>
      {onEditTemplates && <Button variant="ghost" data-testid="launcher-edit-templates" onClick={onEditTemplates}>Manage templates</Button>}
      {footerHost ? createPortal(footer, footerHost) : footer}
    </div>
  );
}
