import type { ArchivedSession } from "../api/sessions";

// Archive providers include read-only imports. Keep them independent of launch capabilities.
export const archiveProviders = [
  { value: "claude", label: "Claude" },
  { value: "codex", label: "Codex" },
  { value: "opencode", label: "OpenCode" },
  { value: "grok", label: "Grok" },
  { value: "gemini-cli", label: "Gemini CLI" },
  { value: "qwen-code", label: "Qwen Code" },
  { value: "antigravity", label: "Antigravity" },
  { value: "cursor", label: "Cursor" },
];

export function archiveFolder(cwd?: string) {
  return cwd?.split(/[\\/]/).filter(Boolean).pop();
}

export function archiveTitle(row: Pick<ArchivedSession, "pane_name" | "cwd" | "id">) {
  return row.pane_name?.trim() || archiveFolder(row.cwd) || row.id.slice(0, 8);
}

// Qualify repeated titles across the whole inventory before filtering or
// virtualizing it. A short qualifier goes first so it survives truncation.
export function identifyArchive(rows: ArchivedSession[], locale?: string): ArchivedSession[] {
  const titles = rows.map(archiveTitle);
  let clock: Intl.DateTimeFormat | undefined;
  let calendar: Intl.DateTimeFormat | undefined;
  function startLabels(group: ArchivedSession[]) {
    const dates = group.map(row => new Date(row.created_at || row.archived_at));
    if (dates.some(date => !Number.isFinite(date.getTime()))) return [];
    const sameDay = dates.every(date => date.toDateString() === dates[0]!.toDateString());
    const format = sameDay
      ? clock ??= new Intl.DateTimeFormat(locale, { timeStyle: "short" })
      : calendar ??= new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "short" });
    return dates.map(date => format.format(date));
  }
  const groups = new Map<string, number[]>();
  titles.forEach((title, index) => {
    const group = groups.get(title);
    if (group) group.push(index);
    else groups.set(title, [index]);
  });
  for (const indices of groups.values()) {
    if (indices.length < 2) continue;
    const group = indices.map(index => rows[index]!);
    const unique = (values: (string | undefined)[]) =>
      values.every(Boolean) && new Set(values).size === group.length;
    const ids = group.map(row => row.id);
    const choices = [
      () => group.map(row => row.group_name?.trim() || archiveFolder(row.cwd)),
      () => group.map(row => row.agent_type === "none" ? "" : row.agent_type),
      () => startLabels(group),
      () => ids.map(id => id.slice(-6)),
      () => {
        // Some providers share both a prefix and a suffix across IDs.
        let start = 0;
        while (start < ids[0]!.length && ids.every(id => id[start] === ids[0]![start])) start++;
        return ids.map(id => id.slice(start, start + 6));
      },
    ];
    let labels: (string | undefined)[] = ids;
    for (const describe of choices) {
      const values = describe();
      if (unique(values)) { labels = values; break; }
    }
    indices.forEach((index, i) => { titles[index] = labels[i] + " · " + titles[index]; });
  }
  return rows.map((row, i) => row.pane_name === titles[i] ? row : { ...row, pane_name: titles[i]! });
}

export function archiveFilter(query: string) {
  const terms = query.toLocaleLowerCase().trim().split(/\s+/).filter(Boolean);
  return (row: ArchivedSession) => {
    if (!terms.length) return true;
    const text = [row.pane_name, row.agent_type, row.group_name, row.cwd, row.archive_note, row.id].join(" ").toLocaleLowerCase();
    return terms.every(term => text.includes(term));
  };
}

export type ArchiveGrouping = "project" | "date";
// Keep project identity separate from its compact title, including on Windows and UNC shares.
export function archiveGrouping(by: ArchiveGrouping, locale: string, unknown: string) {
  const date = by === "date" ? new Intl.DateTimeFormat(locale, { dateStyle: "medium" }) : null;
  return (row: ArchivedSession) => {
    if (date) {
      const time = Date.parse(row.archived_at);
      const day = Number.isFinite(time) ? date.format(time) : "";
      return { key: day, label: day || unknown };
    }
    const name = row.group_name?.trim();
    if (name) return { key: "group:" + name, label: name };
    const path = row.cwd?.trim();
    const folder = path?.replace(/[\\/]+$/, "") || path;
    return { key: "folder:" + (folder ?? ""), label: folder?.split(/[\\/]/).pop() || folder || unknown, qualifiedLabel: folder };
  };
}
