import { execFile, spawn } from 'node:child_process';
import { once } from 'node:events';
import { createServer, type Server } from 'node:http';
import { resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { promisify } from 'node:util';
import { loadConfig } from '../../src/config';
import { setupRoutes } from '../../src/server';
import { SessionCleanup, SessionManager } from '../../src/session';
import { FaultController } from '../../src/fault-control';
import { logger } from '../../src/utils';

type StartResponse = { session_id: string; lease_id: string; active_page_id: string };

jest.setTimeout(30000);

async function requestJSON(
  base: string,
  path: string,
  init: RequestInit = {}
): Promise<{ status: number; body: any }> {
  const response = await fetch(`${base}${path}`, init);
  const text = await response.text();
  return { status: response.status, body: text ? JSON.parse(text) : undefined };
}

describe('protected session transport routes', () => {
  let fixture: Server;
  let otherFixture: Server;
  let driver: Server;
  let fixtureOrigin: string;
  let otherOrigin: string;
  let driverOrigin: string;
  let manager: SessionManager;
  let ordinary: SessionManager;
  let cleanup: SessionCleanup;
  let submitCount = 0;
  let foreignSubmitCount = 0;
  let redirectedReads = 0;

  beforeAll(async () => {
    const other = { origin: '' };
    fixture = createServer((req, res) => {
      if (req.url === '/redirect-list') {
        res.writeHead(302, { location: other.origin + '/private-list' });
        res.end();
        return;
      }
      if (req.method === 'POST' && req.url === '/submit') {
        submitCount += 1;
        res.writeHead(302, { location: '/authenticated' });
        res.end();
        return;
      }
      if (req.method === 'GET' && req.url === '/authenticated') {
        res.writeHead(200, { 'content-type': 'text/html' });
        res.end('<!doctype html><p id="authenticated-marker">authenticated</p>');
        return;
      }
      if (req.method === 'POST' && req.url === '/redirect-foreign') {
        foreignSubmitCount += 1;
        res.writeHead(302, { location: `${other.origin}/foreign-auth` });
        res.end();
        return;
      }
      if (req.method === 'GET' && req.url === '/foreign-login') {
        res.writeHead(200, { 'content-type': 'text/html' });
        res.end(
          '<!doctype html><form method="post" action="/redirect-foreign"><button id="foreign-submit" type="submit">Submit</button></form>'
        );
        return;
      }
      res.writeHead(200, { 'content-type': 'text/html' });
      res.end(
        `<!doctype html><form method="post" action="/submit"><input id="username"><input id="password" type="password"><button id="submit" type="submit">Submit</button></form>`
      );
    });
    otherFixture = createServer((req, res) => {
      if (req.url === '/private-list') {
        redirectedReads++;
        res.writeHead(200, { 'content-type': 'application/json' });
        res.end('[]');
        return;
      }
      if (req.url === '/foreign-form') {
        res.writeHead(200, { 'content-type': 'text/html' });
        res.end(
          '<!doctype html><form method="post" action="http://foreign.invalid/submit"><button id="foreign-submit" type="submit">Submit</button></form>'
        );
        return;
      }
      if (req.url === '/foreign-auth') {
        res.writeHead(200, { 'content-type': 'text/html' });
        res.end('<!doctype html><p id="authenticated-marker">foreign</p>');
        return;
      }
      res.writeHead(200, { 'content-type': 'text/html' });
      res.end(
        `<!doctype html><script>setTimeout(() => location.href = '${other.origin}/changed', 150)</script><input id="username">`
      );
    });
    await Promise.all([
      new Promise<void>((resolve) => fixture.listen(0, '127.0.0.1', resolve)),
      new Promise<void>((resolve) => otherFixture.listen(0, '127.0.0.1', resolve)),
    ]);
    const fixtureAddress = fixture.address();
    const otherAddress = otherFixture.address();
    if (
      !fixtureAddress ||
      typeof fixtureAddress === 'string' ||
      !otherAddress ||
      typeof otherAddress === 'string'
    )
      throw new Error('fixture did not bind');
    fixtureOrigin = `http://127.0.0.1:${fixtureAddress.port}`;
    otherOrigin = `http://127.0.0.1:${otherAddress.port}`;
    other.origin = otherOrigin;

    process.env.PLAYWRIGHT_DRIVER_PORT = '1';
    const config = loadConfig();
    manager = new SessionManager(config);
    ordinary = new SessionManager(config);
    cleanup = new SessionCleanup(ordinary, config);
    const router = setupRoutes(ordinary, cleanup, config, logger, new FaultController(), manager);
    driver = createServer((req, res) => {
      void router.handle(req, res);
    });
    await new Promise<void>((resolve) => driver.listen(0, '127.0.0.1', resolve));
    const driverAddress = driver.address();
    if (!driverAddress || typeof driverAddress === 'string')
      throw new Error('driver fixture did not bind');
    driverOrigin = `http://127.0.0.1:${driverAddress.port}`;
  }, 30000);

  afterAll(async () => {
    await manager?.shutdown();
    await ordinary?.shutdown();
    await Promise.all([
      new Promise<void>((resolve) => driver?.close(() => resolve())),
      new Promise<void>((resolve) => fixture?.close(() => resolve())),
      new Promise<void>((resolve) => otherFixture?.close(() => resolve())),
    ]);
  });

  const crossServiceTest = process.env.BAS_RUN_SECRETS_MANAGER_JOURNEY === '1' ? it : it.skip;
  crossServiceTest(
    'checks workflow-issued identity delivery to its verified owner',
    async () => {
      const api = resolve(__dirname, '../../../..', 'agent-manager', 'api');
      await promisify(execFile)(
        'go',
        [
          'test',
          '-count=1',
          '-run',
          '^TestWorkflowIssuedIdentityReachesVerifiedOwnerBeforeDispatchAcknowledgement$',
          './internal/orchestration',
        ],
        {
          cwd: api,
          env: { ...process.env, BAS_PROTECTED_DRIVER_FIXTURE_URL: driverOrigin },
          timeout: 90000,
        }
      ).catch((error: Error & { stdout?: string }) => {
        throw new Error(`${error.message}\n${error.stdout ?? ''}`);
      });
    },
    100000
  );

  crossServiceTest(
    'runs the Secrets Manager credential route against real Chromium',
    async () => {
      const api = resolve(__dirname, '../../../..', 'secrets-manager', 'api');
      const name = 'TestBrowserCredentialJourneyThroughProtectedDriver';
      const { stdout } = await promisify(execFile)(
        'go',
        ['test', '-v', '-count=1', '-run', '^' + name + '$', '.'],
        {
          cwd: api,
          env: { ...process.env, BAS_PROTECTED_DRIVER_FIXTURE_URL: driverOrigin },
          timeout: 90000,
        }
      ).catch((error: Error & { stdout?: string }) => {
        throw new Error(error.message + '\n' + (error.stdout ?? ''));
      });
      expect(stdout).toContain('--- PASS: ' + name);
    },
    100000
  );

  async function start(): Promise<{ session: StartResponse; headers: Record<string, string> }> {
    const started = await requestJSON(driverOrigin, '/protected/session/start', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({
        execution_id: `protected-transport-${Date.now()}-${Math.random()}`,
        workflow_id: 'synthetic-protected-fixture',
        session_options: {
          viewport: { width: 900, height: 700 },
          reuse_mode: 'fresh',
          browser_backend: 'managed',
          frame_scale: 'css',
        },
      }),
    });
    if (started.status !== 200)
      throw new Error(`protected start failed: ${started.status} ${JSON.stringify(started.body)}`);
    const session = started.body as StartResponse;
    return {
      session,
      headers: {
        'content-type': 'application/json',
        'x-bas-execution-id': (await manager.peekSession(session.session_id)).spec.execution_id,
        'x-bas-session-lease-id': session.lease_id,
      },
    };
  }

  it('closes a protected browser at expiry after the requester process dies', async () => {
    const requester = spawn(
      process.execPath,
      [
        '-e',
        `(async () => {
        const response = await fetch(process.argv[1] + '/protected/session/start', {
          method: 'POST',
          headers: { 'content-type': 'application/json' },
          body: JSON.stringify({
            execution_id: 'expiry-fixture-' + process.pid,
            workflow_id: 'expiry-fixture',
            protected_expires_at: new Date(Date.now() + 10000).toISOString(),
            session_options: {
              viewport: { width: 900, height: 700 },
              reuse_mode: 'fresh',
              browser_backend: 'managed',
              frame_scale: 'css',
            },
          }),
        });
        if (!response.ok) throw new Error('fixture admission failed: ' + response.status + ' ' + await response.text());
        console.log((await response.json()).session_id);
        setInterval(() => {}, 1000);
      })().catch((error) => { console.error(error.message); process.exitCode = 1; });`,
        driverOrigin,
      ],
      { stdio: ['ignore', 'pipe', 'inherit'] }
    );
    const exited = once(requester, 'exit');
    const output = createInterface({ input: requester.stdout });
    try {
      const [id] = await Promise.race([
        once(output, 'line'),
        exited.then(() => {
          throw new Error('fixture requester exited before admission');
        }),
      ]);
      const page = manager.peekSession(String(id)).page;
      const closed = page.waitForEvent('close', { timeout: 15000 });
      expect(requester.kill('SIGKILL')).toBe(true);
      expect(await exited).toEqual([null, 'SIGKILL']);
      expect(page.isClosed()).toBe(false);
      await closed;
    } finally {
      output.close();
      requester.kill('SIGKILL');
      await exited;
    }
  });

  it('uses actual protected routes for fill while ordinary reads and exports are refused', async () => {
    const { session, headers } = await start();
    const navigate = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/navigate`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({ url: `${fixtureOrigin}/login` }),
      }
    );
    expect(navigate.status).toBe(200);
    const binding = navigate.body as { origin: string; document_id: string };
    const filled = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/fill`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          expected_origin: binding.origin,
          expected_document_id: binding.document_id,
          fields: [{ name: 'username', selector: '#username', value: 'synthetic-route-user' }],
        }),
      }
    );
    expect(filled.status).toBe(200);
    expect(filled.body).not.toHaveProperty('values');
    expect(await manager.peekSession(session.session_id).page.inputValue('#username')).toBe(
      'synthetic-route-user'
    );

    const queryBypass = await requestJSON(
      driverOrigin,
      `/session/${session.session_id}/record/navigation-state?execution_id=${encodeURIComponent(headers['x-bas-execution-id'])}&lease_id=${encodeURIComponent(headers['x-bas-session-lease-id'])}&expected_page_id=${encodeURIComponent(session.active_page_id)}`
    );
    expect(queryBypass.status).toBe(404);
    const bodyBypass = await requestJSON(
      driverOrigin,
      `/session/${session.session_id}/record/navigate`,
      {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({
          execution_id: headers['x-bas-execution-id'],
          lease_id: headers['x-bas-session-lease-id'],
          url: `${fixtureOrigin}/ordinary-bypass`,
        }),
      }
    );
    expect(bodyBypass.status).toBe(404);

    for (const path of [
      `/session/${session.session_id}/accessibility-tree?expected_page_id=unknown`,
      `/session/${session.session_id}/storage-state`,
      `/session/${session.session_id}/record/screenshot`,
      '/artifacts?path=/tmp/videos-protected/private.webm',
    ]) {
      const refused = await requestJSON(driverOrigin, path, { headers });
      expect(refused.status).toBe(404);
    }
    const wrongLease = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/clear`,
      {
        method: 'POST',
        headers: { ...headers, 'x-bas-session-lease-id': 'wrong-lease' },
        body: JSON.stringify({
          expected_origin: binding.origin,
          expected_document_id: binding.document_id,
          fields: [{ name: 'username', selector: '#username' }],
        }),
      }
    );
    expect(wrongLease.status).toBe(404);
  }, 30000);

  it('refuses a protected fill after the bound document changes', async () => {
    const { session, headers } = await start();
    const navigate = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/navigate`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({ url: `${otherOrigin}/switch` }),
      }
    );
    expect(navigate.status).toBe(200);
    await new Promise((resolve) => setTimeout(resolve, 400));
    const refused = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/fill`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          expected_origin: navigate.body.origin,
          expected_document_id: navigate.body.document_id,
          fields: [{ name: 'username', selector: '#username', value: 'must-refuse' }],
        }),
      }
    );
    expect(refused.status).toBe(409);
    expect(['STALE_DOCUMENT', 'ORIGIN_MISMATCH']).toContain(refused.body?.error?.code);
  }, 30000);

  it('submits one same-origin POST form, consumes the lease, and refuses a foreign action', async () => {
    const { session, headers } = await start();
    const navigate = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/navigate`,
      { method: 'POST', headers, body: JSON.stringify({ url: `${fixtureOrigin}/login` }) }
    );
    expect(navigate.status).toBe(200);
    const binding = navigate.body as { origin: string; document_id: string };
    const submitted = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/submit`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          expected_origin: binding.origin,
          expected_document_id: binding.document_id,
          submit_selector: '#submit',
        }),
      }
    );
    expect([200, 202]).toContain(submitted.status);
    expect(['submitted', 'uncertain']).toContain(submitted.body?.status);
    await new Promise((resolve) => setTimeout(resolve, 250));
    expect(submitCount).toBe(1);

    const repeated = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/submit`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          expected_origin: binding.origin,
          expected_document_id: binding.document_id,
          submit_selector: '#submit',
        }),
      }
    );
    expect(repeated.status).toBe(409);
    expect(repeated.body?.status).toBe('consumed');
    expect(submitCount).toBe(1);

    const foreign = await start();
    const foreignNavigate = await requestJSON(
      driverOrigin,
      `/protected/session/${foreign.session.session_id}/navigate`,
      {
        method: 'POST',
        headers: foreign.headers,
        body: JSON.stringify({ url: `${otherOrigin}/foreign-form` }),
      }
    );
    expect(foreignNavigate.status).toBe(200);
    const foreignSubmit = await requestJSON(
      driverOrigin,
      `/protected/session/${foreign.session.session_id}/submit`,
      {
        method: 'POST',
        headers: foreign.headers,
        body: JSON.stringify({
          expected_origin: foreignNavigate.body.origin,
          expected_document_id: foreignNavigate.body.document_id,
          submit_selector: '#foreign-submit',
        }),
      }
    );
    expect(foreignSubmit.status).toBe(409);
    expect(foreignSubmit.body?.status).toBe('refused');
    expect(submitCount).toBe(1);
  }, 30000);

  it('confirms only a redirected same-origin marker and refuses a foreign destination', async () => {
    const { session, headers } = await start();
    const navigate = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/navigate`,
      { method: 'POST', headers, body: JSON.stringify({ url: `${fixtureOrigin}/login` }) }
    );
    expect(navigate.status).toBe(200);
    const submitted = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/submit`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          expected_origin: navigate.body.origin,
          expected_document_id: navigate.body.document_id,
          submit_selector: '#submit',
        }),
      }
    );
    expect([200, 202]).toContain(submitted.status);
    await new Promise((resolve) => setTimeout(resolve, 250));
    const confirmed = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/confirm`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          expected_origin: fixtureOrigin,
          success_selector: '#authenticated-marker',
        }),
      }
    );
    expect(confirmed.status).toBe(200);
    expect(confirmed.body).toEqual({
      status: 'observed',
      operation_class: 'protected_confirm',
      matched: true,
    });
    for (const path of [
      '/redirect-list',
      otherOrigin + '/private-list',
      '//elsewhere.test/private-list',
      '/a/../private-list',
      '/a?query=value',
    ]) {
      const refused = await requestJSON(
        driverOrigin,
        '/protected/session/' + session.session_id + '/count-records',
        { method: 'POST', headers, body: JSON.stringify({ path }) }
      );
      expect(refused.status).toBe(409);
    }
    expect(redirectedReads).toBe(0);
    const cssOracle = await requestJSON(
      driverOrigin,
      `/protected/session/${session.session_id}/confirm`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          expected_origin: fixtureOrigin,
          success_selector: '[id="authenticated-marker"]',
        }),
      }
    );
    expect(cssOracle.status).toBe(409);
    expect(cssOracle.body?.status).toBe('refused');

    const foreign = await start();
    const foreignNavigate = await requestJSON(
      driverOrigin,
      `/protected/session/${foreign.session.session_id}/navigate`,
      {
        method: 'POST',
        headers: foreign.headers,
        body: JSON.stringify({ url: `${fixtureOrigin}/foreign-login` }),
      }
    );
    expect(foreignNavigate.status).toBe(200);
    const foreignSubmitted = await requestJSON(
      driverOrigin,
      `/protected/session/${foreign.session.session_id}/submit`,
      {
        method: 'POST',
        headers: foreign.headers,
        body: JSON.stringify({
          expected_origin: fixtureOrigin,
          expected_document_id: foreignNavigate.body.document_id,
          submit_selector: '#foreign-submit',
        }),
      }
    );
    expect([200, 202]).toContain(foreignSubmitted.status);
    await new Promise((resolve) => setTimeout(resolve, 250));
    const foreignConfirmed = await requestJSON(
      driverOrigin,
      `/protected/session/${foreign.session.session_id}/confirm`,
      {
        method: 'POST',
        headers: foreign.headers,
        body: JSON.stringify({
          expected_origin: fixtureOrigin,
          success_selector: '#authenticated-marker',
        }),
      }
    );
    expect(foreignConfirmed.status).toBe(409);
    expect(foreignConfirmed.body?.status).toBe('refused');
    expect(foreignSubmitCount).toBe(1);
  }, 30000);
});
