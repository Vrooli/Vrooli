import "@testing-library/jest-dom/vitest";
import { installJsdomTestEnvironment } from "@vrooli/api-base/testing";

installJsdomTestEnvironment();

Object.defineProperty(HTMLCanvasElement.prototype, "getContext", {
  value: () => null,
  writable: true
});
