/** Column-major 4x4 matrices, only the ones the house needs. */
import type { Vec3 } from '../color.js';

export type Mat4 = Float32Array;

export const M4 = {
  mul(a: Mat4, b: Mat4): Mat4 {
    const o = new Float32Array(16);
    for (let i = 0; i < 4; i++)
      for (let j = 0; j < 4; j++) {
        let s = 0;
        for (let k = 0; k < 4; k++) s += a[k * 4 + j]! * b[i * 4 + k]!;
        o[i * 4 + j] = s;
      }
    return o;
  },
  id: (): Mat4 => new Float32Array([1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]),
  /** Place, size, turn about the upright, tilt. */
  make(x: number, y: number, z: number, s = 1, ry = 0, rz = 0): Mat4 {
    const c = Math.cos(ry);
    const n = Math.sin(ry);
    const d = Math.cos(rz);
    const e = Math.sin(rz);
    return new Float32Array([c * d * s, e * s, -n * d * s, 0, -c * e * s, d * s, n * e * s, 0, n * s, 0, c * s, 0, x, y, z, 1]);
  },
  look(e: Vec3, t: Vec3): Mat4 {
    let zx = e[0] - t[0];
    let zy = e[1] - t[1];
    let zz = e[2] - t[2];
    let l = Math.hypot(zx, zy, zz);
    zx /= l;
    zy /= l;
    zz /= l;
    let xx = zz;
    let xz = -zx;
    l = Math.hypot(xx, xz);
    xx /= l;
    xz /= l;
    const yx = zy * xz;
    const yy = zz * xx - zx * xz;
    const yz = -zy * xx;
    return new Float32Array([xx, yx, zx, 0, 0, yy, zy, 0, xz, yz, zz, 0, -(xx * e[0] + xz * e[2]), -(yx * e[0] + yy * e[1] + yz * e[2]), -(zx * e[0] + zy * e[1] + zz * e[2]), 1]);
  },
  persp(f: number, aspect: number, near: number, far: number, shiftX: number, shiftY: number): Mat4 {
    const t = 1 / Math.tan(f / 2);
    return new Float32Array([t / aspect, 0, 0, 0, 0, t, 0, 0, -shiftX, -shiftY, (far + near) / (near - far), -1, 0, 0, (2 * far * near) / (near - far), 0]);
  },
  ortho(w: number, h: number, near: number, far: number): Mat4 {
    return new Float32Array([1 / w, 0, 0, 0, 0, 1 / h, 0, 0, 0, 0, -2 / (far - near), 0, 0, 0, -(far + near) / (far - near), 1]);
  },
  inv(m: Mat4): Mat4 {
    const [a0, a1, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14, a15] = m as unknown as number[] as [number, number, number, number, number, number, number, number, number, number, number, number, number, number, number, number];
    const b0 = a0 * a5 - a1 * a4;
    const b1 = a0 * a6 - a2 * a4;
    const b2 = a0 * a7 - a3 * a4;
    const b3 = a1 * a6 - a2 * a5;
    const b4 = a1 * a7 - a3 * a5;
    const b5 = a2 * a7 - a3 * a6;
    const b6 = a8 * a13 - a9 * a12;
    const b7 = a8 * a14 - a10 * a12;
    const b8 = a8 * a15 - a11 * a12;
    const b9 = a9 * a14 - a10 * a13;
    const b10 = a9 * a15 - a11 * a13;
    const b11 = a10 * a15 - a11 * a14;
    const d = 1 / (b0 * b11 - b1 * b10 + b2 * b9 + b3 * b8 - b4 * b7 + b5 * b6);
    return new Float32Array([
      (a5 * b11 - a6 * b10 + a7 * b9) * d, (a2 * b10 - a1 * b11 - a3 * b9) * d, (a13 * b5 - a14 * b4 + a15 * b3) * d, (a10 * b4 - a9 * b5 - a11 * b3) * d,
      (a6 * b8 - a4 * b11 - a7 * b7) * d, (a0 * b11 - a2 * b8 + a3 * b7) * d, (a14 * b2 - a12 * b5 - a15 * b1) * d, (a8 * b5 - a10 * b2 + a11 * b1) * d,
      (a4 * b10 - a5 * b8 + a7 * b6) * d, (a1 * b8 - a0 * b10 - a3 * b6) * d, (a12 * b4 - a13 * b2 + a15 * b0) * d, (a9 * b2 - a8 * b4 - a11 * b0) * d,
      (a5 * b7 - a4 * b9 - a6 * b6) * d, (a0 * b9 - a1 * b7 + a2 * b6) * d, (a13 * b1 - a12 * b3 - a14 * b0) * d, (a8 * b3 - a9 * b1 + a10 * b0) * d,
    ]);
  },
};
