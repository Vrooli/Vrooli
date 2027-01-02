// Explicit local load and latency checks. Use the disposable journey owner,
// with activity reports during the longer frame and journal checks.
const journeys = require('./jest.journeys.config');
module.exports = {
  ...journeys,
  setupFilesAfterEnv: [...journeys.setupFilesAfterEnv, '<rootDir>/tests/setup/native-case-progress.cjs'],
  roots: ['<rootDir>/tests/qualification'],
  reporters: ['default', '<rootDir>/tests/setup/native-progress.cjs'],
  testTimeout: 10 * 60_000,
};
