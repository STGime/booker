# Deploy

The app runs on **Scaleway Serverless Containers in Paris (fr-par)**, the
same region as Eurobase, where all its data lives. One namespace per
environment (`<slug>-staging`, later `<slug>-prod`; the slug comes from
`packages/brand/brand.json`), two containers each:

| Container | What | Size | Scale |
|---|---|---|---|
| `api` | Go API (`services/api/cmd/api`) | 512 MB / 280 mvCPU | staging 0–3, prod 1–5 |
| `web` | nginx: admin app, `/widget.js`, `/v1/` forwarded to `api` | 128 MB / 70 mvCPU | staging 0–3, prod 1–5 |

The admin app talks to its own domain only; `/v1/...` goes on to the api
container (no CORS). Venues embed the widget from `https://<web domain>/widget.js`;
the widget calls `https://<web domain>/v1/...` from their sites (CORS
`ALLOWED_ORIGINS`, default `*`).

## Scheduled jobs

Containers scale to zero, so nothing runs in the background. A CRON trigger
on the api container (`daily-backups`, every hour at :07 UTC) POSTs
`{"job":"daily-backups","secret":CRON_SECRET}` to `/`; each venue gets one
backup per day after `BACKUP_HOUR` (venue time). The in-process backup loop
is off there (`BACKUPS=0`).

## First time

1. `scw init` (Scaleway account, project, credentials), Docker with buildx, `jq`, `openssl`.
2. `cp deploy/env.example deploy/staging.env` and fill it in (`*.env` is gitignored).
   The Eurobase project needs, under Auth settings: the admin's address
   (`https://staging.<domain>`) in the allowed redirect URLs and CORS
   origins, and "Require email confirmation" on.
3. `make deploy-staging`
4. Point `staging.<domain>` (CNAME) at the web container's host printed by
   the script, set `WEB_DOMAIN`, and deploy again: the script attaches the
   domain and Scaleway issues the certificate.
5. Open the admin, create an account with the email listed in `SUPERUSERS`,
   confirm it, sign in.

## From GitHub (no Docker or scw needed locally)

Actions → **deploy-staging** → Run workflow. It builds, pushes and runs
`deploy/deploy.sh staging` with one repo secret, `STAGING_ENV`: the whole
content of `deploy/staging.env`, including the Scaleway API key
(`SCW_ACCESS_KEY`, `SCW_SECRET_KEY`, `SCW_DEFAULT_PROJECT_ID`; Scaleway
console → IAM → API keys, with a policy that allows Serverless Containers
and Container Registry in the project). A container's own token (Security &
tokens on a container) is only for calling that container and can't deploy.

With the repo variable `DEPLOY_STAGING_ON_MAIN=true` it deploys every push
to main.

**deploy-prod** works the same with the repo secret `PROD_ENV` (the whole
`deploy/prod.env`), by hand only, in the GitHub environment `production`
(add required reviewers there). Run it with "check only" first: it checks
`PROD_ENV` (public site, no test shortcuts, no Mollie key while testing, its
own table prefix and secrets when it shares staging's Eurobase project) and
deploys nothing. Prod starts in the testing phase (`TESTING_ONLY`, default on
for prod): the site, the demo and the waiting list are public, only
superusers create venues, and nothing is paywalled or billed.

The container host names are `<namespace prefix>-<name>.functions.fnc.fr-par.scw.cloud`,
so the CNAME for `WEB_DOMAIN` can be set before the first deploy.

## Every deploy

```sh
make deploy-staging                                  # build, push, roll out the current commit
SKIP_BUILD=1 TAG=abc1234 deploy/deploy.sh staging    # images already pushed (e.g. by CI)
make deploy-prod                                     # asks first
```

Images are tagged with the git commit; uncommitted changes are refused
unless `ALLOW_DIRTY=1`. To go back: `SKIP_BUILD=1 TAG=<older commit> deploy/deploy.sh staging`.

The CI builds both images on every PR and smoke-tests them (staging login,
widget, API through nginx); on `main` it pushes them to
`rg.fr-par.scw.cloud/$SCW_REGISTRY_NAMESPACE` when the repo variable
`SCW_REGISTRY_NAMESPACE` and the secret `SCW_SECRET_KEY` are set.

## Staging login

With `WEB_LOGIN_USER` and `WEB_LOGIN_PASSWORD` in `deploy/staging.env`, the
web container asks for that login (HTTP Basic auth in nginx) before the
admin app. Only the password's hash leaves your machine. Not behind it:

- `/v1/`: the API has its own sign-in (the same `Authorization` header), and
  the widget calls it from venues' sites.
- `/widget.js`: venues' test pages load it.
- `/healthz`: Scaleway's health check.

Prod leaves the two lines empty.
