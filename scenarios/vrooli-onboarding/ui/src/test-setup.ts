import { configure } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { installJsdomTestEnvironment } from "@vrooli/api-base/testing";

installJsdomTestEnvironment();

// jsdom has no canvas implementation. The browser suite exercises the graphics path.
Object.defineProperty(HTMLCanvasElement.prototype, "getContext", { configurable: true, value: () => null });

// Waiting ends as soon as the words are there. This is only how long to wait on a busy computer.
configure({ asyncUtilTimeout: 5_000 });
