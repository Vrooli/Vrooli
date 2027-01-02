import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import {
  DEFAULT_ASSET,
  FONT_FILE,
  ICONS_FILE,
  SIZE,
  checkArtwork,
  buildArtworkHtml,
  buildSceneScript,
  decodeBmp,
  inspectBmp,
  readDisplayName,
  readLogoMark,
  renderArtwork,
  validateDisplayName,
} from "./setup-artwork.mjs";

const SCRIPT_FILE = new URL("./setup-artwork.mjs", import.meta.url);

function luminance([r, g, b]) {
  const channel = (value) => {
    const c = value / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

function contrast(a, b) {
  const [high, low] = luminance(a) >= luminance(b) ? [luminance(a), luminance(b)] : [luminance(b), luminance(a)];
  return (high + 0.05) / (low + 0.05);
}

function median(values) {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length / 2)];
}

function pixelsIn(bmp, predicate, yStart = 0, yEnd = bmp.height) {
  const found = [];
  for (let y = yStart; y < yEnd; y += 1) {
    for (let x = 0; x < bmp.width; x += 1) {
      const rgb = bmp.pixel(x, y);
      if (predicate(rgb, x, y)) found.push({ x, y, rgb });
    }
  }
  return found;
}

function bounds(pixels) {
  return {
    minX: Math.min(...pixels.map((pixel) => pixel.x)),
    maxX: Math.max(...pixels.map((pixel) => pixel.x)),
    minY: Math.min(...pixels.map((pixel) => pixel.y)),
    maxY: Math.max(...pixels.map((pixel) => pixel.y)),
  };
}

test("the artwork reads the customer name from desktop.json and never hardcodes a brand heading", async () => {
  const name = await readDisplayName();
  assert.equal(name, "Cepheus");

  const source = await readFile(SCRIPT_FILE, "utf8");
  assert.doesNotMatch(source, /Onboarding/, "the builder must not hardcode the old heading");

  const html = buildArtworkHtml({
    displayName: name,
    fontBase64: (await readFile(FONT_FILE)).toString("base64"),
    logoMarkup: (await readLogoMark()).markup,
  });
  assert.match(html, /<h2>Cepheus<\/h2>/);
  assert.doesNotMatch(html, /Onboarding/);
  assert.match(html, /default-src 'none'; style-src 'unsafe-inline'; script-src 'self'; font-src data:/);
  assert.match(html, /connect-src 'none'/);
  assert.match(html, /<script type="module" src="\/scene\.js"><\/script>/);
  assert.doesNotMatch(html, /https?:\/\//, "the page must not reference an external origin");
  assert.match(html, /Windows desktop/);
  assert.match(html, /data:font\/woff2;base64,/);
});

test("display names follow the desktop manifest validation contract", () => {
  assert.equal(validateDisplayName("  Cepheus  "), "Cepheus");
  assert.equal(validateDisplayName("Aster & Co"), "Aster & Co");
  for (const invalid of ["", "   ", "Cepheus\nNext", 'Cepheus "Next"', "Cepheus\\Next", "Cepheus {1}", "C".repeat(65)]) {
    assert.throws(() => validateDisplayName(invalid), /display_name/);
  }
});

test("the wordmark comes from the UI icon module, not a copied external file", async () => {
  const logo = await readLogoMark();
  const source = await readFile(ICONS_FILE, "utf8");
  const constellation = source.slice(source.indexOf("export const Constellation"), source.indexOf(");", source.indexOf("export const Constellation")) + 2);
  const pathMatch = constellation.match(/<path\s+d="([^"]+)"/);
  assert.ok(pathMatch, "Constellation path is present in icons.tsx");
  assert.equal(logo.path, pathMatch[1]);
  assert.deepEqual(logo.stars, [
    { x: 18.1, y: -3.6 },
    { x: 23.1, y: -45.8 },
    { x: 0, y: -96 },
    { x: -19.5, y: -41.7 },
    { x: -18.1, y: 3.6 },
  ]);
  assert.equal((logo.markup.match(/<circle/g) ?? []).length, 5);
  assert.match(logo.markup, /viewBox="-38 -110 76 128"/);
});

