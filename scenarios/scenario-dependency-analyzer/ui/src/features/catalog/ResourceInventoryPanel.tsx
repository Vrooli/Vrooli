import { FormEvent, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1.3.1";

import { searchResourceInventory } from "../../api/resourceInventory";

export function ResourceInventoryPanel() {
  const [query, setQuery] = useState("resource driver ports health check runtime shape");
  const [includeRuntimeStatus, setIncludeRuntimeStatus] = useState(false);
  const search = useMutation({ mutationFn: () => searchResourceInventory(query.trim(), 10, includeRuntimeStatus) });

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (query.trim()) search.mutate();
  }

  return (
    <Card className="glass border border-border/40" aria-labelledby="resource-inventory-heading">
      <CardHeader>
        <CardTitle id="resource-inventory-heading" className="text-base">Declared resource anatomy</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        <p className="text-xs text-muted-foreground">
          Searches canonical catalog and manifest declarations. Runtime health is probed only when explicitly selected below, using health-only checks for at most three ranked resources. This does not start resources or establish dependency readiness or Search Hub answerability.
        </p>
        <form className="space-y-2" onSubmit={submit}>
          <label htmlFor="resource-inventory-query" className="text-xs font-medium text-foreground">Declared resource query</label>
          <input id="resource-inventory-query" value={query} onChange={(event) => setQuery(event.target.value)} maxLength={512} className="w-full rounded-md border border-border/60 bg-background/70 px-3 py-2 text-xs" />
          <label className="flex items-center gap-2 text-xs text-muted-foreground">
            <input type="checkbox" checked={includeRuntimeStatus} onChange={(event) => setIncludeRuntimeStatus(event.target.checked)} />
            Probe health for up to 3 ranked resources
          </label>
          <button type="submit" disabled={search.isPending || !query.trim()} className="rounded-md bg-primary px-3 py-2 text-xs font-semibold text-primary-foreground">
            {search.isPending ? "Searching…" : includeRuntimeStatus ? "Search and probe" : "Search declarations"}
          </button>
        </form>
        {search.error && <p role="alert" className="text-xs text-destructive">Resource declaration search failed: {search.error.message}</p>}
        {search.data && <div className="space-y-3">
          <p className="text-[11px] text-muted-foreground">Scan basis: {search.data.scan.basis} · {search.data.scan.resourcesScanned} catalog entries · complete {String(search.data.scan.complete)} · runtime status known {String(search.data.scan.runtimeStatusKnown)}</p>
          {search.data.results.length === 0 && <p className="rounded-md border border-border/40 bg-background/40 p-2 text-xs text-muted-foreground">No declaration matched this query. A lexical no-match is not proof that a resource, runtime, or capability is absent.</p>}
          {search.data.results.map((result) => {
            const resource = result.resource;
            return <article key={result.id} className="space-y-2 rounded-md border border-border/50 bg-background/40 p-3">
              <h3 className="font-medium text-foreground">{resource.displayName || resource.resourceId} <span className="font-mono text-xs text-muted-foreground">({resource.resourceId})</span></h3>
              <p className="text-[11px] text-muted-foreground">Manifest/catalog declarations: name {resource.manifestName} · identity consistent {String(resource.identityConsistent)} · driver {resource.driver} · registered {String(resource.registered)} · enabled {String(resource.enabled)} · required {String(resource.required)}. These config fields are not runtime observations.</p>
              {resource.description && <p className="text-xs text-muted-foreground">{resource.description}</p>}
              <p className="text-xs text-muted-foreground">Declared ports: {resource.ports.length ? resource.ports.map((port) => `${port.name || "unnamed"} ${port.protocol} ${port.host}→${port.container}`).join(", ") : "none"}</p>
              <p className="text-xs text-muted-foreground">Health-check declarations: {resource.healthChecks.length ? resource.healthChecks.map((check) => `${check.type}${check.kind ? `/${check.kind}` : ""} (target declared ${String(check.targetDeclared)}, command declared ${String(check.commandDeclared)}, expected statuses ${check.expectedStatusCount})`).join("; ") : "none"}</p>
              <p className="text-xs text-muted-foreground">Declared resource dependencies: {resource.dependencies.length ? resource.dependencies.join(", ") : "none"}</p>
              <p className="text-xs text-muted-foreground">Declared runtime shape: image {String(resource.runtime.imageDeclared)}, container name {String(resource.runtime.containerNameDeclared)}, command {String(resource.runtime.commandDeclared)}, working directory {String(resource.runtime.workingDirDeclared)}, volumes {resource.runtime.volumeCount}, memory limit {String(resource.runtime.memoryLimitDeclared)}.</p>
              <p className="text-[11px] font-semibold text-muted-foreground">Current runtime condition: {result.runtimeStatus?.state ?? "UNKNOWN"}{result.runtimeStatus?.checkedAt ? ` · checked ${result.runtimeStatus.checkedAt}` : " · not probed"} · health evidence does not establish dependency readiness, reachability, or answerability.</p>
              <p className="break-all border-t border-border/30 pt-2 font-mono text-[10px] text-muted-foreground">{result.evidenceBasis} · {resource.sourcePath} · {resource.fingerprint}{result.runtimeStatus && ` · ${result.runtimeStatus.evidenceBasis}`}</p>
            </article>;
          })}
          {search.data.degradations.map((item, index) => <p key={`${item.code}:${index}`} role="status" className="text-xs text-muted-foreground">Partial catalog evidence · {item.resource || "resource catalog"} · {item.code}: {item.reason}</p>)}
          {search.data.scan.resourcesFailed > 0 && <p role="status" className="text-xs text-muted-foreground">{search.data.scan.resourcesFailed} manifest(s) were unavailable; catalog evidence is incomplete. Runtime status remains unknown.</p>}
        </div>}
      </CardContent>
    </Card>
  );
}
