export function ReviewField({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0 [overflow-wrap:anywhere] rounded-control border border-app-border bg-app-surface-muted p-3 text-sm">
      <span className="block text-xs font-semibold uppercase tracking-wide text-app-muted-foreground">
        {label}
      </span>
      <span className="mt-1 block font-semibold text-app-foreground">{value}</span>
    </div>
  );
}
