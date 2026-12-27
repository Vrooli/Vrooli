/**
 * What an agent hands to a person: made by the library's own PageOf (api/library_changes.go) for two wishes,
 * Pan always on and a newer Letterbox. Kept as it came, so that both sides cannot drift apart.
 */
export const PLAN_LINK = "/plan?wishes=W3sic2V0TW9kZSI6eyJhcHBJZCI6InBhbiIsIm1vZGUiOiJNT0RFX0FMV0FZU19PTiJ9fSx7InVwZGF0ZUFwcCI6eyJhcHBJZCI6ImxldHRlcmJveCJ9fV0";

/** Any wishes, written the same way. */
export const planLink = (wishes: unknown): string => `/plan?wishes=${btoa(JSON.stringify(wishes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "")}`;
