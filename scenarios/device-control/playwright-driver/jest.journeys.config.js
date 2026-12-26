// Device Control journeys. Driver-only cases use tests/journeys/fixture-setup.mjs.
// `pnpm test:journeys` prints each [REQ:BAS-RH-Jxx] result; add `--json --outputFile=<path>` for a machine-readable report.
const base = require('./jest.common.config');

module.exports = {
  ...base,
  roots: ['<rootDir>/tests/journeys'],
  testMatch: ['**/*.test.ts'],
  testPathIgnorePatterns: ['/node_modules/'],
  collectCoverage: false,
  coverageThreshold: undefined,
  globalSetup: '<rootDir>/tests/journeys/global-setup.mjs',
  globalTeardown: '<rootDir>/tests/journeys/global-teardown.mjs',
  testTimeout: 60000,
};
