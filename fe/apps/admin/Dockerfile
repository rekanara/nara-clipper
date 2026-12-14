# Build context is fe/ (the workspace root): docker build -f apps/admin/Dockerfile fe
FROM node:25-alpine AS build
RUN corepack enable
WORKDIR /app
COPY . .
RUN pnpm install --frozen-lockfile && pnpm --filter admin build

# Unprivileged variant: runs as uid 101 and listens on 8080.
FROM nginxinc/nginx-unprivileged:alpine
COPY apps/admin/nginx.conf /etc/nginx/conf.d/default.conf
# Templates render into snippets/ at start (nginx image entrypoint).
ENV NGINX_ENVSUBST_OUTPUT_DIR=/etc/nginx/snippets STORAGE_ORIGIN=""
USER root
RUN apk upgrade --no-cache && install -d -o 101 -g 101 /etc/nginx/snippets
USER 101
COPY apps/admin/security-headers.conf /etc/nginx/templates/security-headers.conf.template
COPY --from=build /app/apps/admin/dist /usr/share/nginx/html
EXPOSE 8080
