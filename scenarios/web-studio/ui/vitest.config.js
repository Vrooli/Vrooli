import { defineConfig } from 'vitest/config';

export default defineConfig({
  test: {
    environment: 'node',
    coverage: {
      provider: 'v8',
      include: ['src/**/*.js'],
      exclude: ['src/rive/runtime.js', 'src/rive/assets.js'],
      reporter: ['text', 'json-summary', 'lcov'],
    },
  },
});
