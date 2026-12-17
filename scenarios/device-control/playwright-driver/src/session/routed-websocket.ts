export interface RoutedWebSocketScope {
  origins: string[];
  lease: string;
  renderer?: string;
}

// Runs before page scripts. Chromium omits custom HTTP headers from WebSocket
// handshakes. Only a document in the leased app may open a marked socket, and
// both the document and the socket endpoint must be explicitly bound.
export function installRoutedWebSocketMarker(scope: RoutedWebSocketScope): void {
  const page = globalThis.location;
  if (
    page.origin === 'null'
      ? !scope.renderer || page.href !== scope.renderer
      : !scope.origins.includes(page.origin)
  )
    return;
  if (Array.from(page.ancestorOrigins ?? []).some((origin) => !scope.origins.includes(origin)))
    return;
  const NativeWebSocket = globalThis.WebSocket;
  const parse = URL;
  const allowed = new Set(scope.origins);
  globalThis.WebSocket = new Proxy(NativeWebSocket, {
    construct(target, args, newTarget) {
      if (args.length === 0) return Reflect.construct(target, args, newTarget);
      const url = new parse(String(args[0]), globalThis.document?.baseURI ?? page.href);
      if (url.protocol === 'ws:') url.protocol = 'http:';
      if (url.protocol === 'wss:') url.protocol = 'https:';
      if (!url.username && !url.password && allowed.has(url.origin)) {
        url.searchParams.set('__vrooli_test_mode', '1');
        url.searchParams.set('__vrooli_test_lease_id', scope.lease);
        url.protocol = url.protocol === 'http:' ? 'ws:' : 'wss:';
        args[0] = url.href;
      }
      return Reflect.construct(target, args, newTarget);
    },
  });
}
