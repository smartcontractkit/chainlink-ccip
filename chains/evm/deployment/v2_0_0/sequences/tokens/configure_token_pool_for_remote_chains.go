package tokens

import (
	"bytes"
	"fmt"
	"maps"
	"math/big"
	"slices"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"

	chainsel "github.com/smartcontractkit/chain-selectors"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/type_and_version"
	v150adapters "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/adapters"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/token_admin_registry"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/advanced_pool_hooks"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/siloed_lock_release_token_pool"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/token_pool"
	"github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	evm_contract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcms_types "github.com/smartcontractkit/mcms/types"
)

// ConfigureTokenPoolForRemoteChainsInput is the input for the ConfigureTokenPoolForRemoteChains sequence.
type ConfigureTokenPoolForRemoteChainsInput struct {
	ChainSelector     uint64
	TokenPoolAddress  common.Address
	AdvancedPoolHooks common.Address
	RemoteChains      map[uint64]tokens.RemoteChainConfig[[]byte, string]
	RegistryAddress   common.Address
	TokenAddress      common.Address
	// SkipActivePoolSupportedChainsCheck disables the upgrade-safety check that requires remoteChains
	// to cover all chains the currently-registered pool supports. Set this when the pool being configured
	// is not a direct replacement for the registered pool (e.g. CCTP-through-CCV alongside USDCTokenPoolProxy).
	SkipActivePoolSupportedChainsCheck bool
}

