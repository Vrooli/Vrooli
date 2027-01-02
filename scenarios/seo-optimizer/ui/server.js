const express = require('express');
const path = require('path');
const http = require('http');

const app = express();
const staticRoot = path.join(__dirname, 'dist');
const PORT = process.env.UI_PORT || process.env.PORT;
const API_PORT = process.env.API_PORT;

// Manual proxy function for API calls
function proxyToApi(req, res, apiPath) {
    const options = {
        hostname: 'localhost',
        port: API_PORT,
        path: apiPath || req.url,
        method: req.method,
        headers: {
            ...req.headers,
            host: req.headers.host,
            "x-forwarded-host": req.headers.host,
            "x-forwarded-for": [req.headers["x-forwarded-for"], req.socket.remoteAddress].filter(Boolean).join(", ")
        }
    };
    
    console.log(`[PROXY] ${req.method} ${req.url} -> http://localhost:${API_PORT}${options.path}`);
    
    const proxyReq = http.request(options, (proxyRes) => {
        res.status(proxyRes.statusCode);
        Object.keys(proxyRes.headers).forEach(key => {
            res.setHeader(key, proxyRes.headers[key]);
        });
        proxyRes.pipe(res);
    });
    
    proxyReq.on('error', (err) => {
        console.error('Proxy error:', err.message);
        res.status(502).json({ 
            error: 'API server unavailable', 
            details: err.message,
            target: `http://localhost:${API_PORT}${options.path}`
        });
    });
    
    if (req.method !== 'GET' && req.method !== 'HEAD') {
        req.pipe(proxyReq);
    } else {
        proxyReq.end();
    }
}

// Health endpoint
app.get('/health', (req, res) => {
    res.json({ status: 'healthy', service: 'seo-optimizer-ui' });
});

// API endpoints proxy
app.use('/api', (req, res) => {
    const fullApiPath = '/api' + (req.url.startsWith('/') ? req.url : '/' + req.url);
    proxyToApi(req, res, fullApiPath);
});

// SEO-specific endpoints that might be at root level
app.use('/audit', (req, res) => {
    proxyToApi(req, res, '/audit' + req.url);
});

app.use('/keywords', (req, res) => {
    proxyToApi(req, res, '/keywords' + req.url);
});

app.use('/content', (req, res) => {
    proxyToApi(req, res, '/content' + req.url);
});

app.use('/competitors', (req, res) => {
    proxyToApi(req, res, '/competitors' + req.url);
});

app.use('/rankings', (req, res) => {
    proxyToApi(req, res, '/rankings' + req.url);
});

// Serve static files
app.use(express.static(staticRoot, {
    index: false,
    setHeaders: (res, path) => {
        if (path.endsWith('.js')) {
            res.setHeader('Cache-Control', 'no-cache');
        }
    }
}));

// Serve the main page
app.get('/', (req, res) => {
    res.sendFile(path.join(staticRoot, 'index.html'));
});

// The owner detail shell selects a stable SEO work ID and the exact current
// snapshot revision. The browser uses the same protected, read-only API proxy
// as every other UI caller; this route does not add a service identity.
app.get('/work/:id', (req, res) => {
    const id = req.params.id;
    const snapshotRevision = req.query.snapshot_revision;
    if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,119}$/.test(id) ||
        typeof snapshotRevision !== 'string' || !/^[1-9][0-9]*$/.test(snapshotRevision)) {
        return res.status(400).type('text/plain').send('A stable work ID and positive snapshot_revision are required.');
    }
    res.set('Cache-Control', 'no-store');
    res.sendFile(path.join(staticRoot, 'due-work.html'));
});

app.listen(PORT, () => {
    console.log(`
╔════════════════════════════════════════════════════════════════════════════╗
║                         SEO OPTIMIZER UI                                  ║
╠════════════════════════════════════════════════════════════════════════════╣
║  UI Server:     http://localhost:${PORT}                                     ║
║  API Proxy:     http://localhost:${API_PORT}                                 ║
║  Status:        READY FOR OPTIMIZATION                                    ║
╚════════════════════════════════════════════════════════════════════════════╝
    `);
});
