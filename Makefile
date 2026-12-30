SHELL := /bin/sh

.PHONY: dev fmt vet test build install clean testacc test-acceptance test-acceptance-customfields test-acceptance-plugins test-acceptance-all test-fast

# Default version used for local install path
VERSION ?= 0.1.0
PROVIDER_NAME := terraform-provider-netbox
MODULE_NAMESPACE := bab3l
MODULE_NAME := netbox

dev: fmt vet test build

fmt:
	go fmt ./...

vet:
	go vet ./...

test:
	go test $$(go list ./... | grep -v acceptance_tests) -v

build:
	go build .

# Install the provider binary into the local Terraform plugin directory
# This supports cross-platform using GOOS/GOARCH from `go env`
install: build
	@GOOS=$$(go env GOOS); \
	GOARCH=$$(go env GOARCH); \
	PLATFORM="$$GOOS_$$GOARCH"; \
	BIN_NAME="$(PROVIDER_NAME)"; \
	OUT_DIR="$$HOME/.terraform.d/plugins/$(MODULE_NAMESPACE)/$(MODULE_NAME)/$(VERSION)/$$PLATFORM"; \
	mkdir -p "$$OUT_DIR"; \
	if [ "$$GOOS" = "windows" ]; then cp "$(PROVIDER_NAME).exe" "$$OUT_DIR/$(PROVIDER_NAME).exe"; else cp "$(PROVIDER_NAME)" "$$OUT_DIR/$(PROVIDER_NAME)"; fi; \
	echo "Installed to $$OUT_DIR"

clean:
	rm -f $(PROVIDER_NAME) $(PROVIDER_NAME).exe

# Acceptance tests require a running NetBox and environment variables:
# - NETBOX_SERVER_URL (e.g. http://localhost:8000)
# - NETBOX_API_TOKEN
testacc:
	@if [ -z "$$NETBOX_SERVER_URL" ]; then \
		echo "NETBOX_SERVER_URL is not set"; \
		echo "Please export NETBOX_SERVER_URL (e.g. http://localhost:8000)"; \
		exit 1; \
	fi
	@if [ -z "$$NETBOX_API_TOKEN" ]; then \
		echo "NETBOX_API_TOKEN is not set"; \
		echo "Please export NETBOX_API_TOKEN"; \
		exit 1; \
	fi
	TF_ACC=1 go test ./... -v -run "TestAcc"

# Run only parallel-safe acceptance tests (fast, no custom field conflicts)
# This is the default for rapid development cycles (30-40 minutes)
# HALF=1 and HALF=2 run about half of the tests each, for CI. Every test is in
# exactly one of them, whatever its name.
ACC_HALF_1 := ^TestAcc[A-I]
ACC_FILTER := $(if $(filter 1,$(HALF)),-run '$(ACC_HALF_1)',$(if $(filter 2,$(HALF)),-skip '$(ACC_HALF_1)'))

test-acceptance:
	@if [ -z "$$NETBOX_SERVER_URL" ]; then \
		echo "NETBOX_SERVER_URL is not set"; \
		echo "Please export NETBOX_SERVER_URL (e.g. http://localhost:8000)"; \
		exit 1; \
	fi
	@if [ -z "$$NETBOX_API_TOKEN" ]; then \
		echo "NETBOX_API_TOKEN is not set"; \
		echo "Please export NETBOX_API_TOKEN"; \
		exit 1; \
	fi
	TF_ACC=1 go test ./internal/resources_acceptance_tests/... ./internal/datasources_acceptance_tests/... -v -timeout 90m $(ACC_FILTER)

# Run only custom field tests (serial execution to prevent conflicts)
# These tests must run serially (60-90 minutes)
test-acceptance-customfields:
	@if [ -z "$$NETBOX_SERVER_URL" ]; then \
		echo "NETBOX_SERVER_URL is not set"; \
		echo "Please export NETBOX_SERVER_URL (e.g. http://localhost:8000)"; \
		exit 1; \
	fi
	@if [ -z "$$NETBOX_API_TOKEN" ]; then \
		echo "NETBOX_API_TOKEN is not set"; \
		echo "Please export NETBOX_API_TOKEN"; \
		exit 1; \
	fi
	TF_ACC=1 go test -tags=customfields ./internal/resources_acceptance_tests_customfields/... ./internal/datasources_acceptance_tests_customfields/... -v -timeout 120m -p 1 -parallel 1

# Run all acceptance tests (parallel + serial, 2-3 hours total)
# Tests for NetBox plugins. They need a NetBox with the plugins: see
# docker-compose.plugins.yml. They run serially, because the plugin Custom Objects
# answers some requests with an error 500 while another test changes a type.
# REQUIRE_NETBOX_PLUGINS makes a missing plugin a failure instead of a skip.
test-acceptance-plugins:
	TF_ACC=1 REQUIRE_NETBOX_PLUGINS=1 go test ./internal/resources_acceptance_tests/ -run '^TestAccCustomObject' -v -timeout 40m -parallel 1

test-acceptance-all: test-acceptance test-acceptance-customfields

# Run only fast unit tests (no acceptance tests)
test-fast:
	go test ./internal/resources_unit_tests/... -v
