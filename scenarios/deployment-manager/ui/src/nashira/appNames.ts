export function appNames(rows: { app: string; name: string }[]) {
  const names = new Map<string, string>();
  const counts = new Map<string, number>();
  for (const { name } of rows) counts.set(name, (counts.get(name) ?? 0) + 1);
  for (const { app, name } of rows)
    names.set(app, counts.get(name) === 1 ? name : name + " (" + app + ")");
  return names;
}

// Historical sales and messages can outlive the profile. Retain their key
// so an unlisted app remains selectable without guessing a new identity.
export function appName(names: ReadonlyMap<string, string>, id: string) {
  return names.get(id) || id;
}

export function matchesApp(row: { app: string; name: string }, query: string) {
  const term = query.trim().toLowerCase();
  return (
    row.name.toLowerCase().includes(term) ||
    row.app.toLowerCase().includes(term)
  );
}
