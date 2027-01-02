const offers = (p) => p.page.getByTestId("more-offers");
/** Hetzner's smallest one, as the page calls it. */
const CHEAPEST = "2 cores, 4 GB";
/** And the one it suggests for builds and tests. */
const FOR_TESTS = "4 cores, 8 GB";
const cheapest = new RegExp(`^Rent ${CHEAPEST}.*Hetzner`, "s");

/** Pastes a key on the page that takes one, which leads back. */
async function paste(p, key) {
  await p.page.getByLabel(/^Paste/).fill(key);
  await p.page.getByRole("button", { name: "Save" }).click();
}

/** Signs in where the app asks for it, once with a wrong password. */
async function signIn(p, { email, password }) {
  const door = p.page.getByRole("dialog", { name: "Sign in" });
  await p.see("why it asks", ["Email", "Password"], { where: door });
  await door.getByLabel("Email").fill(email);
  await door.getByLabel("Password").fill("not the password");
  await p.tap("Sign in", { where: door, exact: true });
  // Checking a password is slow on purpose, and slower on a busy computer.
  await p.see("a wrong one says so", ["not accepted"], { where: door, within: 20_000 });
  await door.getByLabel("Password").fill(password);
  await p.tap("Sign in", { where: door, exact: true });
  await door.waitFor({ state: "hidden" });
}

/** What a browser itself writes when the app is told to ask for a sign-in. */
const ASKED = "status of 401";
/** And when a press is refused, which the page explains. */
const REFUSED = "RentalService/ApplyChange";

/** Opens the first offer of the size that builds and tests need. */
async function pick(p) {
  await p.goTo("Get more");
  await p.tap("Build and test");
  await openOffer(p);
}

/** The same size, set by hand. What kinds of tasks there are is only told to a person who signed in. */
async function pickBySize(p) {
  await p.goTo("Get more");
  await p.see("it asks for a size instead", ["How big should it be?"], { where: main(p) });
  for (const [part, wanted] of [["Graphics memory", "None"], ["Processor", "4 cores"], ["Memory", "8 GB"]]) {
    const group = main(p).getByRole("group", { name: part, exact: true });
    for (let press = 0; press < 12; press++) {
      const before = await group.getByRole("status").innerText();
      if (before === wanted) break;
      await p.tap(`Less, ${part}`, { where: group, exact: true });
      await group.getByRole("status").filter({ hasNotText: before }).waitFor();
    }
  }
  await openOffer(p);
}

async function openOffer(p) {
  await offers(p).getByRole("button", { name: /cx33/ }).first().click();
  await p.see("the whole price, and how long", ["At most €0.04", "Ends", "Keep a copy on"], { where: offers(p) });
}

/** Presses "Rent it", through the sign-in when the page asks for one. */
async function rent(p, given) {
  if (given) {
    await p.tap("Sign in to rent", { where: offers(p) });
    await signIn(p, given);
    await p.see("back at the same offer, nothing rented yet", ["At most €0.04", "Rent it"], { where: offers(p), never: ["Sign in to rent"] });
  }
  await p.tap("Rent it", { where: offers(p) });
}

const heading = (p) => p.page.locator("h1");
const main = (p) => p.page.getByRole("main");

/**
 * The stories the rehearsal walks against the real programs. Each may name the
 * console errors that belong to it.
 */
