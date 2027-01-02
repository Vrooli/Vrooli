import { useLayoutEffect, useRef, type RefObject } from "react";
import { authenticatedRestFetch } from "../api/client";
import type { MobileToolbarHandle } from "../components/MobileToolbar";
import type { ComposerDraft } from "./useComposerDraft";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { useMessagesViewStore } from "../stores/useMessagesViewStore";

interface Composer {
  pane: string | null;
  available: boolean;
  messages: boolean;
  showMessages(pane: string): void;
  toolbar: RefObject<MobileToolbarHandle | null>;
  draft: ComposerDraft;
  dictate(text: string): boolean;
  undoDictation(): void;
}

const uuid = /^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i;

export function usePortalComposer(composer: Composer) {
  const latest = useRef(composer);
  useLayoutEffect(() => { latest.current = composer; });
  useLayoutEffect(() => {
    if (window.parent === window || window.parent !== window.top) return;
    const parent = window.parent;
    const controller = new AbortController();
    const seen = new Set<string>();
    let binding: { session: string; origin: string; field: HTMLTextAreaElement; inserted?: string; receipt?: string; suspended?: boolean; voiceOnly?: boolean } | undefined;
    let busy = false;
    const pane = latest.current.pane;
    const eligible = () => !controller.signal.aborted && pane && latest.current.available
      && useWorkspaceStore.getState().activePane === pane && latest.current.draft.getSessionId() === pane
      && !document.hidden && !document.querySelector('[aria-modal="true"]');
    const inMessages = () => latest.current.messages && pane && useMessagesViewStore.getState().viewModes[pane] === "messages";
    function invalidate() {
      if (binding?.voiceOnly) delete binding.field.dataset.portalVoice;
      binding = undefined;
    }
    function cancelVoiceSelection() {
      if (binding?.voiceOnly) invalidate();
    }
    // WebKit can refuse DOM focus in a cross-origin frame after the
    // microphone gesture expires. Only select an unobstructed editor.
    function selectable(field: HTMLTextAreaElement) {
      if (document.activeElement !== document.body || field.closest('[inert], [aria-hidden="true"]')) return false;
      const rect = field.getBoundingClientRect();
      return rect.width > 0 && rect.height > 0 &&
        document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2) === field;
    }
    function onBlur(event: FocusEvent) {
      if (!binding || event.target !== binding.field) return;
      // Changing focus to the parent is required to type a Portal command.
      // Only a typed action may resume the same untouched draft. Any local
      // refocus (even back into that field) ends the old binding.
      if (event.relatedTarget) invalidate();
      else binding.suspended = true;
    }
    function onFocus() {
      if (binding?.suspended || binding?.voiceOnly) invalidate();
    }
    function stillBound(field: HTMLTextAreaElement) { return binding?.field === field; }
    async function receive({ source, origin, data }: MessageEvent<Record<string, unknown> | null>) {
      if (source !== parent || data?.channel !== "vrooli.composer.v1") return;
      const { id, session, action, text } = data;
      if (typeof id !== "string" || !uuid.test(id) || typeof session !== "string" || !uuid.test(session)) return;
      const reply = (ok: boolean) => { parent.postMessage({ channel: "vrooli.composer.result.v1", id, session, ok }, origin); };
      if (action === "receipt") {
        const field = binding?.field;
        reply(!!field && !busy && !!eligible() && !!inMessages() && binding?.session === session &&
          binding.origin === origin && binding.receipt === id && !binding.suspended &&
          field === latest.current.toolbar.current?.voiceEditor() && !field.disabled && !field.readOnly &&
          field.value === binding.inserted && field.value === latest.current.draft.getValue());
        return;
      }
      if (seen.has(id)) return;
      if (seen.size >= 4096) { reply(false); return; }
      seen.add(id);
      if (busy || !eligible() || !pane) { reply(false); return; }
      busy = true;
      try {
        if (action === "focus") {
          invalidate();
          if (!inMessages()) {
            latest.current.showMessages(pane);
            // The Messages toolbar may mount after the view store updates.
            const deadline = performance.now() + 1500;
            while (eligible() && (!inMessages() || !latest.current.toolbar.current?.voiceEditor()) && performance.now() < deadline) {
              await new Promise<void>(resolve => window.setTimeout(resolve, 20));
            }
          }
          if (!eligible() || !inMessages()) { reply(false); return; }
          const field = latest.current.toolbar.current?.voiceEditor();
          if (!field || field.readOnly || field.disabled || field.value || latest.current.draft.getValue()) { reply(false); return; }
          field.focus();
          const voiceOnly = document.activeElement !== field;
          if (voiceOnly) {
            if (data.input !== "speech" || !selectable(field)) { reply(false); return; }
            field.dataset.portalVoice = "selected";
          }
          latest.current.draft.trackSelection(field);
          binding = { session, origin, field, voiceOnly };
          reply(true); return;
        }
        if (!binding || binding.session !== session || binding.origin !== origin) { reply(false); return; }
        if (action === "release") {
          invalidate();
          reply(true); return;
        }
        const toolbar = latest.current.toolbar.current;
        const { draft } = latest.current;
        const { field } = binding;
        if (!inMessages() || !toolbar || field !== toolbar.voiceEditor()
          || field.disabled || field.readOnly || field.value !== draft.getValue() || field.value !== (binding.inserted ?? "")) {
          invalidate();
          reply(false); return;
        }
        if (binding.suspended && data.input === "typed" && !document.hasFocus() &&
            (document.activeElement === document.body || document.activeElement === field)) {
          binding.suspended = false;
          field.focus();
        }
        if (!stillBound(field) || binding.suspended || (binding.voiceOnly
          ? data.input !== "speech" || !selectable(field)
          : field !== document.activeElement)) {
          invalidate();
          reply(false); return;
        }
        if (action === "undo" && binding.receipt && binding.inserted) {
          const before = binding.inserted;
          latest.current.undoDictation();
          binding.receipt = undefined;
          binding.inserted = draft.getValue();
          if (binding.inserted === before || field.value !== binding.inserted) {
            invalidate();
            reply(false); return;
          }
          reply(true); return;
        }
        if (action === "insert" && typeof text === "string" && text.trim() && text.length <= 8192
          && !/\p{Cc}/u.test(text.replace(/[\n\t]/g, ""))) {
          const before = field.value;
          const accepted = data.input === "speech" ? latest.current.dictate(text) : draft.appendAtCaret(text);
          if (!accepted || field.value === before) {
            invalidate();
            reply(false); return;
          }
          binding.inserted = draft.getValue();
          if (field.value !== binding.inserted) { invalidate(); reply(false); return; }
          binding.receipt = id;
          reply(true); return;
        }
        if (action === "send" && binding.inserted) {
          const selected = binding.voiceOnly ? field : undefined;
          binding.inserted = undefined;
          binding.receipt = undefined;
          const ok = await new Promise<boolean>(resolve => {
            const timer = setTimeout(() => { resolve(false); }, 5000);
            toolbar.sendVoiceMessage(result => {
              clearTimeout(timer);
              resolve(result);
            }, selected);
          });
          reply(ok); return;
        }
        reply(false);
      } finally {
        busy = false;
      }
    }
    const unsubscribe = useMessagesViewStore.subscribe(state => {
      if (pane && state.viewModes[pane] !== "messages") invalidate();
    });
    let origins: string[] = [];
    const listener = (event: MessageEvent<Record<string, unknown> | null>) => {
      if (origins.includes(event.origin)) void receive(event);
    };
    void authenticatedRestFetch("/api/v1/portal-origins", { signal: controller.signal })
      .then(async response => {
        if (!response.ok) return;
        const list: unknown = await response.json();
        if (Array.isArray(list)) origins = list.filter((item: unknown): item is string => typeof item === "string");
      }).catch(() => { /* Discovery unavailable. No embedding origin gets authority. */ });
    window.addEventListener("message", listener);
    document.addEventListener("pointerdown", cancelVoiceSelection, true);
    document.addEventListener("keydown", cancelVoiceSelection, true);
    document.addEventListener("focus", onFocus, true);
    document.addEventListener("blur", onBlur, true);
    document.addEventListener("visibilitychange", invalidate);
    return () => {
      invalidate();
      document.removeEventListener("pointerdown", cancelVoiceSelection, true);
      document.removeEventListener("keydown", cancelVoiceSelection, true);
      unsubscribe();
      controller.abort();
      window.removeEventListener("message", listener);
      document.removeEventListener("focus", onFocus, true);
      document.removeEventListener("blur", onBlur, true);
      document.removeEventListener("visibilitychange", invalidate);
    };
  }, [composer.pane, composer.available]);
}
