import type { DeploymentProfile } from "../api/profiles";
import { request, type Shop } from "./shops";

interface Overview {
  app: string;
  name: string;
  shops: (Partial<Shop> & Pick<Shop, "id" | "state">)[];
}

// Share static destination descriptions across the entire street. Summary
// rows never enter the shop detail cache or supply available mutations.
export async function readPortfolio(
  profiles: DeploymentProfile[],
  catalog: Shop[],
) {
  const results = new Map<string, { name: string; shops: Shop[] }>();
  for (let offset = 0; offset < profiles.length; offset += 50) {
    const group = profiles.slice(offset, offset + 50);
    const ids = new URLSearchParams();
    for (const p of group) ids.append("profile", p.id);
    const rows = await request<Record<string, Overview>>(
      "shops/portfolio?" + ids.toString(),
    );
    for (const p of group) {
      const row = rows[p.id];
      if (row?.app !== p.scenario || !Array.isArray(row.shops))
        throw new Error(
          "The saved deployment changed. Refresh the profile list.",
        );
      const byID = new Map(row.shops.map((s) => [s.id, s]));
      const shops = catalog.map((shop) => {
        const item = byID.get(shop.id);
        if (!item?.state)
          throw new Error(
            "The shop overview is incomplete. Refresh the street.",
          );
        return {
          ...shop,
          ...item,
          parts: item.parts ?? [],
          actions: [],
          profile: p.id,
        };
      });
      results.set(p.id, { name: row.name, shops });
    }
  }
  return results;
}
