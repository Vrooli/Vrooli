import { describe, expect, it } from 'vitest'
import {
  clearSunsetLocation,
  computeSunWindow,
  formatSunTime,
  getSunWindow,
  localClockWindow,
  readSunsetLocation,
  sunsetLocationKey,
  writeSunsetLocation,
} from './sun'

const london = { latitude: 51.5074, longitude: -0.1278 }
const sydney = { latitude: -33.8688, longitude: 151.2093 }

function storage() {
  const values = new Map<string, string>()
  return {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => { values.set(key, value) },
    removeItem: (key: string) => { values.delete(key) },
  }
}

describe('world sun window', () => {
  it('puts sunset earlier in winter than in summer for London', () => {
    const summer = computeSunWindow(new Date('2026-06-21T12:00:00Z'), london)
    const winter = computeSunWindow(new Date('2026-12-21T12:00:00Z'), london)
    expect(summer.polar).toBeUndefined()
    expect(summer.sunset.getUTCHours()).toBeGreaterThan(winter.sunset.getUTCHours())
    expect(Number.isFinite(summer.sunrise.getTime())).toBe(true)
    expect(summer.sunrise.getTime()).toBeLessThan(summer.sunset.getTime())
  })

  it('classifies day and night around real sunrise and sunset', () => {
    const noon = computeSunWindow(new Date('2026-06-21T12:00:00Z'), london)
    expect(noon.isNight).toBe(false)
    const late = computeSunWindow(new Date('2026-06-21T23:30:00Z'), london)
    expect(late.isNight).toBe(true)
    const morning = computeSunWindow(new Date('2026-06-21T02:00:00Z'), london)
    expect(morning.isNight).toBe(true)
    expect(computeSunWindow(new Date('2026-12-21T01:00:00Z'), sydney).isNight).toBe(false)
    expect(computeSunWindow(new Date('2026-12-21T12:00:00Z'), sydney).isNight).toBe(true)
  })

  it('falls back to local-clock hours without a location', () => {
    const day = localClockWindow(new Date(2026, 5, 21, 12, 0))
    expect(day.source).toBe('local-clock')
    expect(day.isNight).toBe(false)
    const night = localClockWindow(new Date(2026, 5, 21, 22, 0))
    expect(night.isNight).toBe(true)
    expect(getSunWindow(new Date(2026, 5, 21, 19, 0), null).isNight).toBe(true)
  })

  it('validates and clears persisted coordinates', () => {
    const store = storage()
    writeSunsetLocation(london, store)
    expect(readSunsetLocation(store)).toEqual(london)
    store.setItem(sunsetLocationKey, JSON.stringify({ latitude: 120, longitude: 0 }))
    expect(readSunsetLocation(store)).toBeNull()
    store.setItem(sunsetLocationKey, 'not-json')
    expect(readSunsetLocation(store)).toBeNull()
    writeSunsetLocation(london, store)
    clearSunsetLocation(store)
    expect(readSunsetLocation(store)).toBeNull()
    expect(writeSunsetLocation({ latitude: 5, longitude: 999 }, store)).toBe(false)
  })

  it('formats sun times canonically', () => {
    expect(formatSunTime(new Date(NaN))).toBe('unknown')
    expect(formatSunTime(new Date('2026-06-21T20:21:00Z'))).toBeTruthy()
  })
})
