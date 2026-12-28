import { lazy } from "react";

export const DeviceCheckPage = lazy(async () => ({
  default: (await import("./nashira/DeviceCheck")).DeviceCheckPage,
}));
export const PlayPage = lazy(async () => ({
  default: (await import("./nashira/PlayPage")).PlayPage,
}));
export const Office = lazy(async () => ({
  default: (await import("./nashira/Office")).Office,
}));
export const Versions = lazy(async () => ({
  default: (await import("./nashira/Versions")).Versions,
}));
export const AddApp = lazy(async () => ({
  default: (await import("./nashira/AddApp")).AddApp,
}));
export const ShopPage = lazy(async () => ({
  default: (await import("./nashira/ShopPage")).ShopPage,
}));
export const Deploy = lazy(async () => ({
  default: (await import("./nashira/Deploy")).Deploy,
}));
export const Cloud = lazy(async () => ({
  default: (await import("./nashira/Cloud")).Cloud,
}));
export const Plugin = lazy(async () => ({
  default: (await import("./nashira/Plugin")).Plugin,
}));
export const Checks = lazy(async () => ({
  default: (await import("./nashira/Checks")).Checks,
}));

export const ReleaseDetail = lazy(async () => ({
  default: (await import("./features/releases/ReleaseDetail")).ReleaseDetail,
}));

export const Listing = lazy(async () => ({
  default: (await import("./nashira/Listing")).Listing,
}));
