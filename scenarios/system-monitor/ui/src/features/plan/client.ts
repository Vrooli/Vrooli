import { QueryClient } from '@tanstack/react-query';
import { createScenarioConnectTransport, resolveApiBase } from '@vrooli/api-base';
import { createComputeClients, createDoor, localeFor, type ComputeClients } from '@vrooli/compute-ui';
import { authorizedFetch } from '../../shared/api/apiFetch';
import { announced } from '../../shared/signIn/gate';
import { chosenStart } from './start';

/**
 * Everything is asked of this app's own address. Its server answers for tasks
 * and passes computers, rentals and pairing on, so the browser never needs to
 * know where those run.
 */
const address = resolveApiBase();

/** The page's words are English, so its dates, figures and names are too, in the person's own regional form. */
export const pageLocale = (): string => localeFor('en');

const transport = createScenarioConnectTransport({
  baseUrl: address,
  fetch: (input, init) => {
    const headers = new Headers(init?.headers);
    // The server names offers for the reader. A browser set to another language would mix two on this page.
    headers.set('Accept-Language', pageLocale());
    return authorizedFetch(input, { ...init, headers });
  },
});

const clients = createComputeClients({ compute: transport, tasks: transport, pairing: transport, door: announced(createDoor(address)) });

/** The services the page talks to: the real ones, unless it was given others to begin with. */
export const currentClients = (): ComputeClients => chosenStart()?.clients ?? clients;

/** Kept between visits, so the page opens on what it last showed. */
export const queryClient = new QueryClient({ defaultOptions: { queries: { retry: 1, staleTime: 5_000 } } });
