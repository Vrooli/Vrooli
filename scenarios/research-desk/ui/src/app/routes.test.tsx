/**
 * Routing smoke: each destination and drill-in renders its page against an
 * empty API (every read answers with an empty message).
 */
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it } from "vitest";

import { selectors } from "../consts/selectors";
import { renderWithProviders, stubWire } from "../test-utils";
import { TestAppRouter } from "./routes";

const ROUTES: [string, string][] = [
  ["/", selectors.pages.now],
  ["/needs-you", selectors.pages.needsYou],
  ["/topics", selectors.pages.topics],
  ["/topics/debt-reduction", selectors.pages.topic],
  ["/commissions", selectors.pages.commissions],
  ["/commissions/programme-four-20261110", selectors.pages.commission],
  ["/launch", selectors.pages.launch],
  ["/launch/standing-teams-w1-20261110", selectors.pages.launchStatus],
  ["/reviews", selectors.pages.reviews],
  ["/reviews/r1", selectors.pages.review],
  ["/files/topics/debt-reduction/MISSION.md", selectors.pages.file],
  ["/desk", selectors.pages.desk],
];

describe("AppRouter", () => {
  afterEach(() => {
    cleanup();
  });

  it.each(ROUTES)("renders %s", (path, testId) => {
    renderWithProviders(<TestAppRouter initialEntries={[path]} />, { withoutRouter: true });
    expect(screen.getByTestId(testId)).toBeInTheDocument();
  });

  it("opens a search evidence report and follows its research-home artifact link", async () => {
    const home = "/home/u/Research Home";
    const paper = "https://arxiv.org/abs/2607.07851v1";
    const state = "Stale at report time";
    const receipt = '{"schema_version":1}';
    const calls = stubWire((path) => {
      if (path.endsWith("/GetOverview")) return { researchHome: home };
      if (path.endsWith("/ListTopics")) {
        return {
          researchHome: home,
          topics: [{
            topic: "math-research",
            workspaceFiles: {
              currentView: { file: { name: "CURRENT.md", path: `${home}/topics/math-research/CURRENT.md` } },
            },
          }],
        };
      }
      if (path.endsWith("/CURRENT.md")) return "[Claim search evidence](runs/search-evidence.md)";
      if (path.endsWith("/search-evidence.md")) {
        return [
          "# Claim search evidence",
          `**${state}**`,
          `[Exact claim source](${paper})`,
          "[Open research-home watch artifact](/home/u/Research%20Home/watch%25receipt.json)",
        ].join("\n\n");
      }
      if (path.endsWith("/watch%25receipt.json")) return receipt;
      return {};
    });
    renderWithProviders(<TestAppRouter initialEntries={["/topics/math-research"]} />, { withoutRouter: true });

    const user = userEvent.setup();
    await user.click(await screen.findByRole("link", { name: "CURRENT.md" }));
    await user.click(await screen.findByRole("link", { name: "Claim search evidence" }));

    expect(await screen.findByText(state)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Exact claim source" })).toHaveAttribute("href", paper);
    await user.click(screen.getByRole("link", { name: "Open research-home watch artifact" }));
    expect(await screen.findByText(receipt)).toBeInTheDocument();
    expect(calls.some(({ path }) => path === "/api/v1/home/watch%25receipt.json")).toBe(true);
  });
});
