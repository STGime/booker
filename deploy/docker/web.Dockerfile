# The website, the admin app (/app/) and the booking widget script, served
# by nginx (unprivileged, port 8080), with /v1/ forwarded to the api
# container. Build context: the
# repo root. Nothing secret goes into these files: the admin app gets the
# Eurobase URL and public key from the API (/v1/auth/config).
FROM node:22-alpine AS build
# French (LANG_FR=1 in the environment's settings; deploy.sh passes it):
# without it the site has no /fr pages and the admin app and widget no French.
ARG LANG_FR=0
WORKDIR /src
COPY packages/ packages/
COPY apps/widget/package.json apps/widget/package-lock.json apps/widget/
COPY apps/admin/package.json apps/admin/package-lock.json apps/admin/
COPY apps/site/package.json apps/site/package-lock.json apps/site/
RUN cd apps/widget && npm ci && cd ../admin && npm ci && cd ../site && npm ci
COPY apps/widget/ apps/widget/
COPY apps/admin/ apps/admin/
COPY apps/site/ apps/site/
RUN export VITE_LANG_FR=$LANG_FR && cd apps/widget && npm run build && cd ../admin && npm run build && cd ../site && npm run build

FROM nginxinc/nginx-unprivileged:1.27-alpine
ARG LANG_FR=0
# the start page sends French browsers to /fr only when it was built
ENV LANG_FR=$LANG_FR
# Where /v1/ goes (set per environment; the default suits docker run locally).
ENV API_UPSTREAM=http://host.docker.internal:8080 PROXY_SECRET= SITE_URL= SITE_INDEX= REDIRECT_HOST=redirect.invalid
COPY deploy/docker/web.nginx.conf.template /etc/nginx/templates/default.conf.template
# Optional login in front of the admin app (BASIC_AUTH_HTPASSWD, set on staging).
COPY --chmod=755 deploy/docker/web-basic-auth.envsh /docker-entrypoint.d/15-basic-auth.envsh
COPY --chmod=755 deploy/docker/web-site.envsh /docker-entrypoint.d/16-site.envsh
COPY --from=build /src/apps/site/build /usr/share/nginx/html
COPY --from=build /src/apps/admin/dist /usr/share/nginx/html/app
COPY --from=build /src/apps/widget/dist/widget.iife.js /usr/share/nginx/html/widget.js
COPY --from=build /src/apps/widget/dist/widget.es.js /usr/share/nginx/html/widget.es.js
EXPOSE 8080
