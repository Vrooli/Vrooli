// The draft remains the source of truth for the writer, Word and PDF. Build
// only known elements so imported text never becomes executable markup.
export const pageBreak = "[[page-break]]";
const token =
  /\[([^[\]\n]+)\]\(([^()\s]+)\)|\*\*\*[^*]+\*\*\*|\*\*[^*]+\*\*|\*[^*]+\*/g;

export function destination(value: string) {
  const address = value.trim().replace(/^mailto:/i, "");
  if (/^[^\s@?%:()\\]+@[^\s@?%:()\\]+\.[^\s@?%:()\\]+$/.test(address))
    return "mailto:" + address;
  if (!/^https?:\/\//i.test(address) || /[\s\\]/.test(address)) return "";
  try {
    const u = new URL(address);
    if (u.username || u.password) return "";
    return address.replace(/\(/g, "%28").replace(/\)/g, "%29");
  } catch {
    return "";
  }
}

function inline(block: HTMLElement, line: string) {
  let start = 0;
  line.replace(
    token,
    (
      match: string,
      label: string | undefined,
      href: string | undefined,
      index: number,
    ) => {
      if (start < index) block.append(line.slice(start, index));
      if (label && href) {
        if (destination(href)) {
          const a = document.createElement("a");
          a.setAttribute("href", destination(href));
          a.textContent = label;
          block.append(a);
        } else block.append(match);
      } else {
        const n = match.startsWith("***") ? 3 : match.startsWith("**") ? 2 : 1;
        let target = block;
        if (n >= 2)
          target = target.appendChild(document.createElement("strong"));
        if (n % 2 === 1)
          target = target.appendChild(document.createElement("em"));
        target.textContent = match.slice(n, -n);
      }
      start = index + match.length;
      return match;
    },
  );
  if (start < line.length) block.append(line.slice(start));
  if (!line) block.append(document.createElement("br"));
}

export function displayDocument(root: HTMLElement, source: string) {
  const fragment = document.createDocumentFragment();
  let list: HTMLElement | undefined;
  let table: HTMLTableElement | undefined;
  if (source)
    for (const line of source.split(/\r?\n/)) {
      if (line === pageBreak) {
        list = undefined;
        table = undefined;
        fragment.appendChild(document.createElement("hr"));
        continue;
      }
      if (line.startsWith("|") && line.endsWith("|")) {
        const cells = line
          .slice(1, -1)
          .split("|", 17)
          .map((cell) => cell.trim());
        if (cells.length >= 2 && cells.length <= 16) {
          list = undefined;
          if (!table || table.rows[0]?.cells.length !== cells.length)
            table = fragment.appendChild(document.createElement("table"));
          const row = table.insertRow();
          for (const cell of cells)
            inline(
              row.insertCell(),
              cell.replace(/&#124;/g, "|").replace(/&amp;/g, "&"),
            );
          continue;
        }
      }
      table = undefined;
      const bullet = line.startsWith("• ");
      const heading = line.startsWith("# ");
      if (!bullet) list = undefined;
      else list ??= fragment.appendChild(document.createElement("ul"));
      const block = document.createElement(
        bullet ? "li" : heading ? "h2" : "div",
      );
      inline(block, bullet || heading ? line.slice(2) : line);
      (list ?? fragment).appendChild(block);
    }
  root.replaceChildren(fragment);
}

const blocks = new Set([
  "HR",
  "TABLE",
  "DIV",
  "P",
  "LI",
  "UL",
  "OL",
  "H1",
  "H2",
  "H3",
  "BLOCKQUOTE",
]);
// Use the same supported formatting as the editor. A detector only needs
// visible wording, never the underlying link destinations.
export function recipientText(source: string) {
  const root = document.createElement("div");
  displayDocument(root, source);
  return content(root, true);
}

function content(node: Node, plain = false): string {
  if (node.nodeType === Node.TEXT_NODE)
    return (node.textContent ?? "").replace(/\u00a0/g, " ");
  if (!(node instanceof HTMLElement)) return "";
  if (node instanceof HTMLTableElement) {
    return Array.from(node.rows, (row) => {
      if (plain)
        return Array.from(row.cells, (cell) => cell.textContent).join("\t");
      const cells = Array.from(row.cells, (cell) =>
        content(cell)
          .trim()
          .replace(/\n/g, " ")
          .replace(/&/g, "&amp;")
          .replace(/\|/g, "&#124;"),
      );
      return "| " + cells.join(" | ") + " |";
    }).join("\n");
  }
  const tag = node.tagName;
  if (tag === "HR") return plain ? "" : pageBreak;
  if (tag === "BR") return node.nextSibling ? "\n" : "";
  let result = "";
  let previousBlock = false;
  for (const child of node.childNodes) {
    const block = blocks.has(child.nodeName);
    if (child.previousSibling && (previousBlock || block)) result += "\n";
    result += content(child, plain);
    previousBlock = block;
  }
  if (tag === "LI") return "• " + result;
  if (plain) return result;
  if (/^H[123]$/.test(tag)) return "# " + result;
  if (tag === "A") {
    const href = destination(node.getAttribute("href") ?? "");
    const label = node.textContent;
    if (href && label && !/[[\]\n]/.test(label))
      return "[" + label + "](" + href + ")";
  }
  if (!result) return "";
  const bold =
    tag === "B" ||
    tag === "STRONG" ||
    node.style.fontWeight === "bold" ||
    Number(node.style.fontWeight) >= 600;
  const italic =
    tag === "I" || tag === "EM" || node.style.fontStyle === "italic";
  const marker = (bold ? "**" : "") + (italic ? "*" : "");
  return marker
    ? result
        .split("\n")
        .map((line) => (line ? marker + line + marker : ""))
        .join("\n")
    : result;
}

export function readDocument(root: HTMLElement) {
  return root.childNodes.length === 1 && root.firstChild?.nodeName === "BR"
    ? ""
    : content(root);
}

// Keep native undo/redo for typing, paste and toolbar edits in one stack.
// Direct Range mutations cannot participate in a browser's editing history.
export function edit(
  command:
    | "insertHTML"
    | "bold"
    | "italic"
    | "insertUnorderedList"
    | "formatBlock",
  value?: string,
) {
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- the browser edit transaction preserves undo
  return document.execCommand(command, false, value);
}
export function supportsVisualEditing() {
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- keep source editing available in unsupported browsers
  return typeof document.execCommand === "function";
}
