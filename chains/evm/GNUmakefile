.PHONY: test
test: ## Run the full Foundry test suite (always uses the `ccip` profile).
	FOUNDRY_PROFILE=ccip forge test

# Creates a gas snapshot
# note `make snapshot` skips fuzz/fork/reverting tests.
.PHONY: snapshot
snapshot: ## Make a snapshot for a specific product.
	FOUNDRY_PROFILE=ccip forge snapshot --nmt "test?(Fuzz|Fork|.*_RevertWhen)_.*"

.PHONY: snapshot-diff
snapshot-diff: ## Make a snapshot for a specific product.
	FOUNDRY_PROFILE=ccip forge snapshot --nmt "test?(Fuzz|Fork|.*_RevertWhen)_.*" --diff

.PHONY: foundry
foundry: ## Install foundry.
	foundryup --install v1.11.0

ccip-precommit: export FOUNDRY_PROFILE=ccip
.PHONY: ccip-precommit
ccip-precommit:
	forge test
	make snapshot
	forge fmt
	pnpm solhint

ccip-lcov: export FOUNDRY_PROFILE=ccip
.PHONY: ccip-lcov
ccip-lcov:
	forge coverage --report lcov
	./scripts/lcov_prune
	./scripts/check_branch_coverage lcov.info.pruned 95
	genhtml -o report lcov.info.pruned --branch-coverage --ignore-errors inconsistent,corrupt

# Generated the gethwrappers
.PHONY: wrappers
wrappers: pnpmdep mockery abigen
	./scripts/compile_all
	go generate ./gobindings

wrappers-release: export metadata=true
.PHONY: wrappers-release
wrappers-release: ## Generate the gethwrappers for release which includes metadata.
	 make wrappers

.PHONY: pnpmdep
pnpmdep: ## Install solidity contract dependencies through pnpm
	 pnpm i

.PHONY: abigen
abigen: ## Build & install abigen.
	./scripts/build_abigen

.PHONY: mockery
mockery: $(mockery) ## Install mockery.
	go install github.com/vektra/mockery/v2@v2.52.3

.PHONY: extract-bytecode-abi
extract-bytecode-abi: ## Extract bytecode and abi from versioned gobindings to bytecode and abi directories
	cd gobindings && go run ./cmd/extract_bytecode/main.go

.PHONY: operations
operations: pnpmdep wrappers
	go run cmd/operations-gen/main.go -config deployment/operations_gen_config.yaml

.PHONY: operations-fast
operations-fast:
	go run cmd/operations-gen/main.go -config deployment/operations_gen_config.yaml
