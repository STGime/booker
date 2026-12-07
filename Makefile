SHELL := bash
.PHONY: test vet fmt check

test:
	go test ./...

vet:
	go vet ./...

# gofmt like CI (every .go file; node_modules has none of ours)
fmt:
	@out=$$(find . -name '*.go' -not -path '*/node_modules/*' -exec gofmt -l {} +); test -z "$$out" || { echo "gofmt needed:"; echo "$$out"; exit 1; }

check: fmt vet test
	./scripts/check-brand.sh
	./scripts/check-inputs.sh

.PHONY: deploy-staging deploy-prod
deploy-staging:
	deploy/deploy.sh staging

# prod gets the images CI built and pushed for this commit (tested on staging)
deploy-prod:
	@read -r -p "Deploy $$(git rev-parse --short HEAD) to PROD? [y/N] " ok && [ "$$ok" = y ]
	SKIP_BUILD=1 TAG=$$(git rev-parse --short HEAD) deploy/deploy.sh prod
