// Standalone driver journeys have no deployed owner, project or API target.
import { startJourneySite } from '../../../fixtures/journey-site/server.mjs';

export default async function fixtureSetup() {
  delete process.env.DEVICE_CONTROL_TEST_JOURNEY_API;
  delete process.env.DEVICE_CONTROL_TEST_JOURNEY_KEY;
  delete process.env.DEVICE_CONTROL_TEST_JOURNEY_ROOT;
  const site = await startJourneySite();
  globalThis.__DEVICE_CONTROL_JOURNEY_SITE__ = site;
  process.env.DEVICE_CONTROL_TEST_SITE = site.origin;
}
