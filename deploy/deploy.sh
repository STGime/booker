#!/usr/bin/env bash
# Deploys to Scaleway Serverless Containers (Paris), next to Eurobase.
#
#   deploy/deploy.sh staging        (or: make deploy-staging)
#
# Needs: scw (logged in with `scw init`, or SCW_ACCESS_KEY/SCW_SECRET_KEY/
# SCW_DEFAULT_PROJECT_ID in the environment), docker with buildx, jq, openssl,
# and deploy/<env>.env (from deploy/env.example). Builds and pushes the
# images tagged with the git commit, then creates or updates, in the
# namespace <slug>-<env>:
#
#   <slug>-api   the Go API                        scales 0..3 (staging) / 1..5 (prod)
#   <slug>-web   website + admin app (/app/) + widget.js + /v1 proxy  scales 0..3 / 1..5
#
# and an hourly cron trigger on the api for the nightly backups.
# Written for the Scaleway CLI >= 2.68 (Containers API v1).
#
# SKIP_BUILD=1 uses images already in the registry (TAG=<commit>).
# ALLOW_DIRTY=1 deploys uncommitted changes (the tag gets "-dirty").
set -euo pipefail

ENV_NAME=${1:-}
case "$ENV_NAME" in staging | prod) ;; *)
	echo "usage: $0 staging|prod" >&2
	exit 2
	;;
esac
cd "$(dirname "$0")/.."

for bin in scw docker jq git openssl curl; do
	command -v "$bin" >/dev/null || {
		echo "needs $bin" >&2
		exit 1
	}
done

CONF=deploy/$ENV_NAME.env
[[ -f $CONF ]] || {
	echo "missing $CONF: copy deploy/env.example and fill it in" >&2
	exit 1
}
set -a
# shellcheck disable=SC1090
. "$CONF"
set +a
for v in SCW_REGISTRY_NAMESPACE EUROBASE_PROJECT EUROBASE_PROJECT_ID EUROBASE_PUBLIC_KEY EUROBASE_API_KEY CRON_SECRET PROXY_SECRET; do
	[[ -n ${!v:-} ]] || {
		echo "$CONF: $v is empty" >&2
		exit 1
	}
done
if [[ $ENV_NAME == prod ]]; then
	# test shortcuts never reach prod
	[[ ${SIMULATE_PAYMENTS:-} == 1 || -n ${ADMIN_TOKEN:-} ]] && {
		echo "$CONF: SIMULATE_PAYMENTS and ADMIN_TOKEN must be empty on prod" >&2
		exit 1
	}
	# the site's canonical links, sitemap and email links need the real address
	[[ -n ${WEB_DOMAIN:-} ]] || {
		echo "$CONF: WEB_DOMAIN must be set on prod" >&2
		exit 1
	}
elif [[ -z ${WEB_LOGIN_PASSWORD:-} ]]; then
	echo "warning: no WEB_LOGIN_USER/WEB_LOGIN_PASSWORD: $ENV_NAME is open to everyone" >&2
fi

# The CLI wants an organization: take it from the project (one lookup).
if [[ -n ${SCW_DEFAULT_PROJECT_ID:-} && -z ${SCW_DEFAULT_ORGANIZATION_ID:-} ]]; then
	SCW_DEFAULT_ORGANIZATION_ID=$(scw account project get project-id="$SCW_DEFAULT_PROJECT_ID" -o json 2>/dev/null | jq -r '.organization_id // empty' || true)
	if [[ -n $SCW_DEFAULT_ORGANIZATION_ID ]]; then export SCW_DEFAULT_ORGANIZATION_ID; else unset SCW_DEFAULT_ORGANIZATION_ID; fi
	[[ -n ${SCW_DEFAULT_ORGANIZATION_ID:-} ]] || echo "note: couldn't read the project's organization (the key may lack ProjectReadOnly); going on with the project id" >&2
fi
# every list/create names the project explicitly
PROJECT=()
[[ -n ${SCW_DEFAULT_PROJECT_ID:-} ]] && PROJECT=(project-id="$SCW_DEFAULT_PROJECT_ID")

SLUG=$(jq -r .slug packages/brand/brand.json)
REGION=fr-par
NS_NAME=$SLUG-$ENV_NAME
REGISTRY=rg.$REGION.scw.cloud/$SCW_REGISTRY_NAMESPACE
TAG=${TAG:-$(git rev-parse --short HEAD)}
if [[ ${SKIP_BUILD:-} != 1 && -n $(git status --porcelain) ]]; then
	[[ ${ALLOW_DIRTY:-} == 1 ]] || {
		echo "uncommitted changes: commit first (or ALLOW_DIRTY=1)" >&2
		exit 1
	}
	TAG=$TAG-dirty
fi
if [[ $ENV_NAME == prod ]]; then MIN=1 MAX=5; else MIN=0 MAX=3; fi
# French is built into the web image (LANG_FR=1): its own tag, so an image
# built with the other setting is never picked up (SKIP_BUILD=1).
[[ ${LANG_FR:-} == 1 ]] && LANG_FR=1 || LANG_FR=0
WEB_TAG=$TAG$([[ $LANG_FR == 1 ]] && echo -fr || true)

