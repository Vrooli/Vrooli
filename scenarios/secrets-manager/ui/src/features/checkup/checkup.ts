import type { CheckupReport } from "../../lib/passwordManagerApi";

// The design's Checkup: "What to put right". Every chore is built from real
// vault data — a group of logins that share a password, or logins whose
// password has not changed in a long time. No secret value ever reaches here.

export type ChoreItem = { id: string; name: string };

export type Chore = {
  id: string;
  title: string;
  detail: string;
  items: ChoreItem[];
  tone: "warning" | "notice";
};

function nameOf(id: string, names: Map<string, string>): string {
  return names.get(id) || "a login";
}

// buildChores turns a Checkup report into the chores to show, in order of how
// urgent they are: shared passwords first, then old ones.
export function buildChores(report: CheckupReport, names: Map<string, string>): Chore[] {
  const chores: Chore[] = [];
  if (report.breach_check === "checked" && report.breached_passwords?.length)
    chores.push({
      id: "breached",
      title: "Found in a password leak",
      detail: "These passwords appear in the local list. Change them everywhere you used them.",
      tone: "warning",
      items: report.breached_passwords.map((id) => ({ id, name: nameOf(id, names) })),
    });
  report.duplicate_accounts?.forEach((group, index) =>
    chores.push({
      id: "duplicates-" + index,
      title: group.count + " copies of one account",
      detail: "Check both versions before moving an old copy to the bin.",
      items: group.item_ids.map((id) => ({ id, name: nameOf(id, names) })),
      tone: "notice",
    }),
  );
  report.reused_passwords.forEach((group, index) => {
    const items = group.item_ids.map((id) => ({ id, name: nameOf(id, names) }));
    const listed = items.map((item) => item.name).join(" and ");
    chores.push({
      id: `reused-${index}`,
      title: `${group.count} logins share one password`,
      detail: `${listed} all use the same password. Changing one leaves the others exposed.`,
      items,
      tone: "warning",
    });
  });
  if (report.old_passwords.length > 0) {
    const items = report.old_passwords.map((id) => ({ id, name: nameOf(id, names) }));
    const count = report.old_passwords.length;
    chores.push({
      id: "old",
      title: `${count} ${count === 1 ? "password is" : "passwords are"} over a year old`,
      detail: "Nothing has changed these in a year. Pick new ones when you have a moment.",
      items,
      tone: "notice",
    });
  }
  return chores;
}
