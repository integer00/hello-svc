# Local shortcuts, mirroring .github/workflows/ci.yaml.
#   make test   - the CI "test" job: go vet, go test -race, helm lint
#   make build  - run the service locally (go run)
#
# :8080 is also used by the kind gateway (*.localtest.me:8080); pick another port with
#   make build LISTEN=127.0.0.1:8081

LISTEN ?= 0.0.0.0:18080

.PHONY: test build

test:
	go vet ./...
	go test -race ./...
	helm lint chart
	helm template chart | kubeconform -strict -ignore-missing-schemas

build:
	go run ./cmd -listen $(LISTEN)