// ConfigureTokenPoolForRemoteChains runs the supported-chains check once (when registry/token set) then calls
// ConfigureTokenPoolForRemoteChain for each remote chain.
var ConfigureTokenPoolForRemoteChains = cldf_ops.NewSequence(
	"configure-token-pool-for-remote-chains",
	semver.MustParse("2.0.0"),
	"Configures a token pool for all configured remote chains; validates active pool supported chains when upgrading.",
	func(b cldf_ops.Bundle, chain evm.Chain, input ConfigureTokenPoolForRemoteChainsInput) (output sequences.OnChainOutput, err error) {
		// Active-pool validation: when RegistryAddress and TokenAddress are set, the registry's
		// "active" pool for that token is queried. For USDC/CCTP the registered pool is the
		// USDCTokenPoolProxy (so the router uses the proxy). The proxy does not implement
		// getSupportedChains like a 2.0.0 TokenPool and may revert—so we treat this check as
		// best-effort and skip validation when the call fails.
		//
		// This best-effort check should only fire in the case of pool upgrades NOT pool extensions.
		// If the pool is already migrated and we only want to connect new pools to it then the code
		// should NOT require the operator to list every single remote chain. Instead we should only
		// need to specify the pools we want to add. With that said this best-effort check will only
		// fire if #1 the active pool is non-zero, #2 the active pool is different from the provided
		// pool, and #3 the active pool supports `getSupportedChains`. The operator can override the
		// supported chains check entirely by setting SkipActivePoolSupportedChainsCheck to true.
		if input.RegistryAddress != (common.Address{}) && input.TokenAddress != (common.Address{}) {
			tokenConfigReport, err := cldf_ops.ExecuteOperation(b, token_admin_registry.GetTokenConfig, chain, evm_contract.FunctionInput[common.Address]{
				ChainSelector: input.ChainSelector,
				Address:       input.RegistryAddress,
				Args:          input.TokenAddress,
			}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[common.Address], evm.Chain]())
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to get token config from registry for supported-chains check: %w", err)
			}
			activePool := tokenConfigReport.Output.TokenPool
			if !input.SkipActivePoolSupportedChainsCheck && activePool != (common.Address{}) && activePool != input.TokenPoolAddress {
				supportedChainsReport, err := cldf_ops.ExecuteOperation(b, token_pool.GetSupportedChains, chain, evm_contract.FunctionInput[struct{}]{
					ChainSelector: input.ChainSelector,
					Address:       activePool,
				}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[struct{}], evm.Chain]())
				if err == nil {
					supportedChains := supportedChainsReport.Output
					for _, sel := range supportedChains {
						// Sunset/superseded chains cannot be migrated, so they are excluded
						// from this "must include all" requirement. A deprecation lookup
						// failure is a hard error: silently treating an unclassifiable
						// selector as deprecated would drop it from the requirement and
						// allow a supported lane to be left unconfigured.
						isDeprecated, err := chainsel.IsDeprecated(sel)
						if err != nil {
							return sequences.OnChainOutput{}, fmt.Errorf("failed to check if supported chain selector %d is deprecated: %w", sel, err)
						}
						if isDeprecated {
							continue
						}
						if _, ok := input.RemoteChains[sel]; !ok {
							slices.Sort(supportedChains)
							return sequences.OnChainOutput{}, fmt.Errorf("remoteChains must include all active pool supported chains: pool has %v, remoteChains has %v",
								supportedChains, slices.Sorted(maps.Keys(input.RemoteChains)))
						}
					}
				}
				// If GetSupportedChains failed (e.g. active pool is USDCTokenPoolProxy and reverts), skip validation.
			}
		}
		// A SiloedLockReleaseTokenPool holds no liquidity itself: lockOrBurn/releaseOrMint go through
		// the ERC20LockBox mapped to the remote chain, and a chain with no lockbox reverts with
		// LockBoxNotConfigured on its first transfer rather than at configuration time. Lockboxes are
		// provisioned by DeploySiloedLockReleaseTokenPool from the pool's declared silo groups, so a
		// chain missing here means it was configured without being covered by those groups. Fail with
		// an actionable error instead of leaving a lane that looks wired up but cannot transfer.
		//
		// getAllLockBoxConfigs only exists on the siloed pool, so a failing call means this is some
		// other pool type and the check does not apply.
		lockBoxConfigsReport, err := cldf_ops.ExecuteOperation(b, siloed_lock_release_token_pool.GetAllLockBoxConfigs, chain, evm_contract.FunctionInput[struct{}]{
			ChainSelector: input.ChainSelector,
			Address:       input.TokenPoolAddress,
		}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[struct{}], evm.Chain]())
		if err == nil {
			withLockBox := make(map[uint64]struct{}, len(lockBoxConfigsReport.Output))
			for _, cfg := range lockBoxConfigsReport.Output {
				if cfg.LockBox != (common.Address{}) {
					withLockBox[cfg.RemoteChainSelector] = struct{}{}
				}
			}
			var missing []uint64
			for remoteChainSelector := range input.RemoteChains {
				if _, ok := withLockBox[remoteChainSelector]; !ok {
					missing = append(missing, remoteChainSelector)
				}
			}
			if len(missing) > 0 {
				slices.Sort(missing)
				return sequences.OnChainOutput{}, fmt.Errorf(
					"siloed lock release pool %s on chain %d has no lock box configured for remote chains %v; add them to the pool's lockBoxGroups",
					input.TokenPoolAddress, input.ChainSelector, missing,
				)
			}
		}

		supportedChainsReport, err := cldf_ops.ExecuteOperation(b, token_pool.GetSupportedChains, chain, evm_contract.FunctionInput[struct{}]{
			ChainSelector: input.ChainSelector,
			Address:       input.TokenPoolAddress,
		}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[struct{}], evm.Chain]())
		if err != nil {
			return sequences.OnChainOutput{}, fmt.Errorf("failed to get supported chains from pool: %w", err)
		}
		supportedSet := make(map[uint64]struct{}, len(supportedChainsReport.Output))
		for _, s := range supportedChainsReport.Output {
			supportedSet[s] = struct{}{}
		}

		// Resolve every remote chain, then emit one batch for the pool so all applyChainUpdates and
		// setRateLimitConfig writes are coalesced into a single call each.
		plans := make([]remoteChainWrites, 0, len(input.RemoteChains))
		for remoteChainSelector, remoteChainConfig := range input.RemoteChains {
			_, alreadySupported := supportedSet[remoteChainSelector]
			plan, err := resolveRemoteChainWrites(b, chain, ConfigureTokenPoolForRemoteChainInput{
				ChainSelector:               input.ChainSelector,
				TokenPoolAddress:            input.TokenPoolAddress,
				AdvancedPoolHooks:           input.AdvancedPoolHooks,
				RemoteChainSelector:         remoteChainSelector,
				RemoteChainConfig:           remoteChainConfig,
				RegistryAddress:             input.RegistryAddress,
				TokenAddress:                input.TokenAddress,
				RemoteChainAlreadySupported: alreadySupported,
			})
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to configure token pool for remote chain %d: %w", remoteChainSelector, err)
			}
			plans = append(plans, plan)
		}

		writes, err := emitRemoteChainWrites(b, chain, input.TokenPoolAddress, plans)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		if len(writes) == 0 {
			return sequences.OnChainOutput{}, nil
		}
		batchOp, err := evm_contract.NewBatchOperationFromWrites(writes)
		if err != nil {
			return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation from writes: %w", err)
		}

		return sequences.OnChainOutput{BatchOps: []mcms_types.BatchOperation{batchOp}}, nil
	},
)

