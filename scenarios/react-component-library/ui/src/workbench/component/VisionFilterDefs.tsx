import { VISION_FILTERS, type VisionFilter } from "./previewEnvironment";

/**
 * Row-major 4x5 colour matrices for dichromatic vision (Machado et al., full
 * severity) in the same sRGB space the page is painted in. They are an
 * approximation for judging colour-only signals by eye, not a measurement.
 */
const MATRICES: Record<Exclude<VisionFilter, "none" | "grayscale">, string> = {
  protanopia: "0.567 0.433 0 0 0  0.558 0.442 0 0 0  0 0.242 0.758 0 0  0 0 0 1 0",
  deuteranopia: "0.625 0.375 0 0 0  0.7 0.3 0 0 0  0 0.3 0.7 0 0  0 0 0 1 0",
  tritanopia: "0.95 0.05 0 0 0  0 0.433 0.567 0 0  0 0.475 0.525 0 0  0 0 0 1 0",
};

/**
 * The SVG filters `simulationFilter` refers to by id. Rendered once beside the
 * controls; the filter then applies to any element in the document.
 */
export function VisionFilterDefs() {
  return (
    <svg
      aria-hidden
      focusable="false"
      width="0"
      height="0"
      style={{ position: "absolute", pointerEvents: "none" }}
      data-testid="vision-filter-defs"
    >
      <defs>
        {VISION_FILTERS.filter((id) => id !== "none").map((id) => (
          <filter key={id} id={`rcl-vision-${id}`} colorInterpolationFilters="sRGB">
            {id === "grayscale" ? (
              <feColorMatrix type="saturate" values="0" />
            ) : (
              <feColorMatrix type="matrix" values={MATRICES[id]} />
            )}
          </filter>
        ))}
      </defs>
    </svg>
  );
}
