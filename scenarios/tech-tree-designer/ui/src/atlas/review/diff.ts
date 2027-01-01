export interface Row {
  mark: '+' | '-' | ' '
  text: string
}

// Bound the matrix for a large paste. A coarser replacement in the middle
// still preserves all bytes, including a change to the final newline.
export function compare(before: string, after: string): Row[] {
  const a = before ? before.split('\n') : []
  const b = after ? after.split('\n') : []
  let start = 0, endA = a.length, endB = b.length
  while (start < endA && a[start] === b[start]) start++
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--
    endB--
  }
  const output: Row[] = []
  for (let i = 0; i < start; i++) output.push({ mark: ' ', text: a[i] ?? '' })
  const width = endB - start + 1
  const total = width * (endA - start + 1)
  const costs = new Uint32Array(total < 750_000 ? total : 0)
  const position = (i: number, j: number) => (i - start) * width + j - start
  const length = (i: number, j: number) => costs[position(i, j)] ?? 0
  if (costs.length) {
    for (let i = endA - 1; i >= start; i--) {
      for (let j = endB - 1; j >= start; j--) {
        costs[position(i, j)] = a[i] === b[j]
          ? length(i + 1, j + 1) + 1
          : Math.max(length(i + 1, j), length(i, j + 1))
      }
    }
  }
  let i = start, j = start
  while (i < endA || j < endB) {
    if (i < endA && j < endB && a[i] === b[j]) {
      output.push({ mark: ' ', text: a[i++] ?? '' })
      j++
    } else if (i < endA && (j === endB || length(i + 1, j) >= length(i, j + 1))) {
      output.push({ mark: '-', text: a[i++] ?? '' })
    } else {
      output.push({ mark: '+', text: b[j++] ?? '' })
    }
  }
  for (; i < a.length; i++) output.push({ mark: ' ', text: a[i] ?? '' })
  return output
}
