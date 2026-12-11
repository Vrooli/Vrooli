export const REQUIRED_PRESENTATIONS = Object.freeze([
  { id: 'plain-library', baseline: true },
  { id: 'horizontal-carousel', baseline: false },
  { id: 'vertical-bookstand', baseline: false },
  { id: 'room-bookshelf', baseline: false },
  { id: 'hybrid', baseline: false },
]);

export function rotatePresentationOrder(presentations, sampleIndex) {
  if (!Array.isArray(presentations) || !presentations.length) throw new Error('at least one presentation is required');
  const offset = ((sampleIndex % presentations.length) + presentations.length) % presentations.length;
  return [...presentations.slice(offset), ...presentations.slice(0, offset)];
}

/**
 * Run balanced repeated conditions sequentially. runOne owns page/context creation,
 * invokes runCondition, and closes its page/context before resolving.
 */
export async function runComparisonMatrix({ presentations = REQUIRED_PRESENTATIONS, samples = 5, runOne }) {
  if (!Number.isInteger(samples) || samples < 1) throw new Error('samples must be a positive integer');
  if (typeof runOne !== 'function') throw new Error('runOne callback is required');
  const ids = presentations.map((presentation) => presentation.id);
  if (new Set(ids).size !== ids.length) throw new Error('presentation IDs must be unique');
  if (ids.filter((id) => presentations.find((candidate) => candidate.id === id)?.baseline).length !== 1) {
    throw new Error('comparison requires exactly one plain-library baseline');
  }
  const results = [];
  for (let sampleIndex = 0; sampleIndex < samples; sampleIndex += 1) {
    const order = rotatePresentationOrder(presentations, sampleIndex);
    for (let position = 0; position < order.length; position += 1) {
      const presentation = order[position];
      results.push(await runOne({ presentation, sampleIndex, position, order: order.map((item) => item.id) }));
    }
  }
  return results;
}
