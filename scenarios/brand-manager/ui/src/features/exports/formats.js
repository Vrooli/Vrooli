"use strict";
/* ---------- every kind of app, and the files each one needs ---------- */
/* file: [path, size, what it is for, draw options or a maker name] */
const TYPE = {
  web: [
    "Websites and web apps",
    "world",
    [
      ["web/icon-16.png", 16, "Browser tab"],
      ["web/icon-32.png", 32, "Browser tab on sharp screens"],
      [
        "web/icon-dark-32.png",
        32,
        "Browser tab on dark browsers",
        { layer: "symbol", shape: false, fit: 0.98, darkTab: true },
      ],
      ["web/favicon.ico", 0, "Older browsers. Holds 16, 32 and 48", "ico"],
      ["web/apple-touch-icon.png", 180, "Added to an iPhone home screen", { round: 0 }],
      ["web/icon-192.png", 192, "Added to an Android home screen"],
      ["web/icon-512.png", 512, "Splash screen and install window"],
      ["web/icon-maskable-512.png", 512, "Android cuts this one to any shape", { round: 0, fit: 0.61 }],
      ["web/link-1200x630.png", 1200, "Shared in a chat or a post", "link"],
      ["web/site.webmanifest", 0, "Name and colours for installing", "manifest"],
      ["web/head.html", 0, "The lines to paste into the page", "head"],
    ],
  ],
  desktop: [
    "Windows, Mac and Linux",
    "mon",
    [
      ["desktop/icon.ico", 0, "Windows. Holds 16 to 256", "ico2"],
      ["desktop/icon.icns", 0, "Mac. Holds 32 to 1024", "icns"],
      ["desktop/icon-512.png", 512, "Linux"],
      ["desktop/tray.png", 32, "Menu bar, one colour", { look: "one", shape: false }],
    ],
  ],
  ios: [
    "iPhone and iPad",
    "phone",
    [
      ["ios/icon-1024.png", 1024, "The icon Apple cuts to shape", { round: 0 }],
      ["ios/layers/background.png", 1024, "Bottom layer for Icon Composer", { round: 0, layer: "bg" }],
      ["ios/layers/symbol.png", 1024, "Top layer. Apple adds the glass", { layer: "symbol", shape: false }],
      ["ios/icon-dark-1024.png", 1024, "Dark home screens", { round: 0, look: "dark" }],
      [
        "ios/icon-tinted-1024.png",
        1024,
        "Tinted home screens",
        { look: "one", shape: false, ink: "#ffffff", back: "#000000" },
      ],
    ],
  ],
  android: [
    "Android",
    "robot",
    [
      ["android/background.png", 432, "Bottom layer", { round: 0, layer: "bg" }],
      [
        "android/foreground.png",
        432,
        "Symbol, sized for the Android foreground",
        { layer: "symbol", shape: false, fit: 0.56 },
      ],
      [
        "android/one-colour.png",
        432,
        "Themed icons take their colour from this",
        { look: "one", shape: false, fit: 0.56 },
      ],
    ],
  ],
  shops: [
    "App shops",
    "star",
    [
      ["shops/app-store-1024.png", 1024, "App Store. No clear edges allowed", { round: 0 }],
      ["shops/google-play-512.png", 512, "Google Play", { round: 0 }],
      ["shops/google-play-1024x500.png", 1024, "Banner at the top of the Play page", "banner"],
      ["shops/windows-300.png", 300, "Microsoft Store", { round: 0 }],
      ["shops/chrome-128.png", 128, "Chrome Web Store. Clear edge all round", { pad: 0.75 }],
    ],
  ],
  ext: [
    "Browser extensions",
    "swap",
    [16, 32, 48, 128].map((z) => [
      `extension/icon-${z}.png`,
      z,
      { 16: "Toolbar", 32: "Windows", 48: "Extensions page", 128: "Install window" }[z],
    ]),
  ],
  plugin: [
    "Plugins and connectors",
    "robot",
    [
      ["plugin/icon-256.png", 256, "Shown in the plugin list"],
      ["plugin/plugin-brand.json", 0, "Name, line and colour", "plug"],
    ],
  ],
  cli: ["Command line", "file", [["cli/brand.txt", 0, "Name, line and colour for the first screen", "cli"]]],
  social: [
    "Social pages",
    "bell",
    [
      ["social/profile-800.png", 800, "Profile picture. Most sites cut a circle", { round: 0, fit: 0.6 }],
      ["social/header-1500x500.png", 1500, "Page header", "header"],
    ],
  ],
  print: [
    "Print and signs",
    "drop",
    [
      ["print/logo-full.png", 2400, "Logo with the name", "lock"],
      ["print/logo-one-colour.png", 2400, "Stamps, engraving, receipts", "lock1"],
      ["print/symbol-3000.png", 3000, "Symbol alone, clear background", { layer: "symbol", shape: false }],
    ],
  ],
  guide: [
    "The guide",
    "bulb",
    [
      ["logo/icon.png", 1024, "Full logo"],
      ["logo/symbol.png", 1024, "Symbol on transparency", { layer: "symbol", shape: false }],
      ["README.md", 0, "Start here", "readme"],
      ["guide.md", 0, "The brand in one page", "md"],
      ["tokens.json", 0, "Colours and type for other tools", "tok"],
    ],
  ],
};
TYPE.design = [
  "Design tools",
  "layers",
  [
    [
      "design/logo-layers.psd",
      1024,
      "Every layer kept apart, for Photoshop, Affinity, Krita and Photopea",
      "psd",
    ],
  ],
];
TYPE.show = [
  "Showing it off",
  "lamp",
  [
    ["show/logo-2048.png", 2048, "The logo in the finish you chose", "fin"],
    ["show/logo-apart-2048.png", 2048, "Its layers, pulled apart", "apart"],
    ["show/logo-measured.svg", 0, "With its measurements drawn on", "lines"],
  ],
];
/* a brand's own list: a logo with several layers gets a file for each */
const isDraft = (b) => !b.ver || ["draft", "review"].includes(b.st);
const exportModels = new WeakMap();
// Keep derived masks off the brand record. Originals stay unsplit when a
// visitor opens Files. A layered export still includes every visible part.
async function prepareExport(b, audience) {
  if (!b.m || !typesOf(audience).some((k) => k === "ios" || k === "design"))
    return;
  if (!b.m.whole) return findLayers(b);
  const source = b.m;
  if (exportModels.has(source)) return;
  const model = await showM(b);
  if (source !== b.m) return;
  exportModels.set(source, model);
  return !!model.layers?.length;
}
const exportModel = (b) => exportModels.get(b.m) || b.m;
const layerFilename = (name) =>
  name
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "") || "layer";
function exportTargets(kind, brand) {
  const targets = TYPE[kind][2];
  if (!look(brand))
    return kind === "guide" || kind === "cli"
      ? targets.filter(([, size]) => !size)
      : [];
  if (kind === "show" && !Scene.ok)
    return targets.filter((file) => file[3] !== "apart");
  if (kind !== "ios" && kind !== "design") return targets;

  const layers =
    exportModel(brand)?.layers?.filter((layer) => !layer.hide) || [];
  const layerFiles = (folder, use) =>
    layers.map((layer, index) => [
      `${folder}/${index + 2}-${layerFilename(layer.name)}.png`,
      1024,
      `${esc(layer.name)}. ${use}`,
      { layer: "symbol", shape: false, only: layer.id },
    ]);
  if (kind === "design") {
    const symbols =
      layers.length > 1
        ? layerFiles("design/layers", "On a clear background")
        : [
            [
              "design/layers/2-symbol.png",
              1024,
              "Symbol layer",
              { layer: "symbol", shape: false },
            ],
          ];
    return [
      ...targets,
      [
        "design/layers/1-background.png",
        1024,
        "Background layer",
        { round: 0, layer: "bg" },
      ],
      ...symbols,
    ];
  }
  if (layers.length <= 1) return targets;
  return targets.flatMap((file) => {
    if (file[0].endsWith("/symbol.png"))
      return layerFiles(
        "ios/layers",
        "A layer for Icon Composer. Apple adds the glass",
      );
    if (file[0].endsWith("/background.png"))
      return [["ios/layers/1-background.png", ...file.slice(1)]];
    return [file];
  });
}
const AUD = {
  dev: [
    "A developer",
    "Every app icon, the page lines and the guide",
    [
      "guide",
      "web",
      "desktop",
      "ios",
      "android",
      "shops",
      "ext",
      "plugin",
      "cli",
    ],
  ],
  print: ["A printer", "Large logos and exact colours", ["guide", "print"]],
  social: ["Social pages", "Profile pictures and headers", ["guide", "social"]],
  designer: [
    "A designer",
    "Every layer on its own, a layered file and the guide",
    ["guide", "design", "show"],
  ],
  agent: [
    "An agent",
    "The guide, colours and the logos it may place",
    ["guide", "web"],
  ],
  all: ["Everything", "All of it", Object.keys(TYPE)],
};
const offT = new Set(),
  typesOf = (u) =>
    [
      ...new Set([
        ...AUD[u][2],
        ...(["dev", "all"].includes(u)
          ? Object.keys(TYPE).filter((k) => TYPE[k][3])
          : []),
      ]),
    ].filter((k) => !offT.has(k));

// The screen, preview, folder index and ZIP all use the same filtered targets.
function exportPlan(b, audience) {
  const groups = typesOf(audience)
    .map((key) => ({ title: TYPE[key][0], files: exportTargets(key, b) }))
    .filter((group) => group.files.length);
  const files = groups.flatMap((group) => group.files);
  const paths = new Set();
  for (const [path, size] of files) {
    if (
      !/^[a-z0-9_-]+(?:\/[a-z0-9_-]+)*\.[a-z0-9]+$/i.test(path) ||
      !Number.isInteger(size) ||
      size < 0 ||
      size > 4096
    )
      throw Error("Invalid export target. Check the file settings.");
    if (paths.has(path.toLowerCase()))
      throw Error(
        "Two files have the same name. Check the file settings for " +
          path +
          ".",
      );
    paths.add(path.toLowerCase());
  }
  return { audience, groups, files };
}
