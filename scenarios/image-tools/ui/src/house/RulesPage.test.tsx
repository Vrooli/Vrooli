import { page } from "../test-utils/house";
import { screen, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { RulesPage } from "./RulesPage";

afterEach(() => vi.unstubAllGlobals());

it("runs an app example with the server's choices and never writes a real setting", async () => {
  const methods: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit) => {
      methods.push(init.method ?? "GET");
      if (url.endsWith("/settings"))
        return Promise.resolve(
          Response.json({
            sell: false,
            monthly_usd: 0,
            away: "ask",
            adult: false,
            apps: { store: { sell: true, host: false, public: false, adult: false } },
          }),
        );
      const reason = {
        id: "model-sale",
        why: "This model rules out selling.",
        then: "refuse",
        ways: [],
        floor: false,
      };
      if (url.endsWith("/rules"))
        return Promise.resolve(
          Response.json({
            facts: { "use.sell": ["yes", "no"], "model.sell": ["no", "yes", "ask"] },
            rules: [reason],
          }),
        );
      if (typeof init.body !== "string") throw new Error("No example");
      const { facts } = JSON.parse(init.body);
      expect(facts["use.sell"]).toBe("yes");
      return Promise.resolve(
        Response.json(
          facts["model.sell"] === "no"
            ? { verdict: "refuse", because: [reason] }
            : { verdict: "allow", because: null, must: null },
        ),
      );
    }),
  );
  const { user } = page(<RulesPage />, "/rules?app=store");
  expect(await screen.findByText(/^It goes ahead$/)).toBeInTheDocument();
  const field = screen.getByRole("group", { name: "The model’s maker allows selling" });
  await user.click(within(field).getByRole("button", { name: "No" }));
  expect(await screen.findByText(/^It is not made$/)).toBeInTheDocument();
  expect(within(screen.getByRole("status")).getByText(/^This model rules out selling\.$/)).toBeInTheDocument();
  expect(methods).not.toContain("PUT");
});

it("can retry the rule catalog and a decision separately without losing the owner defaults", async () => {
  const tests: Record<string, string>[] = [];
  const reasons = [
    { id: "ask", why: "Check with the owner.", then: "ask", when: { place: ["online"] } },
    { id: "private", why: "Use private storage.", then: "allow", when: {} },
    { id: "floor", why: "Non-optional.", then: "refuse", floor: true, when: {} },
  ];
  let offline = true;
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit) => {
      if (url.endsWith("/settings")) return Response.json({ adult: true, sell: true, apps: {}, monthly_usd: 12, away: "ask" });
      if (url.endsWith("/rules")) {
        if (offline) {
          offline = false;
          return new Response("Unavailable", { status: 503 });
        }
        return Response.json({
          facts: { place: ["here", "online"], "set.away": ["ask", "no"], "new.setting": ["draft", "final"] },
          rules: reasons,
        });
      }
      if (typeof init.body !== "string") throw new Error("Missing facts");
      tests.push((JSON.parse(init.body) as { facts: Record<string, string> }).facts);
      if (tests.length === 1) return new Response("Try later", { status: 503 });
      return Response.json({ verdict: "ask", must: ["private", "terms"], because: [reasons[0]] });
    }),
  );
  const { click, user } = page(<RulesPage />, "/rules", { expert: true });
  await click(/^Try again$/);
  await screen.findByText(/Try later/);
  await click(/^Try again$/);
  await screen.findByText(/It asks you first/);
  expect(screen.getByRole("status")).toHaveTextContent(/It goes to Private/);
  expect(screen.getByRole("status")).toHaveTextContent(/private · terms/);
  expect(screen.getByText(/Cannot be turned off/)).toBeInTheDocument();
  expect(screen.getByText(/Goes ahead with conditions/)).toBeInTheDocument();
  await user.click(screen.getByText(/More facts/));
  await click(/^draft$/);
  expect(tests.at(-1)).toMatchObject({ "set.adult": "on", "use.sell": "yes", "new.setting": "draft" });
  await click(/^Reset example$/);
  expect(tests.at(-1)).not.toHaveProperty("new.setting");
  expect(tests.at(-1)).toEqual(tests[0]);
});
