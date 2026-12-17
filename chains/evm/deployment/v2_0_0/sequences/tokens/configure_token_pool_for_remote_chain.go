package tokens

import (
	"fmt"
	"math/big"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"

	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	evm_contract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/advanced_pool_hooks"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/token_pool"
	v17seq "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/sequences"

	evmutils "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils"
)

// ConfigureTokenPoolForRemoteChainInput is the input for the ConfigureTokenPoolForRemoteChain sequence.
type ConfigureTokenPoolForRemoteChainInput struct {
	// ChainSelector is the chain selector for the chain being configured.
	ChainSelector uint64
	// TokenPoolAddress is the address of the token pool.
	TokenPoolAddress common.Address
	// AdvancedPoolHooks is the address of the AdvancedPoolHooks contract.
	AdvancedPoolHooks common.Address
	// RemoteChainSelector is the selector of the remote chain to configure.
	RemoteChainSelector uint64
	// RemoteChainConfig is the configuration for the remote chain.
	RemoteChainConfig tokens.RemoteChainConfig[[]byte, string]
	// RegistryAddress is the TokenAdminRegistry address; used by ConfigureTokenPoolForRemoteChains for upgrade validation.
	RegistryAddress common.Address
	// TokenAddress is the token address; used with RegistryAddress for supported-chains validation on upgrade.
	TokenAddress common.Address
	// RemoteChainAlreadySupported is true when the pool already has this remote chain in its supported list (avoids an on-chain read).
	RemoteChainAlreadySupported bool
}

func (c ConfigureTokenPoolForRemoteChainInput) Validate(chain evm.Chain) error {
	if c.ChainSelector != chain.Selector {
		return fmt.Errorf("chain selector %d does not match chain %s", c.ChainSelector, chain)
	}
	return evmutils.Wrap(c.RemoteChainConfig.Validate(), "invalid remote chain config")
}

var ConfigureTokenPoolForRemoteChain = cldf_ops.NewSequence(
	"configure-token-pool-for-remote-chain",
	semver.MustParse("2.0.0"),
	"Configures a token pool on an EVM chain for transfers with other chains",
	func(b cldf_ops.Bundle, chain evm.Chain, input ConfigureTokenPoolForRemoteChainInput) (output sequences.OnChainOutput, err error) {
		plan, err := resolveRemoteChainWrites(b, chain, input)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		writes, err := emitRemoteChainWrites(b, chain, input.TokenPoolAddress, []remoteChainWrites{plan})
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		batchOp, err := evm_contract.NewBatchOperationFromWrites(writes)
		if err != nil {
			return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation from writes: %w", err)
		}
		return sequences.OnChainOutput{BatchOps: []mcms_types.BatchOperation{batchOp}}, nil
	},
)

// resolveRateLimitUpdates checks each desired TPRL bucket against on-chain state and returns the
// args that still need writing.
func resolveRateLimitUpdates(
	b cldf_ops.Bundle,
	chain evm.Chain,
	chainSelector uint64,
	tokenPoolAddress common.Address,
	remoteChainSelector uint64,
	desiredRateLimiterConfigs []tokens.TPRLRateLimitBucket,
) ([]token_pool.RateLimitConfigArgs, error) {
	args := []token_pool.RateLimitConfigArgs{}
	for _, desiredRL := range desiredRateLimiterConfigs {
		// Check existing rate limiters
		rateLimiterStateReport, err := cldf_ops.ExecuteOperation(b, token_pool.GetCurrentRateLimiterState, chain, evm_contract.FunctionInput[token_pool.GetCurrentRateLimiterStateArgs]{
			ChainSelector: chainSelector,
			Address:       tokenPoolAddress,
			Args: token_pool.GetCurrentRateLimiterStateArgs{
				RemoteChainSelector: remoteChainSelector,
				FastFinality:        desiredRL.FastFinality,
			},
		}, cldf_ops.WithForceExecute[evm_contract.FunctionInput[token_pool.GetCurrentRateLimiterStateArgs], evm.Chain]())
		if err != nil {
			return nil, fmt.Errorf("failed to get rate limiter state: %w", err)
		}

		// Update whenever on-chain state differs from the resolved desired config, including
		// IsEnabled=false (explicit limiter off). Stopping traffic without disabling the limiter remains
		// represented as IsEnabled=true with rate and capacity zero.
		onchainRL := rateLimiterStateReport.Output
		if !rateLimiterConfigsEqual(onchainRL.InboundRateLimiterState, desiredRL.InboundRateLimiterConfig) ||
			!rateLimiterConfigsEqual(onchainRL.OutboundRateLimiterState, desiredRL.OutboundRateLimiterConfig) {
			args = append(args, token_pool.RateLimitConfigArgs{
				OutboundRateLimiterConfig: token_pool.Config{
					IsEnabled: desiredRL.OutboundRateLimiterConfig.IsEnabled,
					Capacity:  desiredRL.OutboundRateLimiterConfig.Capacity,
					Rate:      desiredRL.OutboundRateLimiterConfig.Rate,
				},
				InboundRateLimiterConfig: token_pool.Config{
					IsEnabled: desiredRL.InboundRateLimiterConfig.IsEnabled,
					Capacity:  desiredRL.InboundRateLimiterConfig.Capacity,
					Rate:      desiredRL.InboundRateLimiterConfig.Rate,
				},
				RemoteChainSelector: remoteChainSelector,
				FastFinality:        desiredRL.FastFinality,
			})
		}
	}

	return args, nil
}

