import { useState, useCallback, useRef, useEffect, useMemo, type CSSProperties, type ReactNode } from "react";
import { MoreHorizontal } from "lucide-react";
import { useTranslation } from "react-i18next";
import { BottomSheet } from "@vrooli/react-component-library/BottomSheet/1";
import { SearchField } from "./SearchField";
import { KEY_COMBOS, CATEGORY_ORDER, filterCombos, type KeyCombo } from "../consts/key-combos";
import { sendComboSequence } from "../lib/comboSequence";
import { strings } from "../consts/strings";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import type { GateResult, InputIntent } from "./terminal/inputGate";

/** One control that is not on the toolbar right now, ready to render. */
export interface OffToolbarControl {
  id: string;
  label: string;
  node: ReactNode;
}

export interface GoalControl {
  label: string;
  icon: ReactNode;
  open: () => void;
}

interface KeyComboPickerProps {
  goalControl?: GoalControl;
  /**
   * Callback to inject input into the active terminal via the input
   * gate. KeyComboPicker always submits as the "named_key" intent.
   */
  onInput: (data: string, intent: Exclude<InputIntent, "control">) => GateResult;
  /** Move focus to the active terminal after sending a combo. */
  onFocusTerminal?: () => void;
  /** Override classes on the trigger button so callers can match neighbour button heights. */
  triggerClassName?: string;
  /** Size the trigger from the toolbar layout rather than from a class. */
  triggerStyle?: CSSProperties;
  /** Accessible name for the trigger. */
  triggerLabel?: string;
  /**
   * Controls the toolbar is not showing — hidden by the user, or pushed out by
   * the row budget. Listing them here is what makes hiding a control safe: the
   * cost of switching something off is one extra tap, not losing it.
   */
  offToolbarControls?: readonly OffToolbarControl[];
  /** Key combos are terminal-only; the messages view hides that section. */
  showKeyCombos?: boolean;
}

