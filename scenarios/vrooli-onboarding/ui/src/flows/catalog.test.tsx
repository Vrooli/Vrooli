import { Code, ConnectError, createRouterTransport, type Transport } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { App } from "../App";
import { button, cleanup, expectNoA11yViolations, FakeLibrary, fireEvent, screen, title } from "../test-utils";

afterEach(cleanup);

/** The production error carries a safe section name. Even an older server's
 * diagnostic must stay off the page when this is the reported problem. */
function damaged(path: string, methods: string[], part = "tools") {
  window.history.replaceState(null, "", path);
  const library = new FakeLibrary({ apps: 0 });
  const base = createRouterTransport(library.routes);
  const calls: string[] = [];
  let missing = true;
  const transport: Transport = {
    ...base,
    unary: async (method, signal, timeout, headers, message, context) => {
      if (methods.includes(method.name)) {
        calls.push(method.name);
        if (missing) throw new ConnectError("open /private/user/catalog: denied", Code.FailedPrecondition, { "Vrooli-Catalog-Missing": part });
      }
      return base.unary(method, signal, timeout, headers, message, context);
    },
  };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 30_000 } } });
  const view = render(<QueryClientProvider client={client}><App transport={transport} picture={() => Promise.reject(new Error("no picture"))} /></QueryClientProvider>);
  return { ...view, calls, library, repair: () => { missing = false; } };
}

// [REQ:ONB-TIER-NO-STEP-ERROR]
describe("an incomplete catalog", () => {
  it("keeps setup closed and rechecks both first reads in one press after repair", async () => {
    const { container, repair, calls, library } = damaged("/", ["GetOverview", "GetSetup"]);
    await title("Vrooli can’t read the list of tools.");
    expect(screen.getByText(/Repair Vrooli/)).toBeInTheDocument();
    expect(container.textContent).not.toContain("/private");
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(screen.queryByRole("link", { name: "Look around" })).toBeNull();
    expect(library.granted).toEqual([]);
    await expectNoA11yViolations(container);
    repair();
    fireEvent.click(await button("Check again"));
    await title("Put this computer to work.");
    expect(calls.sort()).toEqual(["GetOverview", "GetOverview", "GetSetup", "GetSetup"]);
  });

  it("does not offer Skip on a direct visit to the affected step", async () => {
    const { repair } = damaged("/welcome/look", ["GetSetup"], "apps");
    await title("Vrooli can’t read the app list.");
    expect(screen.queryByRole("link", { name: "Skip" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Choose what moves in" })).toBeNull();
    repair();
    fireEvent.click(await button("Check again"));
    await title("Your computer at a glance.");
  });

  it("retries a missing safeguards list without leaving house rules", async () => {
    const { repair } = damaged("/rules/computer", ["ListHostRequirements"], "safeguards");
    await title("Vrooli can’t read the list of safeguards.");
    expect(screen.queryByRole("switch")).toBeNull();
    repair();
    fireEvent.click(await button("Check again"));
    await title("Changes to this computer.");
    expect(window.location.pathname).toBe("/rules/computer");
  });
});
