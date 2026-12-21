const seq = (n, f) => Array.from({ length: n }, (_, i) => f(i)).join("");
function folioOriginal(n) {
  const bg = [
    "#150a32",
    "#fa5025",
    "#e9e4cd",
    "#0e202d",
    "#ffdfdb",
    "#f6edd8",
    "#eadfc4",
    "#240d46",
    "#151420",
    "#241055",
  ][n];
  let t = (
    x,
    y,
    size,
    txt,
    color = "white",
    w = 690,
    ff = "Inter,Arial,sans-serif",
  ) =>
    '<text x="' +
    x +
    '" y="' +
    y +
    '" fill="' +
    color +
    '" font-family="' +
    ff +
    '" font-weight="' +
    w +
    '" letter-spacing="' +
    -size * 0.047 +
    '" font-size="' +
    size +
    '">' +
    txt +
    "</text>";
  let c = (x, y, r, f) =>
    '<circle cx="' + x + '" cy="' + y + '" r="' + r + '" fill="' + f + '"/>';
  let a = [
    '<rect width="400" height="500" fill="url(#sky)"/><circle cx="200" cy="236" r="129" fill="url(#heat)" mask="url(#stripes)"/><path fill="#170931" d="M0 284L75 250 161 312 208 294 253 324 347 235 400 266V500H0Z"/>' +
      seq(
        29,
        (i) =>
          '<path d="M200 315L' + (i * 64 - 696) + ' 500" stroke="#b33bfb"/>',
      ) +
      seq(
        12,
        (i) => '<path d="M0 ' + (320 + 1.48 ** i) + 'h400" stroke="#df49ea"/>',
      ) +
      t(
        20,
        35,
        13,
        "STEREO   ◉    HI-FI                                       NTSC",
      ) +
      t(18, 95, 68, "Afterglow") +
      t(18, 477, 33, "T–120") +
      t(302, 478, 19, "VHS ▰"),
    t(15, 66, 61, "raumklang", "#12131a") +
      t(20, 94, 15, "musikhalle zürich      /      06.09 — 18.11", "#141414") +
      '<g transform="rotate(-28 210 310)">' +
      seq(
        12,
        (i) =>
          '<ellipse cx="' +
          (34 + i * 30) +
          '" cy="320" rx="' +
          (10 + i * 4) +
          '" ry="' +
          (46 + i * 13) +
          '" fill="none" stroke="#121212" stroke-width="12"/>',
      ) +
      "</g>",
    t(24, 68, 58, "Herbarium", "#233b27", 400, "Georgia") +
      t(25, 96, 13, "PLATE   08      /      OLEA EUROPAEA", "#233b27") +
      '<g transform="rotate(24 200 320)">' +
      seq(9, (i) =>
        seq(
          2,
          (j) =>
            '<g transform="translate(200 ' +
            (438 - i * 32 - j * 11) +
            ") scale(" +
            (j ? 1 : -1) +
            " 1) rotate(" +
            i * 5 +
            ')"><path d="M0 0Q38 -92 140 -94Q84 -9 0 0" fill="' +
            ["#465432", "#788447", "#233c30"][i % 3] +
            '"/><path d="M0 0L125 -86" stroke="#d8d6b2"/></g>',
        ),
      ) +
      '<path d="M200 500V162" stroke="#66543a" stroke-width="4"/></g>' +
      t(22, 477, 14, "Olive    /    1794", "#233b27"),
    seq(
      54,
      (i) =>
        '<ellipse rx="151" ry="58" transform="translate(200 215) rotate(' +
        i * 3.3 +
        ')" stroke="hsl(' +
        (182 + i * 3) +
        ' 90% 68%)" fill="none" stroke-width="2"/>',
    ) +
      t(20, 36, 15, "NO. 04      /      OPTICAL STUDIES") +
      t(15, 468, 78, "Spectrum", "#eee", 300),
    seq(
      2,
      (j) =>
        '<g style="mix-blend-mode:multiply">' +
        seq(22, (i) =>
          c(120 + j * 148, 238 + i * 5, 123 - i * 4, j ? "#ff2469" : "#1857ee"),
        ) +
        "</g>",
    ) +
      t(13, 103, 110, "echo", "#163dab", 850) +
      t(23, 467, 25, "print fair     /     14–16 oct", "#163dab"),
    seq(
      6,
      (i) =>
        '<path d="M-20 ' +
        (142 + i * 31) +
        "H120 Q210 " +
        (142 + i * 31) +
        " 210 " +
        (232 + i * 31) +
        "T300 " +
        (322 + i * 31) +
        'H440" stroke="' +
        ["#20292b", "#126166", "#469c91", "#ffba33", "#ee6524", "#bf3822"][i] +
        '" stroke-width="32" fill="none"/>',
    ) + t(20, 72, 61, "Transit 76", "#20292b", 870),
    '<g transform="rotate(-32 200 260)">' +
      c(182, 188, 129, "#d94723") +
      '<rect x="31" y="208" width="303" height="122" fill="#15191b"/><path d="M100 417L260 151 260 417Z" fill="#244b97"/></g>' +
      t(16, 476, 63, "bauhaus", "#161719"),
    '<rect width="400" height="500" fill="url(#haze)"/>' +
      t(20, 50, 18, "SOUND     /     008") +
      t(20, 464, 74, "Horizon", "white", 320),
    seq(
      6,
      (i) =>
        '<path d="M-20 ' +
        (328 + i * 27) +
        "L420 " +
        (44 + i * 27) +
        '" stroke="' +
        ["#e13283", "#e24254", "#ff8044", "#fec551", "#72cad9", "#564aaa"][i] +
        '" stroke-width="28"/>',
    ) +
      t(18, 71, 66, "E–180") +
      t(20, 96, 15, "SUPER HIGH GRADE") +
      t(20, 472, 32, "VIDEO CASSETTE"),
    seq(
      44,
      (i) =>
        '<path d="M0 ' +
        (260 + i * 4) +
        " Q80 " +
        (70 + i * 9) +
        " 200 " +
        (243 + i * 3) +
        "T400 " +
        (200 + i * 5) +
        '" stroke="hsl(' +
        (183 + i * 3) +
        ' 90% 67%)" fill="none" stroke-width="2"/>',
    ) +
      t(16, 90, 72, "Phase 01") +
      t(19, 466, 21, "DIGITAL STEREO     •     LP"),
  ][n];
  return (
    '<svg viewBox="0 0 400 500" style="background:' +
    bg +
    '" role="img" aria-label="' +
    "Folio" +
    ' study"><defs><linearGradient id="heat" x2="0" y2="1"><stop stop-color="#ffe785"/><stop offset="1" stop-color="#ff0076"/></linearGradient><linearGradient id="sky" x2="0" y2="1"><stop stop-color="#110c34"/><stop offset=".68" stop-color="#c62a99"/></linearGradient><linearGradient id="haze" x2=".15" y2="1"><stop stop-color="#142555"/><stop offset=".49" stop-color="#677adb"/><stop offset=".66" stop-color="#ffd58a"/><stop offset=".74" stop-color="#ef5222"/><stop offset="1" stop-color="#340e46"/></linearGradient><mask id="stripes"><rect width="400" height="500" fill="white"/>' +
    seq(
      14,
      (i) =>
        '<rect y="' +
        (178 + i * 13) +
        '" width="400" height="' +
        (2 + i * 0.68) +
        '"/>',
    ) +
    "</mask></defs>" +
    a +
    "</svg>"
  );
}
// Paper, ink, two accents, type family, three compositions and their titles.
const editions = {
  "historic-movements-bauhaus-1919-1933":
    "eee2c6 171921 d43b26 234b99 b 6 blocks wheel bauhaus form werk",
  "historic-movements-swiss-international-typographic-style-1945-1985":
    "ff5624 121212 f9ead0 121212 b 1 bars rings raumklang takt kreis",
  "mood-print-looks-risograph":
    "ffdbdc 183ecc ff2766 1536b0 b 4 flower wave echo flora tide",
  "screen-internet-neubrutalism":
    "fcdf31 18131c ff8cb9 9885ff b sticker panel wheel Pop! Click Spin",
  "futurisms-italian-futurism-speed-and-motion-1909":
    "eadcbf 29261f b73120 94826f b speed wheel rays Vento Moto Luce",
  "futurisms-retrofuturism-the-1950s-future":
    "ffedd1 104951 ea6551 67bcbc s rocket planet star Mars Venus Astro",
  "futurisms-raygun-gothic":
    "112f47 fff1b0 ef623d 73d4bb b planet rocket rays Orbit Nova Ion",
  "futurisms-dieselpunk-decodence":
    "242324 f4dbab b0603d 96816d s tower wheel speed Empire Dynamo Rail",
  "futurisms-space-age":
    "f5ede4 202738 ff612a a9bcc5 b planet chair rings Luna Pod Axis",
  "futurisms-cassette-futurism-chunky-keys-green-screens":
    "182222 83ffa0 f38b42 465351 m keys radar wave TAPE SYS-6 AUDIO",
  "futurisms-80s-synthwave-vhs":
    "150a32 fcf5ff ff2686 803cff b 0 8 9 Afterglow E–180 Phase",
  "futurisms-moody-corporate-futurism":
    "101922 e1ecfc 82a7d8 344865 l tower mesh rings Strata Union Array",
  "futurisms-y2k-futurism-y2k-chrome-later-cybercore":
    "a0c4ff 161269 f8f9ff 474cc1 c star planet flower Byte Orb Flux",
  "futurisms-neo-futurism-white-flowing-buildings":
    "a3c5de 152c44 ffffff e2f0fc l arch rings tower Arc Line Spire",
  "futurisms-afrofuturism-space-gold-ancient-egypt":
    "1e1223 f7ce66 d48c33 69314c s face planet rays Solar Aster Ra",
  "futurisms-sinofuturism-china-s-future-already-here":
    "130e23 8bfff2 ff4141 4243bc m city speed radar EAST RAIL LINK",
  "futurisms-gulf-futurism-desert-towers-man-made-islands":
    "e9caaa 573942 fff9e7 84c2cb l tower city palm Mirage Gulf Oasis",
  "historic-movements-arts-and-crafts-1850-1900":
    "193e32 f0daaa bc674e 78935e s garden flower palm Briar Rose Fern",
  "historic-movements-art-nouveau-c-1890-1910":
    "f6dca5 56392e bd6643 748c61 s cameo garden face Iris Mai Muse",
  "historic-movements-italian-futurism-1909":
    "dfcea8 1d2023 ab2f1f 787161 b rays speed bars ZANG Corso Treno",
  "historic-movements-constructivism-agitprop-c-1915-1935":
    "ecd9af 17171a c23118 9c8971 b wedge rays blocks PRESS CALL BUILD",
  "historic-movements-new-typography-tschichold-1928":
    "efe8da 1e1e1b e32d11 191919 b bars wedge grid typus neu satz",
  "historic-movements-art-deco-1925-1940-dark-deco":
    "132a30 ecc386 da9539 53736c s fan tower arch PALM RITZ CLUB",
  "historic-movements-googie-mid-century-kitsch-1940-1960":
    "f5deaa 1b4546 e53f30 45aea4 s star planet speed Motel Dine Jet",
  "historic-movements-brutalism-architecture":
    "d4cec4 262626 75726a 9b988e b slab tower blocks Beton Block Mass",
  "historic-movements-psychedelia-1960-1975":
    "fc80ac 491661 ffee47 f65b20 s ripple flower eye Melt Bloom Vision",
  "historic-movements-minimalism":
    "faf9f4 212121 ab4735 b7b6ad l dot line moon Still Rest Dusk",
  "historic-movements-maximalism-more-is-more":
    "410994 fffe76 ff4781 52edc4 b collage garden ripple MORE Wild Loud",
  "historic-movements-postmodernism-1975-1990-less-is-a-bore":
    "f0e6cd 1d2747 d35140 6486ae s collage blocks arch Form Play Port",
  "historic-movements-memphis-1980-1987-sottsass":
    "f7cadd 1e2021 fff24e 39bcba b confetti sticker collage Zig Pop Mix",
  "historic-movements-grunge-digital-1985-2000s":
    "322e2c f1edd5 d95529 85817e b tear noise eye Riot Static Raw",
  "historic-movements-japanese-modernism-1960s":
    "f4f1de 191815 ea3720 bdb3a0 b moon rings wave Nami En Umi",
  "mood-print-looks-dark-academia-tiktok-early-2020s":
    "251c16 e2c89c a5613c 725538 s book cameo palm Folio Vera Latin",
  "mood-print-looks-cottagecore-named-2018-surged-2020":
    "fff1da 545a33 e38f85 9ba96c s garden fruit flower Clover Apple Daisy",
  "mood-print-looks-botanical-general":
    "e9e4cd 233b27 ad5641 788447 s 2 fruit flower Herbarium Pomona Aster",
  "mood-print-looks-old-masters-renaissance-branding":
    "29180f f9daa0 c58147 70412a s cameo fruit face Oro Fig Alba",
  "mood-print-looks-ukiyo-e":
    "f4dfba 1b3444 c34026 558394 s wave peak moon Tide Snow Dawn",
  "mood-print-looks-techwear-label":
    "161819 f6f9e6 dfff21 44484a m label grid radar SHELL GRID ZONE",
  "mood-print-looks-art-history-glitch":
    "201c22 f4d6b6 fe5078 36d7c3 s glitch tear noise Venus Ruin Fade",
  "mood-print-looks-one-colour-perfume-ad":
    "eadcd4 553a37 936b63 bfa499 s scent flower face Nuit Fleur Soie",
  "mood-print-looks-koichi-sato-gradients":
    "182454 f6e4c1 ff7660 6861d9 l sphere mesh moon Air Mist Glow",
  "poster-look-fusions-old-masters-oil-c-1400-1700":
    "180f0e f7d5a1 c86c30 533327 s fruit face cameo Still Leda Vita",
  "poster-look-fusions-colour-woodblock-prints-c-1760-1860":
    "e6d5aa 25344b d05332 729588 s peak wave palm Fuji Sea Pine",
  "poster-look-fusions-19th-century-display-type-c-1810-1890":
    "f6dfb2 3c2118 b53621 90724b s circus fan rays SHOW FAIR STAR",
  "poster-look-fusions-sports-photographs":
    "15181b ffffff ee4426 696e75 b run ball speed Pace Court Sprint",
  "poster-look-fusions-instrument-layer-hud-micrographics":
    "061e27 78f6df ef8346 26636e m radar grid wave SCAN MAP WAVE",
  botanical: "eee3c2 374226 b35944 82905e s palm flower fruit Fern Rosa Pear",
  "space-age":
    "f5f0df 112645 ee462c 457aaa b rocket planet moon Lift Space Sol",
  "japanese-swiss":
    "eeeade 101619 e4321c 617586 b peak moon grid Kita Sun Grid",
  "neo-swiss":
    "efefed 0d0d0b 3249f8 919092 b rings bars blocks unit signal modul",
  "motion-blur-sports-poster-micrographics":
    "132037 f3fcfd ccfb38 377de5 b speed run ball Rush Fly Goal",
  "hard-tech":
    "07152b c6ecfa 4faadf 204372 m grid radar rings XR-12 ECHO SONAR",
  "american-dynamism":
    "ff6321 181816 f9eddb a23922 m label wheel slab JOB-8 PLANT MILL",
  "magazine-cover":
    "edd1c7 251514 dd3929 975442 s face cameo flower Mode Elle Edit",
  supergraphics:
    "f6edd8 20292b ee6524 126166 b 5 track ripple Transit Rally Loop",
  "soft-focus-screened":
    "203878 fce7e5 f58989 b599db l haze sphere dots Dream Velvet Veil",
  "soft-focus-bare":
    "fde3cc 693c54 d05d76 989ceb s sphere haze mesh Iris Rose Lake",
  "halftone-poem": "f0e4ce 282229 db4136 74646e s dots moon eye Rain Ash Ink",
  "ethereal-night-glow":
    "081126 f8f5ff 58fff3 4532ba l haze star sphere Aura Lux Moon",
  "tech-spec": "114693 e9fbff 9edbff 2667ae m grid rings rocket AX-1 B-04 V-72",
  "bitmap-editorial":
    "f4f3df 101010 1e1e1e 949488 m pixels dots noise BIT DUST COPY",
  "duotone-anime": "271953 f9adc7 eb6798 865cba b eye face star Look Rei Sky",
  "torn-paper-portrait":
    "f1e7d5 1f2021 dc4735 909083 b tear glitch face Cut Split Skin",
  "editorial-brutalism":
    "ffefca 111211 ea3626 3844a7 b blocks bars label PAGE TYPE VOL",
  "line-and-spectrum":
    "0e202d f5f9ff 56f5ff cb49fa l 3 rings wave Spectrum Prism Stereo",
  "visible-grid":
    "f3f2ec 222326 dd3b24 b9beb9 m grid wheel bars AXIS FORM UNIT",
  "second-world":
    "93b9d2 121b24 ffff65 fffcef b collage eye sticker Hello Look Day",
  "grainy-gradient":
    "240d46 ffffff ff7754 734de7 l 7 mesh sphere Horizon Flare Orbit",
  stamp: "efdead 15394d ac4327 709595 s peak rocket flower Alps Post Flora",
  "screen-internet-skeuomorphism-to-2010-2013":
    "40382e f8dfbc e5a64d 78624c s dial keys panel Radio Tape Notes",
  "screen-internet-frutiger-aero-c-2004-2013-revival-2023-24":
    "6ebee9 063666 b3f336 ffffff l bubble wave sphere Fresh Aqua Blue",
  "screen-internet-frutiger-metro-c-2012":
    "0c2736 eefafa 34ddce b5dc22 l track flower rings Beat Mix Spin",
  "screen-internet-flat-metro-2012-13":
    "062e58 ffffff e02975 00a8df l tiles panel keys Start Mail Home",
  "screen-internet-material-design-2014":
    "e7e9f1 252254 ed4461 5a67cb b panel tiles dial Inbox Today Timer",
  "screen-internet-web-brutalism":
    "ffffff 000000 ffff00 0000ff m panel label pixels WEB LINK PAGE",
  "screen-internet-neumorphism-viral-2020":
    "dde4ef 40526c c4cfdf e8edf7 l dial keys panel Pulse Play Focus",
  "screen-internet-glassmorphism-2021":
    "25206e ffffff f54dba 477aff l glass bubble panel Blur Flow Cast",
  "screen-internet-claymorphism":
    "f8d9f0 452451 f49dac a183fd b bubble dial tiles Puff Mood Play",
  "screen-internet-bento-grid-2023":
    "eeede8 191921 f9a641 b4aeff b tiles panel keys Studio Data Apps",
  "screen-internet-aurora-gradient-mesh-purple-ai-gradient-2024":
    "130e32 ffffff ee70ff 474cff l mesh haze sphere Muse Aura Nova",
  "screen-internet-liquid-glass-2025-ios-26":
    "4095d2 ffffff 50dec5 435fee l bubble glass dial Water Lens Time",
  "screen-internet-retro-web-win95":
    "008180 ffffff 000080 bfbfbf m window tiles keys Files Desk Calc",
  "screen-internet-intelligence-hud-live-data-dashboard":
    "061716 98ffba ffc562 286455 m radar city grid LIVE FEED EAST",
  "screen-internet-the-2024-26-ai-default-look":
    "f9f8ff 242139 8252ff b6bdf8 b panel mesh tiles Ask Spark Plan",
};
// eslint-disable-next-line no-unused-vars -- Called by the asset builder in its script context.
function poster(record, index = 0) {
  if (!Object.hasOwn(editions,record.id)) return null;
  const prefix = "folio-" + record.id + "-" + index + "-";
  const [paper, ink, accent, secondary, type, ...art] =
    editions[record.id].split(" ");
  const motif = art[index],
    title = art[index + 3];
  const scope = (svg) =>
    svg
      .replaceAll('id="', 'id="' + prefix)
      .replaceAll("url(#", "url(#" + prefix)
      .replace(
        "<svg ",
        '<svg xmlns="http://www.w3.org/2000/svg" aria-label="' + title + '" ',
      )
      .replace('aria-label="Folio study"', "");
  if (/^\d$/.test(motif)) return scope(folioOriginal(+motif));
  const [p, k, a, b] = [paper, ink, accent, secondary].map((x) => "#" + x),
    colors = [a, b, k],
    grad = "url(#mix)",
    glow = "url(#soft)";
  const rect = (x, y, w, h, f, r = 0) =>
    `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${f}" rx="${r}"/>`;
  const oval = (x, y, w, h, f, s = "none", v = 2) =>
    `<ellipse cx="${x}" cy="${y}" rx="${w}" ry="${h}" fill="${f}" stroke="${s}" stroke-width="${v}"/>`;
  const c = (x, y, r, f) => oval(x, y, r, r, f);
  const path = (d, f = "none", s = "none", w = 2) =>
    `<path d="${d}" fill="${f}" stroke="${s}" stroke-width="${w}"/>`;
  const group = (transform, body) => `<g transform="${transform}">${body}</g>`;
  const rotate = (angle, body) => group("rotate(" + angle + " 200 250)", body);
  const rays = (n, body) => seq(n, (i) => rotate((i * 360) / n, body));
  const text = (x, y, size, label, f = k) =>
    `<text x="${x}" y="${y}" fill="${f}" font-family="${type === "s" ? "Georgia,serif" : type === "m" ? "monospace" : "Inter,Arial,sans-serif"}" font-size="${size}" font-weight="${type === "b" ? 850 : type === "l" ? 350 : 500}" letter-spacing="${-size * 0.045}">${label}</text>`;
  const grid = seq(21, (i) =>
    path("M0 " + (i * 20 + 50) + "h400M" + i * 20 + " 50v400", "none", b, 0.8),
  );
  const star = rays(
    8,
    path("M188 250L200 79 212 250Z", type === "c" ? grad : a),
  );
  const leaf =
    path("M200 250Q100 188 200 100Q300 188 200 250", grad) +
    path("M200 250V108", "none", p);
  const flower = rays(10, leaf) + c(200, 250, 39, k) + c(200, 250, 26, a);
  const face =
    oval(200, 255, 143, 170, b) +
    path(
      "M179 419L189 329Q114 334 135 275L100 264L135 214Q149 131 220 141Q325 162 249 318L304 407Z",
      grad,
    ) +
    path("M142 225Q167 209 201 232L158 237Z", k) +
    path("M132 287L176 288L135 296Z", p) +
    path("M119 199C150 20 400 131 292 356L232 327L249 206L213 241L211 179Z", p);
  const peak =
    c(270, 190, 87, a) +
    path("M-40 370L187 146L450 393Z", k) +
    path("M102 230L187 146L286 238L213 207L187 255L174 204Z", p) +
    path("M0 321Q113 389 200 359T400 327V414H0Z", b);
  const wheel =
    c(200, 250, 152, k) +
    rays(28, rect(194, 102, 12, 121, p)) +
    c(200, 250, 59, a) +
    c(200, 250, 22, p);
  const rings = seq(38, (i) =>
    rotate(
      i * 4.75,
      oval(200, 250, 166, 59, "none", type === "l" ? grad : k, 2),
    ),
  );
  const ball =
    c(200, 250, 139, a) +
    rotate(
      -34,
      path(
        "M61 250H339M200 111V389M117 138Q222 250 117 362M283 138Q178 250 283 362",
        "none",
        k,
        8,
      ),
    );
  const run =
    c(264, 141, 32, a) +
    path(
      "M95 203L187 164L265 189L286 234L359 201M244 188L160 281L280 297L221 408M160 281L93 350L21 287",
      "none",
      k,
      27,
    );
  const tower = seq(
    6,
    (i) =>
      rect(24 + i * 29, 385 - i * 51, 352 - i * 58, 51, grad) +
      rect(32 + i * 29, 393 - i * 51, 336 - i * 58, 6, p),
  );
  const panel =
    rect(48, 123, 304, 258, b, type === "m" ? 0 : 24) +
    rect(48, 123, 304, 62, a, 8) +
    c(89, 154, 15, p) +
    seq(
      4,
      (i) =>
        c(87, 217 + i * 43, 11, a) +
        rect(115, 210 + i * 43, 194 - i * 23, 13, p, 6),
    );
  const bubble = (x, y, r) =>
    c(x, y, r, grad) +
    oval(x - r * 0.24, y - r * 0.58, r * 0.45, r * 0.19, "#ffffffaa") +
    oval(x, y, r, r, "none", "#fff9", 3);
  const soft = c(200, 250, 240, glow);
  const motifs = {
    blocks: rotate(
      -18,
      rect(68, 131, 155, 213, k) +
        c(246, 189, 88, a) +
        path("M101 388L322 219V388Z", b),
    ),
    wheel,
    rings,
    ball,
    run,
    peak,
    face,
    flower,
    star,
    panel,
    tower,
    bars: rotate(
      -33,
      seq(10, (i) =>
        rect(-30, 105 + i * 29, 190 + i * 28, 20, i === 3 ? a : k),
      ),
    ),
    wave: seq(23, (i) =>
      path(
        "M-30 " + (140 + i * 10) + "q105 -99 230 0t230 0",
        "none",
        i % 4 ? b : k,
        6,
      ),
    ),
    sticker: rotate(
      -15,
      rect(85, 125, 260, 260, k, 50) +
        rect(71, 111, 260, 260, a, 50) +
        c(154, 214, 18, k) +
        c(246, 214, 18, k) +
        path("M128 267Q200 385 272 267", "none", k, 15),
    ),
    speed:
      seq(16, (i) => rect(0, 110 + i * 18, 380 - i * 16, 14, i % 2 ? a : b)) +
      rotate(12, run),
    rays: rays(20, path("M200 250L126 32L165 32Z", a)) + c(200, 250, 85, k),
    planet:
      c(200, 250, 116, grad) +
      rotate(-25, oval(200, 250, 207, 38, "none", k, 10)) +
      c(329, 105, 18, a),
    rocket: rotate(
      32,
      path("M152 298L96 391L200 347L304 391L248 298Z", a) +
        path("M200 76Q292 172 245 339H155Q108 172 200 76", grad) +
        c(200, 204, 32, k) +
        c(200, 204, 23, p) +
        path("M173 351L200 444L227 351Z", a),
    ),
    chair:
      c(214, 209, 114, grad) +
      oval(187, 201, 85, 95, k) +
      oval(186, 255, 73, 39, a) +
      path("M204 310L173 375L113 397H305L236 375L222 310Z", b),
    keys:
      rect(37, 109, 326, 280, b, 17) +
      rect(55, 128, 290, 66, p, 8) +
      text(74, 175, 40, "012.45") +
      seq(12, (i) =>
        rect(
          56 + (i % 4) * 74,
          208 + Math.floor(i / 4) * 58,
          65,
          49,
          i === 11 ? a : grad,
          8,
        ),
      ),
    radar:
      grid +
      seq(6, (i) => oval(200, 250, 26 * i, 26 * i, "none", k)) +
      path("M200 250L200 96Q310 93 341 189Z", grad) +
      c(260, 181, 9, k) +
      c(108, 305, 7, a),
    mesh:
      rect(0, 0, 400, 500, grad) +
      c(93, 196, 266, glow) +
      c(353, 394, 237, glow),
    arch: seq(16, (i) =>
      oval(
        233 - i * 7,
        362 - i * 2,
        195 - i * 9,
        253 - i * 10,
        "none",
        i % 2 ? a : b,
        9,
      ),
    ),
    city:
      c(247, 195, 118, a) +
      seq(13, (i) =>
        rect(
          i * 33,
          135 + ((i * 97) % 200),
          32,
          295 - ((i * 97) % 200),
          i % 2 ? b : k,
        ),
      ),
    palm:
      path("M200 422V94", "none", k, 4) +
      seq(7, (i) =>
        group(
          "translate(0 " + (i * 33 - 42) + ")",
          rotate(55, leaf) + rotate(-55, leaf),
        ),
      ),
    garden: seq(12, (i) =>
      group(
        "translate(" +
          ((i % 4) * 102 - 150) +
          " " +
          (Math.floor(i / 4) * 110 - 110) +
          ") translate(120 150) scale(.4)",
        flower,
      ),
    ),
    cameo: oval(200, 250, 164, 190, k) + oval(200, 250, 157, 183, p) + face,
    wedge:
      c(256, 240, 130, k) +
      path("M0 162L259 236L0 395Z", a) +
      rotate(-22, rect(40, 117, 322, 18, b)),
    fan: seq(21, (i) =>
      group(
        "rotate(" + (i * 7 - 70) + " 200 395)",
        path("M200 395L184 136L200 100L216 136Z", grad, k),
      ),
    ),
    slab: seq(
      7,
      (i) =>
        rect(48 - i * 6, 107 + i * 42, 340, 40, b) +
        rect(70 - i * 6, 118 + i * 42, 318, 19, k),
    ),
    ripple: seq(24, (i) =>
      oval(
        200 + 30 * Math.sin(0.25 * i),
        250,
        221 - 9 * i,
        170 - 7 * i,
        colors[i % 3],
      ),
    ),
    dot: c(200, 250, 42, a),
    line: rect(81, 244, 238, 7, k),
    moon:
      c(200, 249, 113, a) +
      rect(0, 275, 400, 112, p) +
      rect(110, 301, 180, 3, k),
    collage: rotate(
      -15,
      rect(63, 85, 240, 260, b) +
        c(258, 263, 119, a) +
        group("translate(2 169) scale(.62)", wheel) +
        rotate(45, rect(20, 190, 371, 24, k)),
    ),
    confetti: seq(30, (i) =>
      group(
        "translate(" +
          ((i * 73) % 390) +
          " " +
          (110 + ((i * 103) % 290)) +
          ") rotate(" +
          i * 31 +
          ")",
        i % 2
          ? c(0, 0, 21, a)
          : path("M0 0l17 -23 17 23 17 -23", "none", i % 3 ? k : b, 9),
      ),
    ),
    tear:
      face +
      rotate(
        -10,
        path(
          "M0 222l43 11 30 -15 117 16 42 -13 80 19 90 -12V297L222 275L110 290L0 287Z",
          a,
        ),
      ),
    noise: seq(200, (i) =>
      rect(
        (i * 83) % 392,
        90 + ((i * 119) % 328),
        i % 91,
        i % 7,
        colors[i % 3],
      ),
    ),
    eye:
      path("M14 249Q177 23 386 249Q190 468 14 249Z", b, k, 14) +
      c(200, 250, 105, a) +
      c(200, 250, 67, k) +
      c(163, 210, 26, p),
    book: rotate(
      -13,
      rect(93, 104, 225, 300, b, 8) +
        rect(105, 99, 225, 300, a, 6) +
        rect(127, 99, 3, 300, k) +
        group("translate(137 124) scale(.45)", flower),
    ),
    fruit:
      c(157, 276, 106, grad) +
      c(249, 272, 106, grad) +
      group("translate(0 -52)", rotate(48, leaf)) +
      path("M199 205L180 99", "none", k, 7),
    label:
      rect(28, 101, 344, 308, k) +
      text(45, 207, 96, "A–12", p) +
      seq(49, (i) => rect(49 + i * 6, 244, (i % 5) + 1, 99, p)) +
      text(49, 382, 21, "0032   /   0814   /   6", p),
    glitch:
      face +
      seq(18, (i) =>
        rect(
          (i * 97) % 300,
          142 + i * 14,
          i % 2 ? 156 : 68,
          3 + (i % 9),
          colors[i % 3],
        ),
      ),
    scent:
      rect(155, 98, 90, 62, k) +
      rect(88, 160, 224, 226, grad, 28) +
      rect(110, 215, 180, 104, p) +
      text(139, 278, 32, "PARFUM"),
    sphere: c(200, 250, 149, grad) + soft,
    circus:
      seq(3, (i) =>
        text(52, 181 + i * 95, 90, ["THE", "BIG", "TOP"][i], i === 1 ? a : k),
      ) + rect(46, 392, 306, 6, k),
    track: rotate(
      -38,
      seq(7, (i) => rect(-80, 147 + i * 31, 550, 32, colors[i % 3])),
    ),
    haze: soft + rect(0, 264, 400, 142, glow),
    dots: seq(400, (i) =>
      c(
        (i % 20) * 18 + 29,
        91 + Math.floor(i / 20) * 17,
        4 + 4 * Math.cos(Math.hypot((i % 20) - 10, Math.floor(i / 20) - 10)),
        k,
      ),
    ),
    grid:
      grid +
      oval(200, 250, 140, 140, "none", k, 4) +
      path("M60 390L200 110L340 390Z", "none", a, 4),
    pixels: seq(144, (i) =>
      rect(
        32 + (i % 12) * 28,
        82 + Math.floor(i / 12) * 28,
        28,
        28,
        Math.sin(i * i) > 0 ? k : p,
      ),
    ),
    dial:
      c(207, 260, 148, b) +
      c(200, 250, 148, grad) +
      rays(40, rect(198, 117, 4, 13, k)) +
      c(200, 250, 99, p) +
      path("M200 173V250L250 275", "none", k, 9),
    bubble: bubble(147, 213, 116) + bubble(290, 333, 83) + bubble(302, 125, 49),
    tiles: seq(
      6,
      (i) =>
        rect(
          39 + (i % 2) * 165,
          90 + Math.floor(i / 2) * 111,
          157,
          103,
          i % 2 ? a : b,
          type === "l" ? 0 : 17,
        ) + c(82 + (i % 2) * 165, 131 + Math.floor(i / 2) * 111, 17, p),
    ),
    glass:
      c(130, 185, 104, a) +
      c(269, 319, 103, b) +
      rect(38, 156, 324, 193, "#ffffff52", 25) +
      text(58, 293, 79, "08:46"),
    window:
      rect(44, 135, 321, 240, "black") +
      rect(39, 130, 321, 240, b) +
      rect(43, 134, 311, 39, a) +
      text(51, 161, 24, "System") +
      text(62, 246, 23, "Ready.", "#111") +
      rect(212, 293, 119, 50, "#eee") +
      text(251, 327, 25, "OK", "#111"),
  };
  const drawing = [
    "rays",
    "bars",
    "track",
    "arch",
    "ripple",
    "collage",
    "blocks",
    "confetti",
    "rocket",
    "garden",
    "cameo",
  ].includes(motif)
    ? group(
        index === 1
          ? "translate(40 15) scale(.8)"
          : "translate(40 79) scale(.8)",
        motifs[motif],
      )
    : motifs[motif];
  const fontSize = Math.min(type === "s" ? 74 : 86, 490 / title.length);
  const heading = text(
    index === 1 ? 30 : 18,
    index === 1 ? 475 : 76,
    fontSize,
    title,
  );
  const caption = text(
    23,
    index === 1 ? 37 : 477,
    14,
    ["01     /     A", "02     /     B", "03     /     C"][index],
  );
  const stamp =
    record.id === "stamp"
      ? seq(
          21,
          (i) =>
            c(0, i * 25, 8, "white") +
            c(400, i * 25, 8, "white") +
            c(i * 25, 0, 8, "white") +
            c(i * 25, 500, 8, "white"),
        )
      : "";
  return scope(
    `<svg viewBox="0 0 400 500" role="img"><defs><linearGradient id="mix" x2=".4" y2="1"><stop stop-color="${a}"/><stop offset=".52" stop-color="${b}"/><stop offset="1" stop-color="${a}"/></linearGradient><radialGradient id="soft"><stop stop-color="${a}"/><stop offset="1" stop-color="${b}" stop-opacity="0"/></radialGradient></defs>${rect(0, 0, 400, 500, p)}${drawing}${heading}${caption}${stamp}</svg>`,
  );
}
