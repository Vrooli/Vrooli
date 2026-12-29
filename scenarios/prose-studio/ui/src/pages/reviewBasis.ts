/** A small glyph that says who produced a reading, so AI and operator numbers never blur. */
export function basisGlyph(judge?: string, basis?: string | null): string {
  if (judge) {
    if (judge.startsWith("critic:check-")) return "⚙";
    if (judge.startsWith("critic:")) return "✦";
    return "★";
  }
  if (basis === "check") return "⚙";
  if (basis === "operator") return "★";
  if (basis === "critic") return "✦";
  return "•";
}
