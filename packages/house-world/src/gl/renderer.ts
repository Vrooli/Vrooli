/** The renderer. One canvas, one kind of surface, a handful of passes. It knows nothing about houses or places. */
import type { Block } from './geo.js';
import { M4, type Mat4 } from './matrix.js';
import { FS_AIR, FS_BRIGHT, FS_DOWN, FS_FINAL, FS_SKY, FS_SOLID, FS_UP, FS_WATER, VS_AIR, VS_FULL, VS_SOLID, VS_WATER } from './shaders.js';

export type Value = number | ArrayLike<number>;
export type Uniforms = Record<string, Value>;

export interface Camera {
  /** Distance to what is in focus. */
  D: number;
  eye: [number, number, number];
  near: number;
  far: number;
  rt: [number, number, number];
  up: [number, number, number];
  vp: Mat4;
}

export interface Mesh {
  a: WebGLVertexArrayObject;
  n: number;
  k: number;
  tris: number;
  free(): void;
}

export interface Air {
  a: WebGLVertexArrayObject;
  k: number;
  free(): void;
}

export interface Texels {
  t: WebGLTexture;
  n: number;
  put(data: Float32Array): void;
  free(): void;
}

interface Mip {
  w: number;
  h: number;
  t: WebGLTexture;
  f: WebGLFramebuffer;
  t2: WebGLTexture;
  f2: WebGLFramebuffer;
  t3: WebGLTexture;
  f3: WebGLFramebuffer;
}

export interface Target {
  w: number;
  h: number;
  ms: WebGLFramebuffer;
  c: WebGLTexture;
  d: WebGLTexture;
  f: WebGLFramebuffer;
  mips: Mip[];
  free(): void;
}

export interface Frame {
  t: number;
  /** Where the finished picture goes; the canvas when left out. */
  out?: WebGLFramebuffer | null;
  ow?: number;
  oh?: number;
  cam: Camera;
  env: Uniforms;
  /** Draw the shadow map again. */
  shadow: boolean | number;
  sun: Mat4;
  sky: Uniforms;
  lines?: Float32Array | null;
  solids: (R: Renderer, shadowPass: boolean) => void;
  water?: ((R: Renderer) => void) | null;
  air?: ((R: Renderer) => void) | null;
  post: Uniforms;
}

const SHADOW_SIZE = 2048;
const PROGRAMS = {
  solid: [VS_SOLID, FS_SOLID],
  sky: [VS_FULL, FS_SKY],
  water: [VS_WATER, FS_WATER],
  air: [VS_AIR, FS_AIR],
  down: [VS_FULL, FS_DOWN],
  up: [VS_FULL, FS_UP],
  bright: [VS_FULL, FS_BRIGHT],
  fin: [VS_FULL, FS_FINAL],
} as const;
type ProgramName = keyof typeof PROGRAMS;

export type Renderer = NonNullable<ReturnType<typeof createRenderer>>;

