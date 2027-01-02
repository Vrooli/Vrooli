const fallbackText = "Recipe photo unavailable";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ArtworkKind, ArtworkAppearance } from "@vrooli/proto-types/nutrition-planner/v1/artwork/artwork_pb";
import { renderWithProviders, requireHTMLElement } from "../../test-utils";
import { strings } from "../../consts/strings";
import { MealMediaFrame } from "./mealMedia";
import { selectMealMedia, type MealMediaRecord } from "./mealMediaInventory";
import starterArtwork from "./starterArtwork";

const listActiveArtwork = vi.hoisted(() => vi.fn());
vi.mock("../../api/artwork", async (load) => ({ ...await load<typeof import("../../api/artwork")>(), listActiveArtwork }));

const approved: MealMediaRecord = {
  id: "owner-reviewed-meal-a",
  src: "/assets/meal-media/owner-reviewed-meal-a.webp",
  contentHash: `sha256:${"a".repeat(64)}`,
  source: { kind: "owned", reference: "owner-media-record-1", rights: "owner-approved-use" },
  approval: { status: "approved", reviewer: "owner-review-record-1", reviewedAt: "2026-10-01" },
  compatibility: { recipeId: "recipe-1", recipeRevision: 3, appearance: "any" },
  crop: { focalPoint: { x: 0.5, y: 0.5 }, bounds: { x: 0, y: 0, width: 1, height: 1 } },
};

const surfaces = [
  { name: "Today", className: "today-hero-scene", fallback: "Meal photo unavailable" },
  { name: "Explore", className: "explore-card-art", fallback: "Recipe photo unavailable" },
];

const workspaceId = "126d5f3c-c074-41d9-92b6-9e42ef394ec1";

