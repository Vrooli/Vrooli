#!/usr/bin/env node
/**
 * Pictures every named screen over the invented world, at computer and phone
 * size, and reports what a person would trip over.
 *
 *   node scripts/shots.mjs [names...] [--size wide|mid|phone|small] [--out folder] [--base address] [--locale tag]
 *
 * Without names it takes every scene. Files are <name>.jpg and <name>-phone.jpg,
 * the names the approved pictures have.
 */
import { mkdirSync, readFileSync } from "node:fs";
import path from "node:path";

import { REPOSITORY, UI, openBrowser, openScene, option, serve } from "./browser.mjs";
import { faultsOn } from "./faults.mjs";

const SENDS_VALUE = ["--size", "--out", "--base", "--locale", "--theme"];
const args = process.argv.slice(2);
const names = args.filter((arg, index) => !arg.startsWith("--") && !SENDS_VALUE.includes(args[index - 1]));
const sizes = option("size")?.split(",") ?? ["wide", "phone"];
const out = path.resolve(option("out") ?? path.join(REPOSITORY, ".vrooli/work/compute-manager-redesign/built"));
const AT_ONCE = 4;
/** Not a scene: any page while a part of the app can't be drawn. */
const CRASH = "crash";

mkdirSync(out, { recursive: true });
const axe = readFileSync(path.join(UI, "node_modules/axe-core/axe.min.js"), "utf8");
const { base, stop } = await serve(option("base"));
const browser = await openBrowser();

/** The scenes are the fixture's own list, read from the page that has them. */
async function allScenes() {
  const page = await browser.newPage();
  await page.goto(`${base}/?scene=home`);
  await page.waitForFunction(() => document.documentElement.dataset.scene === "home");
  const list = await page.evaluate(() => document.documentElement.dataset.scenes?.split(" ") ?? []);
  await page.close();
  return list;
}

const wanted = names.length ? names : [...await allScenes(), CRASH];
const jobs = wanted.flatMap((name) => sizes.map((size) => ({ name, size })));
const total = jobs.length;
let faulty = 0;

async function work() {
  for (let job = jobs.shift(); job; job = jobs.shift()) {
    const { name, size } = job;
    const faults = [];
    try {
      const { page, errors, close } = await openScene(browser, base, name === CRASH ? "home" : name, { size, broken: name === CRASH, locale: option("locale"), theme: option("theme") });
      const suffix = size === "wide" ? "" : `-${size}`;
      await page.screenshot({ path: path.join(out, `${name}${suffix}.jpg`), type: "jpeg", quality: 86 });
      faults.push(...await faultsOn(page, axe), ...(name === CRASH ? [] : errors));
      await close();
    } catch (error) {
      faults.push(String(error).split("\n")[0]);
    }
    if (faults.length) {
      faulty += 1;
      console.log(size, name, JSON.stringify([...new Set(faults)].slice(0, 12)));
    }
  }
}
await Promise.all(Array.from({ length: AT_ONCE }, work));
await browser.close();
await stop();
console.log(`${total} pictures in ${out}, ${faulty} with faults`);
process.exitCode = faulty ? 1 : 0;