// setRateLimiterConfigWithLaneVisibilityRetry executes SetRateLimitConfig with a short block-scale
// backoff. When the lane is being added in the same sequence (this pool just went through the not-
// supported add-lane path) the `applyChainUpdates` tx that created the lane may not yet be visible
// to the RPC node's estimate view when SetRateLimitConfig is prepared, which produces a misleading
// NonExistentChain revert. Retrying over base-block intervals lets the change propagate before the
// next prepare attempt.
func setRateLimiterConfigWithLaneVisibilityRetry(
	b cldf_ops.Bundle,
	chain evm.Chain,
	tokenPoolAddress common.Address,
	args []token_pool.RateLimitConfigArgs,
) (*evm_contract.WriteOutput, error) {
	type RateLimitArgs = evm_contract.FunctionInput[[]token_pool.RateLimitConfigArgs]

	retryBuffer := 2 * time.Second
	retryPolicy := cldf_ops.RetryPolicy{MaxAttempts: 5}
	retryConfig := cldf_ops.RetryConfig[RateLimitArgs, evm.Chain]{
		Enabled: true,
		Policy:  retryPolicy,
		InputHook: func(attempt uint, err error, in RateLimitArgs, _ evm.Chain) RateLimitArgs {
			wait := time.Duration(attempt+1) * retryBuffer

			b.Logger.Infof(
				"Retrying SetRateLimitConfig for chain %d, attempt %d/%d, waiting %s, err: %v",
				chain.Selector, attempt+1, retryPolicy.MaxAttempts, wait, err,
			)

			// We avoid time.Sleep since it doesn't respect context cancellation. Instead, we either wait
			// for the entire backoff duration or for the context to be cancelled, whichever comes first.
			select {
			case <-b.GetContext().Done():
			case <-time.After(wait):
			}

			return in
		},
	}

	setRateLimitReport, err := cldf_ops.ExecuteOperation(
		b, token_pool.SetRateLimitConfig, chain,
		evm_contract.FunctionInput[[]token_pool.RateLimitConfigArgs]{
			ChainSelector: chain.Selector,
			Address:       tokenPoolAddress,
			Args:          args,
		},
		cldf_ops.WithRetryConfig(retryConfig),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to set rate limiters config: %w", err)
	}

	return &setRateLimitReport.Output, nil
}

// rateLimiterConfigsEqual returns true if the current rate limiter config on-chain matches the desired config.
func rateLimiterConfigsEqual(current token_pool.TokenBucket, desired tokens.RateLimiterConfig) bool {
	return current.IsEnabled == desired.IsEnabled &&
		current.Capacity.Cmp(desired.Capacity) == 0 &&
		current.Rate.Cmp(desired.Rate) == 0
}

