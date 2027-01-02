// Chromium runs as a child of a service. Inheriting that service's tokens,
// proxy credentials, integration keys or linker overrides is unnecessary.
const runtimeKeys = [
  'PATH', 'HOME', 'LANG', 'TZ', 'LC_ALL', 'LC_CTYPE', 'TMPDIR', 'TEMP', 'TMP',
  'DISPLAY', 'XAUTHORITY', 'WAYLAND_DISPLAY', 'XDG_RUNTIME_DIR', 'PULSE_SERVER',
  'PIPEWIRE_REMOTE', 'SystemRoot', 'LOCALAPPDATA', 'APPDATA', 'USERPROFILE',
];

export function browserEnvironment(source = process.env): Record<string, string> {
  const variables: Record<string, string> = {};
  for (const key of runtimeKeys) {
    const value = source[key];
    if (value) variables[key] = value;
  }
  // The Go supervisor strips overrides and validates the helper's owner,
  // permissions and parent directories before passing it to the driver.
  const helper = source.CHROME_DEVEL_SANDBOX;
  if (process.platform === 'linux' && helper && (
    helper === '/opt/google/chrome/chrome-sandbox' || helper === '/usr/lib/chromium/chrome-sandbox'
  )) {
    variables.CHROME_DEVEL_SANDBOX = helper;
  }
  return variables;
}
