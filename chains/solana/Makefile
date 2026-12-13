BIN_DIR = bin
export GOPATH ?= $(shell go env GOPATH)
export GO111MODULE ?= on
export ANCHOR_VERSION ?=v0.29.0
export ANCHOR_IMAGE ?= backpackapp/build:$(ANCHOR_VERSION)
export ANCHOR_BUILD_ARGS ?=
# Allow overriding the output directory for docker builds
TARGET_DIR ?= $(PWD)/contracts/target
# Image that rebuilds the programs for sBPFv3. Keep the tag equal to the solana version in
# contracts/Cargo.toml ([workspace.metadata.cli]) and to contracts/scripts/verify_build.sh.
export SBF_BUILD_IMAGE ?= solanafoundation/solana-verifiable-build:4.3.0
# Agave release used to rebuild the programs for sBPFv3 and to run the Go tests, which need
# a solana-test-validator from Agave 4.2 or later. It is installed next to the 1.17 CLI that
# `anchor build` needs, by scripts/setup-contract-env.sh, and is only put first in PATH for
# the targets that need it. Keep the version equal to the one in that script and in
# .github/workflows/solana.yml.
SOLANA_TEST_VERSION ?= 4.3.2
SOLANA_TEST_BIN ?= $(HOME)/.local/share/solana/install/releases/$(SOLANA_TEST_VERSION)/solana-release/bin

.PHONY: projectserum_version
anchor_version:
	@echo "${ANCHOR_VERSION}"

.PHONY: clippy
clippy:
	cd ./contracts && cargo clippy -- -D warnings

.PHONY: gomods
gomods: ## Install gomods
	go install github.com/jmank88/gomods@v0.1.7

.PHONY: gomodtidy
gomodtidy: gomods
	gomods tidy

.PHONY: format-contracts
format-contracts:
	cd ./contracts && cargo fmt && go fmt ./...

.PHONY: rust-tests
rust-tests:
	cd ./contracts && cargo test

.PHONY: lint-go
lint-go:
	golangci-lint run --max-issues-per-linter 0 --max-same-issues 0 --color=always --timeout 15m

.PHONY: lint-go-fix
lint-go-fix:
	golangci-lint run --max-issues-per-linter 0 --max-same-issues 0 --color=always --timeout 15m --verbose --fix

.PHONY: anchor-go-gen
anchor-go-gen:
	cd ./contracts && find ./target -mindepth 1 -maxdepth 1 ! -name vendor -exec rm -rf {} + && anchor build && cd .. && ./scripts/anchor-go-gen.sh

.PHONY: format
format:
	go fmt ./... && cd ./contracts && cargo fmt

.PHONY: go-tests
go-tests:
	# -timeout: the default 10m is not enough now that tests wait for finalized commitment
	PATH="$(SOLANA_TEST_BIN):$$PATH" go test -v ./... -timeout 90m -json -covermode=atomic -coverpkg=./... -coverprofile=integration_coverage.txt 2>&1 | tee /tmp/gotest.log | gotestloghelper -ci=true -singlepackage=true -hidepassingtests=false -hidepassinglogs=false

.PHONY: ccip-router-contracts-go-tests
ccip-router-contracts-go-tests:
	PATH="$(SOLANA_TEST_BIN):$$PATH" go test -run TestCCIPRouter -v -failfast ./... -json -covermode=atomic -coverpkg=./... -coverprofile=integration_coverage.txt 2>&1 | tee /tmp/gotest.log | gotestloghelper -ci=true -singlepackage=true -hidepassingtests=false -hidepassinglogs=false

.PHONY: test-token-pool-contracts-go-tests
test-token-pool-contracts-go-tests:
	PATH="$(SOLANA_TEST_BIN):$$PATH" go test -run TestBaseTokenPoolHappyPath -run TestTokenPool -v -failfast ./... -json -covermode=atomic -coverpkg=./... -coverprofile=integration_coverage.txt 2>&1 | tee /tmp/gotest.log | gotestloghelper -ci=true -singlepackage=true -hidepassingtests=false -hidepassinglogs=false

.PHONY: build-contracts
build-contracts:
	cd ./contracts && anchor build

# Rebuilds target/deploy for sBPFv3, which `anchor build` cannot target on Anchor 0.29.
# Run it after build-contracts. See contracts/scripts/build_sbfv3.sh for the toolchain.
.PHONY: build-contracts-sbfv3
build-contracts-sbfv3:
	PATH="$(SOLANA_TEST_BIN):$$PATH" ./contracts/scripts/build_sbfv3.sh

# The deployment changesets run this target to build the programs they deploy
# (deployment/v1_6_0/changesets/cs_build_solana.go), so it has to leave sBPFv3 binaries
# in target/deploy: `anchor build` for the IDLs and keypairs, then the sBPFv3 rebuild.
#
# Note on CARGO_REGISTRIES_CRATES_IO_PROTOCOL=sparse
# Sparse index significantly speeds up dependency fetching, supposedly default in 1.70 but anchor build was still using a slow git download
.PHONY: docker-build-contracts
docker-build-contracts:
	docker run --rm \
		-v $(shell pwd)/contracts:/workdir \
		-v ${TARGET_DIR}:/workdir/target \
		-e CARGO_TARGET_DIR=/workdir/target \
		-e CARGO_REGISTRIES_CRATES_IO_PROTOCOL=sparse \
		${ANCHOR_IMAGE} anchor build ${ANCHOR_BUILD_ARGS}
	$(MAKE) docker-build-contracts-sbfv3

# Same as build-contracts-sbfv3, in the image the release build uses. The image only
# exists for amd64.
.PHONY: docker-build-contracts-sbfv3
docker-build-contracts-sbfv3:
	docker run --rm --platform linux/amd64 \
		-v $(shell pwd)/contracts:/workdir \
		-v ${TARGET_DIR}:/workdir/target \
		-w /workdir \
		-e CARGO_TARGET_DIR=/workdir/target \
		-e CARGO_REGISTRIES_CRATES_IO_PROTOCOL=sparse \
		${SBF_BUILD_IMAGE} bash scripts/build_sbfv3.sh

.PHONY: docker-update-contracts
docker-update-contracts:
	docker run --rm \
		-v $(shell pwd)/contracts:/workdir \
		-v ${TARGET_DIR}:/workdir/target \
		-e CARGO_TARGET_DIR=/workdir/target \
		-e CARGO_REGISTRIES_CRATES_IO_PROTOCOL=sparse \
		${ANCHOR_IMAGE} anchor keys sync

.PHONY: solana-checks
# anchor-go-gen builds the programs with anchor (IDLs, sBPFv0); build-contracts-sbfv3 then
# rebuilds them for sBPFv3, so the Go tests run what gets deployed.
solana-checks: clippy anchor-go-gen format gomodtidy lint-go rust-tests build-contracts-sbfv3 go-tests
