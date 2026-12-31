declare module "virtual:brand-editor" {
  type Services = {
    renderNavigation: ReturnType<
      typeof import("./layout/ManualShell").ManualShell
    >;
    createSaveQueue: typeof import("./features/workspace/saveQueue").createSaveQueue;
    publishSaveStatus: ReturnType<
      typeof import("./features/workspace/saveNotice").saveNotice
    >;
    brandApiBase: string;
    brandRequest: ReturnType<
      typeof import("./api/brandRequest").createBrandRequest
    >;
    assetURL: (src: string) => string;
  };
  export function startEditor(services: Services): Promise<void>;
}
