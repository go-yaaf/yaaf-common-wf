const target =
  process.env.WORKFLOW_SERVICE_URL ||
  process.env.WORKFLOW_API_URL ||
  'http://localhost:8080';

module.exports = {
  '/api': {
    target,
    secure: false,
    changeOrigin: true,
    logLevel: 'warn',
  },
  '/health': {
    target,
    secure: false,
    changeOrigin: true,
    logLevel: 'warn',
  },
};
