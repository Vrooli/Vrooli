// A pattern is the dots it visits, numbered 1 to 9 from the top left.
export const dots = [1, 2, 3, 4, 5, 6, 7, 8, 9];
export const at = (dot: number) => ({ x: ((dot - 1) % 3) * 40 + 20, y: Math.floor((dot - 1) / 3) * 40 + 20 });

// A lock screen adds the dot a straight stroke passes over, so 1 to 3 is 1, 2, 3.
export function extend(path: string, dot: number) {
  if (path.includes(String(dot))) return path;
  const last = Number(path.at(-1));
  if (last) {
    const [a, b] = [at(last), at(dot)];
    const between = dots.find((d) => at(d).x * 2 === a.x + b.x && at(d).y * 2 === a.y + b.y);
    if (between && !path.includes(String(between))) path += String(between);
  }
  return path + String(dot);
}
