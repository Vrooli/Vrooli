export function calendarCategoryHue(identity: string) {
  let hash = 0;
  for (const character of identity) hash = (hash * 31 + (character.codePointAt(0) ?? 0)) % 360;
  return `${hash}deg`;
}