export const STORIES = {
  "the first rental": {
    expects: [ASKED],
    walk: async (p, given) => {
      await p.see("nothing yet", ["Nothing rented", "See what you already pay for"]);
      await p.tap("Connect an account");
      await p.tap(/Hetzner/);
      await p.tap("Connect to Hetzner");
      await signIn(p, given);
      await p.see("nothing old is said after signing in", ["Connect to Hetzner"], { where: p.front, never: ["Sign in again"] });
      await p.tap("Connect to Hetzner");
      await p.tap("Enter the key");
      await paste(p, given.keys.look);
      await p.see("what it found", ["Hetzner", "Nothing is running there"], { where: p.front });
      await p.escape();

      await pick(p);
      await p.tap("Allow renting from Hetzner");
      await p.tap("Save", { exact: true });
      await p.tap("Enter the key");
      await paste(p, given.keys.full);
      await p.see("it may rent now", ["You can rent from it now"], { where: p.front });
      await p.escape();
      await p.see("back at the same offer", ["At most €0.04", "Set a monthly limit first"], { where: offers(p), never: ["Rent it"] });
      await p.tap("Set a limit");
      await p.tap(/^Set it to \$50/);
      await p.see("the limit is there", ["$0 due by", "$50"], { where: p.page.getByTestId("accounts-limit"), never: ["Set it to"] });

      await pick(p);
      await p.see("what keeps watch", ["Only ends while Studio PC is on"], { where: offers(p) });
      await p.see("that its files can be lost, before the press", ["If Studio PC is off then, they're lost", "Rent it"], { where: offers(p) });
      const warning = offers(p).getByText(/off then, they.re lost/).first();
      p.ok("in plain sight", await warning.isVisible());
      await warning.scrollIntoViewIfNeeded();
      await given.picture(p, "files can be lost");
      await rent(p);
      await p.see("it opens and starts", [FOR_TESTS], { where: heading(p) });
      await p.see("what it costs and when it ends", ["Ends", "So far €0.01", "At most €0.04"], { where: main(p) });
      await p.see("it is on", [FOR_TESTS], { where: main(p), never: ["Starting"], within: 30_000 });
      await p.goTo("Computers");
      await p.see("once", ["2 computers"]);

      await p.open(FOR_TESTS);
      await p.tap("End it now");
      await p.see("what is lost", ["Everything on it is erased for good"], { where: p.front });
      await p.tap("Erase and end it");
      await p.see("proof it is gone", ["Really gone", "Hetzner confirmed it", "No disks or addresses left behind"], { where: p.front, within: 40_000 });
      await p.escape();
      await p.goTo("Costs");
      await p.see("what it cost", ["$0.02", "1 rental"], { where: main(p) });
    },
  },

  // Over plain http a browser leaves out several of its abilities, and other devices at home come that way.
  "from another device at home": {
    expects: [ASKED],
    walk: async (p, given) => {
      p.ok("this really is another address, without https", await p.page.evaluate(() => !window.isSecureContext));
      const open = { never: ["Sign in to see this", "Compute Manager isn't answering"] };
      await p.see("looking needs no sign-in", ["1 computer", "Studio PC"], open);
      await p.goTo("Costs");
      await p.see("nor do the costs", [" so far"], { where: main(p), ...open });
      await given.picture(p, "looking");
      // The first press that costs something asks, and leads back to the same offer.
      await pickBySize(p);
      await rent(p, given);
      await p.see("the paid press works: it is rented", [FOR_TESTS], { where: heading(p) });
      await p.goTo("Computers");
      await p.see("once", ["2 computers"]);
      await p.open(FOR_TESTS);
      await p.see("it is on", [FOR_TESTS], { where: main(p), never: ["Starting"], within: 30_000 });
      await given.picture(p, "rented");
      await p.tap("End it now");
      await p.tap("Erase and end it");
      await p.see("the free press works: it is gone", ["Really gone", "Hetzner confirmed it"], { where: p.front, within: 40_000 });
      await given.picture(p, "ended");
    },
  },

  "the price rises before the press": {
    expects: [ASKED, REFUSED],
    walk: async (p, given) => {
      await pick(p);
      await p.tap("Sign in to rent", { where: offers(p) });
      await signIn(p, given);
      await p.see("the old price", ["At most €0.04", "Rent it"], { where: offers(p) });
      await given.tell({ provider: "hetzner", price: { size: "cx33", hourly: "0.5000000000", monthly: "300.0000000000" } });
      // Someone who presses twice has still not agreed to the new price.
      await p.control("Rent it", { where: offers(p) }).dblclick();
      await p.see("it says so, with the old and the new price", ["nothing happened yet", "The price was €0.04. Now it's €1.50.", "Rent it"], { where: offers(p) });
      await p.page.waitForTimeout(3000);
      await p.goTo("Computers");
      await p.see("still nothing rented", ["1 computer"], { never: ["2 computers"] });
    },
  },

  "a rental never starts": {
    expects: [ASKED],
    walk: async (p, given) => {
      await pick(p);
      await p.tap("Sign in to rent", { where: offers(p) });
      await signIn(p, given);
      await p.see("the offer", ["At most €0.04", "Rent it"], { where: offers(p) });
      // It sells out between the price and the press.
      await given.tell({ provider: "hetzner", sold_out: { "cx33@fsn1": true } });
      await p.tap("Rent it", { where: offers(p) });
      await p.page.getByRole("dialog").waitFor({ state: "hidden" }).catch(() => {});
      await p.goTo("Computers");
      await p.see("never started, not charged", ["never started", "You weren't charged"], { where: main(p), within: 30_000 });
      await p.see("the next best, by name, with its price on the press", ["Try ", "at most €"], { where: main(p), within: 20_000 });
      await p.tap(/^Try .+, at most €/, { where: main(p) });
      await p.see("it is rented", ["is starting"], { within: 20_000 });
    },
  },

  "a task runs long": {
    expects: [ASKED],
    walk: async (p, given) => {
      await p.see("a task runs long", ["is running long", "unless you keep it"], { where: main(p), within: 150_000 });
      await p.tap("Decide");
      await p.see("a choice with a price", ["Running long", "Keep it 1 h more, up to"], { where: p.front, within: 20_000 });
      await p.tap("Sign in", { where: p.front });
      await signIn(p, given);
      await p.tap(/^Keep it 1 h more/, { where: p.front });
      await p.page.getByRole("dialog").waitFor({ state: "hidden" });
      await p.see("kept", ["Website tests keeps going"]);
      await p.see("and the choice is made", ["Your computers"], { where: main(p), never: ["is running long"], within: 40_000 });
    },
  },

  "two tabs press the same button": {
    expects: [ASKED, REFUSED],
    walk: async (p, given) => {
      await pick(p);
      await p.tap("Sign in to rent", { where: offers(p) });
      await signIn(p, given);
      await p.see("ready", ["Rent it"], { where: offers(p) });
      const url = new URL(p.page.url());
      const other = await given.open(url.pathname + url.search);
      await other.see("the other tab is signed in too", ["Rent it"], { where: offers(other), never: ["Sign in to rent"] });
      await Promise.all([p, other].map((one) => one.control("Rent it", { where: offers(one) }).dblclick()));
      await p.page.waitForTimeout(6000);
      await p.goTo("Computers");
      await p.see("each tab rented at most one", [FOR_TESTS], { never: ["4 computers", "5 computers"] });
    },
  },

  "a copy, or none": {
    expects: [ASKED],
    walk: async (p, given) => {
      const copy = { role: "switch", where: offers(p) };
      await pick(p);
      await p.see("in plain words", ["Keep a copy on Studio PC"], { where: offers(p), never: ["err=", "scenario=", "exec:"] });
      p.ok("a copy is kept unless told otherwise", await p.control("Keep a copy on Studio PC", copy).getAttribute("aria-checked") === "true");
      await p.tap("Keep a copy on Studio PC", copy);
      await p.see("what that means", ["erased"], { where: offers(p) });
      await rent(p, given);
      await p.see("it opens", [FOR_TESTS], { where: heading(p) });
      await p.see("and the choice was kept", ["erased"], { where: main(p) });
    },
  },

  "still charging": {
    expects: [ASKED],
    walk: async (p, given) => {
      await p.open("Graphics box");
      await p.see("it is on", ["Graphics box"], { where: main(p), never: ["Starting"], within: 30_000 });
      await given.tell({ provider: "hetzner", fault: { method: "DELETE", status: 503 } });
      await p.tap("End it now");
      await p.see("what is lost, and why", ["it has not joined yet", "Everything on it is erased for good"], { where: p.front });
      await p.tap("Sign in to end it");
      await signIn(p, given);
      await p.tap("Erase and end it");
      await p.see("said out loud", ["still charging"], { within: 40_000 });
      await p.escape();
      await p.goTo("Costs");
      await p.see("it is in the forecast", ["an hour until Graphics box ends"], { where: main(p) });
      await p.open("Graphics box");
      await given.tell({ provider: "hetzner", clear_faults: true });
      await p.escape();
      await p.tap("Try now");
      await p.see("then it is gone", ["Really gone"], { within: 40_000 });
    },
  },

  "a rental that repeats": {
    expects: [ASKED],
    walk: async (p, given) => {
      await p.open("Studio PC");
      await p.tap("Plan a task");
      await p.front.getByRole("button", { name: "Something else" }).last().click();
      await p.front.getByRole("textbox", { name: "Command or app" }).fill("/bin/true");
      await p.front.getByRole("combobox", { name: "Repeat" }).selectOption({ label: "Every day" });
      await p.tap(cheapest);
      await p.see("a price", ["at most"], { where: p.front });
      await given.picture(p, "price");
      await p.see("one price for each time", ["About €0.0088, €0.02 at most each time"], { where: p.front });
      await p.tap("Sign in to rent");
      await signIn(p, given);
      await p.see("how often, and all of it together", ["more times this month", "at most altogether", "It ends when the task is done"], { where: p.front });
      await p.tap(/^Rent for /);
      await p.page.getByRole("dialog").waitFor({ state: "hidden" });
      await p.goTo("Computers");
      await p.neverWith("it counts as rented while it starts", "2 computers", "Nothing rented", { where: main(p) });
      await p.see("the first one is there", ["2 computers", CHEAPEST]);
      await given.picture(p, "rented");
    },
  },

  "a task that waits": {
    expects: [ASKED],
    walk: async (p, given) => {
      await p.see("it says what waits", ["Train the voice model", "It needs a computer.", "Find it a computer"], { where: main(p), within: 20_000 });
      await given.picture(p, "waits");
      await p.tap("Find it a computer");
      await p.see("where it can run", [CHEAPEST], { where: p.front, within: 20_000 });
      await p.front.locator("details summary").first().click();
      await p.see("why not elsewhere, in plain words", ["Attic", "Set to run no tasks"], { where: p.front, never: ["set_to_never", "undefined"] });
      await given.picture(p, "places");
      await p.tap(cheapest, { where: p.front });
      await p.see("one price for the whole job", ["at most"], { where: p.front });
      await given.picture(p, "price");
      const press = p.front.getByRole("button", { name: /^(Rent for|Sign in)/ }).first();
      if (/^Sign in/.test(await press.innerText())) {
        await press.click();
        await signIn(p, given);
      }
      await p.tap(/^Rent for/);
      await p.page.getByRole("dialog").waitFor({ state: "hidden", timeout: 20_000 });
      await p.neverWith("it counts as rented while it starts", "3 computers", "Nothing rented", { where: main(p), within: 20_000 });
      await p.see("nothing is left waiting", ["Train the voice model"], { where: main(p), never: ["It needs a computer."], within: 20_000 });
      await given.picture(p, "rented");
    },
  },

  "undo is exact": {
    expects: [ASKED],
    walk: async (p, given) => {
      const remove = async (signedIn = true) => {
        await p.open("Attic");
        await p.page.getByTestId("computer-end").click();
        await p.tap(/^Remove it/, { where: p.front });
        if (!signedIn) {
          await signIn(p, given);
          await p.tap(/^Remove it/, { where: p.front });
        }
        await p.see("it goes later, and that can be taken back", ["Attic goes when its last task is done", "Undo"]);
      };
      await remove(false);
      await p.tap("Undo", { where: p.page, exact: true });
      await p.see("taken back", ["Attic"], { never: ["Attic goes when", "Removes when"], within: 20_000 });
      await remove();
      // Something else changes, so the older way back is gone and undoes nothing.
      await p.open("Studio PC");
      await p.tap("Plan a task");
      await p.tap("Something else");
      await p.front.getByRole("textbox", { name: "Command or app" }).fill("/bin/true");
      await p.tap("Plan on Studio PC");
      await p.page.getByRole("dialog").waitFor({ state: "hidden" });
      // The way back is now the plan's: it takes the plan back, and Attic is
      // still on its way out.
      await p.tap("Undo", { where: p.page, exact: true });
      await p.see("a plan can be undone", [], { never: ["/bin/true"], where: main(p), within: 20_000 });
    },
  },

  "a computer stops answering": {
    walk: async (p) => {
      await p.see("said, with what to do", ["Attic isn't answering", "Move its tasks"], { where: main(p), within: 60_000 });
      await p.tap("Move its tasks");
      await p.see("every task on it, and where it goes", ["Website tests", "Studio PC", "It starts over"], { where: p.front, within: 20_000 });
      await p.tap("Move it", { where: p.front, exact: true });
      await p.see("moved", ["1 task moved"]);
    },
  },

  "a provider locks us out": {
    walk: async (p) => {
      await p.see("on the first page", ["Hetzner no longer lets us in", "our own count until this is fixed"], { where: main(p), within: 20_000 });
      await p.goTo("Accounts");
      await p.see("a dead key", ["Won't let us in"], { where: main(p) });
    },
  },

  "a task of your own": {
    walk: async (p) => {
      await p.goTo("Get more");
      await p.tap("Build and test");
      await p.see("your own computer comes first, and is free", ["Studio PC can do this", "Free"], { where: main(p) });
      await p.open("Studio PC");
      await p.tap("Plan a task");
      await p.tap("Something else");
      await p.front.getByRole("textbox", { name: "Command or app" }).fill("/bin/true");
      await p.see("free, and here", ["Studio PC", "Free"], { where: p.front });
      // It costs nothing, so nobody has to sign in.
      await p.tap("Plan on Studio PC");
      await p.page.getByRole("dialog").waitFor({ state: "hidden" });
      await p.see("it is on the list", ["/bin/true"], { where: main(p), within: 30_000 });
    },
  },

  "a browser with an unusual language": {
    locale: "en-US@posix",
    walk: async (p) => {
      p.ok("the browser really says that", await p.page.evaluate(() => navigator.languages[0]) === "en-US@posix");
      await p.see("the first page", ["Your computers", "Studio PC"]);
      await pick(p);
      await p.goTo("Costs");
      await p.see("costs", ["so far"]);
      await p.goTo("Accounts");
      await p.see("accounts", ["Hetzner", "Monthly limit"]);
    },
  },
};
