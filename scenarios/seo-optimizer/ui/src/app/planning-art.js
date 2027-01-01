const arr = (n) => Array.from({ length: n }, (_, i) => i);
// A continuous alpine cable line. The stops are dates, height is scenery.
function ascent() {
  let seed = 480,
    r = () =>
      (seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) / 4294967296,
    n = (a, b) => a + r() * (b - a),
    q = (x) => Math.round(x * 10) / 10;
  let shape = (f, d, o = 1) => `<path fill="${f}" opacity="${o}" d="${d}"/>`;
  function fir(x, y, h, c) {
    let d = "M0 0",
      m = -1;
    for (let i = 1; i <= 8; i++)
      d += "L" + q(-i * n(1.9, 3.1)) + " " + i * 11 + "l" + q(i * 1.8) + " -3";
    d += "L-1 100H2L3 89";
    for (let i = 8; i > 0; i--)
      d += "L" + q(i * n(1.8, 3.1)) + " " + i * 11 + "l-" + q(i * 1.8) + " -4";
    return `<path fill="${c}" d="${d}Z" transform="translate(${x} ${y - h}) scale(${h / 100})"/>`;
  }
  function rangeLine(pts, fill, chop, woods = 0) {
    let s = "M-1 250",
      trees = "";
    for (let i = 2; i < pts.length; i += 2) {
      let [x, y, x2, y2] = pts.slice(i - 2, i + 2);
      for (let j = x; j < x2; j += 3) {
        let k = q(
          y +
            ((y2 - y) * (j - x)) / (x2 - x) +
            chop * (n(-1, 1) + 0.55 * Math.sin(j / 4)),
        );
        s += "L" + j + " " + k;
        if (woods && r() > 0.29) trees += fir(j, k + 4, q(n(6, woods)), fill);
      }
    }
    return shape(fill, s + "L1201 250Z") + trees;
  }
  function peak(x, y, w, h, c, d) {
    let line = "M0 0",
      f = "M0 0",
      facets = "";
    let jag = [
      0, 0, 0.12, 0.16, 0.18, 0.172, 0.28, 0.346, 0.34, 0.32, 0.51, 0.54, 0.6,
      0.55, 0.72, 0.74, 0.88, 0.82, 1.2, 1,
    ];
    for (let side of [-1, 1]) {
      let a = "M0 0";
      for (let i = 2; i < jag.length; i += 2) {
        let px = q(jag[i] * side * w * n(0.94, 1.05)),
          py = q(jag[i + 1] * h);
        a += `L${px} ${py}`;
        let bx = px * 0.8,
          by = py + n(25, 64);
        if (side < 0)
          facets += shape(
            "#fff1cc",
            `M${px} ${py + 1} l${n(2, 9)} 10 4 -2 2 9 L${px + n(-16, 0)} ${by} l3 -20 -9 11 Z`,
            0.7,
          );
        else
          facets += shape(
            "#fff3d8",
            `M${px} ${py + 1} l6 10 -10 -6 5 14 -11 -10 10 17 L${bx} ${py + n(1, 9)} Z`,
            0.66,
          );
      }
      line += shape(side < 0 ? c : d, a + "L0 " + (h + 30) + "Z");
    }
    return `<g transform="translate(${x} ${y})">${line.substring(4)}${shape(c, "M0 0 L22 39 21 31 56 89 34 71 55 120 22 74 28 111 -8 120Z")}${shape("#fff6d9", "M0 0L15 26 3 17 -5 35 -4 24 -21 46 -12 21 -29 33Z")}${facets}</g>`;
  }
  let art7 = `<svg viewBox="0 0 1200 240" preserveAspectRatio="none" aria-hidden="true"><defs><linearGradient id="sky" x1="0" x2="0" y2="1"><stop stop-color="#a5ded5"/><stop offset=".41" stop-color="#ffe8b6"/><stop offset=".75" stop-color="#ffba69"/></linearGradient><filter id="etch"><feTurbulence type="fractalNoise" baseFrequency=".63" numOctaves="3" stitchTiles="stitch"/></filter></defs><path fill="url(#sky)" d="M0 0H1200V240H0Z"/><circle cx="818" cy="79" r="59" fill="#fff6cc"/><circle cx="818" cy="79" r="54" fill="#ffbf53"/>
 ${arr(17)
   .map((i) => {
     let x = n(0, 1250),
       y = n(8, 94);
     return shape(
       "#fff8dd",
       `M${x} ${y}h-74l52 -3q10 -12 31 -4l9 -1q15 0 22 4l62 4Z`,
       n(0.26, 0.72),
     );
   })
   .join("")}
 ${rangeLine([-1, 72, 64, 90, 132, 62, 250, 113, 375, 38, 510, 117, 650, 56, 716, 79, 790, 59, 867, 104, 930, 55, 1080, 106, 1190, 40, 1202, 45], "#ebb172", 3)}
 ${peak(206, 44, 210, 119, "#ffe5b2", "#9db6a5")}
 ${peak(530, 19, 242, 155, "#ffdc9c", "#79a79b")}
 ${peak(398, 69, 175, 111, "#f7c889", "#6e9c96")}
 ${peak(1050, 14, 217, 128, "#ffdf9c", "#5a968a")}
 ${peak(962, 40, 150, 85, "#f6c883", "#61a18c")}
 ${rangeLine([-1, 74, 139, 138, 249, 81, 377, 148, 492, 80, 550, 120, 660, 77, 755, 125, 828, 97, 870, 117, 1032, 65, 1070, 96, 1204, 31], "#47988a", 3)}
 ${rangeLine([-1, 119, 127, 152, 221, 112, 326, 150, 426, 119, 590, 172, 690, 129, 752, 149, 851, 107, 906, 110, 973, 73, 1068, 121, 1205, 49], "#237d75", 2, 11)}
 ${rangeLine([-1, 112, 65, 147, 210, 189, 329, 164, 434, 129, 594, 173, 660, 184, 821, 131, 991, 174, 1083, 119, 1204, 99], "#155b5c", 1, 21)}
 ${rangeLine([-1, 139, 180, 196, 298, 177, 435, 208, 674, 147, 811, 189, 1078, 132, 1203, 105], "#0d4349", 1.2, 17)}
 ${rangeLine([-1, 159, 135, 218, 273, 187, 445, 244, 725, 195, 841, 217, 1057, 192, 1203, 124], "#0b343b", 1, 22)}
 ${arr(39)
   .map((i) => {
     let x = n(0, 80);
     return fir(i % 2 ? x : 1200 - x, 225, q(n(29, 157 - x)), "#092e34");
   })
   .join("")}
 <g stroke="#193d3d" stroke-width="1.6" fill="none">${arr(7)
   .map(
     (i) =>
       `<path transform="translate(${n(660, 750)} ${n(14, 44)}) scale(${n(0.5, 1)})" d="M-6 -2 Q-2 -2 0 2 Q2 -2 7 -2"/>`,
   )
   .join("")}</g>
 <path filter="url(#etch)" opacity=".23" style="mix-blend-mode:multiply" d="M0 0H1200V240H0Z"/></svg>`;
  return art7;
}
const panorama = ascent(),
  points = [147, 119, 140, 93, 113, 67];