say() { printf '\n== %s\n' "$*"; }

# --- images -----------------------------------------------------------------
if [[ ${SKIP_BUILD:-} != 1 ]]; then
	say "build and push $TAG"
	scw registry namespace list name="$SCW_REGISTRY_NAMESPACE" region=$REGION ${PROJECT[@]+"${PROJECT[@]}"} -o json | jq -e 'length > 0' >/dev/null ||
		scw registry namespace create name="$SCW_REGISTRY_NAMESPACE" region=$REGION is-public=false ${PROJECT[@]+"${PROJECT[@]}"} >/dev/null
	printf '%s' "${SCW_SECRET_KEY:-$(scw config get secret-key)}" | docker login "rg.$REGION.scw.cloud" -u nologin --password-stdin >/dev/null
	docker buildx build --platform linux/amd64 --push -f deploy/docker/api.Dockerfile -t "$REGISTRY/api:$TAG" .
	docker buildx build --platform linux/amd64 --push -f deploy/docker/web.Dockerfile --build-arg LANG_FR="$LANG_FR" -t "$REGISTRY/web:$WEB_TAG" .
fi

# --- namespace --------------------------------------------------------------
say "namespace $NS_NAME"
NS_ID=$(scw container namespace list name="$NS_NAME" region=$REGION ${PROJECT[@]+"${PROJECT[@]}"} -o json | jq -r '.[0].id // empty')
if [[ -z $NS_ID ]]; then
	NS_ID=$(scw container namespace create name="$NS_NAME" region=$REGION ${PROJECT[@]+"${PROJECT[@]}"} -w -o json | jq -r .id)
fi

# The API's settings: every line of the env file except SCW_* and WEB_*,
# as secret variables (hidden in the console). Note: a setting left empty
# is not sent; check on the first deploys whether Scaleway then keeps the
# old value (if so, remove it in the console).
SECRETS=()
while IFS= read -r line; do
	[[ $line =~ ^([A-Z][A-Z0-9_]*)= ]] || continue
	key=${BASH_REMATCH[1]}
	[[ $key == SCW_* || $key == WEB_* ]] && continue
	val=${!key:-}
	[[ -z $val ]] && continue
	SECRETS+=("secret-environment-variables.$key=$val")
done <"$CONF"

# upsert <name> <image> <memory MB> <min> <max> <health path> [arg=value ...]:
# creates the container or updates it (which redeploys), waits until it's
# ready and prints "<id> <host name>".
upsert() {
	local name=$1 image=$2 mem=$3 min=$4 max=$5 health=$6
	shift 6
	# Scaleway pairs CPU with memory: 70 mvCPU per 128 MB.
	# the CLI takes sizes in GB only (512 MB = 0.512GB)
	local args=(image="$image" memory-limit-bytes="$(printf '0.%03dGB' "$mem")" mvcpu-limit=$((mem * 70 / 128))
		min-scale="$min" max-scale="$max" port=8080 privacy=public
		startup-probe.http.path="$health" startup-probe.failure-threshold=30 startup-probe.interval=10s startup-probe.timeout=5s
		liveness-probe.http.path="$health" liveness-probe.failure-threshold=3 liveness-probe.interval=30s liveness-probe.timeout=5s
		region=$REGION "$@")
	local id out
	id=$(scw container container list namespace-id="$NS_ID" name="$name" region=$REGION -o json | jq -r '.[0].id // empty')
	if [[ -z $id ]]; then
		out=$(scw container container create namespace-id="$NS_ID" name="$name" https-connections-only=true "${args[@]}" -o json)
	else
		# (update spells it https-connection-only)
		out=$(scw container container update "$id" https-connection-only=true "${args[@]}" -o json)
	fi
	id=$(jq -r .id <<<"$out")
	# Our own wait: the CLI gives up after 12m30s, while Scaleway sometimes
	# takes longer to roll out and then succeeds anyway.
	local waited=15
	sleep 15 # the update may still report the old revision as ready
	while :; do
		out=$(scw container container get "$id" region=$REGION -o json)
		case $(jq -r .status <<<"$out") in
		ready | error) break ;;
		esac
		((waited >= ${DEPLOY_WAIT:-1500})) && break
		sleep 15
		waited=$((waited + 15))
	done
	jq -r '"\(.name): \(.status) after \('"$waited"')s"' <<<"$out" >&2
	[[ $(jq -r .status <<<"$out") == ready ]] || {
		echo "$name is not ready: $(jq -r '.error_message // empty' <<<"$out")" >&2
		exit 1
	}
	# public_endpoint may come with or without https://
	jq -r '"\(.id) \(.public_endpoint | sub("^https?://"; "") | sub("/$"; ""))"' <<<"$out"
}

