import type { BehaviorSettings, BrowserProfile, ProfilePreset, ResolvedBrowserProfile } from '../types/browser-profile';

// Only explicit timing preferences change input pacing. A viewer or recording
// can never enable a different page script, identity or network policy.
const defaults: Required<BehaviorSettings> = {
  typing_delay_min: 0,
  typing_delay_max: 0,
  typing_start_delay_min: 0,
  typing_start_delay_max: 0,
  typing_paste_threshold: 0,
  typing_variance_enabled: false,
  mouse_movement_style: 'linear',
  mouse_jitter_amount: 0,
  click_delay_min: 0,
  click_delay_max: 0,
  scroll_style: 'smooth',
  scroll_speed_min: 100,
  scroll_speed_max: 300,
  micro_pause_enabled: false,
  micro_pause_min_ms: 0,
  micro_pause_max_ms: 0,
  micro_pause_frequency: 0,
};

const timings: Record<ProfilePreset, BehaviorSettings> = {
  none: {},
  fast: {
    typing_delay_min: 10,
    typing_delay_max: 30,
    typing_start_delay_min: 10,
    typing_start_delay_max: 30,
    typing_paste_threshold: 100, // Paste text longer than 100 chars
    typing_variance_enabled: true,
    mouse_movement_style: 'linear',
    click_delay_min: 20,
    click_delay_max: 50,
    micro_pause_enabled: false,
  },
  balanced: {
    typing_delay_min: 30,
    typing_delay_max: 80,
    typing_start_delay_min: 50,
    typing_start_delay_max: 150,
    typing_paste_threshold: 150, // Paste text longer than 150 chars
    typing_variance_enabled: true,
    mouse_movement_style: 'bezier',
    click_delay_min: 50,
    click_delay_max: 150,
    micro_pause_enabled: true,
    micro_pause_min_ms: 100,
    micro_pause_max_ms: 400,
    micro_pause_frequency: 0.08,
  },
};

export function mergeWithPreset(profile?: BrowserProfile): ResolvedBrowserProfile {
  return {
    fingerprint: {
      viewport_width: 1280,
      viewport_height: 720,
      device_scale_factor: 2,
      user_agent: '',
      locale: '',
      timezone_id: '',
      geolocation_enabled: false,
      latitude: 0,
      longitude: 0,
      accuracy: 100,
      color_scheme: 'light',
      ...profile?.fingerprint,
    },
    behavior: { ...defaults, ...timings[profile?.preset ?? 'none'], ...profile?.behavior },
    proxy: { enabled: false, server: '', bypass: '', username: '', password: '', ...profile?.proxy },
  };
}
