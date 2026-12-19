/** The item at `i`, failing the test when it is missing (the project checks indexed access). */
export function nth<T>(list: readonly T[], i: number): T {
  const v = list[i];
  if (v === undefined) throw new Error(`no item at ${i}`);
  return v;
}
