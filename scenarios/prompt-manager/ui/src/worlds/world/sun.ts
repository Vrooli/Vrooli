/**
 * Local sunrise/sunset calculation and opt-in location storage for world
 * appearance. Nothing leaves the browser; coordinates are only used locally to
 * decide whether the current time is night. When no location has been shared,
 * a conservative local-clock fallback keeps sunset mode usable.
 */

export interface SunsetLocation {
  latitude: number
  longitude: number
}

export type SunsetSource = 'location' | 'local-clock'

export interface SunWindow {
  source: SunsetSource
  sunrise: Date
  sunset: Date
  isNight: boolean
  now: Date
  polar?: 'day' | 'night'
}

export const sunsetLocationKey = 'prompt-manager.sunset-location.v1'

const dayMs = 86400000
const rad = Math.PI / 180
const J1970 = 2440588
const J2000 = 2451545
const orbitalE = rad * 23.4397
const sunriseAltitude = rad * -0.833

function toJulian(date: Date) { return date.valueOf() / dayMs - 0.5 + J1970 }
function fromJulian(julian: number) { return new Date((julian + 0.5 - J1970) * dayMs) }
function toDays(date: Date) { return toJulian(date) - J2000 }
function solarMeanAnomaly(days: number) { return rad * (357.5291 + 0.98560028 * days) }
function eclipticLongitude(meanAnomaly: number) {
  const center = rad * (1.9148 * Math.sin(meanAnomaly) + 0.02 * Math.sin(2 * meanAnomaly) + 0.0003 * Math.sin(3 * meanAnomaly))
  const perihelion = rad * 102.9372
  return meanAnomaly + center + perihelion + Math.PI
}
function declination(eclipticLon: number) { return Math.asin(Math.sin(orbitalE) * Math.sin(eclipticLon)) }
function julianCycle(days: number, longitudeWest: number) { return Math.round(days - 0.0009 - longitudeWest / (2 * Math.PI)) }
function approxTransit(hourAngle: number, longitudeWest: number, cycle: number) { return 0.0009 + (hourAngle + longitudeWest) / (2 * Math.PI) + cycle }
function solarTransitJulian(ds: number, meanAnomaly: number, eclipticLon: number) {
  return J2000 + ds + 0.0053 * Math.sin(meanAnomaly) - 0.0069 * Math.sin(2 * eclipticLon)
}
function hourAngle(altitude: number, latitude: number, declinationValue: number) {
  const cos = (Math.sin(altitude) - Math.sin(latitude) * Math.sin(declinationValue)) /
    (Math.cos(latitude) * Math.cos(declinationValue))
  return Math.acos(cos)
}
function setJulian(altitude: number, longitudeWest: number, latitude: number, declinationValue: number,
  cycle: number, meanAnomaly: number, eclipticLon: number) {
  const angle = hourAngle(altitude, latitude, declinationValue)
  const transit = approxTransit(angle, longitudeWest, cycle)
  return solarTransitJulian(transit, meanAnomaly, eclipticLon)
}

function localMidnight(date: Date) {
  const day = new Date(date)
  day.setHours(0, 0, 0, 0)
  return day
}

export function localClockWindow(now = new Date()): SunWindow {
  const sunrise = localMidnight(now)
  sunrise.setHours(6, 0, 0, 0)
  const sunset = localMidnight(now)
  sunset.setHours(18, 0, 0, 0)
  const time = now.getTime()
  return { source: 'local-clock', sunrise, sunset, isNight: time < sunrise.getTime() || time >= sunset.getTime(), now }
}

export function computeSunWindow(now: Date, location: SunsetLocation): SunWindow {
  if (!Number.isFinite(location.latitude) || !Number.isFinite(location.longitude) ||
      Math.abs(location.latitude) > 90 || Math.abs(location.longitude) > 180) {
    return localClockWindow(now)
  }
  const longitudeWest = rad * -location.longitude
  const latitude = rad * location.latitude
  const days = toDays(now)
  const cycle = julianCycle(days, longitudeWest)
  const ds = approxTransit(0, longitudeWest, cycle)
  const meanAnomaly = solarMeanAnomaly(ds)
  const eclipticLon = eclipticLongitude(meanAnomaly)
  const declinationValue = declination(eclipticLon)
  const noonJulian = solarTransitJulian(ds, meanAnomaly, eclipticLon)
  const noon = fromJulian(noonJulian)
  const cosHourAngle = (Math.sin(sunriseAltitude) - Math.sin(latitude) * Math.sin(declinationValue)) /
    (Math.cos(latitude) * Math.cos(declinationValue))
  if (!Number.isFinite(cosHourAngle) || cosHourAngle < -1 || cosHourAngle > 1) {
    // Polar summer or winter: the sun stays above/below the horizon all day.
    const polar: 'day' | 'night' = cosHourAngle < -1 ? 'day' : 'night'
    return { source: 'location', sunrise: noon, sunset: noon, isNight: polar === 'night', now, polar }
  }
  const setJ = setJulian(sunriseAltitude, longitudeWest, latitude, declinationValue, cycle, meanAnomaly, eclipticLon)
  const sunriseJ = noonJulian - (setJ - noonJulian)
  const sunrise = fromJulian(sunriseJ)
  const sunset = fromJulian(setJ)
  const time = now.getTime()
  return {
    source: 'location',
    sunrise,
    sunset,
    isNight: time < sunrise.getTime() || time >= sunset.getTime(),
    now,
  }
}

export function getSunWindow(now = new Date(), location: SunsetLocation | null = null): SunWindow {
  if (!location) return localClockWindow(now)
  try {
    return computeSunWindow(now, location)
  } catch {
    return localClockWindow(now)
  }
}

export function formatSunTime(date: Date): string {
  if (!Number.isFinite(date.getTime())) return 'unknown'
  return date.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
}

export function readSunsetLocation(storage?: Pick<Storage, 'getItem'>): SunsetLocation | null {
  try {
    const store = storage ?? (typeof window !== 'undefined' ? window.localStorage : null)
    if (!store) return null
    const raw = store.getItem(sunsetLocationKey)
    if (!raw) return null
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object') return null
    const record = parsed as Record<string, unknown>
    const latitude = Number(record.latitude)
    const longitude = Number(record.longitude)
    if (!Number.isFinite(latitude) || !Number.isFinite(longitude) ||
        Math.abs(latitude) > 90 || Math.abs(longitude) > 180) return null
    return { latitude, longitude }
  } catch {
    return null
  }
}

export function writeSunsetLocation(location: SunsetLocation, storage?: Pick<Storage, 'setItem'>): boolean {
  try {
    const store = storage ?? (typeof window !== 'undefined' ? window.localStorage : null)
    if (!store || !Number.isFinite(location.latitude) || !Number.isFinite(location.longitude) ||
        Math.abs(location.latitude) > 90 || Math.abs(location.longitude) > 180) return false
    store.setItem(sunsetLocationKey, JSON.stringify({ latitude: location.latitude, longitude: location.longitude }))
    return true
  } catch {
    return false
  }
}

export function clearSunsetLocation(storage?: Pick<Storage, 'removeItem'>): void {
  try {
    const store = storage ?? (typeof window !== 'undefined' ? window.localStorage : null)
    store?.removeItem(sunsetLocationKey)
  } catch { /* Storage may be unavailable. */ }
}
