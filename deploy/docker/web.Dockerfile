# syntax=docker/dockerfile:1
#
# Build context is the web/ directory:
#   docker build -f deploy/docker/web.Dockerfile -t assemble-web web
#
# nginx serves the static files. TLS and HSTS are the deployer's concern.
# This image does not redirect HTTP to HTTPS and does not send HSTS.

FROM node:22-alpine AS build
WORKDIR /src
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable && corepack prepare pnpm@10.33.4 --activate
COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY . .
RUN pnpm build && rm -f dist/mockServiceWorker.js

FROM nginxinc/nginx-unprivileged:stable-alpine
COPY nginx/default.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 8080
