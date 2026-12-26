/**
 * What a person does on System Monitor's own page, against the real programs.
 * Each story starts on that page. The rehearsal prepares what it finds there.
 */
const nav = (p, page) => p.tap(page, { role: "link", where: p.page.locator("body"), exact: true });
const plan = (p) => p.page.getByTestId("plan-page");
const list = (p) => plan(p).getByRole("region", { name: "Running and next" });
const row = (p, title) => list(p).getByRole("button", { name: title }).first();

/** Opens "Plan a task" and types a command. It asks for so little that it always fits. */
async function type(p, command) {
  await p.tap("Plan a task", { where: plan(p) });
  await p.tap("Something else");
  await p.front.getByRole("textbox", { name: "Command or app" }).fill(command);
}

/** What a browser itself writes when the app is told to ask for a sign-in. */
const ASKED = "status of 401";

export const MONITOR_STORIES = {
  "planning on System Monitor's page": {
    walk: async (p, given) => {
      await nav(p, "Plan");
      await p.see("this computer, and nothing planned", ["Plan", "Studio PC", "Nothing is running or planned"], { where: plan(p), within: 20_000 });
      await type(p, "/bin/sleep 8");
      await p.see("free, and here", ["Studio PC", "Free"], { where: p.front });
      await given.picture(p, "price");
      await p.tap("Plan on Studio PC");
      await p.page.getByRole("dialog").waitFor({ state: "hidden" });
      await p.see("it runs", ["1 running", "/bin/sleep 8"], { where: plan(p), within: 30_000 });
      await given.picture(p, "runs");
      await p.see("it finished", ["Finished today", "Finished"], { where: list(p), within: 60_000 });
      await row(p, /sleep 8/).click();
      await p.see("its own page says so", ["/bin/sleep 8", "Finished", "It took"], { where: p.front });
      await given.picture(p, "finished");
      await p.tap("Run it again");
      await p.see("it runs once more", ["1 running"], { where: plan(p), within: 30_000 });
      await p.see("and finishes once more", ["Nothing is running or planned", "Finished today"], { where: plan(p), within: 60_000 });
    },
  },

  "a task nobody saw end": {
    walk: async (p, given) => {
      await nav(p, "Plan");
      await p.see("it doesn't claim that it failed", ["Copy the archive", "We lost track of it"], { where: list(p), never: ["It failed"], within: 30_000 });
      await given.picture(p, "list");
      await row(p, /Copy the archive/).click();
      await p.see("what that means, before it runs again", ["We lost track of it", "It may have finished, or may still be running", "Run it again"], { where: p.front, never: ["It failed", "lease"] });
      await given.picture(p, "task");
    },
  },

  "a computer that doesn't answer": {
    walk: async (p, given) => {
      await nav(p, "Plan");
      await p.see("it says so", ["Attic", "isn't answering"], { where: plan(p), within: 60_000 });
      await given.picture(p, "plan");
      await type(p, "/bin/true");
      await p.see("another one takes it", ["Studio PC", "Free"], { where: p.front });
      p.ok("nobody can plan on the silent one", await p.front.getByRole("button", { name: /^Attic.*Free/s }).count() === 0);
      await given.picture(p, "places");
    },
  },

  "System Monitor from another address": {
    expects: [ASKED],
    walk: async (p, given) => {
      p.ok("this really is another address, without https", await p.page.evaluate(() => !window.isSecureContext));
      await p.see("the figures are there without a sign-in", ["CPU", "Memory", "%"], { within: 20_000 });
      await given.picture(p, "figures");
      await nav(p, "Plan");
      const door = p.page.getByRole("dialog", { name: "Sign in" });
      await p.see("planning asks who it is", ["it needs to know it's you", "Email", "Password"], { where: door });
      await given.picture(p, "door");
      await p.see("and shows no plans before that", ["Sign in to see this"], { never: ["Water the plants"] });
      await door.getByLabel("Email").fill(given.email);
      await door.getByLabel("Password").fill(given.password);
      await p.tap("Sign in", { where: door, exact: true });
      await door.waitFor({ state: "hidden" });
      await p.see("then the plans are there", ["Water the plants"], { where: plan(p), never: ["Sign in to see this"], within: 20_000 });
      await given.picture(p, "signed-in");
      // A browser keeps some of its abilities from an address like this one.
      await type(p, "/bin/true");
      await p.tap("Plan on Studio PC");
      await p.page.getByRole("dialog").waitFor({ state: "hidden" });
      await p.see("and a press works from here too", ["/bin/true", "Finished today"], { where: list(p), within: 60_000 });
    },
  },
};