export function cable(wk, windowStart, when, monday, action, showWeek) {
  let path =
    "M-10 140" +
    points
      .map(
        (y, i) =>
          " Q" + 200 * i + " " + (y + 26) + " " + (200 * i + 100) + " " + y,
      )
      .join("") +
    " Q1190 47 1250 8";
  return `<div class="cable">${panorama}<svg viewBox="0 0 1200 240" aria-hidden="true" preserveAspectRatio="none"><path d="${path}" fill="none" stroke="#092e34" stroke-width="5"/><path d="${path}" fill="none" stroke="#fff2c7" stroke-width="2.4"/></svg>
 <div class="car" style="left:${((wk - windowStart + 0.5) * 100) / 6}%;top:${points[wk - windowStart] / 2.4}%"><svg viewBox="0 0 68 80" width="100%" height="100%" aria-hidden="true"><path stroke="#062f36" stroke-width="4" d="M34 2V30"/><path d="M8 37L15 29H53L60 37L64 61L56 73H12L4 61Z" fill="#fa5525" stroke="#082f35" stroke-width="3"/><path fill="#ffb34c" d="M15 31H53L59 38H9ZM7 57H61V60H7Z"/><path fill="#113b42" d="M13 40H54L58 55H10Z"/><path d="M17 40H25L16 54H11ZM35 40H40L31 54H26Z" fill="#95dad1"/><path stroke="#fd9350" stroke-width="2" d="M22 39V56M45 39V56"/><path fill="#ffda9d" d="M25 63H43V66H25Z"/></svg></div>
 ${points.map((y, i) => `<button class="stop ${wk === i + windowStart ? "current" : ""}" aria-label="Week of ${when(monday(i + windowStart))}" aria-pressed="${wk === i + windowStart}" data-action="${action(() => showWeek(i + windowStart))}" style="left:${((i + 0.5) * 100) / 6}%;top:${y / 2.4}%"><i></i></button>`).join("")}</div>`;
}

