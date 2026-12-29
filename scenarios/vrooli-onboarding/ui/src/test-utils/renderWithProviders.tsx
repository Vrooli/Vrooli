import { createRouterTransport, type Transport } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { onTestFinished } from "vitest";
import * as house from "@vrooli/house-world";
import * as houseReact from "@vrooli/house-world/react";
import { ComputersService } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { App } from "../App";
import { FakeLibrary, type FakeOptions, librariesThere } from "./fakeLibrary";

/** One door, as the real API: the computer that is named answers, and this one knows about them all. */
function oneDoor(here: FakeLibrary, there: Record<string, FakeLibrary>): Transport {
  const home = createRouterTransport(here.routes);
  const others = new Map(Object.entries(there).map(([id, library]) => [id, createRouterTransport(library.routes)]));
  const answering = (service: string, input: object): Transport => {
    const target = "target" in input && typeof input.target === "string" ? input.target : "";
    return (service === ComputersService.typeName ? undefined : others.get(target)) ?? home;
  };
  return {
    unary: (method, signal, timeout, header, input, values) => answering(method.parent.typeName, input).unary(method, signal, timeout, header, input, values),
    stream: (method, signal, timeout, header, input, values) => home.stream(method, signal, timeout, header, input, values),
  };
}

/** The whole UI at one address, against a library in memory, with one more for each other computer. */
export function renderAt(address: string, options: FakeOptions | FakeLibrary = {}, picture = true) {
  const library = options instanceof FakeLibrary ? options : new FakeLibrary(options);
  const there = librariesThere(library);
  window.history.replaceState(null, "", address);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 30_000 } } });
  // Keep the usual cache through navigation, then release its timers and the
  // libraries for all simulated computers before rendering the next case.
  onTestFinished(() => client.clear());
  const load = picture ? () => Promise.resolve({ ...house, ...houseReact }) : () => Promise.reject(new Error("no picture on this computer"));
  const view = render(<QueryClientProvider client={client}><App transport={oneDoor(library, there)} picture={load} /></QueryClientProvider>);
  return { ...view, client, library, there, user: userEvent.setup() };
}
