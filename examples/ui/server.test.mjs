import assert from 'node:assert/strict';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

import { createApp, resolveConfig } from './server.mjs';

function startServer(handler) {
  return new Promise((resolve, reject) => {
    const srv = http.createServer(handler);
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      resolve({
        server: srv,
        url: `http://127.0.0.1:${addr.port}`,
      });
    });
  });
}

function closeServer(srv) {
  return new Promise((resolve, reject) => {
    srv.close((err) => (err ? reject(err) : resolve()));
  });
}

test('resolveConfig handles defaults, aliases, trailing slashes, and invalid URLs', () => {
  const defaults = resolveConfig({});
  assert.equal(defaults.port, 3000);
  assert.equal(defaults.host, '0.0.0.0');
  assert.equal(defaults.workflowServiceUrl, 'http://localhost:8080');
  assert.equal(defaults.proxyTimeoutMs, 30000);

  const primary = resolveConfig({
    WORKFLOW_SERVICE_URL: 'https://wf.example.com///',
    WORKFLOW_API_URL: 'http://ignored:8080',
    PORT: '4100',
    PROXY_TIMEOUT_MS: '15000',
  });
  assert.equal(primary.workflowServiceUrl, 'https://wf.example.com');
  assert.equal(primary.port, 4100);
  assert.equal(primary.proxyTimeoutMs, 15000);

  const alias = resolveConfig({
    WORKFLOW_API_URL: 'http://wf-backend:9090/',
  });
  assert.equal(alias.workflowServiceUrl, 'http://wf-backend:9090');

  assert.throws(() => resolveConfig({ WORKFLOW_SERVICE_URL: 'not-a-url' }), /Invalid WORKFLOW_SERVICE_URL/);
  assert.throws(() => resolveConfig({ WORKFLOW_SERVICE_URL: 'ftp://example.com' }), /protocol must be http: or https:/);
  assert.throws(() => resolveConfig({ PORT: '-1' }), /Invalid PORT/);
});

