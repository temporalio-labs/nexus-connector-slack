.PHONY: generate clients build test lint fmt vet workflowcheck ci docs configui

# nexgen is downloaded from its GitHub release into .build/ the first time it is needed.
NEXGEN_VERSION := 0.2.9
NEXGEN_OS := $(if $(filter Darwin,$(shell uname -s)),apple-darwin,unknown-linux-gnu)
NEXGEN_ARCH := $(if $(filter arm64 aarch64,$(shell uname -m)),aarch64,x86_64)
NEXGEN := .build/nexgen-$(NEXGEN_VERSION)

$(NEXGEN):
	mkdir -p .build
	curl --silent --show-error --fail --location https://github.com/temporalio/nexgen/releases/download/v$(NEXGEN_VERSION)/nexgen-v$(NEXGEN_VERSION)-$(NEXGEN_ARCH)-$(NEXGEN_OS).tar.gz | tar --extract --gzip --directory .build nexgen
	mv .build/nexgen $@

# nexgen never deletes files, so a stale one from an earlier run would stay behind.
generate: $(NEXGEN)
	rm -rf generated/slackapi
	$(NEXGEN) go slack.nexusrpc.yaml --output generated/slackapi
	gofmt -w generated/slackapi

# Callers' types in each language nexgen supports, into .build/clients/<language> (not committed),
# to show what a caller generates. The Java package's last segment must match the output folder.
clients: $(NEXGEN)
	rm -rf .build/clients
	$(NEXGEN) go slack.nexusrpc.yaml --output .build/clients/go/slackapi
	$(NEXGEN) python slack.nexusrpc.yaml --output .build/clients/python/slackapi
	$(NEXGEN) typescript slack.nexusrpc.yaml --output .build/clients/typescript/slackapi
	$(NEXGEN) java slack.nexusrpc.yaml --output .build/clients/java/slackapi --package-name com.example.slackapi

# Regenerates docs/setup.md's table of environment variables from slackconnector/settings.go.
docs:
	go run ./configui/gendocs --file docs/setup.md

# Serves the setup page on http://localhost:8090, for working out and testing the variables.
configui:
	go run ./configui --addr localhost:8090

build:
	go build ./...

test:
	go test -race -count=1 ./...

fmt:
	golangci-lint run --fix --timeout=5m

vet:
	go vet ./...

workflowcheck:
	go vet -vettool=$$(go env GOPATH)/bin/workflowcheck ./...

lint:
	golangci-lint run --timeout=5m

ci: vet workflowcheck lint test