func makeTokenTransferFeeConfigUpdates(b cldf_ops.Bundle, chain evm.Chain, input ConfigureTokenPoolForRemoteChainInput, remoteChainSelector uint64) (token_pool.ApplyTokenTransferFeeConfigUpdatesArgs, error) {
	desiredTokenTransferFeeConfig := input.RemoteChainConfig.TokenTransferFeeConfig
	if desiredTokenTransferFeeConfig == nil {
		return token_pool.ApplyTokenTransferFeeConfigUpdatesArgs{}, nil
	}

	// Only read the on-chain fee config when the remote chain is already supported by the pool.
	// For a not-yet-supported remote (e.g. a brand-new lane) pools that resolve their CCVs per
	// destination can revert (CCVNotSetOnResolver) because the resolver and chain-update writes in
	// this same batch have not been executed yet. In that case treat the current config as unset and
	// rely on the defaults.
	var currentConfig tokens.TokenTransferFeeConfig
	if input.RemoteChainAlreadySupported {
		report, err := cldf_ops.ExecuteOperation(
			b, token_pool.GetTokenTransferFeeConfig, chain,
			evm_contract.FunctionInput[token_pool.GetTokenTransferFeeConfigArgs]{
				ChainSelector: input.ChainSelector,
				Address:       input.TokenPoolAddress,
				Args: token_pool.GetTokenTransferFeeConfigArgs{
					Arg0:              common.Address{},            // unused
					DestChainSelector: remoteChainSelector,         // this IS used
					Arg2:              finality.RawWaitForFinality, // unused
					Arg3:              []byte{},                    // unused
				},
			},
			cldf_ops.WithForceExecute[evm_contract.FunctionInput[token_pool.GetTokenTransferFeeConfigArgs], evm.Chain](),
		)
		if err != nil {
			return token_pool.ApplyTokenTransferFeeConfigUpdatesArgs{}, fmt.Errorf("failed to get token transfer fee config: %w", err)
		}
		currentConfig = tokens.TokenTransferFeeConfig{
			DefaultFinalityTransferFeeBps: report.Output.FinalityTransferFeeBps,
			CustomFinalityTransferFeeBps:  report.Output.FastFinalityTransferFeeBps,
			DefaultFinalityFeeUSDCents:    report.Output.FinalityFeeUSDCents,
			CustomFinalityFeeUSDCents:     report.Output.FastFinalityFeeUSDCents,
			DestBytesOverhead:             report.Output.DestBytesOverhead,
			DestGasOverhead:               report.Output.DestGasOverhead,
			IsEnabled:                     report.Output.IsEnabled,
		}
	}

	defaultConfig := tokens.GetDefaultChainAgnosticTokenTransferFeeConfig(
		input.ChainSelector,
		input.RemoteChainSelector,
	)

	// Resolution strategy:
	// (1) If on-chain config is enabled, merge it with the user's provided config (giving precedence to user's config)
	// (2) Fall back to sensible defaults merged with user's provided config (giving precedence to user's config)
	var resolvedConfig tokens.TokenTransferFeeConfig
	if currentConfig.IsEnabled {
		resolvedConfig = desiredTokenTransferFeeConfig.MergeWith(currentConfig)
	} else {
		resolvedConfig = desiredTokenTransferFeeConfig.MergeWith(defaultConfig)
	}

	if !resolvedConfig.IsEnabled && !currentConfig.IsEnabled {
		return token_pool.ApplyTokenTransferFeeConfigUpdatesArgs{}, nil
	}

	if resolvedConfig == currentConfig {
		return token_pool.ApplyTokenTransferFeeConfigUpdatesArgs{}, nil
	}

	if !resolvedConfig.IsEnabled {
		return token_pool.ApplyTokenTransferFeeConfigUpdatesArgs{
			DisableTokenTransferFeeConfigs: []uint64{
				remoteChainSelector,
			},
		}, nil
	} else {
		return token_pool.ApplyTokenTransferFeeConfigUpdatesArgs{
			TokenTransferFeeConfigArgs: []token_pool.TokenTransferFeeConfigArgs{
				{
					DestChainSelector: remoteChainSelector,
					TokenTransferFeeConfig: token_pool.TokenTransferFeeConfig{
						FastFinalityTransferFeeBps: resolvedConfig.CustomFinalityTransferFeeBps,
						FastFinalityFeeUSDCents:    resolvedConfig.CustomFinalityFeeUSDCents,
						FinalityTransferFeeBps:     resolvedConfig.DefaultFinalityTransferFeeBps,
						FinalityFeeUSDCents:        resolvedConfig.DefaultFinalityFeeUSDCents,
						DestBytesOverhead:          resolvedConfig.DestBytesOverhead,
						DestGasOverhead:            resolvedConfig.DestGasOverhead,
						IsEnabled:                  resolvedConfig.IsEnabled,
					},
				},
			},
		}, nil
	}
}

