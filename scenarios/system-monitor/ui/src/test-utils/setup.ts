import { afterEach, beforeEach, vi } from 'vitest';
import { installJsdomTestEnvironment } from '@vrooli/api-base/testing';
import '@testing-library/jest-dom/vitest';

beforeEach(() => {
  if (typeof window !== 'undefined') {
    window.localStorage.clear();
  }
});

afterEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

installJsdomTestEnvironment();
