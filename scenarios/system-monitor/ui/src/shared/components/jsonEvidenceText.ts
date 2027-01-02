export const EVIDENCE_TEXT_PART_SIZE = 16 * 1024;

/** Insert whitespace only outside strings; preserve numbers, keys and duplicate fields. */
export function formatJsonEvidence(value: string): string {
  try { JSON.parse(value); } catch { return value; }
  const chunks: string[] = [];
  let depth = 0, inString = false, escaped = false, segmentStart = 0;
  const indent = () => '  '.repeat(depth);
  for (let index = 0; index < value.length; index += 1) {
    const character = value.charAt(index);
    if (inString) {
      if (escaped) escaped = false;
      else if (character === '\\') escaped = true;
      else if (character === '"') inString = false;
    } else if (character === '"') inString = true;
    else if (character === '{' || character === '[') {
      chunks.push(value.slice(segmentStart, index), `${character}\n`);
      depth += 1;
      chunks.push(indent());
      segmentStart = index + 1;
    } else if (character === '}' || character === ']') {
      chunks.push(value.slice(segmentStart, index), `\n${indent()}${character}`);
      depth = Math.max(0, depth - 1);
      segmentStart = index + 1;
    } else if (character === ',') {
      chunks.push(value.slice(segmentStart, index), `,\n${indent()}`);
      segmentStart = index + 1;
    } else if (character === ':') {
      chunks.push(value.slice(segmentStart, index), ': ');
      segmentStart = index + 1;
    } else if (/\s/.test(character)) {
      chunks.push(value.slice(segmentStart, index));
      segmentStart = index + 1;
    }
  }
  chunks.push(value.slice(segmentStart));
  return chunks.join('');
}
