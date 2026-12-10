.PHONY: generate build test lint fmt vet workflowcheck ci docs configui

# nexgen is downloaded from its GitHub release into .build/ the first time it is needed.
NEXGEN_VERSION := 0.2.13
NEXGEN_OS := $(if $(filter Darwin,$(shell uname -s)),apple-darwin,unknown-linux-gnu)
NEXGEN_ARCH := $(if $(filter arm64 aarch64,$(shell uname -m)),aarch64,x86_64)
NEXGEN := .build/nexgen-$(NEXGEN_VERSION)

$(NEXGEN):
	mkdir -p .build
	curl --silent --show-error --fail --location https://github.com/temporalio/nexgen/releases/download/v$(NEXGEN_VERSION)/nexgen-v$(NEXGEN_VERSION)-$(NEXGEN_ARCH)-$(NEXGEN_OS).tar.gz | tar --extract --gzip --directory .build nexgen
	mv .build/nexgen $@

# Generates the typed clients in every language nexgen supports into clients/<language>.
# nexgen never deletes files, so a stale one from an earlier run would stay behind.
# The Java package's last segment must match the output folder.
CONTRACT := clients/slack.nexusrpc.yaml
generate: $(NEXGEN)
	rm -rf clients/go clients/python clients/typescript clients/java clients/dotnet
	$(NEXGEN) go $(CONTRACT) --output clients/go/slackapi
	gofmt -w clients/go/slackapi
	$(NEXGEN) python $(CONTRACT) --output clients/python/slackapi
	$(NEXGEN) typescript $(CONTRACT) --output clients/typescript/slackapi
	$(NEXGEN) java $(CONTRACT) --output clients/java/io/temporal/connectors/slack --package-name io.temporal.connectors.slack
	$(NEXGEN) dotnet $(CONTRACT) --output clients/dotnet --namespace Temporalio.Connectors.Slack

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
