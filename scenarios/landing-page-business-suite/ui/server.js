/** Scenario-managed UI server. Public HTML uses the published presentation owner. */
import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { createScenarioServer, proxyToApi } from '@vrooli/api-base/server';
import { createPresentationDocuments } from './server/presentation-documents.mjs';

export function createLandingServer({ uiPort, apiPort, distDir = './dist', fetchImplementation = fetch, verbose = false, allowedOrigins = [] }) {
  const validPort = value => /^\d+$/.test(String(value)) && Number(value) > 0 && Number(value) <= 65535;
  if (!validPort(uiPort) || !validPort(apiPort)) throw new Error('UI_PORT and API_PORT must be ports between 1 and 65535');
  const indexPath = resolve(distDir, 'index.html');
  return createScenarioServer({
    uiPort, apiPort, distDir, serviceName: 'landing-page-business-suite', version: '1.0.0',
    verbose, allowedOrigins,
    setupRoutes: app => {
      // The keys that verify what this website signs. Computers fetch them from
      // the standard address, which is outside the /api proxy.
      app.get('/.well-known/jwks.json', (req, res) => proxyToApi(req, res, req.originalUrl, { apiPort: Number(apiPort) }));
      // Handle HTML before express.static: its root index uses sendFile, which
      // bypasses send-interception and previously skipped root-page SEO entirely.
      app.use(createPresentationDocuments({
        apiBase: `http://127.0.0.1:${apiPort}`, fetchImplementation,
        readIndex: (file) => readFile(file ? resolve(distDir, file) : indexPath, 'utf8'),
      }));
    },
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  createLandingServer({ uiPort: process.env.UI_PORT, apiPort: process.env.API_PORT }).listen(process.env.UI_PORT);
}
