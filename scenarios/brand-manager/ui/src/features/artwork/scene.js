"use strict";
/* The lit view. Every layer of a logo is a real sheet with thickness, standing at its own height under one lamp.
   Nothing here changes a logo: it only shows it. If a device has no 3D, everything falls back to the flat drawing. */
const Scene = (() => {
  let gl,
    pr,
    U = {},
    cv,
    ok = null;
  const sets = new Map(),
    bits = new Map(),
    F = 4.2;
  const FINS = [
      ["flat", "Flat", "Exactly what goes in the files"],
      ["enamel", "Enamel", "Coloured glass, domed and lit"],
      ["glass", "Glass", "Clear sheets with bright edges"],
      ["metal", "Metal", "Brushed, with a moving shine"],
      ["paper", "Paper", "Cut card with soft shadows"],
    ],
    FI = Object.fromEntries(FINS.map((f, i) => [f[0], i]));
  const VS = `attribute vec2 q;uniform mat3 Rm;uniform vec4 V;uniform float Zp,Dx;varying vec2 u;varying vec2 sp;
void main(){vec2 p=q*V.w*.5;vec3 w=Rm*vec3(p,Zp);float k=1.-w.z/${F.toFixed(2)};u=p+.5;vec2 s=w.xy*V.xy;s.y+=V.z*k;s.x+=Dx*k;sp=s/k;gl_Position=vec4(s,0.,k);}`;
  const FS = `#extension GL_OES_standard_derivatives : enable
precision highp float;varying vec2 u;varying vec2 sp;uniform sampler2D C,H,S0,S1,S2,S3;uniform vec4 Dz;uniform mat3 Rm;uniform vec2 L;
uniform float R,Cl,Bg,Side,Op,Shine,Rel,Gl,F0,F1,W,Sh,Warm,Sel;uniform vec3 Gc;
float box(vec2 p,float h,float r){vec2 q=abs(p)-h+r;return length(max(q,0.))+min(max(q.x,q.y),0.)-r;}
float hash(vec2 p){return fract(sin(dot(p,vec2(41.3,289.1)))*43758.5453);}
float ns(vec2 p){vec2 i=floor(p),f=fract(p);f=f*f*(3.-2.*f);return mix(mix(hash(i),hash(i+vec2(1,0)),f.x),mix(hash(i+vec2(0,1)),hash(i+vec2(1,1)),f.x),f.y);}
/* a photographer's table: a tall soft box, a strip light above, a warm floor */
vec3 env(vec3 r){float a=r.x-L.x*.75,b=r.y-L.y*.75;vec3 c=mix(vec3(.10,.09,.10),vec3(.62,.60,.60),smoothstep(-.7,.9,b));
 c+=vec3(1.7,1.66,1.6)*smoothstep(.24,.12,abs(a+.36))*smoothstep(.85,.25,abs(b-.12));c+=vec3(1.3)*smoothstep(.12,.03,abs(b-.62))*smoothstep(1.,.2,abs(a));c+=mix(vec3(.30,.34,.42),vec3(.62,.36,.24),Warm)*smoothstep(.2,.02,abs(b+.55));return c;}
/* height and shadow pictures carry a clear margin, so nothing smears past the edge */
vec2 hu(vec2 q){return (q+.18)/1.36;}
float occ1(sampler2D s,float dz){float bl=clamp(log2(dz*150.+1.),0.,6.),r=dz*.34;vec2 o=u+L*vec2(1.,1.)*dz*.62;r/=1.36;o=hu(o);float v=0.;
 v+=texture2D(s,o,bl).g*2.;v+=texture2D(s,o+vec2(r,0.),bl).g+texture2D(s,o-vec2(r,0.),bl).g+texture2D(s,o+vec2(0.,r),bl).g+texture2D(s,o-vec2(0.,r),bl).g;vec2 d=vec2(.7,.7)*r;v+=texture2D(s,o+d,bl).g+texture2D(s,o-d,bl).g+texture2D(s,o+vec2(d.x,-d.y),bl).g+texture2D(s,o-vec2(d.x,-d.y),bl).g;return v*.1;}
float shade(){float s=1.;if(Dz.x>0.)s*=1.-occ1(S0,Dz.x);if(Dz.y>0.)s*=1.-occ1(S1,Dz.y);if(Dz.z>0.)s*=1.-occ1(S2,Dz.z);if(Dz.w>0.)s*=1.-occ1(S3,Dz.w);return 1.-s;}
/* f: 0 flat, 1 enamel, 2 glass, 3 metal, 4 paper. b: own colour, n: slope, e: 1 at the rim to 0 inside */
vec4 mat(float f,vec3 b,vec3 n0,vec2 p,float e,float dome){vec3 n=normalize(Rm*n0);vec3 v=normalize(vec3(p*-.3,1.));vec3 r=reflect(-v,n);float lit=dot(n.xy,L);
 if(f<.5)return vec4(b,1.);
 if(f<1.5){vec3 c=b*(1.-.08*dome+.50*lit);vec3 E=env(r);float hi=pow(max(dot(n,normalize(vec3(L*1.05,.9))),0.),46.);c+=vec3(1.,.98,.94)*hi*(.75-.25*dome)*Shine;c+=E*(.035+.5*pow(1.-clamp(n.z,0.,1.),1.4))*Shine;
  c+=(b*1.5+.10)*pow(e,2.2)*max(lit*1.6,0.)*Shine;c*=1.-.42*pow(e,1.6)*max(-lit*1.7,0.);
  vec3 gn=normalize(Rm*normalize(vec3(n0.xy*.25+p*1.1,1.)));vec3 gr=reflect(-v,gn);vec2 w=vec2(gr.x+.60-L.x*.5,gr.y-.70-L.y*.4);float win=smoothstep(.31,.22,abs(w.x))*smoothstep(.21,.12,abs(w.y))*smoothstep(.0,.02,abs(w.x+.02)-.008);
  c+=vec3(1.,.98,.95)*win*.17*Shine*dome;c*=1.+.26*dome*smoothstep(.75,0.,length(p-L*.32));return vec4(c,1.);}
 if(f<2.5){float ri=pow(e,2.);vec3 c=mix(b,b*b*1.1+b*.25,.25);c*=.94+.3*lit;float d=dot(normalize(n0.xy+1e-4),normalize(L+1e-4));
  c+=ri*(smoothstep(.1,1.,d)*1.5+smoothstep(.35,1.,-d)*.8+.10)*Shine;c+=env(r)*.10*Shine*(1.-n.z*.6);vec2 q=p-L*.16;c+=(.10+.25*b)*smoothstep(.62,.0,length(q-vec2(0.,.34)))*dome*Shine;return vec4(c,mix(.93,mix(.70,1.,ri),dome));}
 if(f<3.5){float g=ns(vec2(p.x*7.,p.y*620.))*.6+ns(vec2(p.x*23.,p.y*1500.))*.4;vec3 m=mix(b,vec3(dot(b,vec3(.3,.6,.1))),.10)*.92+.028;vec2 q=p+vec2(L.x*.05,.0);
  float an=1.-smoothstep(0.,.34,abs(r.x*.55+q.x*.62-L.x*.42+(g-.5)*.10));float an2=1.-smoothstep(0.,.20,abs(q.x*.62-L.x*.42+.42+(g-.5)*.10));vec3 c=m*(.50+.32*g+.55*lit);c+=(m*2.1+.16)*(an*.75+an2*.35)*Shine*(.7+.6*g);c+=env(r)*(m+.10)*.55*pow(e,1.2)*Shine*2.;return vec4(c,1.);}
 float fb=ns(p*220.)*.5+ns(p*vec2(90.,480.))*.5;vec3 c=b*(.985+.05*(fb-.5)+.16*lit*(1.-e*.3));c=mix(c,min(b*1.25+.10,1.),smoothstep(.72,.95,e)*.7);return vec4(c,1.);}
void main(){vec2 p=u-.5;float d=box(p,.5,R);float aw=max(fwidth(d),1e-5);float tile=clamp(.5-d/aw,0.,1.);
 if(Bg>1.5){float s=shade()*smoothstep(1.35,.75,length(p));s*=mix(.34*smoothstep(1.05,.45,length(p)),.6,Cl);gl_FragColor=vec4(0.,0.,0.,s*Sh);return;}
 vec4 t=texture2D(C,u);float inb=step(0.,u.x)*step(u.x,1.)*step(0.,u.y)*step(u.y,1.);float a;vec3 b,n0;float e;
 if(Bg>.5){a=tile;b=t.rgb/max(t.a,.004);vec2 g=vec2(box(p+vec2(.002,0.),.5,R)-box(p-vec2(.002,0.),.5,R),box(p+vec2(0.,.002),.5,R)-box(p-vec2(0.,.002),.5,R))/.004;e=1.-clamp(-d/.036,0.,1.);n0=normalize(vec3(g*e*1.15*Rel+p*.20*Rel,1.));}
 else{a=t.a;float aa=fwidth(a);a=mix(a,clamp((a-.5)/max(aa,.02)+.5,0.,1.),.55*step(.35,a))*inb;b=t.rgb/max(t.a,.004);vec2 q=hu(u);vec4 h=texture2D(H,q);float s=1.4/256.;vec2 g=vec2(texture2D(H,q-vec2(s,0.)).r-texture2D(H,q+vec2(s,0.)).r,texture2D(H,q-vec2(0.,s)).r-texture2D(H,q+vec2(0.,s)).r);e=(1.-clamp(h.r*2.4,0.,1.));n0=normalize(vec3(g*2.6*Rel,1.));}
 a*=mix(1.,tile,Cl);b=clamp(b,0.,1.);b*=b;
 float w=smoothstep(-.10,.10,W*1.8-.4-(u.x*.62+(1.-u.y)*.38));float f=w>.5?F1:F0;vec4 o;
 if(Side>.5){float k=f<.5?.62:f<1.5?.46:f<2.5?.95:f<3.5?.5:.8;o=vec4(b*k+(f>1.5&&f<2.5?.10:.0),f>1.5&&f<2.5?.30:1.);if(Bg>.5&&dot(b,vec3(.33))<.02)o.rgb+=.012;}
 else{o=mat(f,b,n0,p,e,Bg);float s=shade()*(f<.5?Sh*.55:f>3.5?.62:.72);o.rgb*=1.-s;o.rgb+=vec3(1.,.97,.92)*exp(-pow((W*1.8-.4-(u.x*.62+(1.-u.y)*.38))*7.,2.))*.5*step(.001,W)*step(W,.999);}
 float al=a*o.a*Op;vec3 c=sqrt(clamp(o.rgb,0.,1.))*al;
 if(Gl>0.&&Side<.5){float g=(texture2D(H,hu(u),2.5).g*.55+texture2D(H,hu(u),4.2).g*.75)*Gl*inb*mix(1.,tile,Cl)*Op*(1.-a);c+=Gc*g*.8;al+=g*.35;}
 if(Sel>0.&&Side<.5&&Bg<.5){float q=texture2D(H,hu(u),1.6).g*(1.-t.a);c+=vec3(.35,.62,1.)*q*Sel*2.;al+=q*Sel;}
 gl_FragColor=vec4(c,min(al,1.));}`;
  /* true when the 3D runs on the processor instead of a graphics chip */
  let sw;
  const soft = () => {
    if (sw != null) return sw;
    if (!init()) return (sw = false);
    const e = gl.getExtension("WEBGL_debug_renderer_info");
    return (sw = /swiftshader|llvmpipe|software|basic render/i.test(
      e ? gl.getParameter(e.UNMASKED_RENDERER_WEBGL) : "",
    ));
  };
  function init() {
    if (ok !== null) return ok;
    try {
      cv = document.createElement("canvas");
      gl = /[?&#,]no3d/.test(location.href)
        ? null
        : cv.getContext("webgl", {
            premultipliedAlpha: true,
            alpha: true,
            antialias: false,
            preserveDrawingBuffer: true,
          });
      if (!gl || !gl.getExtension("OES_standard_derivatives")) return (ok = false);
      const sh = (t, s) => {
        const o = gl.createShader(t);
        gl.shaderSource(o, s);
        gl.compileShader(o);
        if (!gl.getShaderParameter(o, gl.COMPILE_STATUS)) throw Error(gl.getShaderInfoLog(o));
        return o;
      };
      pr = gl.createProgram();
      gl.attachShader(pr, sh(gl.VERTEX_SHADER, VS));
      gl.attachShader(pr, sh(gl.FRAGMENT_SHADER, FS));
      gl.linkProgram(pr);
      if (!gl.getProgramParameter(pr, gl.LINK_STATUS)) throw Error("link");
      gl.useProgram(pr);
      gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
      gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
      const q = gl.getAttribLocation(pr, "q");
      gl.enableVertexAttribArray(q);
      gl.vertexAttribPointer(q, 2, gl.FLOAT, false, 0, 0);
      for (let i = 0, n = gl.getProgramParameter(pr, gl.ACTIVE_UNIFORMS); i < n; i++) {
        const k = gl.getActiveUniform(pr, i).name;
        U[k] = gl.getUniformLocation(pr, k);
      }
      ["C", "H", "S0", "S1", "S2", "S3"].forEach((k, i) => gl.uniform1i(U[k], i));
      gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, true);
      gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true);
      gl.enable(gl.BLEND);
      gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
      cv.addEventListener("webglcontextlost", () => {
        ok = false;
        sets.clear();
        bits.clear();
      });
      return (ok = true);
    } catch (e) {
      console.warn("No lit view here: " + e.message);
      return (ok = false);
    }
  }
  const tex = (c, t, mip) => {
    t = t || gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, t);
    if (c.data)
      gl.texImage2D(
        gl.TEXTURE_2D,
        0,
        gl.RGBA,
        c.width,
        c.height,
        0,
        gl.RGBA,
        gl.UNSIGNED_BYTE,
        new Uint8Array(c.data.buffer),
      );
    else gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, c);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.generateMipmap(gl.TEXTURE_2D);
    return t;
  };
  /* distance from every inside pixel to the edge, so a stroke of any width gets the same rounded shoulder */
  function dist(A, n) {
    const INF = 1e9,
      D = new Float32Array(n * n),
      f = new Float32Array(n),
      v = new Int32Array(n),
      z = new Float32Array(n + 1);
    for (let i = 0; i < n * n; i++) {
      const a = A[i * 4 + 3] / 255;
      D[i] = a <= 0.02 ? 0 : a >= 0.98 ? INF : a * a;
    }
    const run = (o, st) => {
      for (let i = 0; i < n; i++) f[i] = D[o + i * st];
      let k = 0;
      v[0] = 0;
      z[0] = -INF;
      z[1] = INF;
      for (let q = 1; q < n; q++) {
        let s;
        for (;;) {
          const p = v[k];
          s = (f[q] + q * q - f[p] - p * p) / (2 * q - 2 * p);
          if (s <= z[k] && k > 0) k--;
          else break;
        }
        if (s <= z[k]) {
          v[k] = q;
          z[k + 1] = INF;
        } else {
          k++;
          v[k] = q;
          z[k] = s;
          z[k + 1] = INF;
        }
      }
      k = 0;
      for (let q = 0; q < n; q++) {
        while (z[k + 1] < q) k++;
        D[o + q * st] = (q - v[k]) ** 2 + f[v[k]];
      }
    };
    for (let x = 0; x < n; x++) run(x, n);
    for (let y = 0; y < n; y++) run(y * n, 1);
    return D;
  }
  function relief(c, n) {
    const h = Engine.mk(n),
      g = h.getContext("2d", { willReadFrequently: true });
    g.imageSmoothingQuality = "high";
    const w = n / 1.36,
      o = w * 0.18;
    g.drawImage(c, o, o, w, w);
    const I = g.getImageData(0, 0, n, n),
      d = I.data,
      D = dist(d, n),
      k = (9 * n) / 320;
    for (let i = 0; i < n * n; i++) {
      const t = Math.min(1, Math.sqrt(D[i]) / k),
        a = d[i * 4 + 3];
      d[i * 4] = 255 * Math.sqrt(1 - (1 - t) ** 2);
      d[i * 4 + 1] = a;
      d[i * 4 + 2] = 0;
      d[i * 4 + 3] = 255;
    }
    for (let t = 0; t < 2; t++) {
      const q = new Uint8ClampedArray(n * n);
      for (let y = 1; y < n - 1; y++)
        for (let x = 1; x < n - 1; x++) {
          const i = y * n + x;
          q[i] =
            (d[i * 4] * 4 +
              (d[i * 4 - 4] + d[i * 4 + 4] + d[(i - n) * 4] + d[(i + n) * 4]) * 2 +
              d[(i - n) * 4 - 4] +
              d[(i - n) * 4 + 4] +
              d[(i + n) * 4 - 4] +
              d[(i + n) * 4 + 4]) /
            16;
        }
      for (let i = 0; i < n * n; i++) d[i * 4] = q[i];
    }
    return I;
  }
  /* read the picture before handing it to the 3D side: Safari gives back scrambled pixels the other way round */
  const pair = (c, hz, sig, old) => {
    const a = avg(c),
      r = relief(c, hz);
    return { sig, avg: a, H: tex(r, old?.H), C: tex(c, old?.C) };
  };
  /* prepare a logo: one pair of pictures per layer. Only layers that changed are made again */
  async function skin(key, m, o = {}) {
    if (!init()) return null;
    const z = o.z || 512,
      hz = o.hz || 256;
    if ("h" in m) return houseSkin(key, m, z, hz);
    // Library badges can be lit from one texture. Avoid queueing a full
    // foreground extraction for every app as its card scrolls into view.
    if (m.whole && !o.badge) m = await wholeModel(m);
    const Lr = o.plain ? null : m.layers?.filter((l) => !l.hide),
      { size, x, y, rot, src, tol, edge, recol, drop } = m,
      core = z + JSON.stringify([size, x, y, rot, src, tol, edge, recol, drop]),
      out = [];
    const bit = async (id, sig, mk) => {
      const K = key + "/" + id,
        h = bits.get(K);
      if (h && h.sig == sig) return h;
      const t = pair(await mk(), hz, sig, h);
      bits.set(K, t);
      return t;
    };
    if (m.whole) {
      const texture = await bit("whole", core, async () => {
        const c = Engine.mk(z);
        await drawAny(c, m, { dpr: 1 });
        return c;
      });
      const S = { L: [{ id: "whole", name: "Logo", op: 1, ...texture }], r: m.round ?? 0.2237 };
      sets.set(key, S);
      return S;
    }
    if (m.bg && m.bg.kind != "none")
      out.push({
        id: "bg",
        bg: 1,
        name: "Background",
        mat: m.bgMat,
        ...(await bit("bg", z + JSON.stringify(m.bg) + m.round, async () => {
          const c = Engine.mk(z),
            g = c.getContext("2d");
          Engine.shape(g, z, m.round ?? 0.2237);
          g.clip();
          Engine.fillBg(g, z, m.bg);
          return c;
        })),
      });
    const one = async (id, sig, op) =>
      bit(id, core + sig, async () => {
        const c = Engine.mk(z);
        await Engine.draw(c, m, { shape: false, noglow: 1, layer: "symbol", ...op });
        return c;
      });
    if (Lr)
      for (const l of Lr)
        out.push({
          id: l.id,
          name: l.name,
          mat: l.mat,
          lift: l.lift,
          glow: l.glow ?? m.glow ?? 0,
          op: l.op ?? 1,
          ...(await one(
            l.id,
            JSON.stringify({ ...l, op: 1, mat: 0, lift: 0, glow: 0, name: 0 }) +
              JSON.stringify(m.layers.map((q) => q.p)),
            { only: l.id, op1: 1 },
          )),
        });
    else out.push({ id: "sym", name: "Symbol", glow: m.glow || 0, op: 1, ...(await one("sym", "", {})) });
    const S = { L: out, r: m.round ?? 0.2237 };
    sets.set(key, S);
    return S;
  }
  function houseSkin(key, m, z, hz) {
    const L = ["bg", "symbol"].map((p) => {
        const c = Engine.mk(z),
          K = key + "/h" + p,
          sig = JSON.stringify([m, HS.v, z]);
        let t = bits.get(K);
        if (t?.sig != sig) {
          house(c, m, p);
          t = pair(c, hz, sig, t);
          bits.set(K, t);
        }
        return { id: p, bg: p == "bg", name: p == "bg" ? "Background" : "Mark", op: 1, ...t };
      }),
      S = { L, r: m.round ?? 0.2237 };
    sets.set(key, S);
    return S;
  }
  function avg(c) {
    const q = Engine.mk(24),
      g = q.getContext("2d", { willReadFrequently: true });
    g.drawImage(c, 0, 0, 24, 24);
    const d = g.getImageData(0, 0, 24, 24).data;
    let r = 0,
      G = 0,
      b = 0,
      n = 0;
    for (let i = 0; i < d.length; i += 4) {
      const a = d[i + 3];
      r += d[i] * a;
      G += d[i + 1] * a;
      b += d[i + 2] * a;
      n += a;
    }
    return n ? [r / n / 255, G / n / 255, b / n / 255] : [1, 1, 1];
  }
  /* view: {ax,ay,az turn in radians, ap how far apart 0-1, gap, t width of the icon in pixels, W,H canvas, up lift in pixels} */
  const rot = (v) => {
    const [a, b, c] = [v.ax || 0, v.ay || 0, v.az || 0],
      ca = Math.cos(a),
      sa = Math.sin(a),
      cb = Math.cos(b),
      sb = Math.sin(b),
      cc = Math.cos(c),
      sc = Math.sin(c);
    const Z = [cc, -sc, 0, sc, cc, 0, 0, 0, 1],
      Y = [cb, 0, sb, 0, 1, 0, -sb, 0, cb],
      X = [1, 0, 0, 0, ca, -sa, 0, sa, ca],
      mul = (p, q) =>
        [0, 1, 2].flatMap((i) =>
          [0, 1, 2].map((j) => p[i * 3] * q[j] + p[i * 3 + 1] * q[3 + j] + p[i * 3 + 2] * q[6 + j]),
        );
    return mul(X, mul(Y, Z));
  };
  const heights = (S, v) => {
    const n = S.L.length,
      base = S.L[0]?.bg ? 1 : 0;
    return S.L.map(
      (l, i) =>
        (l.bg ? 0 : 0.026 * (v.rel ?? 1) * (i - base + 1)) +
        (l.lift || 0) * 0.1 * (v.rel ?? 1) +
        (v.ap || 0) * (i - (n - 1) / 2) * (v.gap ?? 0.34),
    );
  };
  function project(v, x, y, z) {
    const M = v._R || rot(v),
      X = M[0] * x + M[1] * y + M[2] * z,
      Y = M[3] * x + M[4] * y + M[5] * z,
      Z = M[6] * x + M[7] * y + M[8] * z,
      k = 1 - Z / F;
    return [v.W / 2 + (X * v.t) / k + (v.dx || 0), v.H / 2 - (Y * v.t) / k - (v.up || 0)];
  }
  function render(out, key, v) {
    const S = sets.get(key);
    if (!S || !init()) return false;
    const W = out.width,
      H = out.height;
    v.W ??= W;
    v.H ??= H;
    v.t ??= W;
    if (cv.width < W || cv.height < H) {
      cv.width = Math.max(cv.width, W);
      cv.height = Math.max(cv.height, H);
    }
    gl.viewport(0, 0, W, H);
    gl.enable(gl.SCISSOR_TEST);
    gl.scissor(0, 0, W, H);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    const M = rot(v),
      Z = heights(S, v),
      turn = Math.hypot(v.ax || 0, v.ay || 0),
      k = (v.t / W) * 2,
      kh = (v.t / H) * 2,
      f0 = FI[v.f0] ?? 1,
      f1 = FI[v.f1 ?? v.f0] ?? 1;
    gl.uniformMatrix3fv(U.Rm, false, [M[0], M[3], M[6], M[1], M[4], M[7], M[2], M[5], M[8]]);
    gl.uniform2f(U.L, v.lx ?? -0.4, v.ly ?? 0.6);
    gl.uniform1f(U.R, S.r);
    gl.uniform1f(U.Cl, 1 - Math.min(1, (v.ap || 0) * 4));
    gl.uniform1f(U.Shine, v.shine ?? 1);
    gl.uniform1f(U.Rel, v.rel ?? 1);
    gl.uniform1f(U.W, v.w ?? 1);
    gl.uniform1f(U.Warm, v.warm ?? 0);
    gl.uniform1f(U.Sh, Math.max(v.floor ?? 0, Math.min(1, (v.ap || 0) * 3)));
    const bind = (u, t) => {
        gl.activeTexture(gl.TEXTURE0 + u);
        gl.bindTexture(gl.TEXTURE_2D, t);
      },
      dz = (i) => {
        const d = [0, 0, 0, 0];
        for (let j = 0; j < 4; j++) {
          const q = S.L[i + 1 + j];
          if (q) {
            d[j] = Math.max(0.004, Z[i + 1 + j] - (i < 0 ? (v.fz ?? -0.12 + Z[0]) : Z[i]));
            bind(2 + j, q.H);
          } else bind(2 + j, S.L[0].H);
        }
        gl.uniform4f(U.Dz, ...d);
      },
      quad = (z, ext) => {
        gl.uniform4f(U.V, k, kh, ((v.up || 0) / H) * 2, ext);
        gl.uniform1f(U.Zp, z);
        gl.uniform1f(U.Dx, ((v.dx || 0) / W) * 2);
        gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      };
    if (v.floor && S.L.length) {
      gl.uniform1f(U.Bg, 2);
      dz(-1);
      quad(v.fz ?? -0.12 + Z[0], 2.8);
    }
    S.L.forEach((l, i) => {
      const th = (l.bg ? 0.05 : 0.03) * (turn > 0.03 ? 1 : 0) * (v.rel ?? 1),
        n = th ? v.ks || 7 : 0,
        m0 = l.mat ? FI[l.mat] : f0,
        m1 = l.mat ? FI[l.mat] : f1;
      bind(0, l.C);
      bind(1, l.H);
      gl.uniform1f(U.Bg, l.bg ? 1 : 0);
      gl.uniform1f(U.Op, l.op ?? 1);
      gl.uniform1f(U.F0, m0);
      gl.uniform1f(U.F1, m1);
      gl.uniform1f(U.Gl, l.bg ? 0 : (l.glow || 0) * (1 - 0.55 * Math.min(1, (v.ap || 0) * 2)));
      gl.uniform3fv(U.Gc, l.avg);
      gl.uniform1f(U.Sel, v.sel == l.id ? (v.selA ?? 1) : 0);
      if (n) {
        gl.uniform1f(U.Side, 1);
        gl.uniform4f(U.Dz, 0, 0, 0, 0);
        for (let j = 0; j < n; j++) quad(Z[i] - th * (1 - j / n), l.bg ? 1.03 : 1);
      }
      gl.uniform1f(U.Side, 0);
      dz(i);
      quad(Z[i], l.bg ? 1.03 : 1);
    });
    const g = out.getContext("2d");
    g.clearRect(0, 0, W, H);
    g.drawImage(cv, 0, cv.height - H, W, H, 0, 0, W, H);
    v._R = M;
    v._Z = Z;
    return true;
  }
  return {
    soft,
    FINS,
    FI,
    init,
    skin,
    render,
    project,
    heights,
    sets,
    get ok() {
      return init();
    },
  };
})();