test('Node.js UI server serves static SPA assets and proxies API requests via WORKFLOW_SERVICE_URL', async () => {
  // 1. Start mock upstream workflow service.
  const recordedRequests = [];
  const upstream = await startServer((req, res) => {
    const chunks = [];
    req.on('data', (c) => chunks.push(c));
    req.on('end', () => {
      const body = Buffer.concat(chunks).toString('utf8');
      recordedRequests.push({ method: req.method, url: req.url, body });

      if (req.url === '/health') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ status: 'upstream-healthy' }));
        return;
      }

      if (req.method === 'GET' && req.url === '/api/v1/workflows?search=demo') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ list: [{ id: 'wf-demo', name: 'Demo Workflow' }] }));
        return;
      }

      if (req.method === 'POST' && req.url === '/api/v1/workflows/wf-1/run') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ receivedBody: JSON.parse(body || '{}'), status: 'COMPLETED' }));
        return;
      }

      if (req.method === 'GET' && req.url === '/api/v1/templates/tpl-1/image') {
        const pngHeader = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
        res.writeHead(200, { 'Content-Type': 'image/png' });
        res.end(pngHeader);
        return;
      }

      res.writeHead(404, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ error: 'not found' }));
    });
  });

  // 2. Create temporary built Angular dist directory.
  const tmpDist = fs.mkdtempSync(path.join(os.tmpdir(), 'yaaf-ui-dist-'));
  fs.writeFileSync(path.join(tmpDist, 'index.html'), '<!doctype html><html><body>YAAF SPA</body></html>');
  fs.writeFileSync(path.join(tmpDist, 'main-ABC123.js'), 'console.log("yaaf");');

  const config = resolveConfig({
    WORKFLOW_SERVICE_URL: upstream.url,
    UI_DIST_DIR: tmpDist,
    PORT: '0',
    HOST: '127.0.0.1',
  });
  const app = createApp(config);
  const uiServer = await startServer(app);

  try {
    // /ui/health reports configured backend URL.
    const uiHealthRes = await fetch(`${uiServer.url}/ui/health`);
    assert.equal(uiHealthRes.status, 200);
    const uiHealth = await uiHealthRes.json();
    assert.equal(uiHealth.status, 'ok');
    assert.equal(uiHealth.workflowServiceUrl, upstream.url);

    // Static index.html with no-cache.
    const indexRes = await fetch(`${uiServer.url}/`);
    assert.equal(indexRes.status, 200);
    assert.equal(indexRes.headers.get('cache-control'), 'no-cache');
    assert.match(await indexRes.text(), /YAAF SPA/);

    // Hashed bundle with immutable cache.
    const bundleRes = await fetch(`${uiServer.url}/main-ABC123.js`);
    assert.equal(bundleRes.status, 200);
    assert.equal(bundleRes.headers.get('cache-control'), 'public, max-age=31536000, immutable');

    // Deep SPA route falls back to index.html.
    const spaRes = await fetch(`${uiServer.url}/designer/sample-order`);
    assert.equal(spaRes.status, 200);
    assert.match(await spaRes.text(), /YAAF SPA/);

    // GET /api/v1/workflows?search=demo is proxied verbatim.
    const listRes = await fetch(`${uiServer.url}/api/v1/workflows?search=demo`);
    assert.equal(listRes.status, 200);
    const listJson = await listRes.json();
    assert.equal(listJson.list[0].id, 'wf-demo');

    // POST /api/v1/workflows/wf-1/run forwards body cleanly.
    const runRes = await fetch(`${uiServer.url}/api/v1/workflows/wf-1/run`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ orderId: 'ORD-42' }),
    });
    assert.equal(runRes.status, 200);
    const runJson = await runRes.json();
    assert.equal(runJson.receivedBody.orderId, 'ORD-42');
    assert.equal(runJson.status, 'COMPLETED');

    // Binary image proxy works cleanly.
    const imgRes = await fetch(`${uiServer.url}/api/v1/templates/tpl-1/image`);
    assert.equal(imgRes.status, 200);
    assert.equal(imgRes.headers.get('content-type'), 'image/png');
    const imgBuf = Buffer.from(await imgRes.arrayBuffer());
    assert.deepEqual([...imgBuf.subarray(0, 4)], [0x89, 0x50, 0x4e, 0x47]);

    // /health proxies to upstream workflow server.
    const healthRes = await fetch(`${uiServer.url}/health`);
    assert.equal(healthRes.status, 200);
    assert.deepEqual(await healthRes.json(), { status: 'upstream-healthy' });

    assert.equal(recordedRequests.length, 4);
  } finally {
    await closeServer(uiServer.server);
    await closeServer(upstream.server);
    fs.rmSync(tmpDist, { recursive: true, force: true });
  }
});

test('Node.js UI server returns 502 JSON when workflow backend is unreachable', async () => {
  const tmpDist = fs.mkdtempSync(path.join(os.tmpdir(), 'yaaf-ui-dist-down-'));
  fs.writeFileSync(path.join(tmpDist, 'index.html'), '<!doctype html><html><body>OK</body></html>');

  // Bind ephemeral port and immediately close it so upstream refuses connections.
  const unused = await startServer((_req, res) => res.end());
  const deadUrl = unused.url;
  await closeServer(unused.server);

  const app = createApp(
    resolveConfig({
      WORKFLOW_SERVICE_URL: deadUrl,
      UI_DIST_DIR: tmpDist,
      PORT: '0',
      HOST: '127.0.0.1',
    }),
  );
  const uiServer = await startServer(app);

  try {
    const res = await fetch(`${uiServer.url}/api/v1/workflows`);
    assert.equal(res.status, 502);
    const json = await res.json();
    assert.equal(json.error, 'Workflow service unavailable');
    assert.equal(json.target, deadUrl);
  } finally {
    await closeServer(uiServer.server);
    fs.rmSync(tmpDist, { recursive: true, force: true });
  }
});
