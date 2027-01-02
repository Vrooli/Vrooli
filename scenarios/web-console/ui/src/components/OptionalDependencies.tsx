import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useActionMutation, useActionQuery } from "../lib/actionQueries";
import { strings } from "../consts/strings";

const P = strings.integrationsPanel.optionalDependencies;

interface OptionalComponent {
  entry: { id: string; owner: string; version: string; size: number; standalone_url?: string; provides: { id: string }[] };
}
interface ComponentStatus {
  catalog_error?: string;
  available: OptionalComponent[];
  installed: { signed: OptionalComponent; state: string; reason?: string }[];
}

function humanize(slug: string): string {
  const words = slug.replace(/[-_.]+/g, " ").trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export default function OptionalDependencies({ open }: { open: boolean }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const bridge = window.desktop?.components;
  const getBridge = () => {
    if (!bridge) throw new Error("Desktop component bridge is unavailable");
    return bridge;
  };
  const [outcome, setOutcome] = useState<string>();
  const [removing, setRemoving] = useState<string>();
  const catalog = useActionQuery({ queryKey: ["desktop-components"], queryFn: async () => await getBridge().list() as ComponentStatus, enabled: open && Boolean(bridge), retry: false, meta: { operation: "integrations.desktop_components.list" } });
  const refresh = () => { void queryClient.invalidateQueries({ queryKey: ["desktop-components"] }); };
  const install = useActionMutation({
    mutationFn: (id: string) => getBridge().install(id),
    onSuccess: () => { setOutcome("Ready for the next time you open the app."); refresh(); },
    onError: () => { setOutcome("The dependency could not be added or updated. Your current installation is unchanged."); },
    meta: { operation: "integrations.desktop_component.install" },
  });
  const remove = useActionMutation({
    mutationFn: ({ id, keepData }: { id: string; keepData: boolean }) => getBridge().remove(id, keepData),
    onSuccess: (_, { keepData }) => { setRemoving(undefined); setOutcome(keepData ? "Dependency removed. Its saved data was kept." : "Dependency and its saved data removed."); refresh(); },
    onError: () => { setOutcome("The dependency could not be removed. Please try again."); },
    meta: { operation: "integrations.desktop_component.remove" },
  });
  const catalogError = catalog.data?.catalog_error;
  if (!bridge) return <section aria-label={t(P.title)} className="mt-4 rounded-xl border border-wc-border p-4">
    <h3 className="m-0 text-base font-semibold">{t(P.title)}</h3>
    <p role="status" className="mt-1 text-sm text-wc-text-muted">{t(P.desktopOnly)}</p>
  </section>;
  if (!catalog.isError && !catalogError && catalog.data && !catalog.data.available.length && !catalog.data.installed.length) return <section aria-label={t(P.title)} className="mt-4 rounded-xl border border-wc-border p-4">
    <h3 className="m-0 text-base font-semibold">{t(P.title)}</h3>
    <p role="status" className="mt-1 text-sm text-wc-text-muted">{t(P.empty)}</p>
  </section>;
  const entries = [...(catalog.data?.available ?? [])];
  for (const row of catalog.data?.installed ?? []) if (!entries.some(item => item.entry.id === row.signed.entry.id)) entries.push(row.signed);
  return <section aria-label={t(P.title)} className="mt-4 rounded-xl border border-wc-border p-4">
    <h3 className="m-0 text-base font-semibold">{t(P.title)}</h3>
    <p className="mt-1 text-sm text-wc-text-muted">{t(P.description)}</p>
    {(catalog.isError || catalogError) && <div role="alert" className="grid justify-items-start gap-2"><p className="m-0">{catalogError ?? t(P.unavailable)}</p><Button type="button" size="sm" variant="secondary" disabled={catalog.isFetching} onClick={refresh}>{catalog.isFetching ? t(P.retrying) : t(P.retry)}</Button></div>}
    {entries.filter(component => component.entry.owner !== "tunnel-manager").map((component) => {
      const installed = catalog.data?.installed.find((row) => row.signed.entry.id === component.entry.id);
      const available = catalog.data?.available.some(row => row.entry.id === component.entry.id);
      const update = installed && installed.signed.entry.version !== component.entry.version;
      const busy = install.isPending || remove.isPending;
      return <div key={component.entry.id} data-testid={`optional-component-${component.entry.id}`} className="flex flex-wrap items-center justify-between gap-3 border-t border-wc-border py-3">
        <div><strong>{humanize(component.entry.owner)}</strong><p className="m-0 text-sm text-wc-text-muted">Version {installed?.signed.entry.version ?? component.entry.version} · {(component.entry.size / 1048576).toFixed(1)} MB</p><p className="m-0 text-sm">{component.entry.provides.map((feature) => humanize(feature.id)).join(", ")}</p>{installed?.reason && <p className="m-0 text-sm">{installed.reason}</p>}</div>
        <div className="flex flex-wrap items-center gap-2">
          {installed ? <><span role="status" className="text-sm">{installed.state === "pending_next_start" ? "Added · starts next time" : humanize(installed.state)}</span>
            {available && (update || installed.state === "needs_update") && <Button type="button" size="sm" disabled={busy} onClick={() => { install.mutate(component.entry.id); }}>{install.isPending ? "Updating…" : `Update to ${component.entry.version}`}</Button>}
            <Button type="button" size="sm" disabled={busy} onClick={() => { setRemoving(component.entry.id); }}>Remove</Button>
          </> : <Button type="button" size="sm" disabled={busy} onClick={() => { install.mutate(component.entry.id); }}>{install.isPending ? "Adding…" : "Add to this app"}</Button>}
          {component.entry.standalone_url && <a className="text-sm underline underline-offset-4" href={component.entry.standalone_url} target="_blank" rel="noopener noreferrer">Get the full app</a>}
        </div>
        {removing === component.entry.id && <div role="group" aria-label="Remove dependency" className="w-full rounded-lg border border-wc-border p-3">
          <p className="mt-0 text-sm">Remove {humanize(component.entry.owner)} from this app? Choose what happens to its saved data.</p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" disabled={busy} onClick={() => { remove.mutate({ id: component.entry.id, keepData: true }); }}>Remove and keep data</Button>
            <Button size="sm" disabled={busy} onClick={() => { remove.mutate({ id: component.entry.id, keepData: false }); }}>Remove and delete data</Button>
            <Button size="sm" disabled={busy} onClick={() => { setRemoving(undefined); }}>Cancel</Button>
          </div>
        </div>}
      </div>;
    })}
    {outcome && <p role="status" className="text-sm">{outcome}</p>}
  </section>;
}
