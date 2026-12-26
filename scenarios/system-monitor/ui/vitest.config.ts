import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  resolve: { alias: {
    '@vrooli/api-base/hosted-account': fileURLToPath(new URL('../../../packages/api-base/src/client/hosted-account.ts', import.meta.url)),
  } },
  test: {
    // Match the browser suite so jsdom workers leave room for the monitored host.
    maxWorkers: 4,
    include: ['src/**/*.test.ts', 'src/**/*.test.tsx'],
    exclude: ['**/node_modules/**', '**/dist/**', '**/coverage/**'],
    setupFiles: ['./src/test-setup.ts'],
    environment: 'jsdom',
    server: { deps: { inline: [/@vrooli\/react-component-library/] } },
    globals: true,
    passWithNoTests: true,
    clearMocks: true,
    restoreMocks: true,
    coverage: {
      provider: 'v8',
      reporter: ['text', 'json-summary', 'json'],
      reportOnFailure: true,
      include: ['src/**/*.{ts,tsx}'],
      exclude: [
        'src/**/*.test.{ts,tsx}',
        'src/**/*.spec.{ts,tsx}',
        'src/**/*.d.ts',
        'src/main.tsx',
        'src/test-setup.ts',
        'src/test-utils/**',
        'src/consts/strings.generated.ts',
        'src/i18n/locales/**',
        'src/**/generated/**',
      ],
    },
  },
})