test("default asset is a native 164x314 24-bit BMP with approved B scene, typography and contrast", async () => {
  const bytes = await readFile(DEFAULT_ASSET);
  const bmp = decodeBmp(bytes);
  assert.deepEqual(inspectBmp(bytes), {
    width: SIZE.width,
    height: SIZE.height,
    bits: 24,
    compression: 0,
    offset: 54,
    imageSize: 154488,
    rowStride: 492,
    fileSize: 154542,
  });
  assert.equal(bytes.length, 154542);

  // Night sky, lit windows and grass are all present and kept inside the frame.
  const topLeft = bmp.pixel(0, 0);
  assert.ok(topLeft[2] > topLeft[0] + 20 && topLeft[2] < 100, `top-left is night sky: ${topLeft}`);
  const bottomCenter = bmp.pixel(Math.floor(bmp.width / 2), bmp.height - 1);
  assert.ok(bottomCenter[1] >= bottomCenter[0] && bottomCenter[1] >= bottomCenter[2], `bottom is ground: ${bottomCenter}`);

  const warmWindows = pixelsIn(bmp, ([r, g, b]) => r > 235 && g > 205 && b < 190, 140, 310);
  assert.ok(warmWindows.length > 300, `lit windows present (${warmWindows.length} pixels)`);
  const windowBounds = bounds(warmWindows);
  assert.ok(windowBounds.minX >= 10 && windowBounds.maxX <= bmp.width - 10, "house is not cut off at the sides");
  assert.ok(windowBounds.minY >= 130 && windowBounds.maxY <= bmp.height - 20, "house base and grass remain in frame");

  const heading = pixelsIn(bmp, ([r, g, b]) => r > 235 && g > 230 && b > 205, 40, 80);
  assert.ok(heading.length > 200, `customer heading is visible (${heading.length} pixels)`);
  const headingBounds = bounds(heading);
  assert.ok(headingBounds.minX >= 10 && headingBounds.maxX <= bmp.width - 10, "heading is not clipped");
  assert.ok(headingBounds.minY >= 40 && headingBounds.maxY <= 80, "heading stays inside its safe band");
  const headingBackground = [];
  for (let y = headingBounds.minY; y <= headingBounds.maxY; y += 1) {
    for (let x = Math.min(headingBounds.maxX + 8, bmp.width - 1); x < bmp.width; x += 1) {
      headingBackground.push(luminance(bmp.pixel(x, y)));
    }
  }
  const headingContrast = (luminance([255, 249, 238]) + 0.05) / (median(headingBackground) + 0.05);
  assert.ok(headingContrast >= 7, `heading contrast ${headingContrast.toFixed(1)}:1 must clear AAA`);

  const tag = pixelsIn(bmp, ([r, g, b]) => r > 235 && g > 170 && g < 225 && b < 140, 80, 105);
  assert.ok(tag.length > 80, `amber tag is visible (${tag.length} pixels)`);
  const tagBounds = bounds(tag);
  assert.ok(tagBounds.minX >= 10 && tagBounds.maxX <= bmp.width - 10, "tag is not clipped");
  const tagBackground = [];
  for (let y = tagBounds.minY; y <= tagBounds.maxY; y += 1) {
    for (let x = Math.min(tagBounds.maxX + 8, bmp.width - 1); x < bmp.width; x += 1) {
      tagBackground.push(luminance(bmp.pixel(x, y)));
    }
  }
  const tagContrast = (luminance([255, 207, 112]) + 0.05) / (median(tagBackground) + 0.05);
  assert.ok(tagContrast >= 4.5, `tag contrast ${tagContrast.toFixed(1)}:1 must clear AA`);
});

test("the deterministic offline render matches the committed installer asset byte-for-byte", { timeout: 60_000 }, async () => {
  const result = await checkArtwork();
  assert.equal(result.displayName, "Cepheus");
  assert.equal(result.width, SIZE.width);
  assert.equal(result.height, SIZE.height);
  assert.equal(result.bits, 24);
  assert.equal(result.bytes, 154542);
});

test("the framed alternative stays inside design B and keeps the whole house in frame", { timeout: 60_000 }, async () => {
  const faithful = await readFile(DEFAULT_ASSET);
  const framed = await renderArtwork({ variant: "framed" });
  assert.notDeepEqual(framed.bmp, faithful, "the alternative is a distinct composition");
  const bmp = decodeBmp(framed.bmp);
  assert.ok(framed.png.readUInt32BE(16) === SIZE.width * 2 && framed.png.readUInt32BE(20) === SIZE.height * 2);
  assert.equal(buildSceneScript("framed").includes('"top":96'), true);
  assert.equal(buildSceneScript("faithful").includes('"top":0'), true);

  const heading = pixelsIn(bmp, ([r, g, b]) => r > 235 && g > 230 && b > 205, 40, 80);
  const tag = pixelsIn(bmp, ([r, g, b]) => r > 235 && g > 170 && g < 225 && b < 140, 80, 105);
  const windows = pixelsIn(bmp, ([r, g, b]) => r > 235 && g > 205 && b < 190, 140, 310);
  assert.ok(heading.length > 200 && tag.length > 80 && windows.length > 300);
  const windowBounds = bounds(windows);
  assert.ok(windowBounds.maxY <= bmp.height - 20, "framed house keeps its base in frame");
});
