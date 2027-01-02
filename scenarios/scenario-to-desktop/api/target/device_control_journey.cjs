// Drive only the selected Electron renderer. The browser behind the canvas
// must receive every action via Studio, without a second debugging connection.
const assert = require('node:assert/strict');
const { join } = require('node:path');
const { chromium } = require('../../../device-control/playwright-driver/node_modules/playwright-core');
const [endpoint, renderer, site, phase, evidence] = process.argv.slice(2);

async function exercise(page) {
  const button = name => page.getByRole('button', { name, exact: true });
  const address = page.getByLabel('Web address', { exact: true });
  const canvas = page.locator('.stage canvas');
  const shot = name => evidence && page.screenshot({ path: join(evidence, name + '.png') });
  page.setDefaultTimeout(20000);
  const failures = [];
  page.on('response', response => {
    const path = new URL(response.url()).pathname;
    if (!response.ok() || path.endsWith('/discover')) failures.push([path, response.status()]);
  });
  async function post(path, name) {
    const [response] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname.endsWith(path) && r.request().method() === 'POST'),
      button(name).click(),
    ]);
    assert(response.ok(), name + ' failed with HTTP ' + response.status());
    return response.json();
  }
  async function click(y) {
    const r = await canvas.boundingBox();
    await page.mouse.click(r.x + r.width / 2, r.y + r.height * y);
  }
  // Match an unobstructed patch of the fixture through lossy frame encoding.
  const frame = rgb => page.waitForFunction(expected => {
    const c = document.querySelector('.stage canvas');
    if (!c || c.width < 50) return false;
    const pixels = c.getContext('2d').getImageData(15, 15, 1, 1).data;
    return expected.every((n, i) => Math.abs(n - pixels[i]) < 15);
  }, rgb);
  const initial = [16, 40, 74], received = [18, 104, 89];
  async function record() {
    await button('Record').click();
    await button('Start recording').click();
    await button('Stop recording').waitFor();
  }
  async function stop() {
    const snapshot = await post('/recording/stop', 'Stop recording');
    assert.equal(snapshot.state, 'stopped');
    assert(!snapshot.interrupted);
    assert(!JSON.stringify(snapshot).includes('atlas'));
    return snapshot.events;
  }

  if (phase === 'reopen') {
    await page.getByRole('link', { name: 'Parcel tests', exact: true }).click();
    await button('Reconnect').click();
    await frame(initial);
    // A restored address is displayed only as its origin.
    assert.equal(await address.inputValue(), new URL(site).origin);
    await button('Take control').waitFor();
    await shot('restored');
    console.log('Recovered profile as an observer');
  } else {
    await button('Open a browser').click();
    await page.getByLabel('New browser name').fill('Parcel tests');
    const opened = await post('/surfaces/browser', 'Create browser');
    assert.equal(opened.provider, 'managed');
    await button('Take control').click();
    await record();
    await address.fill(site);
    await address.press('Enter');
    await frame(initial);
    await shot('fixture');
    await click(0.29);
    await page.keyboard.type('atlas', { delay: 110 });
    await click(0.49);
    await frame(received);
    await shot('received');
    const typed = (await stop()).filter(event => event.action === 'type');
    assert(typed.length && typed.every(event => event.redacted));
    console.log('Confirmed input and redaction in the stopped recording');

    // Replay only an explicit second recording with no private text.
    await page.keyboard.press('Escape');
    await button('Reload').click();
    await frame(initial);
    await record();
    await click(0.49);
    await frame(received);
    const steps = await stop();
    assert.deepEqual(steps.map(event => event.action), ['navigate', 'click']);
    assert.equal(steps[0].url, site);
    assert.equal(steps[1].selector, '#check');
    await button('Create program draft').click();
    await page.getByTestId('program-review-test').click();
    await page.getByTestId('program-review').waitFor();
    const review = await post('/review', 'Validate');
    assert(review.report.runnable);
    const approval = page.getByRole('checkbox', { name: 'I reviewed the steps and approve this one run.' });
    await approval.waitFor();
    assert(!await approval.isChecked());
    assert(!await button('Run once').isEnabled());
    await shot('review');
    await approval.check();
    const run = await post('/run', 'Run once');
    assert.equal(run.execution_id, review.approval.id);
    await page.getByText('Completed', { exact: true }).first().waitFor();
    await shot('receipt');
    console.log('Confirmed review, one-run approval and completed replay');
  }
  assert.deepEqual(failures, []);
}

async function main() {
  const app = await chromium.connectOverCDP(endpoint);
  try {
    const pages = app.contexts().flatMap(context => context.pages()).filter(page => page.url() === renderer);
    assert.equal(pages.length, 1);
    await exercise(pages[0]);
  } finally {
    await app.close();
  }
}
main().catch(error => {
  console.error(error.message);
  process.exitCode = 1;
});
