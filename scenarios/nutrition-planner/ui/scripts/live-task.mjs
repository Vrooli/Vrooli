// Deterministic live-sync proof for two already-open authenticated views of the
// same fresh workspace. All writes go through the real UI or the same-origin
// authenticated Connect API; changes are observed without reloading or
// manually refreshing either view.
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";

const TIMEOUT = 20_000;
const groceriesRoot = '[data-testid="page-groceries"]';

function stage(name) {
  console.log("[live-task] " + name);
}

async function callApi(page, method, input = {}) {
  return page.evaluate(async ({ method, input }) => {
    const response = await fetch("/vrooli.nutrition_planner.v1." + method, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Connect-Protocol-Version": "1" },
      body: JSON.stringify(input),
    });
    const body = await response.text();
    if (!response.ok) throw new Error(`${method} returned ${response.status}: ${body.slice(0, 240)}`);
    return body ? JSON.parse(body) : {};
  }, { method, input });
}

async function showGroceries(page) {
  const onGroceries = () => new URL(page.url()).pathname.endsWith("/groceries");
  if (!onGroceries()) {
    const link = page.getByRole("link", { name: "Groceries", exact: true });
    await link.waitFor({ state: "visible", timeout: TIMEOUT });
    await link.click({ timeout: TIMEOUT });
    await page.waitForURL((url) => url.pathname.endsWith("/groceries"), { timeout: TIMEOUT });
  }
  const root = page.locator(groceriesRoot);
  await root.waitFor({ state: "visible", timeout: TIMEOUT });
  await page.getByRole("heading", { name: "Groceries", exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
  await page.getByRole("button", { name: "Add item", exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
  return root;
}

async function waitForSubscription(page) {
  // An authenticated long-poll with a cursor means the app has already
  // accepted a server cursor and is now watching the persisted dataset.
  await page.waitForRequest((request) => {
    if (request.method() !== "POST") return false;
    const url = new URL(request.url());
    return url.pathname.endsWith("/vrooli.live_change.v1.ChangeFeedService/WatchChanges") && Boolean(request.postDataJSON()?.after);
  }, { timeout: TIMEOUT });
}

function markerLocator(page, label) {
  return page.locator(groceriesRoot).getByRole("heading", { name: label, exact: true });
}

async function waitForMarker(page, label) {
  const marker = markerLocator(page, label);
  await marker.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await marker.count(), 1, `expected exactly one rendered marker for ${label}`);
  assert.equal((await marker.textContent()).trim(), label, `unexpected rendered marker for ${label}`);
  return marker;
}

async function assertMarkerAbsent(page, label) {
  assert.equal(await markerLocator(page, label).count(), 0, `marker rendered before catch-up: ${label}`);
}

async function addManualItem(page, label, { offline = false } = {}) {
  await page.getByRole("button", { name: "Add item", exact: true }).click({ timeout: TIMEOUT });
  await page.getByRole("textbox", { name: "Item name", exact: true }).fill(label, { timeout: TIMEOUT });
  await page.getByRole("textbox", { name: "Quantity", exact: true }).fill("2", { timeout: TIMEOUT });
  await page.getByRole("textbox", { name: "Unit", exact: true }).fill("bottle", { timeout: TIMEOUT });
  await page.getByRole("combobox", { name: "Aisle", exact: true }).selectOption("household", { timeout: TIMEOUT });
  const save = offline
    ? page.getByRole("button", { name: "Save on this device", exact: true })
    : page.getByRole("button", { name: "Save item", exact: true });
  if (offline) await save.waitFor({ state: "visible", timeout: TIMEOUT });
  await save.click({ timeout: TIMEOUT });
}

function lineLocator(page, label) {
  return page.locator(groceriesRoot).locator("li").filter({
    has: page.getByRole("heading", { name: label, exact: true }),
  });
}

async function installPurchaseDraft(page, label, value) {
  const line = lineLocator(page, label);
  await line.locator("summary").click({ timeout: TIMEOUT });
  const input = line.getByLabel(`Actual quantity ${label}`, { exact: true });
  await input.fill(value, { timeout: TIMEOUT });
  assert.equal(await input.inputValue({ timeout: TIMEOUT }), value, "purchase draft was not recorded");
  return input;
}

async function assertDraft(input, expected, when) {
  assert.equal(await input.inputValue({ timeout: TIMEOUT }), expected, `purchase draft changed ${when}`);
}

async function assertPreviewHasOne(page, workspaceId, lineKey, label) {
  const preview = await callApi(page, "planning.PlanningService/GetShoppingPreview", {
    workspaceId,
    expectedRevision: "-1",
  });
  const lines = preview.lines ?? [];
  const byKey = lines.filter((line) => line.key === lineKey);
  const byLabel = lines.filter((line) => line.label === label);
  assert.equal(byKey.length, 1, `expected exactly one stored line for ${label} by key`);
  assert.equal(byLabel.length, 1, `expected exactly one stored line for ${label} by label`);
  assert.equal(byKey[0].label, label, `unexpected stored label for ${label}`);
  assert.equal(byKey[0].manual, true, `stored line for ${label} is not a manual item`);
  return byKey[0];
}

export async function liveTask(first, second, { disconnectOnLoss = false } = {}) {
  const marker = randomBytes(6).toString("hex");
  const labels = {
    api: `Live proof ${marker} api`,
    first: `Live proof ${marker} first`,
    second: `Live proof ${marker} second`,
    offline: `Live proof ${marker} offline`,
    lost: `Live proof ${marker} lost`,
  };

  stage("groceries");
  await Promise.all([showGroceries(first), showGroceries(second)]);

  stage("workspace");
  const [firstWorkspaces, secondWorkspaces] = await Promise.all([
    callApi(first, "workspace.WorkspaceService/ListWorkspaces"),
    callApi(second, "workspace.WorkspaceService/ListWorkspaces"),
  ]);
  const firstWorkspace = firstWorkspaces.workspaces?.[0];
  const secondWorkspace = secondWorkspaces.workspaces?.[0];
  assert.ok(firstWorkspace, "expected a workspace in the first view");
  assert.ok(secondWorkspace, "expected a workspace in the second view");
  assert.equal(firstWorkspace.id, secondWorkspace.id, "the two views must share one workspace");
  const workspaceId = firstWorkspace.id;

  stage("subscribe");
  await Promise.all([waitForSubscription(first), waitForSubscription(second)]);

  stage("api-write");
  await callApi(first, "planning.PlanningService/AddManualShoppingItem", {
    workspaceId,
    lineKey: `manual:${marker}-api`,
    label: labels.api,
    amount: "2",
    unit: "bottle",
    aisle: "household",
  });
  const apiAckAt = Date.now();
  const [apiFirstVisibleMs, apiSecondVisibleMs] = await Promise.all([
    waitForMarker(first, labels.api).then(() => Date.now() - apiAckAt),
    waitForMarker(second, labels.api).then(() => Date.now() - apiAckAt),
  ]);

  stage("ui-first");
  const firstStartedAt = Date.now();
  await addManualItem(first, labels.first);
  const firstUiRemoteVisibleMs = await waitForMarker(second, labels.first).then(() => Date.now() - firstStartedAt);
  await waitForMarker(first, labels.first);

  stage("draft");
  const draftInput = await installPurchaseDraft(first, labels.api, "3");

  stage("ui-second");
  const secondStartedAt = Date.now();
  await addManualItem(second, labels.second);
  const secondUiRemoteVisibleMs = await waitForMarker(first, labels.second).then(() => Date.now() - secondStartedAt);
  await waitForMarker(second, labels.second);
  await assertDraft(draftInput, "3", "after a live update");

  stage("lost-response");
  const routePattern = /\/vrooli\.nutrition_planner\.v1\.planning\.PlanningService\/AddManualShoppingItem$/;
  const syntheticRequests = [];
  const retryRequests = [];
  // A live refresh can start a retry before the browser paints the error.
  // Hold that retry at the network boundary until both clients have been
  // checked. The UI and the outbox still decide when to attempt it.
  const retryStarted = Promise.withResolvers();
  const allowRetry = Promise.withResolvers();
  let dropped = false;
  let committedStatus;
  let commitError;
  const dropFirstSyntheticResponse = async (route) => {
    let body;
    try { body = route.request().postDataJSON(); }
    catch { body = undefined; }
    if (!body || body.label !== labels.lost) {
      await route.continue();
      return;
    }
    syntheticRequests.push({
      lineKey: body.lineKey,
      label: body.label,
      amount: body.amount,
      unit: body.unit,
      aisle: body.aisle,
    });
    if (!dropped) {
      dropped = true;
      try {
        const response = await route.fetch();
        committedStatus = response.status();
      } catch (error) {
        commitError = error;
      }
      // Only the acknowledgment disappears. The other client must be
      // able to observe the commit while the sender still has it queued.
      if (disconnectOnLoss) await second.context().setOffline(true);
      await route.abort();
      return;
    }
    retryRequests.push(route.request());
    retryStarted.resolve();
    await allowRetry.promise;
    await route.continue();
  };
  await second.route(routePattern, dropFirstSyntheticResponse);
  let lostLineKey;
  try {
    await addManualItem(second, labels.lost);
    const outbox = second.locator('section[aria-label="Pending items"]');
    await outbox.waitFor({ state: "visible", timeout: TIMEOUT });
    await outbox.getByText(labels.lost, { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
    await outbox.getByText("Saved on this device", { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
    const retryNotice = second.locator(groceriesRoot).getByText(
      "Some pending items could not be synced. Try again when connected.",
      { exact: true },
    ).waitFor({ state: "visible", timeout: TIMEOUT });
    if (disconnectOnLoss) await retryNotice;
    else await Promise.race([retryNotice, retryStarted.promise]);
    assert.equal(dropped, true, "the synthetic submission was not intercepted");
    assert.equal(commitError, undefined, "the first successful commit failed");
    assert.equal(committedStatus, 200, "the first successful commit was not accepted");
    assert.equal(syntheticRequests.length - retryRequests.length, 1, "expected one lost submission before recovery");
    lostLineKey = syntheticRequests[0]?.lineKey;
    assert.equal(typeof lostLineKey, "string", "the synthetic submission did not include a lineKey");
    assert.match(lostLineKey, /^manual:[\w-]+$/, "unexpected synthetic lineKey");
    const pendingKey = `nooch.manual-shopping.v1:${encodeURIComponent(workspaceId)}:${lostLineKey}`;
    const pending = await second.evaluate((key) => {
      const raw = localStorage.getItem(key);
      return raw ? JSON.parse(raw) : undefined;
    }, pendingKey);
    assert.equal(pending?.status, "sent", "the committed item was not retained as pending");
    assert.equal(pending?.item?.lineKey, lostLineKey, "the pending entry lost its submission identity");
    assert.equal(pending?.item?.label, labels.lost, "the pending entry lost its label");

    stage("lost-response-recover");
    await waitForMarker(first, labels.lost);
    await assertPreviewHasOne(first, workspaceId, lostLineKey, labels.lost);
    allowRetry.resolve();
    // A refresh delivered by the feed can recover the outbox automatically.
    // If an item remains pending, use its ordinary retry button once.
    if (disconnectOnLoss) {
      await second.waitForFunction(() => !navigator.onLine, undefined, { timeout: TIMEOUT });
      await second.context().setOffline(false);
    } else if (syntheticRequests.length === 1 && await outbox.isVisible()) {
      const retry = second.getByRole("button", { name: "Retry syncing items", exact: true });
      try { await retry.click({ timeout: 1500 }); }
      catch (error) { if (syntheticRequests.length !== 2) throw error; }
    }
    await outbox.waitFor({ state: "hidden", timeout: TIMEOUT });
    if (!disconnectOnLoss) assert.equal(retryRequests.length, 1, "expected exactly one retry");
    for (const attempt of syntheticRequests.slice(1)) {
      assert.deepEqual(attempt, syntheticRequests[0], "retry changed the submission");
    }
    const successes = [];
    for (const request of retryRequests) {
      const response = await request.response();
      if (response) successes.push(response.status());
      else assert.ok(disconnectOnLoss && request.failure(), "unexpected lost retry");
    }
    assert.deepEqual(successes, [200], "expected exactly one acknowledged retry");
    await Promise.all([waitForMarker(first, labels.lost), waitForMarker(second, labels.lost)]);
    await Promise.all([
      assertPreviewHasOne(first, workspaceId, lostLineKey, labels.lost),
      assertPreviewHasOne(second, workspaceId, lostLineKey, labels.lost),
    ]);
    assert.equal(
      await second.evaluate((key) => localStorage.getItem(key), pendingKey),
      null,
      "the acknowledged pending entry was not removed",
    );
    await assertDraft(draftInput, "3", "after lost-response recovery");
  } finally {
    allowRetry.resolve();
    if (disconnectOnLoss) await second.context().setOffline(false).catch(() => undefined);
    await second.unroute(routePattern, dropFirstSyntheticResponse).catch(() => undefined);
  }

  stage("offline");
  let offlineReconnectToVisibleMs;
  try {
    await first.context().setOffline(true);
    await first.waitForFunction(() => navigator.onLine === false, undefined, { timeout: TIMEOUT });
    await addManualItem(first, labels.offline, { offline: true });
    const outbox = first.locator('section[aria-label="Pending items"]');
    await outbox.waitFor({ state: "visible", timeout: TIMEOUT });
    await outbox.getByText(labels.offline, { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
    await assertMarkerAbsent(first, labels.offline);
    await assertMarkerAbsent(second, labels.offline);
  } finally {
    await first.context().setOffline(false).catch(() => undefined);
  }
  const reconnectAt = Date.now();
  await waitForMarker(second, labels.offline);
  offlineReconnectToVisibleMs = Date.now() - reconnectAt;
  await waitForMarker(first, labels.offline);
  await first.locator('section[aria-label="Pending items"]').waitFor({ state: "hidden", timeout: TIMEOUT });
  await assertDraft(draftInput, "3", "after offline catch-up");

  stage("done");
  return {
    apiAckToVisibleMs: Math.max(apiFirstVisibleMs, apiSecondVisibleMs),
    apiAckToFirstVisibleMs: apiFirstVisibleMs,
    apiAckToSecondVisibleMs: apiSecondVisibleMs,
    userWriteToRemoteVisibleMs: Math.max(firstUiRemoteVisibleMs, secondUiRemoteVisibleMs),
    firstUiWriteToRemoteVisibleMs: firstUiRemoteVisibleMs,
    secondUiWriteToRemoteVisibleMs: secondUiRemoteVisibleMs,
    offlineReconnectToVisibleMs,
    draftPreserved: true,
    lostResponseRecovered: true,
    disconnectOnLoss,
    acknowledgedRetries: 1,
    matchingPersistedItems: 1,
    lostResponseCommittedStatus: committedStatus,
    lostResponseAttempts: syntheticRequests.length,
    lostResponseLineKey: lostLineKey,
    markers: { api: true, first: true, second: true, lost: true, offline: true },
  };
}
