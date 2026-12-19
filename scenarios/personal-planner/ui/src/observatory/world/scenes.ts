/** Scene plates ship under `public/scenes/`; URLs stay relative to the document base. */
export function sceneUrl(plate: string): string {
  return `public/scenes/${plate}.webp`;
}
