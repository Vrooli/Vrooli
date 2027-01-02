function lastImportKey(workspaceId: string) {
  return `nooch:meal-import:${workspaceId}`;
}

export function lastImport(workspaceId: string) {
  try { return localStorage.getItem(lastImportKey(workspaceId)); } catch { return null; }
}

export function rememberImport(workspaceId: string, id: string) {
  try { localStorage.setItem(lastImportKey(workspaceId), id); } catch { /* Browser storage can be disabled. */ }
}

export function forgetMealImport(workspaceId: string) {
  try { localStorage.removeItem(lastImportKey(workspaceId)); } catch { /* Browser storage can be disabled. */ }
}
