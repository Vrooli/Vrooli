export interface Findings {
  /** What this browser says about itself at that address. */
  missing: { secure: boolean; randomUUID: string; subtle: string; clipboard: string; serviceWorker: boolean };
  problems: string[];
  /** Every kind of control that was pressed: "dialog > name". */
  pressed: string[];
  /** What a person could paste after each copy button. */
  copied: Record<string, string>;
}
export const browserFile: () => string | undefined;
export function pressEverything(options: { port: number; size: 'wide' | 'phone'; pages: string[]; pictures: string }): Promise<Findings>;
