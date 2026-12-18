describe('private driver channel', () => {
  function channel() {
    jest.resetModules();
    process.env.DEVICE_CONTROL_DRIVER_KEY = 'test-command';
    process.env.DEVICE_CONTROL_CALLBACK_KEY = 'test-response';
    process.env.DEVICE_CONTROL_OWNER_PORT = '31800';
    return require('../../src/owner-channel') as typeof import('../../src/owner-channel');
  }
  it('requires the owner key before parsing control requests and keeps health readable', () => {
    const { requireOwnerChannel, admitsCommand } = channel();
    requireOwnerChannel();
    expect(process.env.DEVICE_CONTROL_DRIVER_KEY).toBeUndefined();
    expect(process.env.DEVICE_CONTROL_CALLBACK_KEY).toBeUndefined();
    expect(admitsCommand({method:'GET',url:'/health',headers:{}})).toBe(true);
    const request = {method:'POST',url:'/session/start'};
    for (const key of ['', 'test-response', 'fake-command', ['test-command', 'test-command']]) {
      expect(admitsCommand({...request,headers:{'x-device-control-driver':key}})).toBe(false);
    }
    expect(admitsCommand({...request,headers:{'x-device-control-driver':'test-command'}})).toBe(true);
  });
  it('keeps the callback key on the allocated owner and on known routes', () => {
    const { callbackHeaders } = channel();
    const base = 'http://127.0.0.1:31800/api/v1/browser';
    for (const url of [base+'/internal/history-callback',base+'/recordings/live/a-b/action','ws://127.0.0.1:31800/ws/frames']) {
      expect(callbackHeaders(url)).toEqual({'X-Device-Control-Callback':'test-response'});
    }
    for (const url of [base+'/targets',base+'/internal/history-callback?redirect=1', 'https://example.test/internal/history-callback','ws://127.0.0.1:31801/ws/frames']) {
      expect(()=>callbackHeaders(url)).toThrow('Unexpected');
    }
  });
});
