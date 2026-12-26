import { SCENES, createFixture } from "@vrooli/compute-ui/fixtures";

import { getCurrentLocale } from "../i18n";
import { savePreference } from "../lib/preferences";
import type { Start } from "./start";

/**
 * Opens one named state of the app over an invented world, with no server:
 * `/?scene=hour`. Only the development server ever loads this file.
 */
export async function startScene(name: string, options: URLSearchParams): Promise<{ start: Start; ready: () => void }> {
  const pace = options.get("pace");
  const fixture = await createFixture(name, pace === null ? {} : { pace: pace === "still" ? Infinity : Number(pace) });
  savePreference("vrooli.theme", options.get("theme") ?? (fixture.dark ? "dark" : "light"));
  document.documentElement.dataset.scenes = Object.keys(SCENES).join(" ");
  window.history.replaceState(null, "", fixture.path);
  return {
    start: { clients: fixture.clients, clock: fixture.clock, timeZone: fixture.timeZone, panels: fixture.panels },
    ready: () => {
      void fixture.play(getCurrentLocale()).then(() => { document.documentElement.dataset.scene = name; });
    },
  };
}
