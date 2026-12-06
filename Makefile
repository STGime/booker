.PHONY: test vet check

test:
	go test ./...

vet:
	go vet ./...

check: vet test
	./scripts/check-brand.sh
	./scripts/check-inputs.sh
