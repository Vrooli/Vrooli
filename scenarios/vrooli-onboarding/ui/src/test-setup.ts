import { configure } from "@testing-library/react";
import "@testing-library/jest-dom/vitest";
import { installJsdomTestEnvironment } from "@vrooli/api-base/testing";

installJsdomTestEnvironment();

// Waiting ends as soon as the words are there. This is only how long to wait on a busy computer.
configure({ asyncUtilTimeout: 5_000 });
