import { createScenarioConnectTransport, resolveApiBase } from "@vrooli/api-base";
import { createComputeClients, createDoor, localeFor } from "@vrooli/compute-ui";

import { getCurrentLocale } from "../i18n";
import { renewing } from "./renewing";

/**
 * Everything is asked of this app's own address. Its server passes tasks on to
 * System Monitor and pairing on to Bridge, so the browser never needs to know
 * where those run.
 */
const base = resolveApiBase();

/**
 * The server names offers and places for the reader, so it is told the language
 * and which digits the pages write numbers in.
 */
export const readerLanguage = (): string => {
  const tag = new Intl.Locale(localeFor(getCurrentLocale()));
  const { numberingSystem } = new Intl.NumberFormat(tag.toString()).resolvedOptions();
  return new Intl.Locale(tag, { numberingSystem }).toString();
};

const door = createDoor(base, { everywhere: true });

const transport = renewing(createScenarioConnectTransport({
  baseUrl: base,
  fetch: (input, init) => {
    const headers = new Headers(init?.headers);
    headers.set("Accept-Language", readerLanguage());
    return fetch(input, { ...init, headers });
  },
}), door);

export const clients = createComputeClients({ compute: transport, tasks: transport, pairing: transport, door });
