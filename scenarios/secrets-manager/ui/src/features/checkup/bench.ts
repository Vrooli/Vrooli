import type { CheckupReport } from "../../lib/passwordManagerApi";

// The design's Checkup picture: the workbench, where "a cracked door has
// leaked". The vault's Checkup finds two things — logins that share a password,
// and logins whose password is old — so the bench shows exactly those doors and
// only those: a shared password is a cracked door, an old one is a worn door.
// It never claims a leak the vault did not find.

export type BenchFlaw = "breached" | "shares-a-password" | "old-password";
export type BenchDoor = { id: string; name: string; flaw: BenchFlaw };
export type Bench = { doors: BenchDoor[]; toPutRight: number };

function nameOf(id: string, names: Map<string, string>): string {
  return names.get(id) || "a login";
}

// benchFromReport turns a Checkup report into the doors on the bench. A login
// that shares a password is cracked; one whose password is old is worn; a login
// that is both is shown once, as cracked, because that is the worse flaw.
export function benchFromReport(report: CheckupReport, names: Map<string, string>): Bench {
  const doors: BenchDoor[] = [];
  const seen = new Set<string>();
  if (report.breach_check === "checked")
    for (const id of report.breached_passwords || []) {
      seen.add(id);
      doors.push({ id, name: nameOf(id, names), flaw: "breached" });
    }
  for (const group of report.reused_passwords) {
    for (const id of group.item_ids) {
      if (seen.has(id)) continue;
      seen.add(id);
      doors.push({ id, name: nameOf(id, names), flaw: "shares-a-password" });
    }
  }
  for (const id of report.old_passwords) {
    if (seen.has(id)) continue;
    seen.add(id);
    doors.push({ id, name: nameOf(id, names), flaw: "old-password" });
  }
  return { doors, toPutRight: doors.length };
}
