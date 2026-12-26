/**
 * Zodiac line figures for the Goals night sky. Figures are not standardized by
 * the IAU; these restrained diagrams follow the familiar Western silhouettes and
 * are decorative, not official boundaries. Coordinates are on a 0–100 grid;
 * an optional third value scales a brighter star.
 */
export type ZodiacName = "aries" | "taurus" | "gemini" | "cancer" | "leo" | "virgo" | "libra" | "scorpio" | "sagittarius" | "capricorn" | "aquarius" | "pisces";

export type Constellation = {
  stars: ReadonlyArray<readonly [number, number, number?]>;
  lines: ReadonlyArray<readonly [number, number]>;
};

/** Month-day windows (MMDD) of the conventional tropical zodiac. */
const ZODIAC_WINDOWS: ReadonlyArray<readonly [number, number, ZodiacName]> = [
  [120, 218, "aquarius"], [219, 320, "pisces"], [321, 419, "aries"],
  [420, 520, "taurus"], [521, 620, "gemini"], [621, 722, "cancer"],
  [723, 822, "leo"], [823, 922, "virgo"], [923, 1022, "libra"],
  [1023, 1121, "scorpio"], [1122, 1221, "sagittarius"], [1222, 1231, "capricorn"],
];

export function zodiacForDate(date: Date): ZodiacName {
  const key = (date.getMonth() + 1) * 100 + date.getDate();
  return ZODIAC_WINDOWS.find(([start, end]) => key >= start && key <= end)?.[2] ?? "capricorn";
}

export const CONSTELLATIONS: Record<ZodiacName, Constellation> = {
  aries: { stars: [[13, 60, 1.1], [34, 45, 1.4], [60, 39, 1.8], [78, 49, 1.2]], lines: [[0, 1], [1, 2], [2, 3]] },
  taurus: { stars: [[10, 20], [39, 48, 1.8], [52, 58, 1.3], [64, 43, 1.5], [92, 17], [43, 72], [58, 78]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [1, 5], [2, 6]] },
  gemini: { stars: [[27, 12, 1.8], [67, 14, 1.7], [32, 35], [62, 37], [25, 61], [67, 62], [14, 86], [38, 84], [57, 86], [82, 84]], lines: [[0, 2], [2, 4], [4, 6], [4, 7], [1, 3], [3, 5], [5, 8], [5, 9], [2, 3]] },
  cancer: { stars: [[48, 13, 1.4], [49, 40, 1.8], [22, 66], [70, 61], [87, 82]], lines: [[0, 1], [1, 2], [1, 3], [3, 4]] },
  leo: { stars: [[16, 57], [27, 35], [43, 23, 1.3], [52, 42, 1.8], [42, 63], [66, 72], [89, 59, 1.5]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [4, 0], [4, 5], [5, 6]] },
  virgo: { stars: [[8, 34], [29, 44], [47, 56, 1.3], [66, 44], [90, 31], [59, 72, 1.9], [45, 88], [78, 73]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [2, 5], [5, 6], [5, 7]] },
  libra: { stars: [[23, 31, 1.5], [72, 28, 1.4], [84, 68], [48, 84], [14, 64]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [4, 0], [0, 3]] },
  scorpio: { stars: [[9, 19], [25, 31], [36, 50, 1.8], [46, 65], [61, 72], [75, 67], [86, 54], [91, 38], [82, 29]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [4, 5], [5, 6], [6, 7], [7, 8]] },
  sagittarius: { stars: [[18, 59], [38, 35], [65, 37], [80, 58], [58, 67], [37, 63], [52, 49, 1.7], [73, 19], [90, 14]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [4, 5], [5, 0], [1, 6], [6, 4], [2, 7], [7, 8]] },
  capricorn: { stars: [[10, 30], [31, 47, 1.3], [51, 74], [76, 83], [91, 57], [76, 39], [45, 24]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [4, 5], [5, 6], [6, 0], [1, 6]] },
  aquarius: { stars: [[12, 21], [29, 15], [43, 26, 1.6], [58, 17], [73, 29], [57, 44], [69, 59], [60, 75], [77, 88], [42, 66]], lines: [[0, 1], [1, 2], [2, 3], [3, 4], [2, 5], [5, 6], [6, 7], [7, 8], [5, 9]] },
  pisces: { stars: [[10, 24], [23, 14], [37, 23], [25, 34], [47, 49], [62, 62], [78, 77], [91, 65], [86, 48], [72, 45]], lines: [[0, 1], [1, 2], [2, 3], [3, 0], [3, 4], [4, 5], [5, 6], [6, 7], [7, 8], [8, 9], [9, 6]] },
};