say "api"
API=$(upsert "$SLUG-api" "$REGISTRY/api:$TAG" 512 "$MIN" "$MAX" /healthz timeout=900s \
	environment-variables.STORE=eurobase environment-variables.BACKUPS=0 environment-variables.ENVIRONMENT="$ENV_NAME" \
	environment-variables.DEMO_VENUE="${DEMO_VENUE:-demo}" \
	${WEB_DOMAIN:+environment-variables.APP_URL=https://$WEB_DOMAIN/app/ environment-variables.SITE_URL=https://$WEB_DOMAIN} "${SECRETS[@]}")
read -r API_ID API_HOST <<<"$API"

# Scheduled jobs (the secret travels in the trigger's body, never in a URL):
# nightly backups, called hourly (each venue once a day after BACKUP_HOUR
# venue time), and the emails job every 15 minutes (reminders, retries).
say "cron"
# recreated on every deploy, so a changed CRON_SECRET reaches them too
for id in $(scw container trigger list container-id="$API_ID" region=$REGION -o json | jq -r '.[] | select(.name == "daily-backups" or .name == "emails") | .id'); do
	scw container trigger delete "$id" region=$REGION >/dev/null
done
trigger() {
	scw container trigger create container-id="$API_ID" name="$1" region=$REGION \
		cron-config.schedule="$2" cron-config.timezone=Europe/Berlin \
		cron-config.body="$(jq -nc --arg j "$1" --arg s "$CRON_SECRET" '{job: $j, secret: $s}')" \
		cron-config.headers.Content-Type=application/json \
		destination-config.http-path=/ destination-config.http-method=post >/dev/null
}
trigger daily-backups "7 * * * *"
trigger emails "*/15 * * * *"

# A login in front of the admin app (staging): only the hash leaves this machine.
WEB_SECRETS=("secret-environment-variables.PROXY_SECRET=$PROXY_SECRET")
if [[ -n ${WEB_LOGIN_USER:-} && -n ${WEB_LOGIN_PASSWORD:-} ]]; then
	hash=$(printf '%s' "$WEB_LOGIN_PASSWORD" | openssl passwd -apr1 -stdin)
	WEB_SECRETS+=("secret-environment-variables.BASIC_AUTH_HTPASSWD=$WEB_LOGIN_USER:$hash")
fi

say "web"
WEB=$(upsert "$SLUG-web" "$REGISTRY/web:$WEB_TAG" 128 "$MIN" "$MAX" /healthz timeout=900s \
	environment-variables.API_UPSTREAM="https://$API_HOST" \
	${WEB_DOMAIN:+environment-variables.SITE_URL=https://$WEB_DOMAIN} \
	${WEB_DOMAIN_REDIRECT:+environment-variables.REDIRECT_HOST=$WEB_DOMAIN_REDIRECT} \
	environment-variables.SITE_INDEX="$([[ $ENV_NAME == prod ]] && echo 1 || echo 0)" "${WEB_SECRETS[@]}")
read -r WEB_ID WEB_HOST <<<"$WEB"

# WEB_DOMAIN, and WEB_DOMAIN_REDIRECT (e.g. the bare domain for www.…):
# served by the same container, which sends it on to WEB_DOMAIN. A bare
# domain needs an ALIAS record (or CNAME flattening) to the container.
attach() {
	local d=$1 rec=$2
	# A domain added before its record pointed here ends in an error state
	# (no certificate) and is not retried by Scaleway: add it again.
	dom=$(scw container domain list container-id="$WEB_ID" region=$REGION -o json | jq -c --arg h "$d" '[.[] | select(.hostname == $h)][0] // empty')
	if [[ -n $dom && $(jq -r .status <<<"$dom") != ready ]]; then
		echo "domain $d: $(jq -r '.status + " " + (.error_message // "")' <<<"$dom"); adding it again" >&2
		scw container domain delete "$(jq -r .id <<<"$dom")" region=$REGION >/dev/null
		sleep 10
		dom=""
	fi
	if [[ -z $dom ]]; then
		say "domain $d (its $rec must point to $WEB_HOST)"
		# fails until the record is visible: the rest of the deploy still counts
		scw container domain create container-id="$WEB_ID" hostname="$d" region=$REGION -o json | jq -r '"domain: " + .status + " (the certificate follows within minutes)"' ||
			echo "warning: $d not attached yet: set its $rec to $WEB_HOST and deploy again" >&2
	else
		echo "domain $d: ready"
	fi
}
if [[ -n ${WEB_DOMAIN:-} ]]; then
	attach "$WEB_DOMAIN" CNAME
fi
if [[ -n ${WEB_DOMAIN_REDIRECT:-} ]]; then
	attach "$WEB_DOMAIN_REDIRECT" "ALIAS record"
fi

say "health"
curl -fsS "https://$WEB_HOST/healthz" >/dev/null
echo "web ok"
curl -fsS "https://$WEB_HOST/v1/auth/config" >/dev/null
echo "api ok through web"
SITE=https://${WEB_DOMAIN:-$WEB_HOST}
echo
echo "admin:  $SITE"
echo "widget: $SITE/widget.js"
echo "api:    https://$API_HOST"
echo "tag:    $TAG"
