import type { ReactElement } from "react";
import {
  renderWithProviders as renderWithSharedProviders,
  type ProviderRenderOptions,
  type ProviderRenderResult,
} from "@vrooli/api-base/testing";
import { i18n } from "../i18n";
import { Providers } from "../app/providers";

export type { ProviderRenderOptions, ProviderRenderResult };

// Test setup registers the same settings and theme as the production root.
// An extra workspace must extend those providers rather than replacing them.
export function renderWithProviders(ui: ReactElement, options: ProviderRenderOptions = {}): ProviderRenderResult {
  const { extraProviders, ...shared } = options;
  return renderWithSharedProviders(ui, {
    i18n,
    ...shared,
    extraProviders: extraProviders ? (children) => <Providers>{extraProviders(children)}</Providers> : undefined,
  });
}
