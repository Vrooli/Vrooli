import { ReviewDecision } from "./ReviewDecision";
import { screen, cleanup } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { it, expect, afterEach } from "vitest";
import { ChromeInstall } from "./ShopInstallation";

afterEach(cleanup);
const item = "abcdefghijklmnop".repeat(2);
const shop = {
  id: "chrome",
  state: "listed",
  chrome_item: item,
  version: "2.1.0",
};
it("gives the operator a public listing and the exact values to compare", () => {
  renderWithProviders(<ChromeInstall shop={shop} />);
  expect(screen.getByRole("link").getAttribute("href")).toBe(
    "https://chromewebstore.google.com/detail/" + item,
  );
  screen.getByText(item);
  screen.getByText(shop.version);
  screen.getByText(/Installation stays unverified/);
});
it.each([
  { state: "in_review" },
  { id: "ios" },
  { chrome_item: item + "/other" },
  { chrome_item: undefined },
])("withholds the link for %o", (change) => {
  renderWithProviders(<ChromeInstall shop={{ ...shop, ...change }} />);
  expect(screen.queryByRole("link")).toBeNull();
});

const upload = {
  ...shop,
  review_time: "Allow time",
  state: "ready_to_send",
  actions: ["submit"],
  approval_id: "checked",
  profile: "release",
  digest: "abc",
  parts: [],
};
it.each([
  { approval_id: "" },
  { digest: "" },
  { profile: "" },
  {
    parts: [
      {
        what: "Missing",
        who: "you",
        minutes: 1,
        waits_for: "",
        proof: "Account",
      },
    ],
  },
])("holds back incomplete submissions for %o", (change) => {
  renderWithProviders(
    <ReviewDecision
      shop={{ ...upload, ...change }}
      name="Sample"
      busy={false}
      confirm={() => {}}
    />,
  );
  expect(
    screen.getByRole("button", { name: "Hold to send for review" }),
  ).toBeDisabled();
  expect(screen.queryByRole("button", { name: "Hold to open" })).toBeNull();
});
it("does not turn a validated ZIP into a staged approval", () => {
  renderWithProviders(
    <ReviewDecision
      shop={{ ...upload, state: "ready", actions: ["put", "observe"] }}
      name="Sample"
      busy={false}
      confirm={() => {}}
    />,
  );
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.queryByText("Approved by Google")).toBeNull();
});
