import { useState } from "react";
import {
  Bold,
  Italic,
  Heading1,
  List,
  Link2,
  Table2,
  SeparatorHorizontal,
} from "lucide-react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";

import { destination, edit, pageBreak, supportsVisualEditing } from "./visual";

export function FormatBar({
  canvas,
  page,
  toggle,
  sync,
  text,
  disabled,
  onChange,
}: {
  page?: React.RefObject<HTMLDivElement | null>;
  toggle: () => void;
  sync: () => void;
  text: string;
  canvas: React.RefObject<HTMLTextAreaElement | null>;
  disabled: boolean;
  onChange: (text: string) => void;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const [link, setLink] = useState<{
    range?: Range;
    label: string;
    address: string;
    start: number;
    end: number;
    source: string;
  }>();
  function beginLink() {
    if (page?.current) {
      const root = page.current;
      root.focus();
      const selection = window.getSelection();
      if (
        !selection?.rangeCount ||
        !root.contains(selection.anchorNode) ||
        !root.contains(selection.focusNode)
      )
        return;
      const range = selection.getRangeAt(0).cloneRange();
      const node = range.startContainer;
      const anchor = (
        node instanceof HTMLElement ? node : node.parentElement
      )?.closest("a");
      if (anchor && anchor.contains(range.endContainer))
        range.selectNode(anchor);
      const label = range.toString();
      setLink({
        range,
        label,
        address:
          anchor?.getAttribute("href") ?? (destination(label) ? label : ""),
        start: 0,
        end: 0,
        source: text,
      });
      return;
    }
    const el = canvas.current;
    if (!el) return;
    const { value: source, selectionStart: start, selectionEnd: end } = el;
    const label = source.slice(start, end);
    setLink({
      label,
      address: destination(label) ? label : "",
      start,
      end,
      source,
    });
  }
  function insertBlock(isBreak: boolean) {
    const template = isBreak ? pageBreak : "|  |  |\n|  |  |";
    if (page?.current) {
      const root = page.current;
      root.focus();
      const selection = window.getSelection();
      if (!selection) return;
      let block = selection.focusNode;
      if (!block || !root.contains(block)) return;
      while (block !== root && block.parentNode && block.parentNode !== root)
        block = block.parentNode;
      const range = document.createRange();
      if (block === root) {
        range.selectNodeContents(root);
        range.collapse(false);
      } else range.setStartAfter(block);
      selection.removeAllRanges();
      selection.addRange(range);
      edit(
        "insertHTML",
        isBreak
          ? "<hr>" + (block.nextSibling ? "" : "<div><br></div>")
          : "<table><tbody>" +
              "<tr><td><br></td><td><br></td></tr>".repeat(2) +
              "</tbody></table><div><br></div>",
      );
      sync();
      return;
    }
    const el = canvas.current;
    if (!el) return;
    const next = text.indexOf("\n", el.selectionEnd);
    const end = next < 0 ? text.length : next;
    const prefix = text.slice(0, end) + (end ? "\n" : "");
    onChange(prefix + template + (text.slice(end) || "\n"));
    el.focus();
    requestAnimationFrame(() => {
      const caret = prefix.length + (isBreak ? template.length + 1 : 2);
      el.setSelectionRange(caret, caret);
    });
  }
  function apply(marker: string) {
    if (page?.current) {
      page.current.focus();
      if (marker === "# ") {
        const node = window.getSelection()?.anchorNode;
        const active = (
          node instanceof Element ? node : node?.parentElement
        )?.closest("h2");
        edit("formatBlock", active ? "div" : "h2");
      } else
        edit(
          marker === "• "
            ? "insertUnorderedList"
            : marker === "**"
              ? "bold"
              : "italic",
        );
      sync();
      return;
    }
    const el = canvas.current;
    if (!el) return;
    const { value, selectionStart: start, selectionEnd: end } = el;
    const block = marker.endsWith(" ");
    const from = block ? value.slice(0, start).lastIndexOf("\n") + 1 : start;
    const selected = value.slice(from, end);
    const remove = block
      ? selected.split("\n").every((line) => line.startsWith(marker))
      : value.slice(0, start).endsWith(marker) &&
        value.slice(end).startsWith(marker);
    const replacement = block
      ? selected
          .split("\n")
          .map((line) =>
            remove
              ? line.slice(marker.length)
              : marker + line.replace(/^(# |• )/, ""),
          )
          .join("\n")
      : remove
        ? selected
        : marker + selected + marker;
    const left = remove && !block ? from - marker.length : from;
    const right = remove && !block ? end + marker.length : end;
    const offset = block || remove ? 0 : marker.length;
    onChange(value.slice(0, left) + replacement + value.slice(right));
    el.focus();
    requestAnimationFrame(() =>
      el.setSelectionRange(left + offset, left + replacement.length - offset),
    );
  }
  return (
    <>
      <div className="draft-formatting">
        {(
          [
            ["# ", Heading1, strings.workspace.heading],
            ["• ", List, strings.workspace.bullets],
            ["**", Bold, strings.workspace.bold],
            ["*", Italic, strings.workspace.italic],
          ] as const
        ).map(([marker, Icon, key]) => (
          <button
            key={marker}
            type="button"
            className="quiet-button"
            disabled={disabled}
            aria-label={t(key)}
            title={t(key)}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => apply(marker)}
          >
            <Icon size={16} />
          </button>
        ))}
        <button
          type="button"
          className="quiet-button"
          disabled={disabled}
          aria-label={t(w.insertLink)}
          title={t(w.insertLink)}
          aria-expanded={!!link}
          onMouseDown={(e) => e.preventDefault()}
          onClick={beginLink}
        >
          <Link2 size={16} />
        </button>
        <button
          type="button"
          className="quiet-button"
          disabled={disabled}
          aria-label={t(w.insertTable)}
          title={t(w.insertTable)}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => insertBlock(false)}
        >
          <Table2 size={16} />
        </button>
        <button
          type="button"
          className="quiet-button"
          disabled={disabled}
          aria-label={t(w.insertPageBreak)}
          title={t(w.insertPageBreak)}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => insertBlock(true)}
        >
          <SeparatorHorizontal size={16} />
        </button>
        {supportsVisualEditing() && (
          <button
            type="button"
            className="editor-mode"
            disabled={disabled}
            onClick={toggle}
          >
            {t(page ? w.editSource : w.editVisual)}
          </button>
        )}
      </div>
      {link && (
        <div className="draft-link">
          <label>
            {t(w.linkLabel)}
            <input
              onKeyDown={(e) => {
                if (e.key === "Escape") setLink(undefined);
              }}
              value={link.label}
              onChange={(e) => setLink({ ...link, label: e.target.value })}
            />
          </label>
          <label>
            {t(w.linkAddress)}
            <input
              onKeyDown={(e) => {
                if (e.key === "Escape") setLink(undefined);
              }}
              value={link.address}
              onChange={(e) => setLink({ ...link, address: e.target.value })}
            />
          </label>
          {link.address && !destination(link.address) && (
            <span role="alert">{t(w.invalidLink)}</span>
          )}
          <div>
            <button
              className="quiet-button"
              type="button"
              onClick={() => setLink(undefined)}
            >
              {t(w.cancel)}
            </button>
            <button
              className="dialog-save"
              type="button"
              disabled={
                disabled ||
                !destination(link.address) ||
                !link.label.trim() ||
                /[[\]\n]/.test(link.label) ||
                text !== link.source
              }
              onClick={() => {
                if (page?.current && link.range) {
                  const root = page.current;
                  if (!root.contains(link.range.commonAncestorContainer))
                    return;
                  root.focus();
                  const selection = window.getSelection();
                  selection?.removeAllRanges();
                  selection?.addRange(link.range);
                  const anchor = document.createElement("a");
                  anchor.setAttribute("href", destination(link.address));
                  anchor.textContent = link.label.trim();
                  edit("insertHTML", anchor.outerHTML);
                  sync();
                  setLink(undefined);
                  return;
                }
                const el = canvas.current;
                if (!el || el.value !== link.source) return;
                const text =
                  "[" +
                  link.label.trim() +
                  "](" +
                  destination(link.address) +
                  ")";
                onChange(
                  link.source.slice(0, link.start) +
                    text +
                    link.source.slice(link.end),
                );
                setLink(undefined);
                el.focus();
                requestAnimationFrame(() =>
                  el.setSelectionRange(
                    link.start + text.length,
                    link.start + text.length,
                  ),
                );
              }}
            >
              {t(w.insertLink)}
            </button>
          </div>
        </div>
      )}
    </>
  );
}