export default function KeyComboPicker({
  onInput,
  onFocusTerminal,
  triggerClassName,
  triggerStyle,
  triggerLabel,
  goalControl,
  offToolbarControls = [],
  showKeyCombos = true,
}: KeyComboPickerProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  const recentCombos = useWorkspaceStore((s) => s.recentCombos);
  const addRecentCombo = useWorkspaceStore((s) => s.addRecentCombo);

  // When the picker opens, dismiss the virtual keyboard first, then focus
  // the search input.  The trigger button uses onPointerDown preventDefault
  // (to avoid stealing focus from the terminal on regular key presses), which
  // means the previously-focused element (xterm's hidden textarea, or the
  // MobileToolbar textarea) is never blurred.  If we don't blur it explicitly,
  // the virtual keyboard stays open behind the picker sheet, which on mobile
  // covers the combo list and is confusing.
  //
  // The 50ms delay before focusing search gives the browser enough time to
  // actually retract the keyboard animation; focusing a new input immediately
  // after blur can cause the keyboard to snap back open on some mobile browsers.
  // The sheet's own initial focus lands on its drag handle first, which is
  // harmless and is what this hand-off replaces.
  useEffect(() => {
    if (open) {
      // Blur whatever currently has focus (dismisses virtual keyboard)
      if (document.activeElement instanceof HTMLElement) {
        document.activeElement.blur();
      }
      const id = setTimeout(() => {
        searchRef.current?.focus();
      }, 50);
      return () => {
        clearTimeout(id);
      };
    }
    setSearchQuery("");
  }, [open]);

  const filtered = useMemo(() => filterCombos(KEY_COMBOS, searchQuery), [searchQuery]);

  const recentItems = useMemo(() => {
    if (searchQuery) return [];
    return recentCombos
      .map((id) => KEY_COMBOS.find((c) => c.id === id))
      .filter((c): c is KeyCombo => c !== undefined);
  }, [recentCombos, searchQuery]);

  const handleSelect = useCallback(
    (combo: KeyCombo) => {
      setOpen(false);
      void sendComboSequence(combo.sequence, onInput);
      addRecentCombo(combo.id);
      onFocusTerminal?.();
    },
    [onInput, onFocusTerminal, addRecentCombo],
  );

  const comboButton = (combo: KeyCombo, testIdPrefix: string) => (
    <button
      key={combo.id}
      data-testid={`${testIdPrefix}-${combo.id}`}
      tabIndex={-1}
      onPointerDown={(e) => {
        e.preventDefault();
      }}
      onClick={() => {
        handleSelect(combo);
      }}
      className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-start text-sm transition active:bg-wc-accent-active hover:bg-wc-surface-input"
    >
      <span className="shrink-0 rounded border border-wc-default bg-wc-surface-input px-1.5 py-0.5 font-mono text-xs text-wc-text-primary">
        {combo.keys}
      </span>
      <span className="min-w-0 truncate text-wc-text-secondary">{combo.label}</span>
    </button>
  );

  return (
    <>
      {/* Trigger button */}
      <button
        data-testid="combo-picker-trigger"
        tabIndex={-1}
        onPointerDown={(e) => {
          e.preventDefault();
        }}
        onClick={() => {
          setOpen(true);
        }}
        className={triggerClassName ?? "shrink-0 rounded border border-wc-default bg-wc-surface-input p-1.5 text-wc-text-secondary transition active:bg-wc-accent-active touch-manipulation"}
        style={triggerStyle}
        aria-label={triggerLabel ?? t(strings.keyComboPicker.triggerTitle)}
        title={triggerLabel ?? t(strings.keyComboPicker.triggerTitle)}
      >
        <MoreHorizontal aria-hidden className="h-4 w-4" />
      </button>

      {/* The sheet is the library's: drag-to-dismiss, backdrop, Escape, focus
          containment, scroll lock, safe-area and motion all arrive with it, so
          this file only describes what is inside. */}
      <BottomSheet
        avoidKeyboard
        open={open}
        onClose={() => {
          setOpen(false);
        }}
        title={t(strings.keyComboPicker.triggerTitle)}
        closeLabel={t(strings.keyComboPicker.closeAriaLabel)}
        testId="combo-picker"
      >
        {/* Controls that are not on the toolbar. Listed first because
            they are why the sheet is reachable at all — the key combos
            below are the long tail. */}
        {(goalControl || offToolbarControls.length > 0) && (
          <div data-testid="more-off-toolbar" className="border-b border-wc-default px-3 pb-3 pt-2">
            <h3 className="pb-1.5 text-xs font-semibold uppercase tracking-wider text-wc-text-muted">
              {t(strings.keyComboPicker.offToolbar)}
            </h3>
            <div className="flex flex-col gap-1.5">
              {offToolbarControls.map((control) => (
                <div
                  key={control.id}
                  data-testid={`more-control-${control.id}`}
                  className="flex items-center gap-3"
                >
                  {control.node}
                  <span className="min-w-0 truncate text-sm text-wc-text-secondary">{control.label}</span>
                </div>
              ))}
              {goalControl && (
                <button type="button" data-testid="more-control-goal"
                  className="flex items-center gap-3 text-sm text-wc-text-secondary"
                  onClick={() => { setOpen(false); goalControl.open(); }}>
                  <span className="grid size-11 place-items-center rounded-lg border border-wc-default bg-wc-surface-input">{goalControl.icon}</span>
                  {goalControl.label}
                </button>
              )}
            </div>
          </div>
        )}

        {/* Search */}
        {showKeyCombos && (
          <div className="border-b border-wc-default px-3 py-2">
            <SearchField
              ref={searchRef}
              testId="combo-picker-search"
              groupTestId="combo-picker-search-group"
              value={searchQuery}
              onValueChange={setSearchQuery}
              placeholder={t(strings.keyComboPicker.searchPlaceholder)}
              label={t(strings.keyComboPicker.searchPlaceholder)}
              size="sm"
              className="w-full"
            />
          </div>
        )}

        {/* Combo list */}
        {showKeyCombos && (
          <div className="px-2 py-2">
            {/* Recent section */}
            {recentItems.length > 0 && (
              <div className="mb-2">
                <h3 className="px-2 pb-1 text-xs font-semibold uppercase tracking-wider text-wc-text-muted">
                  {t(strings.keyComboPicker.recent)}
                </h3>
                {recentItems.map((c) => comboButton(c, "combo-recent"))}
              </div>
            )}

            {/* Category sections */}
            {CATEGORY_ORDER.map((cat) => {
              const items = filtered.filter((c) => c.category === cat);
              if (items.length === 0) return null;
              return (
                <div key={cat} className="mb-2">
                  <h3 className="px-2 pb-1 text-xs font-semibold uppercase tracking-wider text-wc-text-muted">
                    {cat}
                  </h3>
                  {items.map((c) => comboButton(c, "combo-item"))}
                </div>
              );
            })}

            {filtered.length === 0 && (
              <p className="px-2 py-4 text-center text-sm text-wc-text-muted">
                {t(strings.keyComboPicker.noResults, { query: searchQuery })}
              </p>
            )}
          </div>
        )}
      </BottomSheet>
    </>
  );
}
