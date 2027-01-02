import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { FormatBar } from "./FormatBar";
import {
  displayDocument,
  readDocument,
  edit,
  supportsVisualEditing,
} from "./visual";

type Props = {
  text: string;
  disabled: boolean;
  label: string;
  onSelection?: (selected: string) => void;
  onChange: (text: string) => void;
  resume: boolean;
  draft: number;
};

export function DraftEditor({
  text,
  disabled,
  label,
  onChange,
  onSelection,
  resume,
  draft,
}: Props) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<boolean>();
  const visual = (mode ?? resume) && supportsVisualEditing();
  const canvas = useRef<HTMLTextAreaElement>(null);
  const page = useRef<HTMLDivElement>(null);
  const last = useRef<string>();
  const mounted = useRef<HTMLElement>();
  const placeholder = t(strings.workspace.pasteADraftToReviseOrStart);
  useLayoutEffect(() => {
    const el = page.current;
    if (!el) {
      last.current = undefined;
      return;
    }
    if (last.current !== text || mounted.current !== el) {
      mounted.current = el;
      displayDocument(el, text);
      last.current = text;
    }
  }, [text, visual, draft]);

  function sync() {
    const el = page.current;
    if (!el) return;
    const value = readDocument(el);
    if (value === last.current) return;
    last.current = value;
    onChange(value);
  }

  return (
    <>
      <FormatBar
        key={String(visual) + String(draft)}
        canvas={canvas}
        text={text}
        disabled={disabled}
        onChange={onChange}
        page={visual ? page : undefined}
        toggle={() => setMode(!visual)}
        sync={sync}
      />
      {visual ? (
        <div
          ref={page}
          key={draft}
          tabIndex={0}
          className={
            "writing-canvas visual-page" + (resume ? " resume-page" : "")
          }
          role="textbox"
          aria-label={label}
          aria-multiline="true"
          aria-readonly={disabled}
          data-placeholder={placeholder}
          contentEditable={!disabled}
          onInput={sync}
          onSelect={() =>
            onSelection?.(window.getSelection()?.toString() ?? "")
          }
          onKeyDown={(e) => {
            if (e.key === "Enter" && e.target instanceof HTMLAnchorElement)
              e.preventDefault();
          }}
          onClick={(e) => {
            if ((e.target as HTMLElement).closest("a")) e.preventDefault();
          }}
          onDrop={(e) => e.preventDefault()}
          onPaste={(e) => {
            e.preventDefault();
            if (disabled) return;
            const plain = e.clipboardData.getData("text/plain");
            if (!plain) return;
            const fragment = document.createElement("div");
            displayDocument(fragment, plain);
            // Single paragraphs insert at the caret, without a block boundary.
            const html =
              fragment.childNodes.length === 1 &&
              fragment.firstElementChild?.tagName === "DIV"
                ? fragment.firstElementChild.innerHTML
                : fragment.innerHTML;
            edit("insertHTML", html);
            sync();
          }}
        />
      ) : (
        <textarea
          ref={canvas}
          className="writing-canvas"
          readOnly={disabled}
          value={text}
          onSelect={({ currentTarget: el }) =>
            onSelection?.(el.value.slice(el.selectionStart, el.selectionEnd))
          }
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          aria-label={label}
        />
      )}
    </>
  );
}
