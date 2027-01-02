import { useEffect, useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { listProfiles } from "./api/profiles";

import { readPortfolio } from "./nashira/portfolio";
import { readShops } from "./nashira/shops";
import { destination } from "./nashira/destinations";

export function useWorkspaceData({
  page,
  selected,
  shopId,
  profileId,
}: {
  page: string;
  selected: string;
  shopId: string;
  profileId: string | null;
}) {
  const profiles = useQuery({
    queryKey: ["profiles"],
    queryFn: listProfiles,
    retry: false,
  });
  const needShops = page === "street" || page === "versions";
  const catalog = useQuery({
    queryKey: ["shops", ""],
    queryFn: () => readShops(""),
    staleTime: 60_000,
    retry: false,
  });
  const all = profiles.data ?? [];

  const apps = Array.from(new Set(all.map((p) => p.scenario)), (scenario) => {
    const choices = all.filter((p) => p.scenario === scenario);
    return (
      choices.find((p) => p.id === profileId) ??
      choices.find((p) => destination(p) === "desktop") ??
      choices[0]
    );
  }).filter((p) => p !== undefined);
  const visible = all.filter((p) => !selected || p.scenario === selected);
  const overview =
    page === "street" && visible.length > 1 && (!shopId || !selected);
  const portfolio = useQuery({
    queryKey: [
      "shops",
      "portfolio",
      visible.map((p) => [p.id, p.scenario, p.version]),
    ],
    enabled: overview && !!catalog.data,
    retry: false,
    queryFn: () => readPortfolio(visible, catalog.data?.shops ?? []),
  });
  const summary = overview ? portfolio.data : undefined;
  const shops = useQueries({
    queries: (overview ? [] : apps).map((p) => ({
      queryKey: ["shops", p.scenario, p.id],
      queryFn: () => readShops(p.scenario, p.id),
      staleTime: 15000,
      enabled: needShops && (!selected || selected === p.scenario),
    })),
  });
  const names = new Map(catalog.data?.apps?.map((a) => [a.id, a.name]));
  const rows = apps.map((profile, i) => ({
    app: profile.scenario,
    name:
      summary?.get(profile.id)?.name ||
      shops[i]?.data?.listing?.name ||
      names.get(profile.scenario) ||
      profile.name,
    shops: summary?.get(profile.id)?.shops ?? shops[i]?.data?.shops ?? [],
    planned: Array.isArray(profile.settings?.opening_shops)
      ? profile.settings.opening_shops.filter(
          (id): id is string => typeof id === "string",
        )
      : undefined,
  }));
  const profile =
    apps.find((p) => p.scenario === selected) ??
    (!selected && apps.length === 1 ? apps[0] : undefined);
  const row = rows.find((r) => r.app === profile?.scenario);
  const shop = row?.shops.find((s) => s.id === shopId);
  const inScope = shops.filter(
    (_, i) => needShops && (!selected || apps[i]?.scenario === selected),
  );
  const error =
    profiles.error ||
    (page !== "listing" && catalog.error) ||
    (overview && portfolio.error) ||
    inScope.find((q) => q.error)?.error;
  const retry = () => {
    if (profiles.error || portfolio.error) void profiles.refetch();
    if (overview && portfolio.error) void portfolio.refetch();
    if (catalog.error) void catalog.refetch();
    for (const q of inScope) if (q.error) void q.refetch();
  };
  const loading =
    !profiles.data ||
    (overview && portfolio.isPending) ||
    inScope.some((q) => q.isPending) ||
    (page !== "listing" && !catalog.data);
  return {
    all,
    profiles,
    catalog,
    apps,
    rows,
    profile,
    row,
    shop,
    summary,
    visible,
    error,
    loading,
    retry,
  };
}

export function usePhone() {
  const [phone, setPhone] = useState(() => window.innerWidth < 700);
  useEffect(() => {
    const update = () => setPhone(window.innerWidth < 700);
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, []);
  return phone;
}
