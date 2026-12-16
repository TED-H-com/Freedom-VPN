export GOTOOLCHAIN := local
export CGO_ENABLED := 0

# The shared host may mount /tmp as tmpfs. Each command gets private disk scratch.
go-with-disk-tmp = set -eu; mkdir -p .agent/tmp; task_tmp=$$(mktemp -d "$$(pwd)/.agent/tmp/go.XXXXXX"); trap 'rm -rf "$$task_tmp"' EXIT; export TMPDIR="$$task_tmp" GOTMPDIR="$$task_tmp";

BUILD_TARGETS += go-build
TEST_TARGETS += go-test
LINT_TARGETS += go-lint
VERIFY_TARGETS += go-verify

.PHONY: go-build go-test go-test-race go-fuzz-smoke go-test-integration go-lint go-verify go-tidy-check

go-build:
	@$(go-with-disk-tmp) for arch in amd64 arm64; do \
		packages="$$(GOOS=linux GOARCH=$$arch go list -f '{{if eq .Name "main"}}{{.ImportPath}}{{end}}' ./...)"; \
		mkdir -p bin/linux_$$arch; \
		for package in $$packages; do \
			name=$${package##*/}; \
			echo "building $$package for linux/$$arch"; \
			GOOS=linux GOARCH=$$arch go build -trimpath -o bin/linux_$$arch/$$name $$package; \
		done; \
	done

go-test:
	@$(go-with-disk-tmp) go test ./...

# The race detector needs cgo, so this recipe turns it on for its own command.
# Every other target keeps the static CGO_ENABLED=0 build. Instrumented tests
# run about five times slower, so each test binary gets 30 minutes instead of
# the default 10.
go-test-race:
	@$(go-with-disk-tmp) CGO_ENABLED=1 go test -race -timeout 30m ./...

# Packages that parse input from the network: resolver answers, signed
# envelopes, billing webhooks, forwarded client addresses and node CSRs. The
# smoke run gives every fuzz target in them FUZZ_TIME on inputs mutated from its
# seeds and its testdata/fuzz corpus; go test fuzzes one target at a time.
# pkg/decstr and pkg/canonjson are fuzzed by the contracts workflow.
GO_FUZZ_PACKAGES = ./internal/billing ./internal/dnspolicy ./internal/httpapi ./internal/pki ./pkg/envelope
FUZZ_TIME = 10s

go-fuzz-smoke:
	@$(go-with-disk-tmp) for package in $(GO_FUZZ_PACKAGES); do \
		names=$$(go test -list '^Fuzz' $$package); found=0; \
		for name in $$names; do \
			case $$name in Fuzz*) ;; *) continue ;; esac; \
			found=1; echo "fuzzing $$name in $$package for $(FUZZ_TIME)"; \
			go test -run='^$$' -fuzz="^$$name\$$" -fuzztime=$(FUZZ_TIME) $$package; \
		done; \
		test "$$found" = 1 || { echo "no fuzz target in $$package"; exit 1; }; \
	done

go-test-integration:
	@$(go-with-disk-tmp) go test -tags integration ./...

go-lint:
	@test -z "$$(gofmt -l $$(git ls-files --cached --others --exclude-standard '*.go'))" || { echo 'gofmt required'; exit 1; }
	@$(go-with-disk-tmp) go vet ./...
	@$(go-with-disk-tmp) go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

go-tidy-check:
	@$(go-with-disk-tmp) go mod tidy -diff

go-verify: go-lint go-test go-build go-tidy-check