describe("bundled starter artwork", () => {
  it("does not reuse another lentil meal's artwork for the new rice pilaf", () => {
    const pilafId = `nooch-starter-${workspaceId}-lemon-lentil-rice-pilaf`;
    expect(selectMealMedia(starterArtwork, pilafId, 1, "light")).toBeUndefined();
    const { container } = renderWithProviders(<MealMediaFrame className="recipe-hero-media" recipeId={pilafId}
      recipeRevision={1} label="Lemon lentil rice pilaf" fallbackText={fallbackText} />);
    expect(screen.getByText(fallbackText)).toBeVisible();
    expect(container.querySelector("img")).toBeNull();
  });

  it("does not reuse another lentil meal's artwork for the dry-lentil stew", () => {
    const stewId = `nooch-starter-${workspaceId}-tomato-carrot-lentil-stew`;
    expect(selectMealMedia(starterArtwork, stewId, 1, "light")).toBeUndefined();
    const { container } = renderWithProviders(<MealMediaFrame className="recipe-hero-media" recipeId={stewId}
      recipeRevision={1} label="Tomato carrot lentil stew" fallbackText={fallbackText} />);
    expect(screen.getByText(fallbackText)).toBeVisible();
    expect(container.querySelector("img")).toBeNull();
  });

  it("does not reuse another breakfast's artwork for the new banana oatmeal", () => {
    const oatmealId = `nooch-starter-${workspaceId}-banana-walnut-oatmeal`;
    expect(selectMealMedia(starterArtwork, oatmealId, 1, "light")).toBeUndefined();
    const { container } = renderWithProviders(<MealMediaFrame className="recipe-hero-media" recipeId={oatmealId}
      recipeRevision={1} label="Banana walnut oatmeal" fallbackText={fallbackText} />);
    expect(screen.getByText(fallbackText)).toBeVisible();
    expect(container.querySelector("img")).toBeNull();
  });

  it.each(starterArtwork)("binds $id to the pinned starter recipe and ships intact WebP renditions", (record) => {
    if (record.compatibility.starterRecipeKey === "np2-variety-split-pea-hand-pies") {
      expect(record.source.generation).toMatchObject({
        status: "complete",
        tool: "Image Tools",
        generatedAt: "2026-12-09",
        model: "FLUX.2 [klein] 4B",
        referenceImageHashes: "none",
      });
    } else if (record.compatibility.starterRecipeKey === "roasted-chickpea-sweet-potato-bowls") {
      expect(record.source.generation).toMatchObject({
        status: "completed",
        tool: "image-tools",
        generatedAt: "2026-12-08",
        route: "openrouter-image/byok-cloud",
        operationId: "104b4fcb-4dfb-4104-9e41-2fa8f18c6cf0",
      });
    } else {
      expect(record.source.generation).toMatchObject({
        status: "historical-incomplete",
        tool: "OpenAI ImageGen",
        prompt: "unknown",
        model: "unknown",
        modelVersion: "unknown",
        reportedCost: "unknown",
        referenceImageHashes: "unknown",
      });
    }
    const { starterRecipeKey } = record.compatibility;
    const recipeId = `nooch-starter-${workspaceId}-${starterRecipeKey}`;
    const scene = record.kind === "scene";
    if (scene) {
      expect(selectMealMedia(starterArtwork, recipeId, 1, "evening", true)).toBe(record);
      expect(selectMealMedia(starterArtwork, recipeId, 1, "light", true)).not.toBe(record);
    } else {
      expect(selectMealMedia(starterArtwork, recipeId, 1, "light")).toBe(record);
      expect(selectMealMedia(starterArtwork, recipeId, 1, "evening")).toBe(record);
      expect(selectMealMedia(starterArtwork, `nooch-starter-nooch-demo-${starterRecipeKey}`, 1, "light")).toBe(record);
      expect(selectMealMedia(starterArtwork, `nooch-starter-nooch-daily-${starterRecipeKey}`, 1, "evening")).toBe(record);
      if ("additionalRecipeRevisions" in record.compatibility && record.compatibility.additionalRecipeRevisions.includes(3)) {
        expect(selectMealMedia(starterArtwork, recipeId, 3, "light")).toBe(record);
        expect(selectMealMedia(starterArtwork, recipeId, 2, "light")).toBeUndefined();
      }
    }
    expect(selectMealMedia(starterArtwork, recipeId, 2, "evening", scene)).toBeUndefined();
    expect(selectMealMedia(starterArtwork, `${workspaceId}-${starterRecipeKey}`, 1, "evening", scene)).toBeUndefined();

    for (const rendition of [record, record.thumbnail]) {
      const bytes = readFileSync(resolve("public", rendition.src.slice(1)));
      expect(bytes.toString("ascii", 8, 12)).toBe("WEBP");
      expect(bytes.length).toBe(rendition.bytes);
      expect(`sha256:${createHash("sha256").update(bytes).digest("hex")}`).toBe(rendition.contentHash);
    }
    expect(record.bytes).toBeLessThan(250 * 1024);
    expect(record.thumbnail.bytes).toBeLessThan(45 * 1024);
  });

  it("uses the Evening hero scene with editorial fallback for the same recipe revision", () => {
    const recipeId = "nooch-starter-nooch-demo-smoky-bean-chili";
    const { container } = renderWithProviders(<MealMediaFrame className="today-hero-scene" recipeId={recipeId} recipeRevision={1}
      label="Smoky bean chili" fallbackText="Meal photo unavailable" appearance="evening" preferScene />);
    const image = () => requireHTMLElement(container.querySelector("img"), "rendered meal image");
    expect(image().getAttribute("src")).toContain("smoky-bean-chili-evening-large.");
    fireEvent.error(image());
    expect(image().getAttribute("src")).toContain("smoky-bean-chili-large.");
    fireEvent.error(image());
    expect(screen.getByRole("img", { name: "Meal photo unavailable" })).toBeInTheDocument();
  });

  it("uses the small rendition for the week strip without repeating its link name", () => {
    const record = starterArtwork[0];
    const recipeId = `nooch-starter-${workspaceId}-${record.compatibility.starterRecipeKey}`;
    const { container } = renderWithProviders(<MealMediaFrame className="today-week-photo" recipeId={recipeId} recipeRevision={1} label="Apple & walnut yogurt" fallbackText="Meal photo unavailable" thumbnailOnly decorative />);
    expect(container.querySelector("img")?.getAttribute("src")).toBe(record.thumbnail.src);
    expect(screen.queryByRole("img")).toBeNull();
  });

  it("describes generated editorial images as serving inspiration", () => {
    const record = starterArtwork[0];
    const recipeId = `nooch-starter-${workspaceId}-${record.compatibility.starterRecipeKey}`;
    renderWithProviders(<MealMediaFrame className="recipe-hero-media" recipeId={recipeId} recipeRevision={1} label="Apple & walnut yogurt" fallbackText="Meal photo unavailable" showOnlyWhenAvailable />);
    expect(screen.getByRole("img", { name: `Apple & walnut yogurt · ${strings.media.servingInspiration}` })).toBeTruthy();
  });

  it("serves both responsive renditions beneath the active proxy mount", () => {
    vi.stubGlobal("__VROOLI_PROXY_INFO__", { generatedAt: 1, primary: { path: "/apps/nooch/proxy/" } });
    try {
      const record = starterArtwork[0];
      const recipeId = `nooch-starter-${workspaceId}-${record.compatibility.starterRecipeKey}`;
      const { container } = renderWithProviders(<MealMediaFrame className="today-hero-scene" recipeId={recipeId} recipeRevision={1} label="Apple & walnut yogurt" fallbackText="Meal photo unavailable" priority />);
      const image = container.querySelector("img");
      expect(image?.getAttribute("src")).toBe(`/apps/nooch/proxy${record.src}`);
      expect(image?.getAttribute("srcset")).toBe(`/apps/nooch/proxy${record.thumbnail.src} 480w, /apps/nooch/proxy${record.src} 1200w`);
      expect(image?.getAttribute("loading")).toBe("eager");
    } finally { vi.unstubAllGlobals(); }
  });
});

