import { REQUIRED_TASK_VARIANTS } from './tasks.mjs';

export const DEVICE_PROFILES = Object.freeze({
  desktop: Object.freeze({
    name: 'desktop-1440x900',
    viewport: Object.freeze({ width: 1440, height: 900 }),
    deviceScaleFactor: 1,
    hasTouch: false,
    taskVariants: Object.freeze(REQUIRED_TASK_VARIANTS.filter((variant) => variant.mode !== 'touch')),
  }),
  phone: Object.freeze({
    name: 'phone-390x844',
    viewport: Object.freeze({ width: 390, height: 844 }),
    deviceScaleFactor: 3,
    hasTouch: true,
    taskVariants: REQUIRED_TASK_VARIANTS,
  }),
});

export function getDeviceProfile(name) {
  const profile = DEVICE_PROFILES[name];
  if (!profile) throw new Error(`unknown device profile "${name}"; expected desktop or phone`);
  return profile;
}

export function createContextOptions(profile) {
  if (!profile?.viewport || !Number.isFinite(profile.deviceScaleFactor)) throw new Error('valid NB8 device profile is required');
  return {
    viewport: { ...profile.viewport },
    deviceScaleFactor: profile.deviceScaleFactor,
    hasTouch: Boolean(profile.hasTouch),
    isMobile: profile.name.startsWith('phone-'),
    reducedMotion: 'no-preference',
  };
}
