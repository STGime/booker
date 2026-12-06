SHELL := bash
.PHONY: test vet check

test:
	go test ./...

vet:
	go vet ./...

check: vet test
	./scripts/check-brand.sh
	./scripts/check-inputs.sh

.PHONY: deploy-staging deploy-prod
deploy-staging:
	deploy/deploy.sh staging

# prod gets the images CI built and pushed for this commit (tested on staging)
deploy-prod:
	@read -r -p "Deploy $$(git rev-parse --short HEAD) to PROD? [y/N] " ok && [ "$$ok" = y ]
	SKIP_BUILD=1 TAG=$$(git rev-parse --short HEAD) deploy/deploy.sh prod
