import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import express from 'express';
import { createProxyMiddleware } from 'http-proxy-middleware';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

/**
 * Resolves runtime configuration from environment variables with validation.
 * Primary workflow target variable: WORKFLOW_SERVICE_URL (alias: WORKFLOW_API_URL).
 */
export function resolveConfig(env = process.env) {
  const rawTarget = (
    env.WORKFLOW_SERVICE_URL ||
    env.WORKFLOW_API_URL ||
    'http://localhost:8080'
  ).trim();

  let parsed;
  try {
    parsed = new URL(rawTarget);
  } catch (err) {
    throw new Error(
      `Invalid WORKFLOW_SERVICE_URL "${rawTarget}": ${err.message}`,
    );
  }

  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    throw new Error(
      `Invalid WORKFLOW_SERVICE_URL "${rawTarget}": protocol must be http: or https:`,
    );
  }

  const workflowServiceUrl = rawTarget.replace(/\/+$/, '');

  const rawPort = env.PORT !== undefined && env.PORT !== '' ? Number(env.PORT) : 3000;
  if (!Number.isInteger(rawPort) || rawPort < 0 || rawPort > 65535) {
    throw new Error(`Invalid PORT "${env.PORT}": must be an integer between 0 and 65535`);
  }

  const rawTimeout =
    env.PROXY_TIMEOUT_MS !== undefined && env.PROXY_TIMEOUT_MS !== ''
      ? Number(env.PROXY_TIMEOUT_MS)
      : 30000;
  if (!Number.isFinite(rawTimeout) || rawTimeout <= 0) {
    throw new Error(`Invalid PROXY_TIMEOUT_MS "${env.PROXY_TIMEOUT_MS}": must be a positive number`);
  }

  const host = (env.HOST || '0.0.0.0').trim();
  const uiDistDir = env.UI_DIST_DIR
    ? path.resolve(env.UI_DIST_DIR)
    : path.resolve(__dirname, 'dist/yaaf-wf-ui/browser');

  return {
    port: rawPort,
    host,
    workflowServiceUrl,
    uiDistDir,
    proxyTimeoutMs: rawTimeout,
  };
}

/**
 * Creates the Express 5 application serving Angular static files and proxying all
 * /api and /health requests to the configured Go workflow backend.
 */
export function createApp(config) {
  const app = express();
  app.disable('x-powered-by');

  // Dedicated UI service health check (distinct from proxied Go workflow /health).
  app.get('/ui/health', (_req, res) => {
    res.status(200).json({
      status: 'ok',
      service: 'yaaf-wf-ui',
      workflowServiceUrl: config.workflowServiceUrl,
    });
  });

  // Mount proxy at root with pathFilter so Express preserves /api/... and /health verbatim.
  // Never register body-parsing middleware before this proxy.
  const apiProxy = createProxyMiddleware({
    pathFilter: ['/api', '/health'],
    target: config.workflowServiceUrl,
    changeOrigin: true,
    ws: true,
    xfwd: true,
    proxyTimeout: config.proxyTimeoutMs,
    timeout: config.proxyTimeoutMs,
    on: {
      error: (err, _req, res) => {
        if (res && typeof res.headersSent === 'boolean' && !res.headersSent) {
          res.status(502).json({
            error: 'Workflow service unavailable',
            target: config.workflowServiceUrl,
            details: err.message,
          });
        }
      },
    },
  });
  app.use(apiProxy);

  // Serve built Angular static assets with long-lived immutable cache for fingerprinted bundles.
  app.use(
    express.static(config.uiDistDir, {
      index: 'index.html',
      setHeaders: (res, filePath) => {
        if (path.basename(filePath) === 'index.html') {
          res.setHeader('Cache-Control', 'no-cache');
        } else {
          res.setHeader('Cache-Control', 'public, max-age=31536000, immutable');
        }
      },
    }),
  );

  // Express 5 safe SPA fallback for non-API client routes.
  app.use((req, res, next) => {
    if (req.method !== 'GET' && req.method !== 'HEAD') {
      return next();
    }
    if (req.path === '/api' || req.path.startsWith('/api/') || req.path === '/health') {
      return next();
    }
    const indexPath = path.join(config.uiDistDir, 'index.html');
    if (!fs.existsSync(indexPath)) {
      return res.status(503).json({
        error: 'UI bundle not built',
        details: `Expected index.html at ${indexPath}. Run "npm run build" in examples/ui.`,
      });
    }
    res.setHeader('Cache-Control', 'no-cache');
    return res.sendFile(indexPath);
  });

  return app;
}

const isEntrypoint =
  Boolean(process.argv[1]) &&
  import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href;

if (isEntrypoint) {
  const config = resolveConfig(process.env);
  const app = createApp(config);

  const server = app.listen(config.port, config.host, () => {
    console.log(
      JSON.stringify({
        severity: 'INFO',
        message: 'YAAF Workflow UI Node.js server started',
        listen: `http://${config.host}:${config.port}`,
        workflowServiceUrl: config.workflowServiceUrl,
        uiDistDir: config.uiDistDir,
      }),
    );
  });

  const shutdown = (signal) => {
    console.log(
      JSON.stringify({
        severity: 'INFO',
        message: `Received ${signal}, shutting down UI server...`,
      }),
    );
    server.close((err) => {
      if (err) {
        console.error(err);
        process.exit(1);
      }
      process.exit(0);
    });
  };

  process.on('SIGINT', () => shutdown('SIGINT'));
  process.on('SIGTERM', () => shutdown('SIGTERM'));
}
