import { recordingPermissionDenied } from '../../../src/routes/record-mode/recording-ownership';

describe('recording navigation permissions', () => {
  function check(current: string, destination?: string, control = true) {
    const session = {
      spec: { permission_profile: { effect: 'act', view: true, control, approval: 'none', url_allow: ['https://allowed.test/*'] } },
      page: { url: () => current }, createdAt: new Date(), instructionCount: 0,
    } as unknown as Parameters<typeof recordingPermissionDenied>[0];
    return recordingPermissionDenied(session, 'navigate', destination);
  }

  it('admits a fresh page and subsequent in-scope navigation', () => {
    expect(check('about:blank', 'https://allowed.test/')).toBeUndefined();
    expect(check('https://allowed.test/', 'https://allowed.test/second')).toBeUndefined();
  });

  it('requires an allowed destination, source and control', () => {
    expect(check('about:blank')).toBeDefined();
    expect(check('about:blank', 'https://other.test/')).toBeDefined();
    expect(check('https://other.test/', 'https://allowed.test/')).toBeDefined();
    expect(check('about:blank', 'https://allowed.test/', false)).toBeDefined();
  });
});
