import canyon from "../art/canyon.webp";
import coast from "../art/coast.webp";
import dunes from "../art/dunes.webp";
import harbor from "../art/harbor.webp";
import skyline from "../art/skyline.webp";

export const scenes = [
  { image: canyon, name: "peak" },
  { image: coast, name: "coast" },
  { image: skyline, name: "skyline" },
  { image: dunes, name: "sands" },
  { image: harbor, name: "harbor" },
] as const;
// The start page opens on the harbor so it matches the product's cover art.
export const heroScenes = [scenes[4], scenes[2], scenes[1], scenes[0], scenes[3]] as const;
export type Scene = (typeof scenes)[number];
