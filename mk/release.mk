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
