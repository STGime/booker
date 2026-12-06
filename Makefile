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

deploy-prod:
	@read -p "Deploy $$(git rev-parse --short HEAD) to PROD? [y/N] " ok && [ "$$ok" = y ]
	deploy/deploy.sh prod
