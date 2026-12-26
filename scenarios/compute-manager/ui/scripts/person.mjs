/** Someone who works the app only by what is on the screen. */
const plain = (text) => text.replace(/[’‘]/g, "'").replace(/\s+/g, " ");
const escaped = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace(/'/g, "[’']");

/** How many checks were made, and how many failed. */
export const tally = { checks: 0, failures: 0 };

export class Person {
  constructor(page, story, size) {
    Object.assign(this, { page, story, size });
  }

  ok(what, good, seen = "") {
    tally.checks += 1;
    if (good) return;
    tally.failures += 1;
    console.log(`FAIL ${this.size} ${this.story}: ${what}${seen ? ` (${seen})` : ""}`);
  }

  /** The panel in front when there is one, else the page. */
  get front() {
    return this.page.locator("[role=dialog]:visible").last().or(this.page.locator("body:not(:has([role=dialog]:not([hidden] *)))"));
  }

  async words(where = this.page.locator("body")) {
    return plain(await where.innerText());
  }

  async see(what, wanted, { never = [], where, within = 9000 } = {}) {
    const until = Date.now() + within;
    let missing;
    do {
      const text = await this.words(where).catch(() => "");
      missing = [...wanted.filter((word) => !text.includes(word)), ...never.filter((word) => text.includes(word)).map((word) => `not ${word}`)];
      if (missing.length) await this.page.waitForTimeout(60);
    } while (missing.length && Date.now() < until);
    this.ok(what, missing.length === 0, missing.join(" | "));
  }

  /** From the moment a page says one thing, it may not say the other with it. */
  async neverWith(what, shown, never, { where, within = 9000 } = {}) {
    const until = Date.now() + within;
    let text;
    do {
      text = await this.words(where).catch(() => "");
      if (!text.includes(shown)) await this.page.waitForTimeout(30);
    } while (!text.includes(shown) && Date.now() < until);
    this.ok(what, text.includes(shown) && !text.includes(never), text.includes(shown) ? `not ${never}` : shown);
  }

  control(name, { role = "button", where = this.front, exact = false } = {}) {
    const wanted = name instanceof RegExp ? name : new RegExp(exact ? `^${escaped(name)}$` : escaped(name));
    return where.getByRole(role, { name: wanted }).filter({ visible: true }).first();
  }

  async tap(name, options) {
    await this.control(name, options).click({ timeout: 6000 });
  }

  goTo(page) {
    return this.tap(page, { role: "link", where: this.page.getByTestId("layout-navigation"), exact: true });
  }

  async open(computer) {
    await this.goTo("Computers");
    await this.tap(computer, { role: "link", where: this.page.getByTestId("home-computers") });
    await this.see(`${computer} opens`, [computer], { where: this.page.locator("h1") });
  }

  async slide(label, value) {
    const slider = this.control(label, { role: "slider" });
    await slider.fill(String(value));
    await slider.press("Shift");
  }

  /** Opens an account that only lets us look, and comes back. */
  async allow(provider) {
    await this.tap(`Allow changes at ${provider}`);
    await this.tap("Save", { exact: true });
    await this.tap("Enter the key");
    await this.see("and back to what they were doing", ["You stop paying"], { where: this.front, within: 15_000 });
  }

  async escape() {
    await this.page.keyboard.press("Escape");
  }
}