/** Null when this computer cannot draw in three dimensions. */
export function createRenderer(canvas: HTMLCanvasElement | OffscreenCanvas, allowSoftware3D = false) {
  // `alpha` stays on although the picture is opaque: without it, Chromium's software renderer now and then
  // hands the page a black or empty rectangle. It also lets the sky behind show until the first picture.
  const g = canvas.getContext('webgl2', {
    antialias: false, alpha: true, powerPreference: 'high-performance', preserveDrawingBuffer: false,
    failIfMajorPerformanceCaveat: !allowSoftware3D,
  }) as WebGL2RenderingContext | null;
  if (!g || g.isContextLost()) return null;
  // Some browsers still return a software context. Fall back before compiling shaders or reading pixels.
  const info = g.getExtension('WEBGL_debug_renderer_info');
  const soft = /swiftshader|llvmpipe|softpipe|software|basic render/i.test(info ? String(g.getParameter(info.UNMASKED_RENDERER_WEBGL)) : '');
  if (soft && !allowSoftware3D) return null;
  const halfFloat = g.getExtension('EXT_color_buffer_float') || g.getExtension('EXT_color_buffer_half_float');
  g.getExtension('OES_texture_float_linear');
  type Format = [number, number, number];
  const RGBA8: Format = [g.RGBA8, g.RGBA, g.UNSIGNED_BYTE];
  const CF: Format = halfFloat ? [g.RGBA16F, g.RGBA, g.HALF_FLOAT] : RGBA8;
  const DF: Format = [g.DEPTH_COMPONENT24, g.DEPTH_COMPONENT, g.UNSIGNED_INT];
  const samples = Math.min(4, g.getParameter(g.MAX_SAMPLES) as number);

  /* All programs are handed over at once and asked for later, so the driver can work on them side by side. */
  const built = (Object.keys(PROGRAMS) as ProgramName[]).map((name) => {
    const program = g.createProgram()!;
    const shaders = ([g.VERTEX_SHADER, g.FRAGMENT_SHADER] as const).map((type, i) => {
      const shader = g.createShader(type)!;
      g.shaderSource(shader, PROGRAMS[name][i]!);
      g.compileShader(shader);
      g.attachShader(program, shader);
      return shader;
    });
    g.linkProgram(program);
    return { name, program, shaders };
  });
  const P = {} as Record<ProgramName, WebGLProgram>;
  const uniforms = new Map<WebGLProgram, Record<string, [WebGLUniformLocation, number] | undefined>>();
  for (const { name, program, shaders } of built) {
    if (!g.getProgramParameter(program, g.LINK_STATUS)) {
      console.warn('The picture is off:', name, shaders.map((s) => g.getShaderInfoLog(s)).join(' '), g.getProgramInfoLog(program));
      return null;
    }
    const u: Record<string, [WebGLUniformLocation, number]> = {};
    for (let i = 0; i < (g.getProgramParameter(program, g.ACTIVE_UNIFORMS) as number); i++) {
      const info = g.getActiveUniform(program, i)!;
      const n = info.name.replace('[0]', '');
      u[n] = [g.getUniformLocation(program, info.name)!, info.type];
    }
    uniforms.set(program, u);
    for (const s of shaders) {
      g.detachShader(program, s);
      g.deleteShader(s);
    }
    P[name] = program;
  }

  let current: WebGLProgram = P.solid;
  const use = (program: WebGLProgram) => {
    current = program;
    g.useProgram(program);
  };
  const set = (name: string, v: Value) => {
    const u = uniforms.get(current)![name];
    if (!u) return;
    const [location, type] = u;
    if (type === g.FLOAT) g.uniform1f(location, v as number);
    else if (type === g.FLOAT_VEC2) g.uniform2fv(location, v as number[]);
    else if (type === g.FLOAT_VEC3) g.uniform3fv(location, v as number[]);
    else if (type === g.FLOAT_VEC4) g.uniform4fv(location, v as number[]);
    else if (type === g.FLOAT_MAT4) g.uniformMatrix4fv(location, false, v as Float32Array);
    else g.uniform1i(location, v as number);
  };
  const all = (o: Uniforms) => {
    for (const k in o) set(k, o[k]!);
  };

  const tex = (w: number, h: number, f: Format, filter: number = g.LINEAR, wrap: number = g.CLAMP_TO_EDGE): WebGLTexture => {
    const t = g.createTexture()!;
    g.bindTexture(g.TEXTURE_2D, t);
    g.texImage2D(g.TEXTURE_2D, 0, f[0], w, h, 0, f[1], f[2], null);
    g.texParameteri(g.TEXTURE_2D, g.TEXTURE_MIN_FILTER, filter);
    g.texParameteri(g.TEXTURE_2D, g.TEXTURE_MAG_FILTER, filter);
    g.texParameteri(g.TEXTURE_2D, g.TEXTURE_WRAP_S, wrap);
    g.texParameteri(g.TEXTURE_2D, g.TEXTURE_WRAP_T, wrap);
    return t;
  };
  const fbo = (color: WebGLTexture | null, depth?: WebGLTexture): WebGLFramebuffer => {
    const f = g.createFramebuffer()!;
    g.bindFramebuffer(g.FRAMEBUFFER, f);
    if (color) g.framebufferTexture2D(g.FRAMEBUFFER, g.COLOR_ATTACHMENT0, g.TEXTURE_2D, color, 0);
    if (depth) g.framebufferTexture2D(g.FRAMEBUFFER, g.DEPTH_ATTACHMENT, g.TEXTURE_2D, depth, 0);
    return f;
  };

  const shadowTexture = tex(SHADOW_SIZE, SHADOW_SIZE, DF);
  g.texParameteri(g.TEXTURE_2D, g.TEXTURE_COMPARE_MODE, g.COMPARE_REF_TO_TEXTURE);
  g.texParameteri(g.TEXTURE_2D, g.TEXTURE_COMPARE_FUNC, g.LEQUAL);
  const shadowBuffer = fbo(null, shadowTexture);
  g.drawBuffers([g.NONE]);

  const target = (w: number, h: number): Target => {
    const ms = g.createFramebuffer()!;
    const colorBuffer = g.createRenderbuffer()!;
    const depthBuffer = g.createRenderbuffer()!;
    g.bindFramebuffer(g.FRAMEBUFFER, ms);
    g.bindRenderbuffer(g.RENDERBUFFER, colorBuffer);
    g.renderbufferStorageMultisample(g.RENDERBUFFER, samples, CF[0], w, h);
    g.framebufferRenderbuffer(g.FRAMEBUFFER, g.COLOR_ATTACHMENT0, g.RENDERBUFFER, colorBuffer);
    g.bindRenderbuffer(g.RENDERBUFFER, depthBuffer);
    g.renderbufferStorageMultisample(g.RENDERBUFFER, samples, DF[0], w, h);
    g.framebufferRenderbuffer(g.FRAMEBUFFER, g.DEPTH_ATTACHMENT, g.RENDERBUFFER, depthBuffer);
    const c = tex(w, h, CF);
    const d = tex(w, h, DF, g.NEAREST);
    const mips: Mip[] = [];
    let a = w;
    let b = h;
    for (let i = 0; i < 6; i++) {
      a = Math.max(2, a >> 1);
      b = Math.max(2, b >> 1);
      const t = tex(a, b, CF);
      const t2 = tex(a, b, CF);
      const t3 = tex(a, b, CF);
      mips.push({ w: a, h: b, t, f: fbo(t), t2, f2: fbo(t2), t3, f3: fbo(t3) });
    }
    const f = fbo(c, d);
    return {
      w, h, ms, c, d, f, mips,
      free() {
        g.deleteFramebuffer(ms);
        g.deleteFramebuffer(f);
        g.deleteRenderbuffer(colorBuffer);
        g.deleteRenderbuffer(depthBuffer);
        g.deleteTexture(c);
        g.deleteTexture(d);
        for (const m of mips) {
          g.deleteTexture(m.t);
          g.deleteTexture(m.t2);
          g.deleteTexture(m.t3);
          g.deleteFramebuffer(m.f);
          g.deleteFramebuffer(m.f2);
          g.deleteFramebuffer(m.f3);
        }
      },
    };
  };

  const white = tex(1, 1, RGBA8);
  let icons = white;
  const attributes = () => {
    g.enableVertexAttribArray(0);
    g.vertexAttribPointer(0, 3, g.FLOAT, false, 28, 0);
    g.enableVertexAttribArray(1);
    g.vertexAttribPointer(1, 4, g.BYTE, true, 28, 12);
    g.enableVertexAttribArray(2);
    g.vertexAttribPointer(2, 4, g.UNSIGNED_BYTE, true, 28, 16);
    g.enableVertexAttribArray(3);
    g.vertexAttribIPointer(3, 4, g.UNSIGNED_BYTE, 28, 20);
    g.enableVertexAttribArray(4);
    g.vertexAttribIPointer(4, 1, g.UNSIGNED_INT, 28, 24);
  };

  const bind = (unit: number, t: WebGLTexture | null) => {
    g.activeTexture(g.TEXTURE0 + unit);
    g.bindTexture(g.TEXTURE_2D, t);
  };
  const full = () => {
    g.bindVertexArray(null);
    g.drawArrays(g.TRIANGLES, 0, 3);
  };

  const R = {
    g,
    soft,
    P,
    use,
    set,
    all,
    tex,
    fbo,
    target,
    bind,
    full,
    RGBA8,
    /** Blocks until the graphics chip has finished, so that its speed can be measured. */
    wait(): void {
      g.readPixels(0, 0, 1, 1, g.RGBA, g.UNSIGNED_BYTE, new Uint8Array(4));
    },
    /** `instances`: eight numbers each: x, y, z, size, turn, shade, phase, spare. */
    mesh(d: Block, instances?: Float32Array): Mesh {
      const a = g.createVertexArray()!;
      const v = g.createBuffer()!;
      const x = g.createBuffer()!;
      let ib: WebGLBuffer | null = null;
      g.bindVertexArray(a);
      g.bindBuffer(g.ARRAY_BUFFER, v);
      g.bufferData(g.ARRAY_BUFFER, d.v, g.STATIC_DRAW);
      attributes();
      if (instances) {
        ib = g.createBuffer();
        g.bindBuffer(g.ARRAY_BUFFER, ib);
        g.bufferData(g.ARRAY_BUFFER, instances, g.STATIC_DRAW);
        for (let i = 0; i < 2; i++) {
          g.enableVertexAttribArray(5 + i);
          g.vertexAttribPointer(5 + i, 4, g.FLOAT, false, 32, i * 16);
          g.vertexAttribDivisor(5 + i, 1);
        }
      }
      g.bindBuffer(g.ELEMENT_ARRAY_BUFFER, x);
      g.bufferData(g.ELEMENT_ARRAY_BUFFER, d.i, g.STATIC_DRAW);
      g.bindVertexArray(null);
      const k = instances ? instances.length / 8 : 0;
      return {
        a,
        n: d.ni,
        k,
        tris: (d.ni / 3) * (k || 1),
        free() {
          g.deleteVertexArray(a);
          g.deleteBuffer(v);
          g.deleteBuffer(x);
          if (ib) g.deleteBuffer(ib);
        },
      };
    },
    /** Small things in the air, eight numbers each. */
    air(list: ArrayLike<number>): Air {
      const a = g.createVertexArray()!;
      const q = g.createBuffer()!;
      const b = g.createBuffer()!;
      g.bindVertexArray(a);
      g.bindBuffer(g.ARRAY_BUFFER, q);
      g.bufferData(g.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), g.STATIC_DRAW);
      g.enableVertexAttribArray(0);
      g.vertexAttribPointer(0, 2, g.FLOAT, false, 0, 0);
      g.bindBuffer(g.ARRAY_BUFFER, b);
      g.bufferData(g.ARRAY_BUFFER, new Float32Array(list), g.STATIC_DRAW);
      for (let i = 0; i < 2; i++) {
        g.enableVertexAttribArray(1 + i);
        g.vertexAttribPointer(1 + i, 4, g.FLOAT, false, 32, i * 16);
        g.vertexAttribDivisor(1 + i, 1);
      }
      g.bindVertexArray(null);
      return {
        a,
        k: list.length / 8,
        free() {
          g.deleteVertexArray(a);
          g.deleteBuffer(q);
          g.deleteBuffer(b);
        },
      };
    },
    drawAir(air: Air | null | undefined): void {
      if (!air) return;
      g.bindVertexArray(air.a);
      g.drawArraysInstanced(g.TRIANGLE_STRIP, 0, 4, air.k);
    },
    /** One row of three texels for each room: how it is lit, how it moves, where it stands. */
    state(n: number): Texels {
      const t = g.createTexture()!;
      g.activeTexture(g.TEXTURE1);
      g.bindTexture(g.TEXTURE_2D, t);
      g.texImage2D(g.TEXTURE_2D, 0, g.RGBA32F, 3, n, 0, g.RGBA, g.FLOAT, null);
      g.texParameteri(g.TEXTURE_2D, g.TEXTURE_MIN_FILTER, g.NEAREST);
      g.texParameteri(g.TEXTURE_2D, g.TEXTURE_MAG_FILTER, g.NEAREST);
      return {
        t,
        n,
        put(data) {
          g.activeTexture(g.TEXTURE1);
          g.bindTexture(g.TEXTURE_2D, t);
          g.texSubImage2D(g.TEXTURE_2D, 0, 0, 0, 3, n, g.RGBA, g.FLOAT, data);
        },
        free() {
          g.deleteTexture(t);
        },
      };
    },
    get icons(): WebGLTexture {
      return icons;
    },
    /** The sheet of the apps' own pictures. */
    setIcons(sheet: TexImageSource): void {
      if (icons !== white) g.deleteTexture(icons);
      const t = g.createTexture()!;
      g.bindTexture(g.TEXTURE_2D, t);
      g.texImage2D(g.TEXTURE_2D, 0, g.RGBA8, g.RGBA, g.UNSIGNED_BYTE, sheet);
      g.generateMipmap(g.TEXTURE_2D);
      g.texParameteri(g.TEXTURE_2D, g.TEXTURE_MIN_FILTER, g.LINEAR_MIPMAP_LINEAR);
      icons = t;
    },
    draw(m: Mesh): void {
      g.bindVertexArray(m.a);
      if (m.k) g.drawElementsInstanced(g.TRIANGLES, m.n, g.UNSIGNED_INT, 0, m.k);
      else {
        g.vertexAttrib4f(5, 0, 0, 0, 1);
        g.vertexAttrib4f(6, 0, 0.5, 0, 0);
        g.drawElements(g.TRIANGLES, m.n, g.UNSIGNED_INT, 0);
      }
    },
    frame(f: Frame, T: Target): void {
      const { w, h } = T;
      const c = f.cam;
      const base: Uniforms = { uT: f.t, uEye: c.eye, ...f.env };
      if (f.shadow) {
        g.bindFramebuffer(g.FRAMEBUFFER, shadowBuffer);
        g.viewport(0, 0, SHADOW_SIZE, SHADOW_SIZE);
        g.depthMask(true);
        g.clear(g.DEPTH_BUFFER_BIT);
        g.enable(g.DEPTH_TEST);
        g.disable(g.BLEND);
        g.enable(g.POLYGON_OFFSET_FILL);
        g.polygonOffset(1.5, 2);
        use(P.solid);
        all(base);
        bind(0, white);
        bind(1, white);
        bind(2, icons);
        set('uSh', 3);
        bind(3, null);
        set('uSt', 1);
        set('uIc', 2);
        set('uVP', f.sun);
        set('uSM', f.sun);
        f.solids(R, true);
        g.disable(g.POLYGON_OFFSET_FILL);
      }
      g.bindFramebuffer(g.FRAMEBUFFER, T.ms);
      g.viewport(0, 0, w, h);
      g.depthMask(true);
      g.clear(g.DEPTH_BUFFER_BIT);
      g.disable(g.BLEND);
      g.depthMask(false);
      g.disable(g.DEPTH_TEST);
      use(P.sky);
      all(base);
      all({ uIV: M4.inv(c.vp), uRes: [w, h], ...f.sky });
      if (f.lines) {
        const u = uniforms.get(current)!.uLine;
        if (u) g.uniform4fv(u[0], f.lines);
      }
      full();
      g.enable(g.DEPTH_TEST);
      g.depthMask(true);
      use(P.solid);
      all(base);
      bind(3, shadowTexture);
      set('uSh', 3);
      bind(2, icons);
      set('uIc', 2);
      set('uSt', 1);
      set('uVP', c.vp);
      set('uSM', f.sun);
      f.solids(R, false);
      g.bindFramebuffer(g.READ_FRAMEBUFFER, T.ms);
      g.bindFramebuffer(g.DRAW_FRAMEBUFFER, T.f);
      g.blitFramebuffer(0, 0, w, h, 0, 0, w, h, g.COLOR_BUFFER_BIT | g.DEPTH_BUFFER_BIT, g.NEAREST);
      const mip = (i: number) => T.mips[i]!;
      const down = (src: WebGLTexture, dst: Mip, sw: number, sh: number) => {
        g.bindFramebuffer(g.FRAMEBUFFER, dst.f);
        g.viewport(0, 0, dst.w, dst.h);
        bind(0, src);
        set('uA', 0);
        set('uPx', [1 / sw, 1 / sh]);
        full();
      };
      g.disable(g.DEPTH_TEST);
      g.depthMask(false);
      if (f.water) {
        use(P.down);
        down(T.c, mip(0), w, h);
        g.bindFramebuffer(g.FRAMEBUFFER, T.f);
        g.viewport(0, 0, w, h);
        g.enable(g.DEPTH_TEST);
        g.depthMask(true);
        use(P.water);
        all(base);
        bind(0, mip(0).t);
        set('uRef', 0);
        set('uVP', c.vp);
        f.water(R);
        g.depthMask(false);
      }
      if (f.air) {
        g.bindFramebuffer(g.FRAMEBUFFER, T.f);
        g.viewport(0, 0, w, h);
        g.enable(g.DEPTH_TEST);
        g.enable(g.BLEND);
        g.blendFunc(g.ONE, g.ONE_MINUS_SRC_ALPHA);
        use(P.air);
        all(base);
        set('uVP', c.vp);
        set('uRt', c.rt);
        set('uUp', c.up);
        f.air(R);
        g.disable(g.BLEND);
      }
      g.disable(g.DEPTH_TEST);
      use(P.down);
      down(T.c, mip(0), w, h);
      for (let i = 1; i < 3; i++) down(mip(i - 1).t, mip(i), mip(i - 1).w, mip(i - 1).h);
      use(P.bright);
      g.bindFramebuffer(g.FRAMEBUFFER, mip(1).f2);
      g.viewport(0, 0, mip(1).w, mip(1).h);
      bind(0, mip(0).t);
      set('uA', 0);
      full();
      use(P.down);
      for (let i = 2; i < 6; i++) {
        const a = mip(i - 1);
        const b = mip(i);
        g.bindFramebuffer(g.FRAMEBUFFER, b.f2);
        g.viewport(0, 0, b.w, b.h);
        bind(0, a.t2);
        set('uA', 0);
        set('uPx', [1 / a.w, 1 / a.h]);
        full();
      }
      use(P.up);
      let src = mip(5).t2;
      let previous = mip(5);
      for (let i = 4; i >= 1; i--) {
        const m = mip(i);
        g.bindFramebuffer(g.FRAMEBUFFER, m.f3);
        g.viewport(0, 0, m.w, m.h);
        bind(0, src);
        bind(1, m.t2);
        set('uA', 0);
        set('uB', 1);
        set('uPx', [1 / previous.w, 1 / previous.h]);
        set('uK', 0.62);
        full();
        src = m.t3;
        previous = m;
      }
      g.bindFramebuffer(g.FRAMEBUFFER, f.out || null);
      g.viewport(0, 0, f.ow || w, f.oh || h);
      use(P.fin);
      bind(0, T.c);
      bind(1, mip(0).t);
      bind(4, mip(2).t);
      bind(5, src);
      bind(6, T.d);
      all({ uA: 0, uB: 1, uC: 4, uD: 5, uZ: 6, uRes: [w, h], uT: f.t, ...f.post });
      full();
    },
    /** Free the programs and the shared textures. The context itself stays usable. */
    dispose(): void {
      for (const { program } of built) g.deleteProgram(program);
      g.deleteTexture(shadowTexture);
      g.deleteFramebuffer(shadowBuffer);
      if (icons !== white) g.deleteTexture(icons);
      g.deleteTexture(white);
    },
  };
  return R;
}
