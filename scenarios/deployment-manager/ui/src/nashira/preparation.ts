import type { Part, Shop } from "./shops";

export interface PreparationScope {
  app: string;
  shops: Shop[];
  planned?: string[];
}

// A narrower plan cannot hide work already under way or a live shop.
export function preparation({ shops, planned }: PreparationScope) {
  return shops.filter(
    (shop) =>
      planned === undefined ||
      planned.includes(shop.id) ||
      shop.state !== "none" ||
      !!shop.store_review?.latest ||
      !!shop.mac_app_store?.latest,
  );
}

interface Assignment {
  part: Part;
  shops: Set<string>;
}

// Account papers and seller identity are shared. A listing or Play test
// belongs to one app, even when another app has the same instructions.
export function preparationWork(rows: PreparationScope[]) {
  const jobs = new Map<string, Assignment>();
  for (const row of rows) {
    for (const shop of preparation(row)) {
      for (const part of shop.parts) {
        if (part.who.toLowerCase() !== "you") continue;
        const id = part.office_id;
        const key =
          id === "seller" || id?.startsWith("paper:")
            ? id
            : part.shop_action
              ? JSON.stringify([row.app, "shop", shop.id, part.shop_action])
              : part.question_id
                ? JSON.stringify([row.app, "question", part.question_id])
                : JSON.stringify([row.app, id || part.what]);
        const job = jobs.get(key) ?? { part, shops: new Set<string>() };
        job.shops.add(shop.name);
        jobs.set(key, job);
      }
    }
  }
  const assignments = [...jobs.values()];
  return {
    count: jobs.size,
    minutes: assignments.reduce((sum, job) => sum + job.part.minutes, 0),
    questions: assignments.filter((job) => job.part.question_id),
    papers: assignments.filter((job) =>
      job.part.office_id?.startsWith("paper:"),
    ),
  };
}