describe.each(surfaces)("$name meal imagery", ({ className, fallback }) => {
  it("shows only fully approved compatible local media", () => {
    renderWithProviders(<MealMediaFrame className={className} recipeId="recipe-1" recipeRevision={3} label="Lentil bowl" fallbackText={fallback} records={[approved]} />);
    expect(screen.getByRole("img", { name: "Lentil bowl" }).querySelector("img")?.getAttribute("src")).toBe(approved.src);
  });

  it("keeps the honest fallback when no asset exists", () => {
    const { container } = renderWithProviders(<MealMediaFrame className={className} recipeId="recipe-1" recipeRevision={3} label="Lentil bowl" fallbackText={fallback} records={[]} />);
    expect(screen.getByText(fallback)).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();
  });

  it("rejects incomplete or incompatible metadata", () => {
    const incomplete: MealMediaRecord = { ...approved, approval: { status: "pending", reviewer: "", reviewedAt: "" } };
    const incompatible = { ...approved, compatibility: { ...approved.compatibility, recipeRevision: 4 } };
    renderWithProviders(<MealMediaFrame className={className} recipeId="recipe-1" recipeRevision={3} label="Lentil bowl" fallbackText={fallback} records={[incomplete, incompatible]} />);
    expect(screen.getByText(fallback)).toBeTruthy();
    expect(document.querySelector("img")).toBeNull();
  });

  it("falls back after a local image load failure without changing the frame", () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    const { container } = renderWithProviders(<MealMediaFrame className={className} recipeId="recipe-1" recipeRevision={3} label="Lentil bowl" fallbackText={fallback} records={[approved]} />);
    const frame = container.firstElementChild;
    expect(frame?.classList.contains(className)).toBe(true);
    const image = container.querySelector("img");
    expect(image?.getAttribute("src")).toMatch(/^\/assets\/meal-media\//);
    fireEvent.error(requireHTMLElement(image, "rendered meal image"));
    expect(screen.getByText(fallback)).toBeTruthy();
    expect(container.firstElementChild?.classList.contains(className)).toBe(true);
    expect(container.querySelector("img")).toBeNull();
    expect(fetchSpy).not.toHaveBeenCalled();
    fetchSpy.mockRestore();
  });
});

it("[REQ:MEDIA-002] uses the active scene for the exact recipe and appearance, then falls back to meal art and curated art", async () => {
  const target = { recipeId: "recipe-1", recipeRevision: 3n, appearance: ArtworkAppearance.LIGHT, kind: ArtworkKind.SCENE };
  listActiveArtwork.mockResolvedValue([
    { id: "wrong-revision", target: { ...target, recipeRevision: 4n }, width: 512, height: 512 },
    { id: "wrong-appearance", target: { ...target, appearance: ArtworkAppearance.EVENING }, width: 512, height: 512 },
    { id: "active-meal", target: { ...target, kind: ArtworkKind.MEAL }, width: 512, height: 512 },
    { id: "active-scene", target, width: 512, height: 512 },
  ]);
  const { container } = renderWithProviders(<MealMediaFrame workspaceId="home" className="today-hero-scene" recipeId="recipe-1" recipeRevision={3} appearance="light" preferScene label="Lentil bowl" fallbackText="Meal photo unavailable" records={[approved]} />);
  const image = () => requireHTMLElement(container.querySelector("img"), "rendered meal image");
  await waitFor(() => expect(image().getAttribute("src")).toContain("/artwork/home/active-scene"));
  fireEvent.error(image());
  expect(image().getAttribute("src")).toContain("/artwork/home/active-meal");
  fireEvent.error(image());
  expect(image().getAttribute("src")).toBe(approved.src);
  expect(listActiveArtwork).toHaveBeenCalledOnce();
});

describe("drawn fallback detail", () => {
  it("draws the meal from its ingredients, not just its name", () => {
    // The detail page's default fallback must pass ingredients through, or the
    // dish loses its details (a chocolate cookie would render as a plain one).
    const ingredients = [
      { name: "All-purpose flour" }, { name: "Dutch-processed cocoa powder" },
      { name: "Non-dairy chocolate chips" }, { name: "Crushed candy cane pieces" },
    ];
    const { container } = renderWithProviders(<MealMediaFrame className="recipe-hero-media" recipeId="cookie-1"
      recipeRevision={2} label="Vegan Chocolate Peppermint Cookies" ingredients={ingredients} fallbackText={fallbackText} records={[]} />);
    const svg = container.querySelector("svg");
    expect(svg?.getAttribute("class")).toContain("form-cookie");
    expect(container.innerHTML).toContain("#D23B34"); // crushed candy cane
  });
});