export function relayArt(active) {
  const id = "rly" + (relayArt.serial = (relayArt.serial || 0) + 1) + "-";
  const ink = "#082f38",
    blue = "#12505a",
    pine = "#0f766c",
    ice = "#a2d9bf",
    milk = "#fff9dd",
    sand = "#ffdc93",
    sun = "#ffb240",
    fire = "#ff5b22",
    rust = "#b63d20";
  const path = (fill, d) => `<path fill="${fill}" d="M${d}"/>`;
  const pen = (c, w, d) =>
    `<path fill="none" stroke="${c}" stroke-width="${w}" d="M${d}"/>`;
  const dot = (c, x, y, r) =>
    `<circle cx="${x}" cy="${y}" r="${r}" fill="${c}"/>`;
  const at = (x, y, s, art) =>
    `<g transform="translate(${x} ${y}) scale(${s})">${art}</g>`;
  const use = (name, x, y, s = 1) =>
    `<use href="#${id + name}" transform="translate(${x} ${y}) scale(${s})"/>`;
  const repeat = (n, f) => Array.from({ length: n }, (_, i) => f(i)).join("");
  let seed = 1749;
  const rand = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  const cloud = path(
    milk,
    "0 0L45 -3Q52 -8 68 -6Q88 -20 107 -7Q127 -10 137 -4L163 -3 154 -2 196 0 88 2Z M30 6L66 4 110 5Z",
  );
  const fir = (shadow, light) => {
    function branches(dir) {
      let d = "0 -100";
      for (let i = 1; i <= 12; i++) {
        const w = dir * Math.round(i * (1.25 + rand() * 0.75)),
          y = i * 7 - 100;
        d += `L${Math.round(w * 0.45)} ${y - 5} ${w} ${y + 4} ${Math.round(w * 0.7)} ${y + 2} ${w} ${y + 7} ${Math.round(w * 0.35)} ${y + 3}`;
      }
      return d + "L0 -8Z";
    }
    return (
      path(shadow, "0 -100L-2 1H2Z") +
      path(light, branches(-1)) +
      path(shadow, branches(1))
    );
  };
  const range = (lit, shadow, snow) =>
    path(
      lit,
      "-239 144L-189 99 -178 102 -141 67 -128 70 -123 64 -95 78 -61 41 -56 45 -41 30 -33 33 -17 11 -12 13 0 0 12 7 20 20 26 22 55 54 71 49 101 77 109 73 148 106 179 100 229 142 232 171 -240 162Z",
    ) +
    path(
      shadow,
      "0 0L12 7 20 20 26 22 55 54 71 49 101 77 109 73 148 106 179 100 229 142 212 148 143 131 111 113 123 134 69 101 91 128 57 112 36 87 40 101 11 57 23 64 3 32 7 53 -4 37Z M-61 41L-56 45 -72 73 -68 59 -87 76Z M-141 67L-128 70 -123 64 -95 78 -122 106 -124 97 -144 116 -136 87Z M-27 69L-33 102 -44 111 -33 79Z",
    ) +
    path(
      snow,
      "0 0L-12 13 -17 11 -33 33 -41 30 -56 45 -61 41 -95 78 -76 68 -63 51 -63 62 -47 46 -78 94 -52 68 -56 78 -24 42 -37 68 -15 43 -19 62 -6 29 -9 34Z M0 0L12 7 20 20 26 22 55 54 33 39 24 31 31 47 15 25 18 34Z M-141 67L-178 102 -151 89 -164 110 -142 90 -148 107 -130 74Z M71 49L55 54 63 65 65 57 78 68 74 59 90 71Z M-45 67L-86 113 -62 94Z M-2 49L-8 88 0 74Z",
    ) +
    path(
      lit,
      "12 34L40 67 32 62 51 89 30 74Z M50 57L82 91 81 84 100 100 79 88Z",
    );
  const defs = `<defs>
    <linearGradient id="${id}sky" x2="0%" y2="77%"><stop stop-color="#9cded3"/><stop offset=".52" stop-color="#ffe9b7"/><stop offset="1" stop-color="#ffae55"/></linearGradient>
    <linearGradient id="${id}lake" x2="0%" y2="100%"><stop stop-color="#f8e1a2"/><stop offset=".28" stop-color="#8dd2ba"/><stop offset="1" stop-color="#247d81"/></linearGradient>
    <filter id="${id}paper" x="0" y="0" width="100%" height="100%"><feTurbulence type="fractalNoise" baseFrequency=".7" numOctaves="2" seed="7" stitchTiles="stitch"/></filter>
    <g id="${id}fir">${fir(ink, blue)}</g>
    <g id="${id}spruce">${fir("#115e60", "#197a6b")}</g>
    <g id="${id}cloud">${cloud}</g>
    <g id="${id}range">${range("#f8bf77", "#61a399", milk)}</g>
    <g id="${id}far">${range("#f6c482", "#9eb99c", "#fff0c7")}</g>
  </defs>`;
  // One serrated silhouette per valley wall, including the fir line.
  function bank(c, pts, woods) {
    let d = "-2 210";
    for (let k = 1; k < pts.length; k++) {
      const [x, y] = pts[k - 1],
        [x2, y2] = pts[k];
      for (let a = x; a < x2; a += 4) {
        const b = Math.round(y + ((y2 - y) * (a - x)) / (x2 - x) + rand() * 4);
        d += "L" + a + " " + b;
        if (woods)
          d += `l1 -${Math.round(woods * (0.15 + 0.85 * rand()))} 2 ${woods}`;
      }
    }
    return path(c, d + "L1204 208Z");
  }
  const sky =
    path("url(#" + id + "sky)", "0 0H1200V200H0Z") +
    `<g opacity=".68">${use("cloud", 12, 62, 0.62) + use("cloud", 233, 43, 0.88) + use("cloud", 452, 52, 0.67) + use("cloud", 734, 28, 0.48) + use("cloud", 803, 67, 0.7) + use("cloud", 1009, 50, 0.84)}</g>`;
  const birds = `<g class="distant">${at(910, 52, 0.82, path(ink, "-11 -4Q-5 -5 0 0Q3 -5 10 -4Q4 -3 0 3Q-5 -3 -11 -4Z M11 8Q15 8 18 11Q21 7 26 7Q21 9 18 14Q16 10 11 8Z M-33 7Q-28 6 -24 9Q-22 6 -18 6Q-22 7 -24 11Q-28 8 -33 7Z"))}</g>`;
  const hills =
    bank("#e7ae6f", [
      [-2, 63],
      [94, 79],
      [140, 66],
      [232, 96],
      [318, 64],
      [377, 89],
      [486, 59],
      [570, 99],
      [661, 63],
      [801, 100],
      [860, 81],
      [992, 102],
      [1102, 78],
      [1204, 55],
    ]) +
    use("far", 77, 64, "1.03 .79") +
    use("far", 479, 57, ".94 .89") +
    use("far", 896, 70, ".8 .68") +
    use("range", 362, 33, "1.02 .91") +
    use("range", 758, 50, "-.92 .81") +
    use("range", 1131, 35, "1 .93") +
    birds +
    bank("#44988b", [
      [-2, 64],
      [85, 96],
      [149, 113],
      [261, 82],
      [337, 127],
      [418, 94],
      [525, 121],
      [649, 89],
      [702, 100],
      [794, 82],
      [902, 116],
      [1004, 84],
      [1111, 104],
      [1204, 61],
    ]) +
    bank(
      "#227e76",
      [
        [-2, 83],
        [93, 111],
        [188, 94],
        [263, 126],
        [316, 103],
        [404, 141],
        [505, 105],
        [593, 131],
        [668, 111],
        [739, 132],
        [793, 125],
        [901, 94],
        [1003, 126],
        [1129, 98],
        [1204, 114],
      ],
      6,
    ) +
    bank(
      "#176263",
      [
        [-2, 70],
        [98, 117],
        [162, 105],
        [306, 141],
        [403, 150],
        [490, 131],
        [550, 120],
        [618, 128],
        [746, 155],
        [833, 133],
        [947, 106],
        [1006, 129],
        [1157, 114],
        [1204, 80],
      ],
      9,
    ) +
    path("url(#" + id + "lake)", "0 146H1200V200H0Z") +
    repeat(78, (i) => {
      let x = Math.round(1200 * rand()),
        y = 149 + Math.round(46 * rand()),
        w = Math.round(rand() * 39 + 5);
      return path(i % 3 ? "#b5dcc0" : milk, `${x} ${y}l${w} -1 -4 1.7Z`);
    }) +
    path(
      sand,
      "787 146H868L832 149 875 151 829 152 846 154 799 155 836 157 791 160 854 162 777 163 812 166 761 167 791 169 834 172 794 172 760 177 789 172 753 169 782 165 743 162 783 158 762 157 806 152 767 151Z",
    ) +
    path(
      blue,
      "0 126L89 129 173 146 243 145 316 151 365 151 323 155 333 157 258 157 201 175 0 184Z M465 153L519 141 555 139 607 142 666 139 718 154 678 155 692 157 624 162 565 163 506 155Z M834 155L927 139 1026 157 1200 122V174L990 167 920 160Z",
    ) +
    path(
      ink,
      "0 109L88 152 169 163 244 159 292 170 316 170 367 185 333 186 344 189 259 192 274 195 98 202 0 201Z M406 187L471 184 494 173 559 169 579 153 624 161 687 164 748 177 700 179 733 182 668 187 785 198 666 201 410 206 476 195 445 193 502 189Z M776 190L868 179 931 157 1073 163 1201 111V202H846L924 193 874 191Z",
    ) +
    [
      [2, 189, 1.14],
      [33, 175, 0.98],
      [59, 179, 0.73],
      [93, 177, 0.53],
      [1100, 179, 0.65],
      [1138, 176, 0.96],
      [1160, 190, 0.73],
      [1191, 194, 1.31],
    ]
      .map(([x, y, s]) => use("fir", x, y, s))
      .join("");
  const edges = `<g class="distant">${repeat(38, (i) => {
    const x = Math.round(115 * rand());
    return use(
      i < 14 ? "spruce" : "fir",
      i % 2 ? x : 1200 - x,
      171 + Math.round(rand() * 13),
      Math.round((1 - x / 150) * (35 + rand() * 92)) / 100,
    );
  })}</g>`;
  const roof = (i) => (active === i ? fire : "#1a716e");
  const windowAt = (x, y, s = 1) =>
    at(
      x,
      y,
      s,
      path(ink, "0 0H15V23H0Z") +
        path(sun, "2 2H13V20H2Z") +
        path(milk, "2 2H6V20H2Z M-1 22L16 21 16 23 -1 24Z") +
        pen(blue, 1.5, "7 1V21M1 9H14"),
    );
  const cabin =
    path(
      milk,
      "-53 -66Q-62 -76 -43 -86C-31 -93 -53 -103 -70 -99Q-56 -98 -60 -91C-78 -84 -53 -83 -58 -79Q-64 -73 -58 -66Z",
    ) +
    path(
      ink,
      "-64 -64V-77H-49V-65L-37 -78 23 -75 58 -38 53 -33 52 0 -74 1 -74 -32 -84 -32Z",
    ) +
    path(sand, "-70 -36L-37 -70 -3 -34 -3 -1 -70 1Z") +
    path("#dc8c3b", "-70 -36L-37 -70 -3 -34 -3 -23 -38 -57 -70 -25Z") +
    pen("#dc8c3b", 1, "-69 -20H-4 M-69 -14H-4 M-69 -8H-4") +
    path(blue, "1 -30L50 -36 50 -2 1 -2Z") +
    path(
      ink,
      "-85 -31L-37 -80 25 -77 65 -36 -2 -27 -37 -65 -76 -26Z M-46 -28H-28V0H-46Z",
    ) +
    path(roof(0), "-82 -32L-37 -76 24 -74 60 -39 -1 -33 -37 -70 -77 -30Z") +
    path("#08394456", "-83 -32L-37 -76 -1 -33 -37 -70 -77 -30Z") +
    repeat(6, (i) => pen("#122b3a55", 1.6, -30 + 10 * i + " -73l31 38")) +
    path(
      milk,
      "-86 -31L-39 -80Q-6 -84 26 -77L39 -62 23 -68 26 -63 14 -67 5 -68 8 -63 -12 -70 -17 -65 -23 -70 -35 -73 -70 -36Z M-2 -38L47 -42 41 -45 60 -42 65 -36 -2 -32Z M-66 -80H-47V-76H-66Z",
    ) +
    dot(ink, -37, -44, 8) +
    dot(sun, -37, -44, 5.4) +
    pen(ink, 1.7, "-43 -44H-31M-37 -50V-38") +
    path(rust, "-43 -25H-31V0H-43Z") +
    path(sun, "-41 -23H-33V-14H-41Z") +
    dot(milk, -34, -8, 1.4) +
    windowAt(-63, -23, 0.72) +
    windowAt(-21, -23, 0.72) +
    windowAt(6, -27, 0.9) +
    // The writer's projecting sign. A bound notebook with a feather fitted into the spine.
    path(ink, "37 -33L29 -51 35 -58 63 -61 79 -69 82 -61 78 -9 40 0 34 -7Z") +
    path(rust, "30 -48L68 -56 71 -4 37 0Z") +
    path(milk, "37 -53L70 -59 73 -11 39 -5Z") +
    pen(
      blue,
      2,
      "35 -44L41 -45 M35 -36L41 -37 M35 -28L42 -29 M36 -20L42 -21 M37 -12L43 -13",
    ) +
    pen(
      "#83b9a8",
      2,
      "46 -41L60 -43 M46 -34L62 -36 M46 -27L61 -29 M46 -20L55 -21",
    ) +
    path(
      ink,
      "52 -13L61 -38C58 -59 80 -85 99 -85L95 -60 85 -47 87 -39 63 -31Z",
    ) +
    path(sand, "62 -39Q62 -65 96 -81L73 -41 64 -35Z") +
    path(
      milk,
      "57 -24L95 -81Q96 -63 90 -56L83 -52 88 -51 82 -46 75 -43 84 -44 80 -40 65 -34Z",
    ) +
    path(ink, "55 -18Q68 -51 89 -72L67 -39Z");
  const antenna =
    path(ink, "-58 -6L-39 -96H-32L-11 -5H-20L-35 -87 -50 -5Z") +
    pen(
      ink,
      2.5,
      "-41 -65L-23 -46H-46L-29 -65H-41 M-45 -46L-20 -24H-51L-26 -46 M-40 -65L-32 -77H-39L-31 -65",
    ) +
    path(milk, "-44 -63L-42 -72H-30L-28 -63Z M-49 -42L-46 -54H-26L-23 -42Z") +
    path(rust, "-43 -64L-42 -68H-30L-29 -64Z M-47 -43L-46 -49H-26L-24 -43Z") +
    dot(milk, -35, -94, 8.8) +
    dot(fire, -35, -94, 6.2) +
    pen(
      ink,
      3.8,
      "-47 -106Q-59 -94 -47 -82 M-23 -106Q-11 -94 -23 -82 M-55 -114Q-74 -94 -55 -74 M-15 -114Q4 -94 -15 -74",
    ) +
    pen(
      sand,
      1.8,
      "-40 -41L-46 -9 M-31 -41L-25 -9 M-40 -40L-28 -26H-43L-31 -40 M-42 -25L-28 -11 M-27 -25L-44 -11",
    ) +
    path(
      ink,
      "-70 -6H-4V1H-70Z M-29 -52L3 -72 54 -69 79 -48 74 -43 73 0 -24 0 -24 -46Z",
    ) +
    path(sand, "-20 -44H27V0H-20Z") +
    path(blue, "28 -44L70 -45V0H28Z") +
    path(ink, "-36 -45L0 -75 54 -72 82 -46 32 -38 -36 -40Z") +
    path(roof(1), "-30 -46L1 -72 54 -69 77 -48 30 -43Z") +
    path("#082f3844", "1 -72L31 -43 77 -48 54 -69Z") +
    repeat(4, (i) => pen("#092f3966", 1.7, 10 + i * 11 + " -68l22 22")) +
    path(
      milk,
      "-34 -48L-2 -76 56 -73 66 -63 49 -65 53 -60 33 -65 27 -62 14 -67 1 -70 -24 -48Z M-35 -48H26L24 -51 47 -48 76 -51 83 -46 32 -42 -36 -44Z",
    ) +
    path(ink, "-18 -37H24V-6H-18Z") +
    path(milk, "-15 -34H21V-10H-15Z") +
    pen(blue, 2.8, "-15 -33L3 -19 21 -33 M-15 -10L-3 -23 M21 -10L8 -23") +
    windowAt(34, -36, 0.9) +
    windowAt(51, -36, 0.9) +
    path(
      ink,
      "25 -19L83 -23V-18L25 -15Z M28 -19L31 -18V0H28Z M79 -20H82V0H79Z M49 -18H52V0H49Z",
    ) +
    pen(sand, 1.7, "26 -20L83 -24M29 -13L81 -15") +
    pen(milk, 2, "-82 -13L-52 -11M-80 -19V-3 M-64 -18V-2 M-54 -17V-3");
  const lodge =
    path(
      ink,
      "-75 -31L-56 -61 -19 -60 -19 -74 -27 -74 -7 -108 15 -108 31 -74 22 -72 22 -50 62 -51 80 -27 73 -24V0H-72V-28Z",
    ) +
    path(sand, "-68 -34H-20V0H-68Z M-16 -76H17V0H-16Z") +
    path(blue, "-11 -45H71V0H-11Z") +
    path(
      ink,
      "-82 -30L-59 -64H-19V-30L-77 -25Z M-17 -71H22L17 -66H-16Z M-19 -31L0 -58 62 -56 84 -27 71 -24 -19 -27Z",
    ) +
    path(
      roof(2),
      "-77 -31L-58 -60H-20V-34Z M-15 -31L1 -55 60 -53 78 -30Z M-21 -77L-5 -109 13 -109 26 -77Z",
    ) +
    path(
      ink,
      "-25 -75L-4 -112 11 -111 30 -75 25 -75 4 -102 -17 -75Z M0 -112H4V-120H0Z",
    ) +
    dot(sun, 2, -119, 3) +
    path(
      milk,
      "-83 -30L-59 -64 -21 -63 -21 -57 -38 -56 -36 -52 -55 -56 -70 -35Z M-25 -74L-6 -109 13 -110 21 -96 10 -100 7 -96 2 -103 -16 -76Z M-26 -77L-2 -79 29 -76 30 -73 -24 -72Z M-16 -36L-1 -57 60 -57 68 -46 55 -49 50 -46 41 -50 28 -48 31 -44 19 -50 4 -51 -9 -36Z",
    ) +
    dot(ink, 0, -57, 16) +
    dot(milk, 0, -57, 12.8) +
    pen(ink, 3, "0 -67V-57L8 -53") +
    dot(rust, 0, -57, 2) +
    path(sand, "-15 -48L-8 -40 9 -40 14 -48V1H-15Z") +
    path(ink, "-9 0V-15A9 9 0 0 1 9 -15V0Z") +
    path(sun, "-5 0V-15A5 5 0 0 1 5 -15V0Z") +
    windowAt(-64, -25, 0.83) +
    windowAt(-45, -26, 0.83) +
    path(ink, "19 -46L67 -48 69 -5 19 -3Z") +
    path(milk, "22 -43L64 -45 65 -7 22 -5Z") +
    path(fire, "22 -44L64 -46V-34L22 -33Z") +
    pen(ink, 3.8, "31 -48V-40 M55 -49V-41") +
    repeat(6, (i) =>
      dot(
        i === 4 ? fire : pine,
        31 + 12 * (i % 3),
        i < 3 ? -26 : -15,
        i === 4 ? 5.4 : 3.5,
      ),
    );
  const stations = [cabin, antenna, lodge]
    .map((building, i) => {
      const woods = [
        [
          [-85, -1, 0.94],
          [-110, 4, 0.68],
          [-74, 0, 0.54],
          [101, 0, 0.49],
        ],
        [
          [-98, 0, 0.84],
          [-119, 5, 0.52],
          [-76, 0, 0.46],
          [97, 0, 0.99],
          [79, 0, 0.67],
          [114, 0, 0.6],
        ],
        [
          [-103, 0, 1.04],
          [-81, 2, 0.7],
          [88, 1, 0.69],
          [113, 2, 0.96],
        ],
      ][i]
        .map(([x, y, s], k) => {
          const fir = use(k % 2 ? "fir" : "spruce", x, y, s);
          return Math.abs(x) > 96 ? `<g class="distant">${fir}</g>` : fir;
        })
        .join("");
      const snow =
        path(
          ink,
          "-135 5L-100 -8 -86 -5 -62 -10 19 -3 87 -7 134 7 88 11 104 13 25 21 -80 15 -52 11Z",
        ) +
        path(
          milk,
          "-109 2L-93 -3 -70 -2 -43 0 -66 2 -11 0 7 -3 53 -1 85 -5 111 0 94 4 112 7 71 6 33 11 5 9 22 6 -29 7 -72 4Z",
        ) +
        path(
          ice,
          "-93 0L-41 1 -74 4 -27 4 -10 9 -65 8 -50 6 -114 4Z M5 3L60 -1 42 3 95 1 64 5 73 7 20 7 33 5Z",
        );
      return `<svg x="${((i + 0.5) * 100) / 3 - 20}%" y="32%" width="40%" height="68%" viewBox="-132 -125 264 145" preserveAspectRatio="xMidYMax meet">${woods + building + snow}</svg>`;
    })
    .join("");
  const plane =
    path(
      ink,
      "-44 -6L-51 -21H-38L-27 -9 -6 -9 0 -18 18 -18 26 -9 37 -7 42 -3V5L35 9 15 12 -17 8 -40 1 -47 -2Z",
    ) +
    path(
      fire,
      "-41 -5L-47 -19H-39L-28 -7 25 -7 37 -5 39 0 36 6 17 9 -10 6 -36 0Z",
    ) +
    path(
      milk,
      "-41 -6L-33 -7 -31 -5 32 -4 32 -2 -39 -2Z M2 -16H8V-10H-1Z M11 -16H17L22 -10H11Z",
    ) +
    path(
      sun,
      "-42 -12L-44 -16 -38 -16 -35 -12Z M-26 0L15 4 30 1 31 5 20 8 -8 6Z",
    ) +
    path(
      ink,
      "-9 -17L-4 -22 20 -21 26 -17Z M-3 -2L13 -1 -4 17 -19 17Z M31 -7L35 -7 35 6 31 8Z M41 0Q39 -17 42 -18Q46 -17 43 -1Q46 18 43 19Q40 18 41 0Z",
    ) +
    path(fire, "-3 -2H10L-5 14 -15 15Z M-8 -18L-4 -21H19L22 -18Z") +
    path(milk, "-12 11H-3L-6 14H-15Z") +
    pen(ink, 2, "14 9L22 17 27 8") +
    dot(ink, 22, 17, 4.5) +
    dot(sand, 22, 17, 1.8) +
    dot(ink, -30, 4, 2.6) +
    dot(fire, 44, 0, 3.3);
  const legs = [
    "-10 56Q95 64 200 35",
    "200 35C339 0 454 22 600 35",
    "600 35C711 51 853 3 1000 35",
  ]
    .map(
      (d, i) =>
        `<path class="flight-leg" fill="none" stroke="${i <= active ? rust : blue}" opacity="${i <= active ? 1 : 0.64}" d="M${d}"/>`,
    )
    .join("");
  const layer = (art) =>
    `<svg width="100%" height="100%" viewBox="0 0 1200 200" preserveAspectRatio="none">${art}</svg>`;
  // The workspace replaces its markup on selection. Take off from the previous stop only on a change.
  const last = Number(document.querySelector(".relay-art")?.dataset.stop);
  const flight =
    Number.isInteger(last) && last !== active
      ? `class="relay-flight" style="--flight-dx:${((last - active) * 100) / 3}%"`
      : "";
  return `<div class="relay-art" data-stop="${active}" aria-hidden="true"><svg width="100%" height="100%" stroke-linecap="round" stroke-linejoin="round">
    ${defs + layer(sky)}
    <svg x="59%" y="21%" width="20%" height="47%" viewBox="-47 -47 94 94">${dot(milk, 0, 0, 46) + dot(sun, 0, 0, 42)}</svg>
    ${layer(hills + edges) + stations}
    <rect width="100%" height="100%" opacity=".25" style="mix-blend-mode:multiply" filter="url(#${id}paper)"/>
    ${layer(legs)}
    <g ${flight}><svg x="${((active + 0.5) * 100) / 3 - 12}%" y="2.5%" width="24%" height="30%" viewBox="-55 -29 110 58" overflow="visible">
      <g class="mailplane"><g transform="rotate(-6)">${plane}</g></g>
    </svg></g>
  </svg></div>`;
}