// remoteChainWrites is the resolved, not-yet-emitted output for one remote chain. The
// applyChainUpdates and setRateLimitConfig writes are coalesced across remote chains by
// emitRemoteChainWrites; the remaining writes are emitted verbatim.
type remoteChainWrites struct {
	removes       []uint64
	add           *token_pool.ChainUpdate
	rateLimitArgs []token_pool.RateLimitConfigArgs
	feeArgs       *token_pool.ApplyTokenTransferFeeConfigUpdatesArgs
	otherWrites   []evm_contract.WriteOutput
}

// emitRemoteChainWrites coalesces the resolved remote-chain writes: one applyChainUpdates call
// carrying every added/removed chain, one setRateLimitConfig call carrying every rate-limit arg,
// then the remaining writes. Callers pass one plan for a single remote chain, or many to batch a
// whole pool.
func emitRemoteChainWrites(b cldf_ops.Bundle, chain evm.Chain, tokenPoolAddress common.Address, plans []remoteChainWrites) ([]evm_contract.WriteOutput, error) {
	var (
		removes       []uint64
		adds          []token_pool.ChainUpdate
		rateLimitArgs []token_pool.RateLimitConfigArgs
		otherWrites   []evm_contract.WriteOutput
	)
	for _, plan := range plans {
		removes = append(removes, plan.removes...)
		if plan.add != nil {
			adds = append(adds, *plan.add)
		}
		rateLimitArgs = append(rateLimitArgs, plan.rateLimitArgs...)
		otherWrites = append(otherWrites, plan.otherWrites...)
	}

	var writes []evm_contract.WriteOutput
	if len(adds) > 0 || len(removes) > 0 {
		report, err := cldf_ops.ExecuteOperation(b, token_pool.ApplyChainUpdates, chain, evm_contract.FunctionInput[token_pool.ApplyChainUpdatesArgs]{
			ChainSelector: chain.Selector,
			Address:       tokenPoolAddress,
			Args: token_pool.ApplyChainUpdatesArgs{
				RemoteChainSelectorsToRemove: removes,
				ChainsToAdd:                  adds,
			},
		})
		if err != nil {
			return nil, fmt.Errorf("failed to apply chain updates: %w", err)
		}
		writes = append(writes, report.Output)
	}

	if len(rateLimitArgs) > 0 {
		report, err := setRateLimiterConfigWithLaneVisibilityRetry(b, chain, tokenPoolAddress, rateLimitArgs)
		if err != nil {
			return nil, err
		}
		writes = append(writes, *report)
	}

	for _, plan := range plans {
		if plan.feeArgs == nil {
			continue
		}
		report, err := cldf_ops.ExecuteOperation(b, token_pool.ApplyTokenTransferFeeConfigUpdates, chain, evm_contract.FunctionInput[token_pool.ApplyTokenTransferFeeConfigUpdatesArgs]{
			ChainSelector: chain.Selector,
			Address:       tokenPoolAddress,
			Args:          *plan.feeArgs,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to apply token transfer fee config updates: %w", err)
		}
		writes = append(writes, report.Output)
	}

	return append(writes, otherWrites...), nil
}

// resolveRemoteChainWrites resolves the writes required to configure one remote chain.
func resolveRemoteChainWrites(b cldf_ops.Bundle, chain evm.Chain, input ConfigureTokenPoolForRemoteChainInput) (plan remoteChainWrites, err error) {
	if err := input.Validate(chain); err != nil {
		return plan, fmt.Errorf("invalid input: %w", err)
	}

	localDecimalsReport, err := cldf_ops.ExecuteOperation(b, token_pool.GetTokenDecimals, chain, evm_contract.FunctionInput[struct{}]{
		ChainSelector: input.ChainSelector,
		Address:       input.TokenPoolAddress,
	})
	if err != nil {
		return plan, fmt.Errorf("failed to get token decimals: %w", err)
	}

	tvReport, err := cldf_ops.ExecuteOperation(b, type_and_version.GetTypeAndVersion, chain, evm_contract.FunctionInput[struct{}]{
		ChainSelector: chain.Selector,
		Address:       input.TokenPoolAddress,
		Args:          struct{}{},
	})
	if err != nil {
		return plan, fmt.Errorf("failed to get type and version of token pool: %w", err)
	}

	// Fetch rate limit buckets from input config
	outbounds := input.RemoteChainConfig.GetOutboundRateLimitBuckets()
	inbounds := input.RemoteChainConfig.GetInboundRateLimitBuckets()
	defaultOutboundBucket, defaultOutboundExists := outbounds.DefaultBucket()
	defaultInboundBucket, defaultInboundExists := inbounds.DefaultBucket()
	if defaultOutboundExists != defaultInboundExists {
		return plan, fmt.Errorf(
			"default outbound and inbound rate limits must both be specified together in deployment input, provided on MigrationMetadata, or fully omitted from both for remote chain %d",
			input.RemoteChainSelector,
		)
	}

	// Resolve default outbound/inbound TPRL limits using the following precedence rules:
	// (1) if both default buckets are provided in the deployment input → GenerateTPRLConfigs (explicit user input has the highest precedence)
	// (2) else if rate limits are provided via migration metadata → use imported legacy rate limits as-is (top-level changeset will have already handled decimal rebasing)
	// (3) else if rate limits are omitted from input and metadata → use the same limits that are on-chain if the remote is already supported otherwise use disabled limits
	// (4) else error — partial defaults in input or metadata are too ambiguous to safely proceed
	var outboundRateLimiterConfig tokens.RateLimiterConfig
	var inboundRateLimiterConfig tokens.RateLimiterConfig
	imported := input.RemoteChainConfig.MigrationMetadata
	switch {
	case defaultOutboundExists && defaultInboundExists:
		outboundRateLimiterConfig, inboundRateLimiterConfig = tokens.GenerateTPRLConfigs(
			defaultOutboundBucket.RateLimit,
			defaultInboundBucket.RateLimit,
			localDecimalsReport.Output,
			input.RemoteChainConfig.RemoteDecimals,
			chain.Family(),
			tvReport.Output.Version,
			tvReport.Output.Type.String(),
		)

	case imported.LegacyRateLimits != nil:
		outboundRateLimiterConfig = imported.LegacyRateLimits.Outbound
		inboundRateLimiterConfig = imported.LegacyRateLimits.Inbound

		// EMERGENCY EXCEPTION: a v1.5.0 *AndProxy pool forwards every transfer
		// to a previous pool that applies its OWN rate limiter, so the
		// effective limit is the tighter of the two. The legacy reader only saw
		// the proxy pool. Remove this once legacy pools are migrated.
		if imported.LegacyPoolVersion != nil &&
			imported.LegacyPoolVersion.Equal(utils.Version_1_5_0) &&
			(imported.LegacyPoolType == utils.BurnMintTokenPoolAndProxy.String() ||
				imported.LegacyPoolType == utils.LockReleaseTokenPoolAndProxy.String()) {
			if len(imported.LegacyPoolAddress) == 0 {
				return plan, fmt.Errorf(
					"v1.5.0 *AndProxy pool detected for lane %d but LegacyPoolAddress is empty",
					input.RemoteChainSelector,
				)
			}
			effective, err := v150adapters.EffectiveMigrationRateLimits(
				b,
				chain,
				common.BytesToAddress(imported.LegacyPoolAddress),
				input.RemoteChainSelector,
				outboundRateLimiterConfig,
				inboundRateLimiterConfig,
				input.RemoteChainConfig.RemoteDecimals,
				localDecimalsReport.Output,
			)
			if err != nil {
				return plan, fmt.Errorf(
					"failed to resolve effective rate limits for v1.5.0 *AndProxy pool: %w", err,
				)
			}
			outboundRateLimiterConfig = effective.Outbound
			inboundRateLimiterConfig = effective.Inbound
		}

	case (!defaultOutboundExists && !defaultInboundExists) && imported.LegacyRateLimits == nil:
		if input.RemoteChainAlreadySupported {
			// Idempotent behavior: if we're re-calling this sequence and no rate limits are
			// specified, then we re-use whatever is currently onchain to avoid accidentally
			// overwriting existing onchain config
			rlStateReport, err := cldf_ops.ExecuteOperation(b, token_pool.GetCurrentRateLimiterState, chain, evm_contract.FunctionInput[token_pool.GetCurrentRateLimiterStateArgs]{
				ChainSelector: input.ChainSelector,
				Address:       input.TokenPoolAddress,
				Args: token_pool.GetCurrentRateLimiterStateArgs{
					RemoteChainSelector: input.RemoteChainSelector,
					FastFinality:        false,
				},
			}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[token_pool.GetCurrentRateLimiterStateArgs], evm.Chain]())
			if err != nil {
				return plan, fmt.Errorf("failed to get default rate limiter state for remote chain %d: %w", input.RemoteChainSelector, err)
			}
			outboundRateLimiterConfig = tokens.RateLimiterConfig{
				IsEnabled: rlStateReport.Output.OutboundRateLimiterState.IsEnabled,
				Capacity:  rlStateReport.Output.OutboundRateLimiterState.Capacity,
				Rate:      rlStateReport.Output.OutboundRateLimiterState.Rate,
			}
			inboundRateLimiterConfig = tokens.RateLimiterConfig{
				IsEnabled: rlStateReport.Output.InboundRateLimiterState.IsEnabled,
				Capacity:  rlStateReport.Output.InboundRateLimiterState.Capacity,
				Rate:      rlStateReport.Output.InboundRateLimiterState.Rate,
			}
		} else {
			// If none of the above sources provided default rate limits, we will fall back to
			// a disabled rate limiter by default (idempotent if chain is not yet supported).
			outboundRateLimiterConfig = tokens.RateLimiterConfig{IsEnabled: false, Capacity: big.NewInt(0), Rate: big.NewInt(0)}
			inboundRateLimiterConfig = tokens.RateLimiterConfig{IsEnabled: false, Capacity: big.NewInt(0), Rate: big.NewInt(0)}
		}

	default:
		return plan, fmt.Errorf(
			"default outbound and inbound rate limits must both be specified together in deployment input, provided on MigrationMetadata, or fully omitted from both for remote chain %d",
			input.RemoteChainSelector,
		)
	}

	// Default rate limit bucket should be fully resolved at this point
	rlInputs := []tokens.TPRLRateLimitBucket{
		{
			OutboundRateLimiterConfig: outboundRateLimiterConfig,
			InboundRateLimiterConfig:  inboundRateLimiterConfig,
			FastFinality:              false,
		},
	}

	// Handle fast finality rate limits
	ffOutboundBucket, ffOutboundExists := outbounds.FastFinalityBucket()
	ffInboundBucket, ffInboundExists := inbounds.FastFinalityBucket()
	if ffOutboundExists != ffInboundExists {
		return plan, fmt.Errorf(
			"fast-finality rate limits for remote chain %d require both OutboundRateLimits and InboundRateLimits to include a bucket with fastFinality=true, or neither",
			input.RemoteChainSelector,
		)
	}
	if ffOutboundExists && ffInboundExists {
		customOutboundRateLimiterConfig, customInboundRateLimiterConfig := tokens.GenerateTPRLConfigs(
			ffOutboundBucket.RateLimit,
			ffInboundBucket.RateLimit,
			localDecimalsReport.Output,
			input.RemoteChainConfig.RemoteDecimals,
			chain.Family(),
			tvReport.Output.Version,
			tvReport.Output.Type.String(),
		)
		rlInputs = append(rlInputs, tokens.TPRLRateLimitBucket{
			OutboundRateLimiterConfig: customOutboundRateLimiterConfig,
			InboundRateLimiterConfig:  customInboundRateLimiterConfig,
			FastFinality:              true,
		})
	}

	// Set CCVs for the remote chain (idempotent: only apply when on-chain differs from desired)
	if input.AdvancedPoolHooks != (common.Address{}) {
		ccvArg, needCCVUpdate, err := makeCCVUpdates(
			b, chain, input.ChainSelector, input.AdvancedPoolHooks, input.RemoteChainSelector,
			input.RemoteChainConfig.InboundCCVs,
			input.RemoteChainConfig.OutboundCCVs,
			input.RemoteChainConfig.InboundCCVsToAddAboveThreshold,
			input.RemoteChainConfig.OutboundCCVsToAddAboveThreshold,
		)
		if err != nil {
			return plan, fmt.Errorf("make CCV updates: %w", err)
		}
		if needCCVUpdate && ccvArg != nil {
			setCCVsReport, err := cldf_ops.ExecuteOperation(b, advanced_pool_hooks.ApplyCCVConfigUpdates, chain, evm_contract.FunctionInput[[]advanced_pool_hooks.CCVConfigArg]{
				ChainSelector: input.ChainSelector,
				Address:       input.AdvancedPoolHooks,
				Args:          []advanced_pool_hooks.CCVConfigArg{*ccvArg},
			})
			if err != nil {
				return plan, fmt.Errorf("failed to set CCVs: %w", err)
			}
			plan.otherWrites = append(plan.otherWrites, setCCVsReport.Output)
		}
	}

	// If the chain is already supported
	// 1. Check remote token, remove and re-add remote config if requested remote token is different
	// 2. Check existing rate limiters and update if necessary
	// 3. Check existing remote pools and add requested remote pool if it does not exist
	removes := make([]uint64, 0, 1) // Cap == 1 because we may need to remove the chain if the remote token is different
	if input.RemoteChainAlreadySupported {
		// Check existing remote token
		getRemoteTokenReport, err := cldf_ops.ExecuteOperation(b, token_pool.GetRemoteToken, chain, evm_contract.FunctionInput[uint64]{
			ChainSelector: input.ChainSelector,
			Address:       input.TokenPoolAddress,
			Args:          input.RemoteChainSelector,
		}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[uint64], evm.Chain]())
		if err != nil {
			return plan, fmt.Errorf("failed to get remote token: %w", err)
		}
		if !bytes.Equal(getRemoteTokenReport.Output, input.RemoteChainConfig.RemoteToken) {
			removes = append(removes, input.RemoteChainSelector)
		}

		// Only proceed further if we do NOT need to remove and re-add the chain
		if len(removes) == 0 {
			// Resolve TPRL buckets in rlInputs (default always; fast-finality only when paired FF floats exist on RemoteChainConfig).
			plan.rateLimitArgs, err = resolveRateLimitUpdates(
				b,
				chain,
				input.ChainSelector,
				input.TokenPoolAddress,
				input.RemoteChainSelector,
				rlInputs,
			)
			if err != nil {
				return plan, fmt.Errorf("failed to resolve rate limit updates: %w", err)
			}

			// Check existing remote pools and add any missing (active pool's remote pools first for upgrade, then requested pool)
			getRemotePoolsReport, err := cldf_ops.ExecuteOperation(b, token_pool.GetRemotePools, chain, evm_contract.FunctionInput[uint64]{
				ChainSelector: input.ChainSelector,
				Address:       input.TokenPoolAddress,
				Args:          input.RemoteChainSelector,
			}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[uint64], evm.Chain]())
			if err != nil {
				return plan, fmt.Errorf("failed to get remote pools: %w", err)
			}
			existingPools := getRemotePoolsReport.Output
			containsPool := func(pool []byte) bool {
				return slices.ContainsFunc(existingPools, func(addr []byte) bool { return bytes.Equal(addr, pool) })
			}
			// Add active pool's remote pools first to protect inflight messages during cutover.
			for _, activePoolAddr := range imported.LegacyRemotePools {
				// Skip empty entries: LeftPadBytes(nil, 32) would otherwise register a 32-zero-byte remote pool.
				if len(activePoolAddr) == 0 {
					continue
				}
				padded := common.LeftPadBytes(activePoolAddr, 32)
				if !containsPool(padded) {
					addReport, err := cldf_ops.ExecuteOperation(b, token_pool.AddRemotePool, chain, evm_contract.FunctionInput[token_pool.AddRemotePoolArgs]{
						ChainSelector: input.ChainSelector,
						Address:       input.TokenPoolAddress,
						Args: token_pool.AddRemotePoolArgs{
							RemoteChainSelector: input.RemoteChainSelector,
							RemotePoolAddress:   padded,
						},
					})
					if err != nil {
						return plan, fmt.Errorf("failed to add active pool remote pool: %w", err)
					}
					plan.otherWrites = append(plan.otherWrites, addReport.Output)
					existingPools = append(existingPools, padded)
				}
			}
			// Skip an empty requested pool: LeftPadBytes(nil, 32) would otherwise register a 32-zero-byte remote pool.
			if len(input.RemoteChainConfig.RemotePool) > 0 && !containsPool(common.LeftPadBytes(input.RemoteChainConfig.RemotePool, 32)) {
				addRemotePoolsReport, err := cldf_ops.ExecuteOperation(b, token_pool.AddRemotePool, chain, evm_contract.FunctionInput[token_pool.AddRemotePoolArgs]{
					ChainSelector: input.ChainSelector,
					Address:       input.TokenPoolAddress,
					Args: token_pool.AddRemotePoolArgs{
						RemoteChainSelector: input.RemoteChainSelector,
						RemotePoolAddress:   common.LeftPadBytes(input.RemoteChainConfig.RemotePool, 32),
					},
				})
				if err != nil {
					return plan, fmt.Errorf("failed to add remote pool: %w", err)
				}
				plan.otherWrites = append(plan.otherWrites, addRemotePoolsReport.Output)
			}

			// Resolve the token transfer fee configuration (chain is already supported); the write is
			// emitted by emitRemoteChainWrites after the lane exists.
			ttfcArgs, err := makeTokenTransferFeeConfigUpdates(b, chain, input, input.RemoteChainSelector)
			if err != nil {
				return plan, fmt.Errorf("failed to make token transfer fee config updates: %w", err)
			}
			if len(ttfcArgs.DisableTokenTransferFeeConfigs) > 0 || len(ttfcArgs.TokenTransferFeeConfigArgs) > 0 {
				plan.feeArgs = &ttfcArgs
			}

			// Return early as no further action is required
			return plan, nil
		}
	}

	// If the chain is not supported, apply the config for the remote chain
	// Build remote pool list: active pool's remote pools first (for upgrade cutover), then the requested pool.
	// Dedupe by normalized 32-byte value: the legacy pool may store the same remote pool as both a raw
	// (20-byte) and a left-padded (32-byte) entry, which LeftPadBytes normalizes to the same value.
	// Without dedupe the on-chain ApplyChainUpdates add reverts with PoolAlreadyAdded.
	remotePoolAddresses := make([][]byte, 0, len(imported.LegacyRemotePools)+1)
	seenPools := make(map[string]struct{}, len(imported.LegacyRemotePools)+1)
	for _, raw := range slices.Concat(imported.LegacyRemotePools, [][]byte{input.RemoteChainConfig.RemotePool}) {
		// Skip empty entries: LeftPadBytes(nil, 32) would otherwise register a 32-zero-byte remote pool.
		if len(raw) > 0 {
			paddedAddr := common.LeftPadBytes(raw, 32)
			stringAddr := string(paddedAddr)
			if _, ok := seenPools[stringAddr]; ok {
				continue
			}
			remotePoolAddresses = append(remotePoolAddresses, paddedAddr)
			seenPools[stringAddr] = struct{}{}
		}
	}

	plan.removes = removes
	plan.add = &token_pool.ChainUpdate{
		RemoteChainSelector: input.RemoteChainSelector,
		RemotePoolAddresses: remotePoolAddresses,
		RemoteTokenAddress:  common.LeftPadBytes(input.RemoteChainConfig.RemoteToken, 32),
		OutboundRateLimiterConfig: token_pool.Config{
			IsEnabled: outboundRateLimiterConfig.IsEnabled,
			Capacity:  outboundRateLimiterConfig.Capacity,
			Rate:      outboundRateLimiterConfig.Rate,
		},
		InboundRateLimiterConfig: token_pool.Config{
			IsEnabled: inboundRateLimiterConfig.IsEnabled,
			Capacity:  inboundRateLimiterConfig.Capacity,
			Rate:      inboundRateLimiterConfig.Rate,
		},
	}

	// applyChainUpdates above already wrote the default (fastFinality=false) bucket, so only
	// fast-finality buckets still need a separate SetRateLimitConfig call. Resolving the default
	// bucket here would compare against the pre-batch on-chain state and emit a redundant call.
	ffRateLimits := slices.DeleteFunc(slices.Clone(rlInputs), func(rl tokens.TPRLRateLimitBucket) bool {
		return !rl.FastFinality
	})
	if len(ffRateLimits) > 0 {
		plan.rateLimitArgs, err = resolveRateLimitUpdates(
			b,
			chain,
			input.ChainSelector,
			input.TokenPoolAddress,
			input.RemoteChainSelector,
			ffRateLimits,
		)
		if err != nil {
			return plan, fmt.Errorf("failed to resolve rate limit updates: %w", err)
		}
	}

	// Resolve the token transfer fee config; the write is emitted after the lane exists.
	ttfcArgs, err := makeTokenTransferFeeConfigUpdates(b, chain, input, input.RemoteChainSelector)
	if err != nil {
		return plan, fmt.Errorf("failed to make token transfer fee config updates: %w", err)
	}
	if len(ttfcArgs.DisableTokenTransferFeeConfigs) > 0 || len(ttfcArgs.TokenTransferFeeConfigArgs) > 0 {
		plan.feeArgs = &ttfcArgs
	}

	return plan, nil
}
