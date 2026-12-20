# syntax=docker/dockerfile:1

# ==============================================================================
# Stage 1: Build Angular 21 + PrimeNG 21 UI bundle
# ==============================================================================
FROM --platform=$BUILDPLATFORM node:22-alpine AS builder

WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY . ./
ENV CI=true NG_CLI_ANALYTICS=false
RUN npm run build && npm prune --omit=dev

# ==============================================================================
# Stage 2: Dedicated Node.js UI Server + http-proxy-middleware Runtime
# ==============================================================================
FROM node:22-alpine

WORKDIR /app

COPY --from=builder /app/package.json ./package.json
COPY --from=builder /app/server.mjs ./server.mjs
COPY --from=builder /app/node_modules ./node_modules
COPY --from=builder /app/dist/yaaf-wf-ui/browser ./dist/yaaf-wf-ui/browser

ENV NODE_ENV=production \
    HOST=0.0.0.0 \
    PORT=3000 \
    WORKFLOW_SERVICE_URL=http://localhost:8080 \
    UI_DIST_DIR=/app/dist/yaaf-wf-ui/browser

USER node
EXPOSE 3000

CMD ["node", "server.mjs"]
