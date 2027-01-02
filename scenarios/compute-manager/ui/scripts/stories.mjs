#!/usr/bin/env node
/**
 * Walks whole stories over the invented world as a person would: only by what
 * is on the screen, from the first press to what it leads to.
 *
 *   node scripts/stories.mjs [names...] [--size wide|phone] [--base address]
 */
import { openBrowser, openScene, option, serve } from "./browser.mjs";
import { Person, tally } from "./person.mjs";

const names = process.argv.slice(2).filter((arg, index, all) => !arg.startsWith("--") && !all[index - 1]?.startsWith("--"));
const sizes = option("size")?.split(",") ?? ["wide", "phone"];
const offers = (p) => p.page.getByTestId("more-offers");

const STORIES = {
  "a task that waits": ["home", async (p) => {
    await p.see("a task is waiting", ["Juno's task needs a bigger computer"]);
    await p.tap("Find it a computer");
    await p.see("where it can run", ["Rent Graphics 24", "Graphics box", "Measured last time"], { where: p.front });
    await p.front.locator("details summary").first().click();
    await p.see("why not elsewhere, in plain words", ["Has no graphics card"], { where: p.front });
    await p.tap("Rent Graphics 24");
    await p.see("one price for the whole job", ["at most"], { where: p.front });
    await p.tap(/^Rent for/);
    await p.see("nothing is left waiting, and the computer is there", ["7 computers", "Graphics 24"], { never: ["needs a bigger computer"] });
    await p.open("Graphics 24");
    await p.see("it ends by itself", ["Train the voice model", "At most"]);
  }],

  "a saving, and back": ["costs", async (p) => {
    const savings = p.page.getByTestId("costs-savings");
    await p.tap(/^Move it at 3/, { where: savings });
    await p.see("the proof comes first", ["3 of 8 cores"], { where: savings });
    await p.tap(/^Move it at 3/, { where: savings });
    await p.see("it is planned, not done", ["gets smaller at 3:00"], { where: savings });
    await p.tap("Don't", { where: savings });
    await p.see("it can be taken back", ["Move Test runner to a smaller computer"], { where: savings });
  }],

  "the limit holds": ["accounts", async (p) => {
    await p.slide("Monthly limit", 130);
    await p.see("over the limit is said plainly", ["over"], { where: p.page.getByTestId("accounts-limit") });
    await p.goTo("Get more");
    await p.tap(/^Graphics 16/, { where: offers(p) });
    await p.see("renting is stopped", ["$130 monthly limit"], { where: offers(p), never: ["Rent it"] });
    await p.open("Graphics box");
    await p.tap("15 minutes more");
    await p.see("keeping one longer is stopped", ["$130 monthly limit"]);
    const pay = p.control(/^Pay .* more/);
    p.ok("and can't be pressed", await pay.count() === 0 || await pay.isDisabled());
  }],

  "an agent asks": ["scene-an-agent-asks-to-spend", async (p) => {
    const asks = p.page.getByTestId("home-attention");
    await p.see("the agent and the price", ["Juno wants to spend $"], { where: asks });
    const price = /wants to spend (\$[\d.]+)/.exec(await p.words(asks))?.[1] ?? "no price";
    await p.tap("Look", { where: asks });
    await p.see("the same price is asked for approval", [`Approve ${price}`, "left this week"], { where: p.front });
    await p.tap("Say no");
    await p.see("a no is a no", ["Your computers"], { never: ["wants to spend"] });
  }],

  "yes to an agent": ["scene-an-agent-asks-to-spend", async (p) => {
    await p.tap("Look", { where: p.page.getByTestId("home-attention") });
    await p.tap(/^Approve/);
    await p.see("nothing is left to answer", ["Your computers"], { never: ["wants to spend"] });
    await p.open("Graphics box");
    await p.see("and it is planned", ["Train the voice model"], { where: p.page.getByTestId("computer-tasks") });
  }],

  "nobody has an allowance": ["agents-none", async (p) => {
    const list = p.page.getByTestId("accounts-agents");
    await p.see("every agent by name, and off", ["Juno", "Echo", "Pilot sessions you start yourself", "Off. It has to ask you each time."], { where: list, never: ["sessions:", "$"] });
    await p.tap(/^Juno/, { role: "switch" });
    await p.see("a small amount to begin with", ["Nothing used of $10 in 7 days", "Each week", "$10", "Ask me above", "$5"], { where: list });
    p.ok("only that one is on", await list.getByRole("switch", { checked: true }).count() === 1);
  }],
  "one agent has an allowance": ["agents-one", async (p) => {
    const list = p.page.getByTestId("accounts-agents");
    await p.see("what it used at most", ["At most $3.10 of $10 used in 7 days"], { where: list });
    await p.tap("More, Juno, each week");
    await p.see("it may spend more", ["At most $3.10 of $15"], { where: list });
    await p.tap("Less, Juno, ask me above");
    await p.see("and asks sooner", ["$0"], { where: list });
    await p.tap(/^Juno/, { role: "switch" });
    await p.see("off again", ["Off. It has to ask you each time."], { where: list, never: ["At most"] });
    await p.tap(/^Juno/, { role: "switch" });
    await p.see("and back with the same amounts", ["At most $3.10 of $15"], { where: list });
  }],
  "an allowance is used up": ["agents-used", async (p) => {
    const list = p.page.getByTestId("accounts-agents");
    await p.see("it says so", ["All $10 used in 7 days, so it can't rent now"], { where: list });
    await p.tap("More, Juno, each week");
    await p.see("more helps at once", ["At most $10 of $15"], { where: list, never: ["All $"] });
  }],
  "Treasury is away": ["agents-away", async (p) => {
    await p.see("why agents can't spend", ["Treasury isn't answering", "agents can't spend anything until it does"], { never: ["Sign in"] });
  }],
  "signed out at the allowances": ["accounts-signed-out", async (p) => {
    await p.see("one calm line", ["Sign in to see and choose what agents may spend."], { never: ["isn't answering"] });
    p.ok("nothing is wrong", await p.page.getByRole("alert").count() === 0);
    await p.tap("Sign in", { exact: true });
    const front = p.page.getByRole("dialog", { name: "Sign in" });
    await front.getByLabel("Email").fill("you@example.com");
    await front.getByLabel("Password").fill("open");
    await p.tap("Sign in", { where: front, exact: true });
    await p.see("and there they are", ["Juno", "At most $3.10 of $10"], { where: p.page.getByTestId("accounts-agents") });
  }],
  "why it asks to sign in": ["door-see", async (p) => {
    await p.see("words for looking, not for spending", ["Sign in to see this", "This is only for you, so sign in first."], { where: p.front, never: ["money"] });
  }],
  "what the limit can't count": ["accounts-unpriced", async (p) => {
    await p.see("is named beside it", ["Shop database isn't counted here, because its price isn't known."], { where: p.page.getByTestId("accounts-limit") });
  }],
  "ending one that hasn't joined": ["end-joining", async (p) => {
    await p.see("why its files can't come home", ["it has not joined yet", "Check again whether they can be copied"], { where: p.front, never: ["Look again"] });
    await p.tap("Erase and end it");
    await p.see("it is gone from the list", ["6 computers"]);
  }],
  "prices that couldn't be read": ["more-prices", async (p) => {
    await p.see("whose they are, once each", ["Prices from Cobalt and Kite couldn't be checked, so they may be missing here."]);
    await p.see("and where each one stands", ["From Harbor · Europe"]);
  }],
  "renting while a price is unknown": ["more-unpriced", async (p) => {
    await p.see("what the limit leaves out", ["Nobody knows what Shop database costs, so your limit doesn't count it."]);
  }],
  "no room for a moment": ["plan-held", async (p) => {
    await p.see("why, and nothing chosen", ["short of memory right now, so nothing new starts there", "Choose where"], { where: p.front, never: ["Rent for about"] });
    p.ok("no place is pressed", await p.front.locator(".vc-opt[aria-pressed=true]").count() === 0);
    await p.front.locator(".vc-opt").first().click();
    await p.see("renting is the person's own choice", ["Rent for about"], { where: p.front });
  }],
  "a limit somebody set there": ["one-look-only", async (p) => {
    await p.see("who set it and where it is lifted", ["A limit set on MacBook itself lets this computer only look", "It can be lifted on MacBook."]);
    p.ok("no button that would be refused", await p.control("Set it up").count() === 0);
  }],
  "a disk that stayed": ["receipt-disk", async (p) => {
    await p.see("with what it costs", ["Old data", "Not in the copy. $4 a month until deleted there."], { where: p.front, never: ["left behind"] });
  }],
  "removing a computer that is needed": ["end-own-busy", async (p) => {
    await p.see("what is in the way, before any press", ["It can't be removed while these need it.", "Read 900 papers"], { where: p.front });
    p.ok("nothing to press that is refused", await p.control("Remove it").count() === 0);
    await p.tap("Move its tasks");
    await p.tap(/^Move (it|them)$/);
    await p.see("back at the question, and now it goes", ["Nothing on it is deleted", "Remove it"], { where: p.front, never: ["Read 900 papers"] });
    await p.tap("Remove it");
    await p.see("it is gone", ["MacBook removed from the list", "5 computers"]);
  }],
  "to the page that takes a key": ["account-away", async (p) => {
    await p.page.route("**/embedded/onboarding/**", (route) => route.fulfill({ contentType: "text/html", body: "<title>Key</title><link rel=icon href='data:,'>" }));
    await p.tap("Connect to Cobalt");
    await p.tap("Enter the key");
    await p.page.waitForURL("**/embedded/onboarding/keys/cobalt?from=compute-manager&back=*");
    p.ok("it knows the way back", new URL(p.page.url()).searchParams.get("back") === "/accounts?account=cobalt&allow=look", p.page.url());
  }],
  "back with a key": ["account-back", async (p) => {
    await p.see("what it found", ["Cobalt", "Found 1 computer", "Shop database"], { where: p.front });
    p.ok("the address says nothing about it any more", new URL(p.page.url()).search === "", p.page.url());
  }],
  "back without a key": ["account-back-none", async (p) => {
    await p.see("what is missing", ["There is no key for Cobalt here yet.", "Enter the key"], { where: p.front, never: ["Waiting for the key"] });
  }],
  "yes to a rental an agent asks for": ["ask-home", async (p) => {
    await p.see("who and how much at most", ["Echo wants to spend $8.37", "Rent a computer called Dubbing for 6 h"], { where: p.page.getByTestId("home-attention") });
    await p.tap(/^Activity/, { where: p.page.locator("header") });
    await p.see("the bell has it too", ["Echo wants to spend $8.37"], { where: p.front });
    await p.tap("Answer");
    await p.see("what, how much, and why", ["Rent Graphics 24 for 6 h", "$8.37 at most", "Echo may spend up to $5 without asking"], { where: p.front });
    await p.tap(/^Approve/);
    await p.see("it goes ahead", ["Echo can go ahead", "7 computers"], { never: ["Echo wants"] });
  }],
  "yes to something cheaper": ["ask", async (p) => {
    await p.tap(/^Graphics 24.*Harbor/);
    await p.see("its own price", ["$7.13 at most."], { where: p.front.locator("footer") });
    await p.tap(/^Approve/);
    await p.see("that one is rented", ["7 computers", "Echo can go ahead"]);
  }],
  "no to a rental an agent asks for": ["ask", async (p) => {
    await p.tap("Say no");
    await p.see("nothing is rented", ["Echo has been told no", "6 computers"], { never: ["Echo wants"] });
  }],
  "an answer that comes too late": ["ask-late", async (p) => {
    await p.tap(/^Approve/);
    await p.see("it says so", ["Nobody answered in time.", "Nothing was rented, and nothing was spent."], { where: p.front, never: ["Approve"] });
    await p.tap("Close", { where: p.front.locator("footer") });
    await p.see("and nothing was", ["6 computers"], { never: ["Echo wants"] });
  }],
  "it costs more than the agent asked for": ["ask-dearer", async (p) => {
    await p.see("the new price and the old one", ["$9.21 at most, not $8.37"], { where: p.front });
    p.ok("it can't be agreed to", await p.control(/^Approve/).isDisabled());
    await p.tap(/^Graphics 24.*Harbor/);
    await p.see("a cheaper one can", ["$7.84 at most."], { where: p.front.locator("footer") });
    p.ok("with one press", await p.control(/^Approve/).isEnabled());
  }],
  "an agent asks about one computer": ["one-ask", async (p) => {
    await p.see("on that computer's own page", ["Echo wants to spend $1.92", "Keep Graphics box until"]);
    await p.tap("Answer");
    await p.tap(/^Approve/);
    await p.see("done, and gone from the page", ["Ends about 5:"], { never: ["Echo wants"] });
  }],

  "ending a rental": ["home", async (p) => {
    await p.open("Graphics box");
    await p.tap("End it now");
    await p.see("what is running, and where files go", ["Product photos in 3D is running", "Keep a copy on Studio PC"], { where: p.front });
    await p.tap("Stop it now");
    await p.see("what stopping means", ["back to waiting"], { where: p.front });
    await p.tap("Copy files, then end it");
    await p.see("proof it is gone", ["Really gone", "Harbor confirmed it", "No disks or addresses left behind"], { where: p.front, within: 20_000 });
    await p.escape();
    await p.goTo("Computers");
    await p.tap("Ended", { exact: true });
    await p.see("ended ones are kept", ["Graphics box", "Confirmed gone"]);
    await p.tap(/^Graphics box/);
    await p.tap(/^Bring it back/);
    await p.see("and can come back", ["Graphics 24", "So far $0", "At most"], { where: p.page.getByRole("main") });
  }],

  "ending a website": ["home", async (p) => {
    await p.open("Web server");
    await p.tap("End or park it");
    await p.see("a website is never ended by surprise", ["Cedar shop website runs here", "goes offline unless you move it first", "keeps watch over your rentals"], { where: p.front });
    p.ok("it can't be ended yet", await p.control(/then end it$/).isDisabled());
    await p.tap("Move it first");
    await p.see("free places come first", ["Move this task", "Studio PC", "Free"], { where: p.front });
    await p.tap(/^Move to/);
    await p.open("Web server");
    await p.see("it moved", ["Tasks"], { never: ["Cedar shop website"], where: p.page.getByTestId("computer-tasks") });
  }],

  "ending one with plans": ["home", async (p) => {
    await p.open("Test runner");
    await p.tap("End or park it");
    await p.see("each planned task has somewhere to go", ["Website tests", "Moves to Studio PC", "Check ten browsers"], { where: p.front });
    await p.tap("Copy files, then end it");
    await p.see("it ends", ["Really gone"], { where: p.front, within: 20_000 });
    await p.escape();
    await p.open("Studio PC");
    await p.see("the task went where it said", ["Website tests"], { where: p.page.getByTestId("computer-tasks") });
  }],

  "parking and back": ["costs", async (p) => {
    await p.tap("Choose", { where: p.page.getByTestId("costs-savings") });
    await p.tap("Park it");
    await p.see("parking has a price", ["$2.40 a month", "$25.60 a month"], { where: p.front });
    await p.allow("Polar");
    await p.front.locator("footer button").first().click();
    await p.see("it says so by itself", ["Old staging is parked"], { within: 20_000 });
    await p.goTo("Computers");
    await p.see("it is parked", ["Parked", "$2.40 a month"], { where: p.page.getByTestId("home-computers") });
    await p.open("Old staging");
    await p.see("what is kept", ["Files kept"]);
    await p.tap(/^Bring it back/);
    await p.see("it comes back", ["Processor", "Memory"], { within: 20_000, where: p.page.getByRole("main") });
  }],

  "more time, less time": ["home", async (p) => {
    await p.open("Graphics box");
    await p.tap("15 minutes more");
    await p.see("a new time and its price", ["4:45 PM", "Pay $"]);
    for (let n = 0; n < 3; n += 1) await p.tap("15 minutes less");
    await p.see("what won't finish", ["Product photos in 3D won't finish by then", "End sooner"]);
    await p.tap("Cancel", { exact: true });
    await p.see("back as it was", ["4:30 PM"], { never: ["End sooner"] });
  }],

  "planning a task": ["home", async (p) => {
    await p.open("Studio PC");
    await p.tap("Plan a task");
    await p.see("what, when and where", ["What do you want to run?", "When", "Repeat", "Where"], { where: p.front });
    await p.tap("Something else");
    await p.see("a guess is called a guess", ["Only a guess"], { where: p.front });
    await p.front.getByRole("textbox", { name: "Command or app" }).fill("render night.blend");
    await p.tap(/^Try it for 5 min/);
    await p.see("a short trial measures it", ["Measured just now"], { where: p.front, never: ["Only a guess"], within: 20_000 });
    const name = '"><img src=x onerror=boom()>';
    await p.front.getByRole("textbox").first().fill(name);
    await p.front.locator("footer button").first().click();
    await p.see("any name is only text", [name], { where: p.page.getByTestId("computer-tasks") });
    p.ok("nothing was injected", await p.page.locator("img[src='x']").count() === 0);
  }],

  "skipping and taking it back": ["home", async (p) => {
    await p.open("Studio PC");
    await p.tap(/Nightly backup|Back up/, { where: p.page.getByTestId("computer-tasks") });
    await p.see("times after midnight have a day", ["2:00 AM tomorrow"], { where: p.front });
    await p.tap("Skip once");
    await p.tap("Undo", { where: p.page.locator("body") });
    await p.see("undo brings it back", ["2:00 AM"]);
  }],

  "still charging": ["scene-a-rental-wont-end", async (p) => {
    await p.see("said out loud", ["still charging"]);
    await p.tap("See options");
    await p.see("what we do and what you can do", ["Trying again", "Open Harbor"], { where: p.front });
    await p.tap("Try now");
    await p.see("then it is gone", ["5 computers"], { within: 20_000, never: ["still charging"] });
  }],

  "a computer goes quiet": ["scene-a-computer-stops-answering", async (p) => {
    await p.see("since when", ["isn't answering", "Last seen 1:38 PM"]);
    await p.tap("Move its tasks");
    await p.see("every task, with where it goes", ["Website tests", "Check ten browsers", "Moves to Studio PC"], { where: p.front });
    await p.tap(/^Move them/);
    await p.see("they moved", ["Your computers"], { never: ["Move its tasks"] });
    await p.open("Studio PC");
    await p.see("and are planned there", ["Website tests"], { where: p.page.getByTestId("computer-tasks") });
  }],

  "never started": ["scene-a-rental-never-starts", async (p) => {
    await p.see("and not charged", ["never started", "You weren't charged"]);
    await p.tap("Try the next best");
    await p.see("the next best has a price", ["at most"], { where: p.front });
  }],

  "a task runs long": ["scene-a-task-runs-long", async (p) => {
    await p.see("said before it is cut off", ["is running long"]);
    await p.tap("Decide");
    await p.see("a choice with a price", ["Keep it 1 h more, $", "Stop and save"], { where: p.front });
    await p.tap(/^Keep it 1 h more/);
    await p.see("it can finish", ["Your computers"], { never: ["is running long"] });
  }],

  "locked out": ["scene-a-provider-locks-us-out", async (p) => {
    await p.goTo("Computers");
    await p.see("on the first page too", ["Kite no longer lets us in", "our own count"]);
    await p.tap("Reconnect", { where: p.page.getByTestId("home-attention") });
    await p.tap("Reconnect Kite");
    await p.tap("Enter the key");
    await p.see("fixed", ["Your computers"], { never: ["no longer lets us in"], within: 15_000 });
  }],

  "the first time": ["scene-first-time", async (p) => {
    await p.see("three ways in", ["See what you already pay for", "Add another computer you own", "Check if something fits"], { never: ["NaN", "Save $"] });
    await p.tap("Connect a computer");
    await p.see("the other computer answers", ["Yes, connect it"], { where: p.front, within: 15_000 });
    await p.tap("No", { exact: true });
    await p.see("a wrong match adds nothing", ["Nothing was added"], { where: p.front });
    await p.escape();
    await p.tap("Connect a computer");
    await p.tap("Yes, connect it", { where: p.page.locator("[role=dialog]") });
    await p.see("connected", ["Office Mac mini"], { within: 15_000 });
  }],

  "accounts": ["accounts", async (p) => {
    const providers = p.page.getByTestId("accounts-providers");
    await providers.getByRole("listitem").filter({ hasText: "Harbor" }).getByRole("button").first().click();
    await p.tap("Disconnect Harbor");
    await p.see("nothing is left running behind", ["still on. End it first"], { where: p.front });
    await p.escape();
    await p.tap("Change the watcher");
    await p.tap("Only Studio PC");
    await p.see("what happens without a watcher", ["Rentals only end while Studio PC is on"]);
  }],

  "looking only": ["home", async (p) => {
    await p.open("Old staging");
    await p.tap("End or park it");
    await p.allow("Polar");
    await p.see("allowed, and back where they were", ["Copy files, then end it"], { where: p.front });
  }],

  "a name, and Back": ["home", async (p) => {
    await p.open("Test runner");
    await p.tap("Rename");
    await p.front.getByRole("textbox").fill("Night tests");
    await p.tap("Save", { exact: true });
    await p.see("renamed", ["Night tests"], { where: p.page.locator("h1") });
    await p.page.goBack();
    await p.see("Back goes back", ["Your computers", "Night tests"]);
  }],

  "thirty computers": ["scene-thirty-computers", async (p) => {
    await p.see("thirty is a list", ["30 computers", "Studio PC"]);
    await p.page.getByRole("searchbox").fill("laptop 3");
    await p.see("find one", ["Desk laptop 3"], { never: ["Studio PC"], where: p.page.getByTestId("home-computers") });
  }],

  "renting": ["more", async (p) => {
    await p.see("own computers first", ["Studio PC can do this"]);
    await p.slide("How long", 6);
    await p.see("hours change the price", ["6 h"]);
    await p.tap(/^Graphics 16/, { where: offers(p) });
    await p.see("the whole price", ["At most"], { where: offers(p) });
    await p.tap("Rent it", { where: offers(p) });
    await p.see("rented", ["Starting", "Graphics 16"], { where: p.page.getByRole("main") });
    await p.goTo("Computers");
    await p.see("once", ["7 computers"]);
  }],

  "sold out": ["scene-sold-out", async (p) => {
    await p.see("said, not hidden", ["Sold out"]);
  }],

  "leaving a provider": ["accounts", async (p) => {
    const providers = p.page.getByTestId("accounts-providers");
    await providers.getByRole("listitem").filter({ hasText: "Northline" }).getByRole("button").first().click();
    await p.tap("Disconnect Northline");
    await p.see("what you stop seeing", ["Web server ($14 a month) will keep running and charging"], { where: p.front });
    await p.tap("Disconnect anyway");
    await p.goTo("Computers");
    await p.see("it is off the list", ["5 computers"]);
  }],
  "sign in to rent": ["door-rent", async (p) => {
    await p.see("the price is there before any sign-in", ["At most", "$2.16", "Only you can spend money here"]);
    await p.tap("Sign in to rent");
    const front = p.page.getByRole("dialog", { name: "Sign in" });
    await p.see("only an email and a password", ["Email", "Password", "Forgot your password?"], { where: front, never: ["Code"] });
    p.ok("the first field has the focus", await front.getByLabel("Email").evaluate((field) => field === document.activeElement));
    await front.getByLabel("Email").fill("you@example.com");
    await front.getByLabel("Password").fill("wrong");
    await front.getByLabel("Password").press("Enter");
    await p.see("a wrong one says so", ["That is not right"], { where: front });
    await front.getByLabel("Password").fill("open");
    await p.tap("Sign in", { where: front, exact: true });
    await front.waitFor({ state: "hidden" });
    await p.see("back at the same offer, nothing rented yet", ["At most", "$2.16", "Rent it"], { never: ["Sign in to rent"] });
    await p.tap("Rent it");
    await p.see("and now it is rented", ["Graphics 16"], { where: p.page.locator("h1") });
  }],
  "erase or keep the files": ["hour", async (p) => {
    const copy = { role: "switch", where: p.page.locator("body") };
    await p.see("what is copied and what isn't", ["Keep a copy on Studio PC", "Only ~/Files is copied", "programs and databases"]);
    await p.tap("Keep a copy on Studio PC", copy);
    await p.see("what that means, before it is so", ["Everything on it is erased for good", "Erase at the end"]);
    await p.tap("Cancel");
    p.ok("nothing changed", await p.control("Keep a copy on Studio PC", copy).getAttribute("aria-checked") === "true");
    await p.tap("Keep a copy on Studio PC", copy);
    await p.tap("Erase at the end");
    await p.see("it is said that they go", ["Nothing is kept when it ends"]);
  }],
  "a problem on its own page": ["one-stuck", async (p) => {
    await p.see("what is wrong, since when and what it has cost", ["It's still charging", "Since", "so far"]);
    await p.tap("Try now");
    await p.see("the provider is asked again", ["Asking Harbor again"]);
  }],
  "more time for the files": ["files-late", async (p) => {
    await p.see("which files, and what helps", ["~/Files won't be copied before it ends", "There's enough time if it ends"]);
    await p.tap(/^Give it more time/);
    await p.see("they have it", ["Graphics box ends"], { never: ["won't be copied"] });
  }],
  "a browser with an unusual language": ["home", async (p) => {
    p.ok("the browser really says that", await p.page.evaluate(() => navigator.languages[0]) === "en-US@posix");
    await p.see("times and money as usual", ["6 computers", "Ends about 4:30 PM", "$0.92 an hour"]);
    await p.goTo("Costs");
    await p.see("costs too", ["June"]);
  }, { locale: "en-US@posix" }],
  "the page itself fails": ["home", async (p) => {
    await p.see("what happened, and that nothing else did", ["This page stopped working", "carry on as they were", "Load it again"]);
    p.ok("it looks like the app", await p.page.evaluate(() => getComputedStyle(document.querySelector("main h1")).fontFamily.includes("Jakarta")));
    await p.page.locator("summary").click();
    await p.see("the reason, for who wants it", ["TypeError"]);
  }, { broken: true }],
  "System Monitor is an older version": ["more-old-monitor", async (p) => {
    await p.see("a size instead of a purpose", ["How big should it be?", "Processor"], { never: ["What is it for?"] });
  }],
  "the price moved": ["again-price", async (p) => {
    await p.see("the old and the new price at once, and nothing rented", ["Something changed, so nothing happened yet.", "The price was $2.16. Now it's $3.24.", "Rent it"], { never: ["Look again"] });
    await p.goTo("Computers");
    await p.see("still nothing rented", ["6 computers"]);
  }],
  "a press that was refused": ["again-rent", async (p) => {
    await p.see("why, and no second press on the same price", ["The provider said no", "Look again"], { never: ["Rent it"] });
    await p.tap("Look again");
    await p.see("the price is there to agree to again", ["The price is the same.", "Rent it"]);
  }],
};

const { base, stop } = await serve(option("base"));
const browser = await openBrowser();
const jobs = Object.entries(STORIES).filter(([name]) => !names.length || names.includes(name)).flatMap(([name, [scene, story, how]]) => sizes.map((size) => ({ name, scene, story, how, size })));

async function work() {
  for (let job = jobs.shift(); job; job = jobs.shift()) {
    const opened = await openScene(browser, base, job.scene, { size: job.size, pace: 0.3, ...job.how }).catch((error) => {
      new Person(undefined, job.name, job.size).ok(`${job.scene} opens`, false, String(error).split("\n")[0]);
    });
    if (!opened) continue;
    const { page, errors, close } = opened;
    const person = new Person(page, job.name, job.size);
    try {
      await job.story(person);
    } catch (error) {
      person.ok("could go on", false, String(error).split("\n").slice(0, 3).join(" "));
    }
    if (!job.how?.broken) person.ok("no errors in the console", errors.length === 0, errors[0]);
    await close();
  }
}

await Promise.all([1, 2, 3, 4].map(work));
await browser.close();
await stop();
console.log(`${tally.checks} checks, ${tally.failures} failed`);
process.exit(tally.failures ? 1 : 0);
