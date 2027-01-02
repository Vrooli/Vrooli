#!/usr/bin/env node
/**
 * One story in a real browser against the real programs. The rehearsal in
 * api/rehearsal starts them, runs this in its closed box, and checks the money
 * afterwards. It is not meant to be started by hand.
 *
 *   node scripts/real.mjs <story> --base <address> --size wide|phone --control <address>
 */
import { mkdirSync } from "node:fs";
import { openBrowser, option, settled, SIZES } from "./browser.mjs";
import { Person, tally } from "./person.mjs";
import { MONITOR_STORIES } from "./monitor-stories.mjs";
import { STORIES } from "./real-stories.mjs";

const [name] = process.argv.slice(2);
const size = option("size") ?? "wide";
const story = { ...STORIES, ...MONITOR_STORIES }[name];
if (!story) throw new Error(`there is no story ${name}`);

const base = option("base");
const browser = await openBrowser();
const context = await browser.newContext({ ...SIZES[size], locale: story.locale ?? "en-US", timezoneId: "America/New_York", reducedMotion: "reduce" });
const errors = [];

/** A page the way a person opens one. */
async function open(path = "/") {
  const page = await context.newPage();
  page.on("console", (message) => { if (message.type() === "error") errors.push(`${message.text()} ${message.location().url}`); });
  page.on("pageerror", (error) => { errors.push(String(error)); });
  page.setDefaultTimeout(10_000);
  await page.goto(base + path);
  await page.waitForSelector("main > *");
  await settled(page);
  return new Person(page, name, size);
}

/** Changes something at a pretend provider. */
async function tell(order) {
  const answer = await fetch(option("control"), { method: "POST", body: JSON.stringify(order) });
  if (!answer.ok) throw new Error(`the pretend provider says ${answer.status}`);
}

/** Keeps a picture of what a page shows now, when somebody wants pictures. */
async function picture(person, what) {
  const folder = option("pictures");
  if (!folder) return;
  mkdirSync(folder, { recursive: true });
  await settled(person.page);
  await person.page.screenshot({ path: `${folder}/${`${name} ${what}`.replaceAll(" ", "-")}-${size}.png` });
}

const first = await open();
try {
  await story.walk(first, { open, tell, picture, email: option("email"), password: option("password"), keys: { look: option("look"), full: option("full") } });
} catch (error) {
  first.ok("could go on", false, String(error).split("\n").slice(0, 3).join(" "));
}
const odd = errors.filter((text) => !story.expects?.some((known) => text.includes(known)));
first.ok("no errors in the console", odd.length === 0, odd[0]);
if (tally.failures) {
  console.log(`on the screen: ${(await first.words().catch(() => "nothing")).slice(0, 3000)}`);
  await picture(first, "failed").catch(() => {}); // A page that is gone has none.
}
await browser.close();
console.log(`${tally.checks} checks, ${tally.failures} failed`);
process.exit(tally.failures ? 1 : 0);
