const safeVariant = /^[A-Za-z0-9][A-Za-z0-9_-]*$/

export function distDirForVariant(rawVariant) {
  const variant = String(rawVariant ?? '').trim() || 'live'
  if (!safeVariant.test(variant)) {
    throw new Error(`Invalid VROOLI_VARIANT for UI artifact selection: ${variant}`)
  }
  return `./dist-${variant}`
}
