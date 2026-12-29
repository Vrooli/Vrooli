import { equals } from "@bufbuild/protobuf";
import { type App, ComputerSchema, type ListAppsResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { WrongComputerError } from "./answer";

export class AppListChanged extends Error {
  constructor() { super("The app list changed or was incomplete. Ask for it again."); }
}

/** One snapshot per filter. A page token is a position, not a snapshot lock. */
export class AppPages {
  readonly apps: App[] = [];
  first?: ListAppsResponse;
  private readonly seen = new Set<string>();
  private readonly tokens = new Set<string>();
  private finished = false;

  constructor(private readonly pageSize: number) {}

  add(page: ListAppsResponse): void {
    const first = this.first ?? page;
    if (!first.computer || !page.computer || !equals(ComputerSchema, page.computer, first.computer)) {
      throw new WrongComputerError(first.computer?.id ?? "", page.computer?.id ?? "");
    }
    if (this.finished || !page.revision || first.revision !== page.revision || first.total !== page.total ||
      first.site?.sequence !== page.site?.sequence || page.apps.length > this.pageSize) throw new AppListChanged();
    for (const app of page.apps) {
      if (!app.id || this.seen.has(app.id)) throw new AppListChanged();
      this.seen.add(app.id);
    }
    const next = page.nextPageToken;
    if (next) {
      if (!page.apps.length || this.tokens.has(next) || this.seen.size >= page.total) throw new AppListChanged();
      this.tokens.add(next);
    } else {
      if (this.seen.size !== page.total) throw new AppListChanged();
      this.finished = true;
    }
    this.first = first;
    this.apps.push(...page.apps);
  }
}
