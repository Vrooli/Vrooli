import { openedPage } from "../test-utils/openedPage";
import { forgetKept } from "../hooks/useKept";
import { isBrowserHere, isWebAddress } from "../lib/support";
import { SIGN_IN_PAGE } from "../test-utils/fakeSupport";
import { button, cleanup, expectNoA11yViolations, fireEvent, link, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("signing in to the website", () => {
  it("opens the page itself when the browser is on this computer", async () => {
    const opened = openedPage();
    const { user, library, container } = renderAt("/account");
    expect(await title("Sign in to vrooli.com.")).toBeInTheDocument();
    expect(screen.getByText("Only for what you paid for. Vrooli works without it.")).toBeInTheDocument();
    await user.click(await button("Sign in"));
    await title("Sign in over there.");
    expect(library.support.started).toEqual([{ browserHere: true }]);
    expect(opened.location.replace).toHaveBeenCalledWith(SIGN_IN_PAGE);
    expect(opened.opener).toBeNull();
    // The address is there too, for when no window opened.
    expect(await link("site.example/sign-in/made-up")).toHaveAttribute("href", SIGN_IN_PAGE);
    expect(await button("Copy the address")).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it("shows a code to type on any device", async () => {
    const opened = openedPage();
    const { user } = renderAt("/account", { code: true });
    await user.click(await button("Sign in"));
    await title("Type this code.");
    expect(screen.getByText("KITE-4821")).toBeInTheDocument();
    expect(await link("site.example/sign-in/made-up")).toBeInTheDocument();
    expect(opened.close).toHaveBeenCalled();
    await user.click(await button("Not now"));
    await title("Sign in to vrooli.com.");
  });

  it("goes on by itself once a person has signed in, and lets them out again", async () => {
    openedPage();
    const { user, library } = renderAt("/account", { signIn: "yes" });
    await user.click(await button("Sign in"));
    await title("You are signed in.");
    expect(await screen.findByText("dana@example.com")).toBeInTheDocument();
    await user.click(await button("Sign out"));
    await title("Sign in to vrooli.com.");
    expect(library.support.signedIn).toBe(false);
  });

  it.each([["no", "The answer was no."], ["late", "That took too long."]] as const)("says when it did not work: %s", async (signIn, said) => {
    openedPage();
    const { user } = renderAt("/account", { signIn });
    await user.click(await button("Sign in"));
    await title(said);
    await user.click(await button("Try again"));
    await title("Sign in to vrooli.com.");
  });

  it("gives another app its person back", async () => {
    renderAt("/account?back=%2Fapps%2Fprompts", { signedIn: true });
    expect(await link("Back")).toHaveAttribute("href", "/apps/prompts");
  });

  it("says when the website does not answer", async () => {
    renderAt("/account", { signedIn: true, accountTrouble: "vrooli.com does not answer" });
    expect(await screen.findByText(/^vrooli.com does not answer\.$/i)).toBeInTheDocument();
  });

  it("is always about this computer", async () => {
    renderAt("/account?target=mini", { others: [{ id: "mini", name: "Mac mini" }] });
    await title("Sign in to vrooli.com.");
  });

  it("trusts the browser to be here only on this computer's own address", () => {
    expect(["localhost", "127.0.0.1", "[::1]"].every(isBrowserHere)).toBe(true);
    expect(["cepheus.example.com", "192.168.1.7", "localhost.example.com"].some(isBrowserHere)).toBe(false);
    expect(isWebAddress("javascript:alert(1)")).toBe(false);
  });
});

describe("supporting Vrooli", () => {
  it.each([true, false])("can recover an existing payment without opening checkout, prices available %s", async (amounts) => {
    const { user } = renderAt("/support", { signedIn: true, paid: true, amounts });
    await user.click(await button("Look again"));
    await title("You support Vrooli.");
    expect(document.body.textContent).not.toContain("$");
  });

  it("can confirm a refund without waiting for the daily check", async () => {
    const { library, user } = renderAt("/support", { supporter: "support" });
    await title("You support Vrooli.");
    library.support.supporter = "";
    await user.click(await button("Look again"));
    await title("Vrooli is free.");
  });

  it("checks the signed-in email for a missing payment before opening checkout", async () => {
    const { user } = renderAt("/support", { signedIn: true, amounts: true });
    await user.click(await button("Look again"));
    expect(await screen.findByText("dana@example.com")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /Support with/ })).toBeNull();
    await user.click(await button("Choose again"));
    expect(await link("Support with $12")).toBeInTheDocument();
    expect(screen.queryByText("dana@example.com")).toBeNull();
  });

  it("never asks while there is nothing to pay for", async () => {
    const { user } = renderAt("/world");
    await user.click(await button(/Castle/));
    await button("Stay the night, free");
    expect(screen.queryByRole("link", { name: "Support Vrooli" })).toBeNull();
    cleanup();
    renderAt("/support");
    await title("Vrooli is free.");
    expect(await link("Sign in")).toHaveAttribute("href", "/account");
    expect(document.body.textContent).not.toContain("$");
  });

  it("asks once, on the website, and opens every world when the payment arrived", async () => {
    const { user, library, container } = renderAt("/world", { amounts: true, signedIn: true, paid: true });
    await user.click(await button(/Castle/));
    await user.click(await link("Support Vrooli"));
    await title("Help us keep building.");
    expect(screen.getByText("All 8 houses and 8 places")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(screen.getByRole("radio", { name: "$25" }));
    const pay = await link("Support with $25");
    expect(pay).toHaveAttribute("href", "https://site.example/pay/2");
    fireEvent.click(pay);
    await user.click(await button("Look again"));
    await title("Thank you.");
    // The look they came with stays.
    await waitFor(() => { expect(library.world.house).toBe("castle"); });
    await user.click(await link("Try the others"));
    expect(await screen.findByText("You support Vrooli. All of it is open.")).toBeInTheDocument();
    await user.click(await button("Rocket"));
    await waitFor(() => { expect(library.world.house).toBe("rocket"); });
  });

  it("looks by itself when a person comes back from paying", async () => {
    renderAt("/support", { amounts: true, signedIn: true, paid: true });
    fireEvent.click(await link("Support with $12"));
    await button("Look again");
    fireEvent(document, new Event("visibilitychange"));
    await title("Thank you.");
  });

  it("asks somebody who paid to sign in, because only then it is known", async () => {
    openedPage();
    const { user } = renderAt("/support", { amounts: true, paid: true, signIn: "yes" });
    fireEvent.click(await link("Support with $12"));
    expect(await screen.findByText(/Sign in with the email you paid with/)).toBeInTheDocument();
    await user.click(await link("Sign in"));
    await user.click(await button("Sign in"));
    await title("You support Vrooli.");
  });

  it("says when no payment has arrived, for whom it looked, and lets them take the other email", async () => {
    const { user, library, container } = renderAt("/support", { amounts: true, signedIn: true });
    fireEvent.click(await link("Support with $12"));
    await button("Look again");
    expect(screen.queryByText("dana@example.com")).toBeNull();
    await user.click(await button("Look again"));
    expect(await screen.findByText(/No payment has arrived yet/)).toBeInTheDocument();
    expect(await screen.findByText("dana@example.com")).toBeInTheDocument();
    expect(screen.getByText("Paid with another email? Sign out, and sign in with that one.")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(await button("Sign out"));
    expect(await screen.findByText(/Sign in with the email you paid with/)).toBeInTheDocument();
    expect(await link("Sign in")).toBeInTheDocument();
    expect(library.support.signedIn).toBe(false);
  });

  it("does not thank anybody who has not paid", async () => {
    renderAt("/support/thanks", { amounts: true, signedIn: true });
    await title("No payment yet.");
  });

  it("knows a plan that includes it", async () => {
    renderAt("/support", { amounts: true, supporter: "plan" });
    await title("You support Vrooli.");
    expect(screen.getByText("Your plan includes it. All of it is open.")).toBeInTheDocument();
  });
});

describe("the morning after", () => {
  const night = { house: "castle", place: "clouds", light: 1 };

  it("says once that the house is as it was, and asks for nothing without a price", async () => {
    const { user, library } = renderAt("/", { night });
    expect(await screen.findByText("The castle went home. Yours is just as you left it.")).toBeInTheDocument();
    await waitFor(() => { expect(library.wentHome).toBeUndefined(); });
    expect(screen.queryByText("Keep it for good")).toBeNull();
    await user.click(await button("That was nice"));
    await title("All quiet.");
    expect(library.world.house).toBe("town");
  });

  it("does not say it again on the next visit", async () => {
    const { user } = renderAt("/", { night });
    await button("That was nice");
    await user.click(await link("Rules"));
    await title("House rules.");
    await user.click(await link("Home"));
    await title("All quiet.");
  });

  it("keeps the look for somebody who supports Vrooli, and leads others there", async () => {
    const { user, library } = renderAt("/", { night, supporter: "support" });
    await user.click(await button("Keep it for good"));
    await waitFor(() => { expect(library.world.house).toBe("castle"); });
    cleanup();
    renderAt("/", { night, amounts: true });
    expect(await link("Keep it for good")).toHaveAttribute("href", "/support");
  });

  it("waits while something needs a person", async () => {
    const { library } = renderAt("/", { night, trouble: true });
    await link(/^Records stopped/);
    expect(library.wentHome).toBeDefined();
  });
});

describe("the balloon", () => {
  it("stops inviting as soon as another app confirms support", async () => {
    const { client, library } = renderAt("/", { balloon: true });
    await button(/^A balloon is passing/);
    await waitFor(() => { expect(library.support.invitations).toHaveLength(1); });
    library.support.supporter = "support";
    await client.invalidateQueries({ queryKey: ["support"] });
    await waitFor(() => { expect(screen.queryByRole("button", { name: /^A balloon/ })).toBeNull(); });
  });

  it("takes the house somewhere for one night, and then is gone", async () => {
    const { user, library } = renderAt("/", { balloon: true });
    const row = await button(/^A balloon is passing/);
    await waitFor(() => { expect(library.support.invitations).toEqual([{ seen: true, neverAgain: false }]); });
    await user.click(row);
    await waitFor(() => { expect(library.trying).toBeDefined(); });
    expect(library.world.house).toBe("town");
    expect(await link(/goes home in the morning/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^A balloon/ })).toBeNull();
  });

  it("never comes again when a person says so", async () => {
    const { user, library } = renderAt("/", { balloon: true });
    await user.click(await button("Not again"));
    await waitFor(() => { expect(library.support.invitations.at(-1)).toEqual({ seen: false, neverAgain: true }); });
    expect(screen.queryByRole("button", { name: /^A balloon/ })).toBeNull();
  });

  it("does not pass for somebody who may only look", async () => {
    renderAt("/", { balloon: true, lookOnly: true });
    await screen.findByText(/^You may only look here/);
    expect(await screen.findByText("All quiet.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /balloon/i })).toBeNull();
  });

  it("does not pass while something needs a person", async () => {
    const { library } = renderAt("/", { balloon: true, trouble: true });
    await link(/^Records stopped/);
    expect(screen.queryByRole("button", { name: /^A balloon/ })).toBeNull();
    expect(library.support.invitations).toEqual([]);
  });
});