// makeCCVUpdates returns the CCV config update to apply for the remote chain, or (nil, false, nil) if on-chain
// state already matches desired. Uses GetRequiredCCVs(amount=0) for standard CCVs and GetRequiredCCVs(amount>threshold)
// to derive threshold-only CCVs; if an input list is empty, the on-chain value is used for comparison.
func makeCCVUpdates(b cldf_ops.Bundle, chain evm.Chain, chainSelector uint64, advancedPoolHooksAddr common.Address, remoteChainSelector uint64, inboundCCVs, outboundCCVs, inboundCCVsToAddAboveThreshold, outboundCCVsToAddAboveThreshold []string) (arg *advanced_pool_hooks.CCVConfigArg, needUpdate bool, err error) {
	// MessageDirection: Outbound = 0, Inbound = 1 (IPoolV2.MessageDirection)
	const directionInbound uint8 = 1
	const directionOutbound uint8 = 0

	thresholdReport, err := cldf_ops.ExecuteOperation(b, advanced_pool_hooks.GetThresholdAmount, chain, evm_contract.FunctionInput[struct{}]{
		ChainSelector: chainSelector,
		Address:       advancedPoolHooksAddr,
	})
	if err != nil {
		return nil, false, fmt.Errorf("get threshold amount: %w", err)
	}
	threshold := thresholdReport.Output
	amountAboveThreshold := new(big.Int).Add(threshold, big.NewInt(1))

	getRequiredCCVs := func(amount *big.Int, direction uint8) ([]common.Address, error) {
		report, err := cldf_ops.ExecuteOperation(b, advanced_pool_hooks.GetRequiredCCVs, chain, evm_contract.FunctionInput[advanced_pool_hooks.GetRequiredCCVsArgs]{
			ChainSelector: chainSelector,
			Address:       advancedPoolHooksAddr,
			Args: advanced_pool_hooks.GetRequiredCCVsArgs{
				RemoteChainSelector: remoteChainSelector,
				Amount:              amount,
				Direction:           direction,
			},
		})
		if err != nil {
			return nil, err
		}
		return report.Output, nil
	}

	stdInbound, err := getRequiredCCVs(big.NewInt(0), directionInbound)
	if err != nil {
		return nil, false, fmt.Errorf("get required CCVs inbound amount=0: %w", err)
	}
	stdOutbound, err := getRequiredCCVs(big.NewInt(0), directionOutbound)
	if err != nil {
		return nil, false, fmt.Errorf("get required CCVs outbound amount=0: %w", err)
	}
	aboveInbound, err := getRequiredCCVs(amountAboveThreshold, directionInbound)
	if err != nil {
		return nil, false, fmt.Errorf("get required CCVs inbound above threshold: %w", err)
	}
	aboveOutbound, err := getRequiredCCVs(amountAboveThreshold, directionOutbound)
	if err != nil {
		return nil, false, fmt.Errorf("get required CCVs outbound above threshold: %w", err)
	}
	onChainThresholdInbound := v17seq.AddressesNotIn(aboveInbound, stdInbound)
	onChainThresholdOutbound := v17seq.AddressesNotIn(aboveOutbound, stdOutbound)

	parse := func(ss []string) []common.Address {
		out := make([]common.Address, len(ss))
		for i, s := range ss {
			out[i] = common.HexToAddress(s)
		}
		return out
	}
	desiredInbound := parse(inboundCCVs)
	if len(desiredInbound) == 0 {
		desiredInbound = stdInbound
	}
	desiredOutbound := parse(outboundCCVs)
	if len(desiredOutbound) == 0 {
		desiredOutbound = stdOutbound
	}
	desiredThresholdInbound := parse(inboundCCVsToAddAboveThreshold)
	if len(desiredThresholdInbound) == 0 {
		desiredThresholdInbound = onChainThresholdInbound
	}
	desiredThresholdOutbound := parse(outboundCCVsToAddAboveThreshold)
	if len(desiredThresholdOutbound) == 0 {
		desiredThresholdOutbound = onChainThresholdOutbound
	}

	addrEq := func(a, b common.Address) bool { return a == b }
	if v17seq.UnorderedSliceEqual(desiredInbound, stdInbound, addrEq) &&
		v17seq.UnorderedSliceEqual(desiredOutbound, stdOutbound, addrEq) &&
		v17seq.UnorderedSliceEqual(desiredThresholdInbound, onChainThresholdInbound, addrEq) &&
		v17seq.UnorderedSliceEqual(desiredThresholdOutbound, onChainThresholdOutbound, addrEq) {
		return nil, false, nil
	}
	return &advanced_pool_hooks.CCVConfigArg{
		RemoteChainSelector:   remoteChainSelector,
		OutboundCCVs:          desiredOutbound,
		ThresholdOutboundCCVs: desiredThresholdOutbound,
		InboundCCVs:           desiredInbound,
		ThresholdInboundCCVs:  desiredThresholdInbound,
	}, true, nil
}
