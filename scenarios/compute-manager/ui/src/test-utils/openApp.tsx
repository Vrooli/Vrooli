import { createFixture, type Fixture, type Scene } from "@vrooli/compute-ui/fixtures";
import { render } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";

import { TestAppRouter } from "../app/routes";
import { setLocale } from "../i18n";
import type { Locale } from "../i18n/locales";
import { ThemeProvider } from "../theme/ThemeProvider";

/** Things that take seconds for a person take milliseconds here. */
const PACE = 0.01;

interface Options {
  path?: string;
  locale?: Locale;
  /** Changes what the servers answer, before the app opens. */
  adjust?: (fixture: Fixture) => void;
}

/** Opens the whole app on one state of the invented world, with real words. */
export async function openApp(scene: string | Scene = "home", { path, locale = "en", adjust }: Options = {}): Promise<Fixture & { user: UserEvent }> {
  await setLocale(locale);
  const fixture = await createFixture(scene, { pace: PACE });
  adjust?.(fixture);
  const start = { clients: fixture.clients, clock: fixture.clock, timeZone: fixture.timeZone, panels: fixture.panels };
  render(<ThemeProvider><TestAppRouter start={start} path={path ?? fixture.path} /></ThemeProvider>);
  return { ...fixture, user: userEvent.setup() };
}
