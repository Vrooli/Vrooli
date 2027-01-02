export default async function globalTeardown() {
  try {
    await globalThis.__DEVICE_CONTROL_JOURNEY_OWNER__?.();
  } finally {
    await globalThis.__DEVICE_CONTROL_JOURNEY_SITE__?.close();
  }
}
