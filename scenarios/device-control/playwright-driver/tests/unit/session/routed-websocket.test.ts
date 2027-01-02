import { installRoutedWebSocketMarker } from '../../../src/session/routed-websocket';
import { browserHeaderScope } from '../../../src/session/header-scope';

describe('routed browser WebSockets', () => {
  it('requires a pinned exact target for every custom header, including a paired local routing lease', () => {
    const paired = { 'X-Vrooli-Test-Mode': '1', 'X-Vrooli-Test-Lease-ID': 'lease-1' };
    const header_origins = ['http://127.0.0.1:18002'];
    expect(browserHeaderScope()).toBeUndefined();
    expect(browserHeaderScope({ extra_headers: {} })).toBeUndefined();
    expect(browserHeaderScope({ extra_headers: paired, header_origins })?.lease).toBe('lease-1');
    for (const extra_headers of [
      { 'X-Vrooli-Test-Mode': '1' },
      { 'X-Vrooli-Test-Lease-ID': 'lease-1' },
      { ...paired, 'X-Vrooli-Test-Lease-ID': 'invalid id' },
      { ...paired, 'x-vrooli-test-mode': '1' },
      { Cookie: 'bad' },
      { Host: 'bad' },
      { 'X-Case': 'bad\r\nheader' },
    ]) {
      expect(() => browserHeaderScope({ extra_headers, header_origins })).toThrow();
    }
    for (const origin of [
      'http://user@localhost:1234',
      'http://*.app',
      'http://localhost:1234/x',
      'https://foreign.invalid',
      'http://localhost:0',
      'http://localhost:4444?.',
      'https://localhost:443/#test',
    ]) {
      expect(() =>
        browserHeaderScope({ extra_headers: paired, header_origins: [origin] })
      ).toThrow();
    }
    expect(() => browserHeaderScope({ extra_headers: { Authorization: 'private' } })).toThrow(
      'header_origins'
    );
  });
  it('preserves constructor protocols, constants, instance identity and existing query', () => {
    const originalSocket = globalThis.WebSocket;
    const originalLocation = Object.getOwnPropertyDescriptor(globalThis, 'location');
    class Socket {
      static OPEN = 1;
      constructor(
        readonly url: string,
        readonly protocols?: string[]
      ) {}
    }
    try {
      globalThis.WebSocket = Socket as unknown as typeof WebSocket;
      Object.defineProperty(globalThis, 'location', {
        configurable: true,
        value: new URL('https://fixture.test/app/'),
      });
      installRoutedWebSocketMarker({ lease: 'run-1', origins: ['https://fixture.test'] });
      const socket = new WebSocket('wss://fixture.test/ws?other=retained', ['application']);
      expect(socket.url).toBe(
        'wss://fixture.test/ws?other=retained&__vrooli_test_mode=1&__vrooli_test_lease_id=run-1'
      );
      expect((socket as unknown as Socket).protocols).toEqual(['application']);
      expect(new WebSocket('wss://other.invalid/ws').url).toBe('wss://other.invalid/ws');
      expect(new WebSocket('/ws?__vrooli_test_lease_id=another').url).toBe(
        'wss://fixture.test/ws?__vrooli_test_lease_id=run-1&__vrooli_test_mode=1'
      );
      expect(new WebSocket('wss://fixture.test:3333/other').url).toBe(
        'wss://fixture.test:3333/other'
      );
      expect(new WebSocket('ws://fixture.test/ws').url).toBe('ws://fixture.test/ws');
      expect(socket).toBeInstanceOf(Socket);
      expect(socket).toBeInstanceOf(WebSocket);
      expect(WebSocket.OPEN).toBe(1);
      expect(new WebSocket('../ws').url).toBe(
        'wss://fixture.test/ws?__vrooli_test_mode=1&__vrooli_test_lease_id=run-1'
      );
      expect(new WebSocket('https://fixture.test/ws').url).toBe(
        'wss://fixture.test/ws?__vrooli_test_mode=1&__vrooli_test_lease_id=run-1'
      );
    } finally {
      globalThis.WebSocket = originalSocket;
      if (originalLocation) Object.defineProperty(globalThis, 'location', originalLocation);
      else Reflect.deleteProperty(globalThis, 'location');
    }
  });
});
