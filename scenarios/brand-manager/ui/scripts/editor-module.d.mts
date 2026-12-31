import type { Plugin } from "vite";

export function editorModule(): Plugin;
export function editorSource(watch?: (file: string) => void): string;
export function featureSource(requested?: string[],watch?: (file: string) => void): string;
