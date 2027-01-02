import { createNoOpLogger, setLogger } from '../../src/utils/logger';

let consoleSpies: jest.SpyInstance[] = [];

beforeEach(() => {
  setLogger(createNoOpLogger());

  if (process.env.DEVICE_CONTROL_BROWSER_JEST_VERBOSE_LOGS === '1') {
    return;
  }

  consoleSpies = [
    jest.spyOn(console, 'log').mockImplementation(() => undefined),
    jest.spyOn(console, 'warn').mockImplementation(() => undefined),
    jest.spyOn(console, 'error').mockImplementation(() => undefined),
  ];
});

afterEach(() => {
  for (const spy of consoleSpies) {
    spy.mockRestore();
  }
  consoleSpies = [];
});
