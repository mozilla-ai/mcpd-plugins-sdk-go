# Proto version to use from mozilla-ai/mcpd-proto repository.
PROTO_VERSION := v0.1.2

# Exported so a recipe can read this value from the environment.
# Make expands a variable into the recipe text before the shell parses it, so a value holding a
# quote would otherwise break out of the shell quoting around it.
export PROTO_VERSION

# Base URL for downloading proto files from GitHub.
PROTO_BASE_URL := https://raw.githubusercontent.com/mozilla-ai/mcpd-proto

# A proto version must be a plain release tag.
# The value reaches the download URL as a path, where any other form can leave the mcpd-proto
# repository and name an unrelated one.
# override keeps a command-line assignment from relaxing the pattern.
# NOTE: The pattern must match the whole value. bash matches a regular expression against the
# string rather than line by line, so a value holding a newline cannot satisfy the pattern on one
# line and carry anything at all on another.
override PROTO_TAG_PATTERN := ^v[0-9]+\.[0-9]+\.[0-9]+$$

# Directories.
TMP_DIR := tmp
PROTO_TMP_DIR := $(TMP_DIR)/plugins
OUT_DIR := pkg/plugins/v1

# Proto files to download.
PROTO_FILES := plugin.proto

.PHONY: all
all: fetch-protos generate

# NOTE: A shell loop reports the status of its last command, so a failed download must leave it.
.PHONY: fetch-protos
fetch-protos: check-proto-version
	@printf 'Fetching proto files from mcpd-proto %s...\n' "$$PROTO_VERSION"
	@mkdir -p $(PROTO_TMP_DIR)
	@for file in $(PROTO_FILES); do \
		printf '  Downloading %s...\n' "$$file"; \
		curl -sSfL "$(PROTO_BASE_URL)/$$PROTO_VERSION/plugins/v1/$$file" \
			-o "$(PROTO_TMP_DIR)/$$file" || exit 1; \
	done
	@printf 'Proto files downloaded successfully.\n'

# NOTE: The rejected value is printed with every non-printable character replaced, so a value
# holding a newline cannot forge a line of output.
.PHONY: check-proto-version
check-proto-version:
	@bash -c '[[ "$$1" =~ $(PROTO_TAG_PATTERN) ]]' check-proto-version "$$PROTO_VERSION"; \
	rc=$$?; \
	if [ "$$rc" -eq 1 ]; then \
		printf 'PROTO_VERSION is not a release tag: %s\n' \
			"$$(printf '%s' "$$PROTO_VERSION" | tr -c '[:print:]' '?')" >&2; \
		exit 1; \
	elif [ "$$rc" -ne 0 ]; then \
		printf 'The release tag check could not run: bash exited with status %s.\n' "$$rc" >&2; \
		exit 1; \
	fi

.PHONY: generate
generate:
	@echo "Generating Go code from proto files..."
	@mkdir -p $(OUT_DIR)
	@protoc \
		--proto_path=$(PROTO_TMP_DIR) \
		--go_out=$(OUT_DIR) \
		--go_opt=paths=source_relative \
		--go-grpc_out=$(OUT_DIR) \
		--go-grpc_opt=paths=source_relative \
		$(PROTO_TMP_DIR)/*.proto
	@echo "Code generation complete."

.PHONY: clean
clean:
	@echo "Cleaning generated files and temporary directories..."
	@rm -rf $(TMP_DIR)
	@find $(OUT_DIR) -name "*.pb.go" -delete 2>/dev/null || true
	@echo "Clean complete."

# This target explains how to correct the pin, so it runs without the release tag check.
.PHONY: update-proto-version
update-proto-version:
	@printf 'Current proto version: %s\n' \
		"$$(printf '%s' "$$PROTO_VERSION" | tr -c '[:print:]' '?')"
	@echo "To update, set PROTO_VERSION in this Makefile and 'Current proto version' in"
	@echo "README.md to the same tag, then run 'make clean all'."
	@echo "Run 'make check-pin' to confirm the two agree."

.PHONY: lint
lint:
	@echo "Running linter..."
	golangci-lint run --fix -v

.PHONY: test
test:
	@echo "Running tests..."
	go test ./...

# The README repeats the proto version for readers, so the two declarations can drift apart.
.PHONY: check-pin
check-pin: check-proto-version
	@echo "Checking the proto version pin..."
	@if [ ! -r README.md ]; then \
		echo "README.md is missing or cannot be read." >&2; \
		exit 1; \
	fi; \
	readme=$$(sed -n 's/^Current proto version: \*\*\(v[0-9][0-9.]*\)\*\*$$/\1/p' README.md); \
	if [ -z "$$readme" ]; then \
		echo "README.md states no proto version in the form 'Current proto version: **vX.Y.Z**'." >&2; \
		exit 1; \
	fi; \
	count=$$(printf '%s\n' "$$readme" | wc -l | tr -d ' '); \
	if [ "$$count" -gt 1 ]; then \
		printf 'README.md states the proto version %s times, so no one declaration is authoritative.\n' "$$count" >&2; \
		exit 1; \
	fi; \
	if [ "$$readme" != "$$PROTO_VERSION" ]; then \
		printf 'Proto version pin disagrees: Makefile says %s, README.md says %s.\n' "$$PROTO_VERSION" "$$readme" >&2; \
		exit 1; \
	fi; \
	printf 'Proto version pin agrees: %s.\n' "$$PROTO_VERSION"

.PHONY: help
help:
	@echo "Available targets:"
	@echo "  all                  - Fetch protos and generate code (default)"
	@echo "  fetch-protos         - Download proto files from mcpd-proto"
	@echo "  generate             - Generate Go code from downloaded protos"
	@echo "  clean                - Remove generated files and temp directories"
	@echo "  lint                 - Run golangci-lint with auto-fix"
	@echo "  test                 - Run tests"
	@echo "  check-pin            - Check the proto version pin agrees in the Makefile and README"
	@echo "  check-proto-version  - Check PROTO_VERSION is a plain release tag"
	@echo "  update-proto-version - Show current proto version"
	@echo "  help                 - Show this help message"
