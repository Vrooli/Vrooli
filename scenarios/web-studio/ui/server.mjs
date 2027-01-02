import { fileURLToPath } from 'node:url';
import { createScenarioServer, proxyToApi } from '@vrooli/api-base/server';

const { UI_PORT: uiPort, API_PORT: apiPort } = process.env;
const app = createScenarioServer({
  serviceName: 'web-studio',
  uiPort,
  apiPort,
  distDir: fileURLToPath(new URL('./dist/', import.meta.url)),
  // A browser capture can spend 150 seconds in the renderer alone.
  proxyTimeoutMs: 240_000,
  // Sandboxed previews have an opaque origin when loading snapshot assets and fonts.
  publicPaths: ['/preview/', '/fonts/'],
  setupBeforeProxy(app) {
    app.use('/preview', (req, res, next) => {
      proxyToApi(req, res, req.originalUrl, { apiPort }).catch(next);
    });
  },
});

app.listen(Number(uiPort), '127.0.0.1');
