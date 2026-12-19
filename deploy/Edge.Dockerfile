# syntax=docker/dockerfile:1
FROM node:24-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS web
WORKDIR /src
RUN corepack enable
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY web ./web
RUN --mount=type=cache,target=/root/.local/share/pnpm/store pnpm install --frozen-lockfile
RUN pnpm -r build

FROM nginx:1.30-alpine@sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce
ENV TZ=UTC
COPY deploy/nginx/nginx.conf /etc/nginx/nginx.conf
COPY --from=web /src/web/console/dist /srv/console
COPY --from=web /src/web/portal/dist /srv/portal
COPY deploy/nginx/ /opt/sonaops/nginx/
COPY deploy/nginx-entrypoint.sh /opt/sonaops/nginx-entrypoint.sh
ENTRYPOINT ["/bin/sh", "/opt/sonaops/nginx-entrypoint.sh"]
CMD ["nginx", "-g", "daemon off;"]
