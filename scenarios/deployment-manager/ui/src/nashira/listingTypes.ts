export type Shape = "wide" | "tall";
export interface Picture {
  id: string;
  shape: Shape;
  image: string;
  version: string;
  hidden: boolean;
  captions: Record<string, string>;
}
export interface Words {
  short: string;
  description: string;
  keywords: string;
}
export interface Price {
  monthly_cents: number;
  trial_days: number;
  audience: string;
  tax: boolean;
}
export interface Draft extends Words {
  app: string;
  revision: number;
  brand: string;
  name: string;
  category: string;
  look: string;
  price: Price;
  translations: Record<string, Words>;
  pictures: Picture[];
  overrides: Record<string, string>;
  facts: Record<string, { source: string; value: string }>;
  help: string;
  terms: string;
  privacy: string;
  leaving: string;
}
export interface CaptureSummary {
  version: string;
  digest: string;
  changed: number;
}
export interface Artwork {
  desktop?: "web" | "dedicated" | "invalid";
  desktop_icon?: string;
  icon?: string;
  colors?: [string, string, string];
}
export interface ContactReview {
  contacts?:
    | {
        shop: string;
        platform: string;
        version: string;
        digest: string;
        checked: string;
        destinations_incomplete?: boolean;
        app_hosts?: string[] | null;
        other_hosts?: string[] | null;
      }[]
    | null;
  contacts_error?: boolean;
}

export type EditListing = (patch: Partial<Draft>) => void;
