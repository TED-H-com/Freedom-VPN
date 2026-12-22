# Release dry run: build, package, write evidence for, sign and verify a node
# release with a TEST ONLY key generated for the run. Nothing is published.
#
# Works standalone (make -f mk/release.mk release-dryrun) and when the root
# Makefile includes mk/*.mk. It needs a clean checkout, so it is not part of
# TEST_TARGETS; the Release dry run workflow runs it.
#
#   release-dryrun   tests/release/dry-run.sh

RELEASE_GO ?= go

.PHONY: release-dryrun

release-dryrun:
	GO=$(RELEASE_GO) bash tests/release/dry-run.sh

.PHONY: release-bundles
release-bundles:
	bash packaging/distribution/build.sh

# Run only on locally built candidates on Linux amd64. Needs 7z and qemu-aarch64.
.PHONY: release-platforms
release-platforms: release-bundles
	python3 -B -m unittest discover -s tests/release -p test_platforms.py
	python3 -IB tests/release/platforms.py "dist/distribution/$$(git rev-parse HEAD)"

.PHONY: release-sign release-verify release-sign-test
release-sign:
	bash packaging/distribution/sign.sh sign
release-verify:
	bash packaging/distribution/sign.sh verify
release-sign-test: release-bundles
	bash tests/release/check-archives.sh
	bash tests/release/distribution-sign.sh

.PHONY: release-checks
release-checks:
	python3 -B -m unittest discover -s tests/release -p 'test_*.py'
	bash tests/release/units.sh

.PHONY: release-e2e
release-e2e: release-bundles
	bash tests/release/live.sh
