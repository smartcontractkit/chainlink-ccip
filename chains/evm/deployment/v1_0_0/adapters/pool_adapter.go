package adapters

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"

	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/tokens/tokenimpl"
	datastore_utils_evm "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/erc20"
	tarseq "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/sequences"
	deployapi "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	cciputils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	evm_contract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

var (
	_ tokensapi.RateLimitReaderAdapter    = &EVMPoolAdapter{}
	_ tokensapi.TokenRefResolver          = &EVMPoolAdapter{}
	_ tokensapi.TokenAdapter              = &EVMPoolAdapter{}
	_ tokensapi.RemotePoolRemover         = &EVMPoolAdapter{}
	_ tokensapi.RemoteChainConfigRemover  = &EVMPoolAdapter{}
	_ tokensapi.TokenPoolOwnershipChecker = &EVMPoolAdapter{}
)

// PoolOps abstracts the version-specific token pool contract calls.
// Each EVM pool version (v1.5.1, v1.6.1, v2.0.0) provides an implementation
// that wires into its own bindings/operations.
type PoolOps interface {
	GetToken(b cldf_ops.Bundle, chain evm.Chain, poolAddr common.Address) (common.Address, error)
	GetTokenDecimals(b cldf_ops.Bundle, chain evm.Chain, poolAddr common.Address) (uint8, error)
	GetPoolAdmins(ctx context.Context, chain *evm.Chain, poolAddr common.Address) (owner, rlAdmin common.Address, err error)
	SetRateLimiterConfig(b cldf_ops.Bundle, chain evm.Chain, poolAddr common.Address, input tokensapi.TPRLRemotes) ([]evm_contract.WriteOutput, error)
	// SetDynamicPoolConfigs updates the router and the admin roles on the pool. A nil
	// pointer means "leave this value unchanged". Implementations own version-specific
	// semantics: pre-2.0 pools reject a non-nil feeAdmin (no such concept on the
	// contract) and set the router via setRouter, while v2.0+ sets router and both
	// admins in a single SetDynamicConfig write. Returns no writes when on-chain state
	// already matches.
	SetDynamicPoolConfigs(b cldf_ops.Bundle, chain evm.Chain, poolAddr common.Address, router, rlAdmin, feeAdmin *common.Address) ([]evm_contract.WriteOutput, error)
	GetCurrentRateLimits(b cldf_ops.Bundle, chain evm.Chain, poolAddr common.Address, remoteSelector uint64, fastFinality bool) (tokensapi.OnchainRateLimits, error)
	// RemoveRemotePools removes the given remote pool entries from the pool. Implementations
	// read the current on-chain remote pools for each remote chain, match them with
	// MatchingRemotePools, and remove each match by its stored bytes. A requested remote pool that
	// is not configured is skipped (with a warning) rather than emitting a no-op transaction, so
	// re-runs are idempotent.
	RemoveRemotePools(b cldf_ops.Bundle, chain evm.Chain, poolAddr common.Address, remotes []tokensapi.RemotePoolToRemove) ([]evm_contract.WriteOutput, error)
	// RemoveRemoteChainConfigs removes the whole remote chain config (remote pools, remote token
	// and rate limits) for each given selector via applyChainUpdates. The caller gates the
	// selectors on the pool's live supported chains, so implementations emit the removal directly.
	RemoveRemoteChainConfigs(b cldf_ops.Bundle, chain evm.Chain, poolAddr common.Address, remoteChainSelectors []uint64) ([]evm_contract.WriteOutput, error)
	// SupportsRemoteChainConfigRemoval reports whether RemoveRemoteChainConfigs is implemented for
	// this version, so the changeset can reject an unsupported version before any write.
	SupportsRemoteChainConfigRemoval() bool
	Version() *semver.Version
}

// EVMPoolAdapter provides the shared pool-specific TokenAdapter methods
// for EVM pool versions that follow the same datastore + TAR + BnM pattern
// (currently v1.5.1, v1.6.1, and v2.0.0). Version-specific contract calls are
// delegated to the Ops field.
//
// Per-version adapters embed this struct and override the sequences whose
// behavior genuinely differs by version (e.g. v2.0.0 overrides
// ConfigureTokenForTransfersSequence).
type EVMPoolAdapter struct {
	EVMTokenBase
	Ops PoolOps
	// DeployTokenPoolSeq is injected at construction time to avoid an import
	// cycle between v1_0_0/adapters and v1_6_0/sequences.
	DeployTokenPoolSeq *cldf_ops.Sequence[tokensapi.DeployTokenPoolInput, sequences.OnChainOutput, cldf_chain.BlockChains]
}

func (a *EVMPoolAdapter) DeriveTokenAddress(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef) (string, error) {
	chain, ok := e.BlockChains.EVMChains()[chainSelector]
	if !ok {
		return "", fmt.Errorf("chain with selector %d not defined", chainSelector)
	}

	// If the ref already has the pool address, then skip the datastore lookup altogether
	// and use it to get the token. If the pool address is NOT in the ref, then fall back
	// to resolving it from the datastore first.
	tokenPoolAddr, err := a.EVMTokenBase.ParseNonZeroAddressRef(e.DataStore, poolRef, chainSelector)
	if err != nil {
		return "", fmt.Errorf("failed to parse token pool address from ref (%s): %w", datastore_utils.SprintRef(poolRef), err)
	}
	tokenAddr, err := a.Ops.GetToken(e.OperationsBundle, chain, tokenPoolAddr)
	if err != nil {
		return "", fmt.Errorf("failed to get token address from token pool ref (%s): %w", datastore_utils.SprintRef(poolRef), err)
	}

	return tokenAddr.Hex(), nil
}

func (a *EVMPoolAdapter) DeriveTokenDecimals(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef, token []byte) (uint8, error) {
	chain, ok := e.BlockChains.EVMChains()[chainSelector]
	if !ok {
		return 0, fmt.Errorf("chain with selector %d not defined", chainSelector)
	}

	// Optimization: most tokens are ERC20s, so try to get the decimals directly from
	// the token contract first instead of going through the datastore and token pool
	// contract.
	report, err := cldf_ops.ExecuteOperation(
		e.OperationsBundle, erc20.GetDecimals, chain,
		evm_contract.FunctionInput[struct{}]{
			ChainSelector: chainSelector,
			Address:       common.BytesToAddress(token),
		},
	)
	if err == nil {
		return report.Output, nil
	} else {
		e.Logger.Warnf(
			"failed to get token decimals directly from token contract at address %s - trying token pool at %s: %v",
			common.BytesToAddress(token).Hex(), datastore_utils.SprintRef(poolRef), err,
		)
	}

	// If we can't source the decimals directly from the token then check if the pool
	// address is directly available in the ref. If so, we can skip the datastore and
	// go straight to the pool contract for the decimals. If the ref doesn't have the
	// pool address, then we need to hit the datastore for the full pool ref then get
	// the token decimals from the pool contract.
	poolAddr, err := a.EVMTokenBase.ParseNonZeroAddressRef(e.DataStore, poolRef, chainSelector)
	if err != nil {
		return 0, fmt.Errorf("failed to find token pool address for ref (%s): %w", datastore_utils.SprintRef(poolRef), err)
	} else {
		return a.Ops.GetTokenDecimals(e.OperationsBundle, chain, poolAddr)
	}
}

// GetOnchainRateLimits reads the on-chain outbound and inbound rate limiter state on the token
// pool referenced by poolRef on chainSelector, for the given remote selector.
func (a *EVMPoolAdapter) GetOnchainRateLimits(b cldf_ops.Bundle, chains cldf_chain.BlockChains, ds datastore.DataStore, chainSelector uint64, poolRef datastore.AddressRef, _ datastore.AddressRef, remoteSelector uint64, fastFinality bool) (tokensapi.OnchainRateLimits, error) {
	chain, ok := chains.EVMChains()[chainSelector]
	if !ok {
		return tokensapi.OnchainRateLimits{}, fmt.Errorf("chain with selector %d not defined", chainSelector)
	}
	poolAddr, err := a.EVMTokenBase.ParseNonZeroAddressRef(ds, poolRef, chainSelector)
	if err != nil {
		return tokensapi.OnchainRateLimits{}, fmt.Errorf("failed to find token pool address for ref (%s): %w", datastore_utils.SprintRef(poolRef), err)
	}
	return a.Ops.GetCurrentRateLimits(b, chain, poolAddr, remoteSelector, fastFinality)
}

// IsPoolExternallyOwned reports whether the pool's owner is neither the CLL MCMS timelock nor
// the chain deployer. An error reading the timelock or the pool owner is returned as-is; callers
// must treat it as fatal rather than as a reason to skip.
func (a *EVMPoolAdapter) IsPoolExternallyOwned(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef, _ datastore.AddressRef) (bool, error) {
	chain, ok := e.BlockChains.EVMChains()[chainSelector]
	if !ok {
		return false, fmt.Errorf("chain with selector %d not defined", chainSelector)
	}
	poolAddr, err := a.EVMTokenBase.ParseNonZeroAddressRef(e.DataStore, poolRef, chainSelector)
	if err != nil {
		return false, fmt.Errorf("failed to find token pool address for ref (%s): %w", datastore_utils.SprintRef(poolRef), err)
	}
	timelockFltr := datastore.AddressRef{Type: datastore.ContractType(cciputils.RBACTimelock), ChainSelector: chainSelector, Qualifier: cciputils.CLLQualifier}
	timelockAddr, err := datastore_utils.FindAndFormatRef(e.DataStore, timelockFltr, chainSelector, datastore_utils_evm.ToNonZeroEVMAddress)
	if err != nil {
		return false, fmt.Errorf("failed to find timelock address for chain %d: %w", chainSelector, err)
	}
	poolOwner, _, err := a.Ops.GetPoolAdmins(e.GetContext(), &chain, poolAddr)
	if err != nil {
		return false, fmt.Errorf("failed to get owner of token pool %s on chain %d: %w", poolAddr.Hex(), chainSelector, err)
	}
	return poolOwner != timelockAddr && poolOwner != chain.DeployerKey.From, nil
}

func (a *EVMPoolAdapter) SetTokenPoolRateLimits() *cldf_ops.Sequence[tokensapi.TPRLRemotes, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"evm-pool-adapter:set-token-pool-rate-limits",
		a.Ops.Version(),
		"Set rate limits for a token pool on an EVM chain",
		func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.TPRLRemotes) (sequences.OnChainOutput, error) {
			var result sequences.OnChainOutput
			chain, ok := chains.EVMChains()[input.ChainSelector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.ChainSelector)
			}
			tokenPoolAddr, err := a.EVMTokenBase.ParseNonZeroAddressRef(input.ExistingDataStore, input.TokenPoolRef, input.ChainSelector)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to find token pool address for ref (%s): %w", datastore_utils.SprintRef(input.TokenPoolRef), err)
			}

			if input.SkipIfMissingPermissions {
				timelockFltr := datastore.AddressRef{Type: datastore.ContractType(cciputils.RBACTimelock), ChainSelector: chain.Selector, Qualifier: cciputils.CLLQualifier}
				timelockAddr, err := datastore_utils.FindAndFormatRef(input.ExistingDataStore, timelockFltr, chain.Selector, datastore_utils_evm.ToNonZeroEVMAddress)
				if err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to find timelock address for chain %d: %w", chain.Selector, err)
				}
				poolOwner, rlAdmin, err := a.Ops.GetPoolAdmins(b.GetContext(), &chain, tokenPoolAddr)
				if err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to get token pool admins for token pool ref (%+v) on chain %d: %w", input.TokenPoolRef, chain.Selector, err)
				}
				isRateLimitAdmin := rlAdmin == timelockAddr || rlAdmin == chain.DeployerKey.From
				isPoolOwner := poolOwner == timelockAddr || poolOwner == chain.DeployerKey.From
				if !isRateLimitAdmin && !isPoolOwner {
					b.Logger.Warnf(
						"Timelock address %q and deployer address %q are not the owner or rate limit admin for token pool at address %q on chain selector %d. Skipping rate limiter config for this chain.",
						timelockAddr.Hex(), chain.DeployerKey.From.Hex(), tokenPoolAddr.Hex(), chain.Selector,
					)
					return sequences.OnChainOutput{}, nil
				}
			}

			output, err := a.Ops.SetRateLimiterConfig(b, chain, tokenPoolAddr, input)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to set rate limiter config: %w", err)
			}
			if len(output) == 0 {
				return sequences.OnChainOutput{}, nil
			}

			batchOp, err := evm_contract.NewBatchOperationFromWrites(output)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation: %w", err)
			}
			result.BatchOps = append(result.BatchOps, batchOp)
			return result, nil
		},
	)
}

// SetTokenPoolDynamicConfig updates the router, rate limit admin, and fee admin on an EVM
// token pool. Nil fields are left unchanged. Pre-2.0 pools only support the router (via
// setRouter) and the rate limit admin (a non-nil FeeAdmin is rejected there), while v2.0+
// pools set router and both admins in a single SetDynamicConfig write. No-op (zero BatchOps)
// when the desired values already match on-chain state.
func (a *EVMPoolAdapter) SetTokenPoolDynamicConfig() *cldf_ops.Sequence[tokensapi.SetTokenPoolDynamicConfigSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"evm-pool-adapter:set-token-pool-dynamic-config",
		a.Ops.Version(),
		"Updates the router and admin roles on an EVM token pool; no-op when the values already match",
		func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.SetTokenPoolDynamicConfigSequenceInput) (sequences.OnChainOutput, error) {
			chain, ok := chains.EVMChains()[input.Selector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.Selector)
			}
			if !common.IsHexAddress(input.TokenPoolRef.Address) {
				return sequences.OnChainOutput{}, fmt.Errorf("invalid pool address for chain %d: %s", input.Selector, input.TokenPoolRef.Address)
			}
			poolAddr := common.HexToAddress(input.TokenPoolRef.Address)

			var router *common.Address
			if input.Router != nil {
				if !common.IsHexAddress(*input.Router) {
					return sequences.OnChainOutput{}, fmt.Errorf("invalid router address for chain %d: %s", input.Selector, *input.Router)
				}
				addr := common.HexToAddress(*input.Router)
				// A zero router always reverts on-chain (ZeroAddressNotAllowed on pre-2.0
				// setRouter, ZeroAddressInvalid on 2.0+ setDynamicConfig), so reject it here
				// rather than emit a transaction or proposal that is certain to fail.
				if addr == (common.Address{}) {
					return sequences.OnChainOutput{}, fmt.Errorf("router address for chain %d must not be the zero address", input.Selector)
				}
				router = &addr
			}
			var rateLimitAdmin *common.Address
			if input.RateLimitAdmin != nil {
				if !common.IsHexAddress(*input.RateLimitAdmin) {
					return sequences.OnChainOutput{}, fmt.Errorf("invalid rate limit admin address for chain %d: %s", input.Selector, *input.RateLimitAdmin)
				}
				addr := common.HexToAddress(*input.RateLimitAdmin)
				rateLimitAdmin = &addr
			}
			var feeAdmin *common.Address
			if input.FeeAdmin != nil {
				if !common.IsHexAddress(*input.FeeAdmin) {
					return sequences.OnChainOutput{}, fmt.Errorf("invalid fee admin address for chain %d: %s", input.Selector, *input.FeeAdmin)
				}
				addr := common.HexToAddress(*input.FeeAdmin)
				feeAdmin = &addr
			}
			if router == nil && rateLimitAdmin == nil && feeAdmin == nil {
				return sequences.OnChainOutput{}, nil
			}

			writes, err := a.Ops.SetDynamicPoolConfigs(b, chain, poolAddr, router, rateLimitAdmin, feeAdmin)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to set dynamic config on token pool %s on chain %d: %w", poolAddr.Hex(), input.Selector, err)
			}
			if len(writes) == 0 {
				return sequences.OnChainOutput{}, nil
			}

			var result sequences.OnChainOutput
			batchOp, err := evm_contract.NewBatchOperationFromWrites(writes)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation from writes: %w", err)
			}
			result.BatchOps = append(result.BatchOps, batchOp)
			return result, nil
		},
	)
}

// RemoveRemotePools removes remote pool entries from an EVM token pool. Version-specific
// contract calls live in PoolOps.RemoveRemotePools, which reads the current on-chain remote
// pools for each remote chain and skips (with a warning) any requested remote pool that is
// not currently configured, so re-runs are idempotent. No-op (zero BatchOps) when there are
// no writes.
func (a *EVMPoolAdapter) RemoveRemotePools() *cldf_ops.Sequence[tokensapi.RemoveRemotePoolsSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"evm-pool-adapter:remove-remote-pools",
		a.Ops.Version(),
		"Removes remote pool entries from an EVM token pool",
		func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.RemoveRemotePoolsSequenceInput) (sequences.OnChainOutput, error) {
			chain, ok := chains.EVMChains()[input.Selector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.Selector)
			}
			if !common.IsHexAddress(input.TokenPoolRef.Address) {
				return sequences.OnChainOutput{}, fmt.Errorf("invalid pool address for chain %d: %s", input.Selector, input.TokenPoolRef.Address)
			}
			poolAddr := common.HexToAddress(input.TokenPoolRef.Address)

			writes, err := a.Ops.RemoveRemotePools(b, chain, poolAddr, input.RemotePoolsToRemove)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to remove remote pools from pool %s on chain %d: %w", poolAddr.Hex(), input.Selector, err)
			}
			if len(writes) == 0 {
				return sequences.OnChainOutput{}, nil
			}

			var result sequences.OnChainOutput
			batchOp, err := evm_contract.NewBatchOperationFromWrites(writes)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation from writes: %w", err)
			}
			result.BatchOps = append(result.BatchOps, batchOp)
			return result, nil
		},
	)
}

// RemoveRemoteChainConfigs removes remote chain configs from an EVM token pool. Version-specific
// contract calls live in PoolOps.RemoveRemoteChainConfigs; the planner rejects a version that does
// not support it (SupportsRemoteChainConfigRemoval false) before planning any write. No-op (zero
// BatchOps) when there are no writes.
func (a *EVMPoolAdapter) RemoveRemoteChainConfigs() *cldf_ops.Sequence[tokensapi.RemoveRemoteChainConfigsSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"evm-pool-adapter:remove-remote-chain-configs",
		a.Ops.Version(),
		"Removes remote chain configs from an EVM token pool",
		func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.RemoveRemoteChainConfigsSequenceInput) (sequences.OnChainOutput, error) {
			chain, ok := chains.EVMChains()[input.Selector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.Selector)
			}
			if !common.IsHexAddress(input.TokenPoolRef.Address) {
				return sequences.OnChainOutput{}, fmt.Errorf("invalid pool address for chain %d: %s", input.Selector, input.TokenPoolRef.Address)
			}
			poolAddr := common.HexToAddress(input.TokenPoolRef.Address)

			writes, err := a.Ops.RemoveRemoteChainConfigs(b, chain, poolAddr, input.RemoteChainSelectors)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to remove remote chain configs from pool %s on chain %d: %w", poolAddr.Hex(), input.Selector, err)
			}
			if len(writes) == 0 {
				return sequences.OnChainOutput{}, nil
			}

			var result sequences.OnChainOutput
			batchOp, err := evm_contract.NewBatchOperationFromWrites(writes)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation from writes: %w", err)
			}
			result.BatchOps = append(result.BatchOps, batchOp)
			return result, nil
		},
	)
}

func (a *EVMPoolAdapter) SupportsRemoteChainConfigRemoval() bool {
	return a.Ops.SupportsRemoteChainConfigRemoval()
}

func (a *EVMPoolAdapter) ManualRegistration() *cldf_ops.Sequence[tokensapi.ManualRegistrationSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"evm-pool-adapter:manual-registration",
		a.Ops.Version(),
		"Manually register a token and token pool on EVM chains",
		func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.ManualRegistrationSequenceInput) (sequences.OnChainOutput, error) {
			chain, ok := chains.EVMChains()[input.ChainSelector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.ChainSelector)
			}

			tarAddress, err := a.EVMTokenBase.GetTokenAdminRegistryAddress(input.ExistingDataStore, chain.Selector)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to get token admin registry address for chain %d: %w", chain.Selector, err)
			}

			// Token address resolution strategy:
			// 1. If TokenRef already has an address, use it directly (skip datastore).
			// 2. Otherwise look up the token in the datastore using TokenRef fields.
			// 3. If step 2 fails (e.g. ambiguous or missing), fall back to reading
			//    the token address from the on-chain token pool contract via TokenPoolRef.
			// 4. If none of the above work, return an error.
			tokenRef := input.TokenRef
			if tokenRef.Address == "" {
				if tokRef, err := datastore_utils.FindAndFormatRef(input.ExistingDataStore, tokenRef, chain.Selector, datastore_utils.FullRef); err != nil {
					b.Logger.Warnf("token address could not be resolved using TokenRef (%s): %v", datastore_utils.SprintRef(tokenRef), err)
					b.Logger.Warnf("attempting to resolve token address using TokenPoolRef instead: (%s)", datastore_utils.SprintRef(input.TokenPoolRef))
					tokenPoolAddr, err := a.EVMTokenBase.ParseNonZeroAddressRef(input.ExistingDataStore, input.TokenPoolRef, chain.Selector)
					if err != nil {
						return sequences.OnChainOutput{}, fmt.Errorf("failed to find token pool address for ref (%s): %w", datastore_utils.SprintRef(input.TokenPoolRef), err)
					}
					tokenAddr, err := a.Ops.GetToken(b, chain, tokenPoolAddr)
					if err != nil {
						return sequences.OnChainOutput{}, fmt.Errorf("failed to get token address from token pool at ref (%s): %w", datastore_utils.SprintRef(input.TokenPoolRef), err)
					}
					tokenRef = datastore.AddressRef{
						ChainSelector: chain.Selector,
						Address:       tokenAddr.Hex(),
					}
				} else {
					tokenRef = tokRef
				}
			}

			tokenAddrBytes, err := a.AddressRefToBytes(tokenRef)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to convert token address ref to bytes: %w", err)
			}
			tokenAddr := common.BytesToAddress(tokenAddrBytes)
			if tokenAddr == (common.Address{}) {
				return sequences.OnChainOutput{}, fmt.Errorf("token address for ref (%+v) is zero address", tokenRef)
			}

			if !common.IsHexAddress(input.ProposedOwner) {
				return sequences.OnChainOutput{}, fmt.Errorf("proposed owner address %q is not a valid hex address", input.ProposedOwner)
			}
			proposedOwnerAddr := common.HexToAddress(input.ProposedOwner)
			if proposedOwnerAddr == (common.Address{}) {
				return sequences.OnChainOutput{}, errors.New("proposed owner address cannot be the zero address")
			}

			var result sequences.OnChainOutput
			result, err = sequences.RunAndMergeSequence(
				b, chains,
				tarseq.ManualRegistrationSequence,
				tarseq.ManualRegistrationSequenceInput{
					AdminAddress:  proposedOwnerAddr,
					ChainSelector: chain.Selector,
					TokenAddress:  tokenAddr,
					Address:       tarAddress,
				},
				result,
			)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to manually register token on chain %d: %w", chain.Selector, err)
			}

			return result, nil
		},
	)
}

func (a *EVMPoolAdapter) DeployTokenPoolForToken() *cldf_ops.Sequence[tokensapi.DeployTokenPoolInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"evm-pool-adapter:deploy-token-pool-for-token",
		a.Ops.Version(),
		"Deploy a token pool for a token on an EVM chain",
		func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.DeployTokenPoolInput) (sequences.OnChainOutput, error) {
			var result sequences.OnChainOutput
			if a.DeployTokenPoolSeq == nil {
				return sequences.OnChainOutput{}, errors.New("DeployTokenPoolSeq is not set on EVMPoolAdapter")
			}

			chain, ok := chains.EVMChains()[input.ChainSelector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.ChainSelector)
			}

			out, err := cldf_ops.ExecuteSequence(b, a.DeployTokenPoolSeq, chains, input)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to deploy token pool on chain %d: %w", input.ChainSelector, err)
			}

			result.Addresses = append(result.Addresses, out.Output.Addresses...)
			result.BatchOps = append(result.BatchOps, out.Output.BatchOps...)
			if input.TokenRef == nil {
				return sequences.OnChainOutput{}, errors.New("token ref must be provided in input to DeployTokenPoolForToken sequence for EVM pools")
			}

			tokenRef := input.TokenRef.Clone()
			if !datastore_utils.IsAddressRefFullyPopulated(tokenRef) {
				// NOTE: if the token ref can't be resolved from the datastore, then this is a very strong indicator
				// that it's a pre-existing 3rd party token which we didn't deploy. In these cases, we still proceed
				// with using the partial token ref as long as it has a valid address. If the partial ref is missing
				// the token type, then this sequence will deliberately skip the role management steps since there's
				// not enough context to perform this portion. Instead, a warning will be logged and we will need to
				// rely on the token owner to perform these adjustments after the fact if necessary.
				if ref, err := datastore_utils.FindAndFormatRef(input.ExistingDataStore, tokenRef, input.ChainSelector, datastore_utils.FullRef); err != nil {
					b.Logger.Warnf("failed to resolve token ref from datastore (%s) on chain %d (%v) - continuing with unresolved token ref", datastore_utils.SprintRef(tokenRef), input.ChainSelector, err)
				} else {
					tokenRef = ref
				}
			}

			var tokenAddr common.Address
			if addr, err := datastore_utils_evm.ToNonZeroEVMAddress(tokenRef); err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to convert token address ref to EVM address for chain %d: %w", input.ChainSelector, err)
			} else {
				tokenAddr = addr
			}

			var tokenImpl tokenimpl.Token
			if impl, ok := tokenimpl.Get(deployment.ContractType(tokenRef.Type)); !ok {
				b.Logger.Warnf("token implementation not found for token ref (%s); skipping token and pool role tidying", datastore_utils.SprintRef(tokenRef))
			} else {
				tokenImpl = impl
			}

			var poolRef datastore.AddressRef
			if len(out.Output.Addresses) >= 1 {
				poolRef = out.Output.Addresses[0]
			}

			var writes []evm_contract.WriteOutput
			if !datastore_utils.IsAddressRefEmpty(poolRef) {
				poolAddr, err := datastore_utils_evm.ToNonZeroEVMAddress(poolRef)
				if err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to convert token pool ref to EVM address for chain %d: %w", input.ChainSelector, err)
				}
				if tokenImpl != nil {
					if tokenPoolRolesWrites, err := a.TidyTokenPoolRoles(b, chain, input, poolAddr, tokenAddr, tokenImpl); err != nil {
						return sequences.OnChainOutput{}, fmt.Errorf("failed to tidy token pool roles: %w", err)
					} else {
						writes = append(writes, tokenPoolRolesWrites...)
					}
				}
				if input.RateLimitAdmin != "" {
					rlAdminHex := input.RateLimitAdmin
					if !common.IsHexAddress(rlAdminHex) {
						return sequences.OnChainOutput{}, fmt.Errorf("rate limit admin address %q is not a valid hex address", input.RateLimitAdmin)
					}
					rlAdminAddr := common.HexToAddress(rlAdminHex)
					output, err := a.Ops.SetDynamicPoolConfigs(b, chain, poolAddr, nil, &rlAdminAddr, nil)
					if err != nil {
						return sequences.OnChainOutput{}, fmt.Errorf("failed to set rate limit admin: %w", err)
					}
					if len(output) > 0 {
						writes = append(writes, output...)
					}
				}
			}

			if tokenImpl != nil {
				if tokenRolesWrites, err := a.TidyTokenRoles(b, chain, input, tokenAddr, tokenImpl); err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to tidy token roles: %w", err)
				} else {
					writes = append(writes, tokenRolesWrites...)
				}
			}

			if len(writes) > 0 {
				batchOp, bErr := evm_contract.NewBatchOperationFromWrites(writes)
				if bErr != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation for token role adjustments: %w", bErr)
				}
				result.BatchOps = append(result.BatchOps, batchOp)
			}

			return result, nil
		},
	)
}

// tidyTokenPoolRoles grants a token pool the token-side roles required for its
// pool type. Burn/mint pools delegate role selection to the registered token
// strategy because token contracts expose different role APIs.
func (a *EVMPoolAdapter) TidyTokenPoolRoles(
	b cldf_ops.Bundle,
	chain evm.Chain,
	input tokensapi.DeployTokenPoolInput,
	poolAddr common.Address,
	tokenAddr common.Address,
	tokenImpl tokenimpl.Token,
) ([]evm_contract.WriteOutput, error) {
	if a.IsBurnMintPoolType(input.PoolType) {
		tokenCaps := tokenImpl.Capabilities()
		if !tokenCaps.ParticipatesInPoolRoleGrant {
			b.Logger.Warnf(
				"token with address %q and type %q has no pool role grant strategy registered, skipping grant for token pool %q on chain %d",
				tokenAddr.Hex(), tokenImpl.ContractType().String(), poolAddr.Hex(), input.ChainSelector,
			)
			return nil, nil
		}
		// Only emit the pool role grant if CLD can actually administer the token's
		// roles: either the deployer EOA (direct execution) or the CLL timelock
		// (MCMS execution) must currently hold the token admin role. For a
		// 3rd-party-administered token neither holds it, so the grant would be
		// rerouted into the MCMS batch and revert on-chain when the timelock (which
		// lacks the admin role) executes it — skip it and rely on the external token
		// admin to grant the pool's mint/burn roles after deploy. Gated on
		// SupportsAdminRole so token types that grant via a different mechanism
		// (e.g. BurnMintERC677) are unaffected.
		if tokenCaps.SupportsAdminRole {
			canAdmin, err := a.canAdministerTokenRoles(b, chain, input, tokenAddr, tokenImpl)
			if err != nil {
				return nil, err
			}
			if !canAdmin {
				b.Logger.Warnf(
					"neither deployer (%s) nor CLL timelock holds the role that authorizes pool mint/burn grants on token %q (type %q) on chain %d; skipping the mint/burn grant for pool %q — the token admin (the DEFAULT_ADMIN_ROLE holder) must grant the pool's mint/burn roles, or re-grant the burn/mint admin role, after deploy",
					chain.DeployerKey.From.Hex(), tokenAddr.Hex(), tokenImpl.ContractType().String(), input.ChainSelector, poolAddr.Hex(),
				)
				return nil, nil
			}
		}
		// The proposal-executor argument is only consumed by BurnMintERC677 (which owner-gates it);
		// every admin-role token type ignores it. Pass the zero address so the ERC677 grant skips the
		// plan-time owner check and is authorized at execution time instead. This lets same-batch
		// "transfer ownership to the timelock, then grant" flows plan cleanly and keeps deployer-owned
		// grants working, rather than failing planning because the deployer (not the timelock) is the
		// current owner. Role-handling execution is CLL-canonical and enforced up front in
		// DeployTokenPoolForToken, so no MCMS executor needs to be threaded through here.
		if grantWrites, grantErr := tokenImpl.GrantPoolRoles(b, chain, tokenAddr, poolAddr, common.Address{}); grantErr != nil {
			return nil, fmt.Errorf("failed to grant pool roles for token with address %s and type %s and pool %s on chain %d: %w", tokenAddr.Hex(), tokenImpl.ContractType().String(), poolAddr.Hex(), input.ChainSelector, grantErr)
		} else {
			return grantWrites, nil
		}
	}

	return nil, nil
}

// tidyTokenRoles will grant timelock admin rights on the token and remove
// the deployer EOA as an admin. If timelock is not found in the datastore
// (i.e. not deployed/not applicable which can be the case in test cases),
// then it leaves the deployer account as an admin so the token isn't left
// without an operator.
func (a *EVMPoolAdapter) TidyTokenRoles(
	b cldf_ops.Bundle,
	chain evm.Chain,
	input tokensapi.DeployTokenPoolInput,
	tokenAddr common.Address,
	tokenImpl tokenimpl.Token,
) ([]evm_contract.WriteOutput, error) {
	tokenCaps := tokenImpl.Capabilities()
	if !tokenCaps.SupportsAdminRole {
		b.Logger.Warnf(
			"token with address %q and type %q does not support admin role management; skipping tidy of token admin roles on chain %d",
			tokenAddr.Hex(), tokenImpl.ContractType().String(), input.ChainSelector,
		)
		return nil, nil
	}

	timelockAddr, err := a.GetTimelockAddressCLL(input.ExistingDataStore, input.ChainSelector)
	if errors.Is(err, ErrCLLTimelockNotConfigured) {
		b.Logger.Infof("no CLL timelock configured for chain %d; keeping deployer as token admin", input.ChainSelector)
		return nil, nil
	}
	if err != nil {
		// A CLL timelock ref exists but is unresolvable (ambiguous/malformed/zero): a real
		// misconfiguration. Fail closed rather than silently leaving the deployer as permanent admin.
		return nil, fmt.Errorf("failed to resolve CLL timelock for admin handover on token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
	}

	// UsesAsyncRoleManagement tokens (e.g. BurnMintERC20Transparent) only *begin* the grant below;
	// grantRole/revokeRole revert unconditionally for their admin role, so RevokeAdminRole has no
	// equivalent here. Instead, queue AcceptDefaultAdminTransfer into the batch: this function
	// always grants to the CLL timelock specifically (never a customer address), so once the
	// resulting MCMS proposal is executed, the timelock itself is the caller, which completes the
	// transfer and atomically revokes the deployer - no separate revoke step needed or possible.
	if tokenCaps.UsesAsyncRoleManagement {
		pending, err := tokenImpl.PendingAdminRoleTarget(b, chain, tokenAddr)
		if err != nil {
			return nil, fmt.Errorf("failed to check pending admin role target for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
		}
		// Don't clobber a transfer that is already in flight: if it targets the timelock, tidy is
		// already satisfied; if it targets a customer-chosen admin, that explicit config wins.
		if pending != (common.Address{}) {
			b.Logger.Infof("token %q on chain %d already has a pending admin transfer to %q; skipping tidy", tokenAddr.Hex(), input.ChainSelector, pending.Hex())
			return nil, nil
		}

		// Nothing is pending. Only begin a transfer when the deployer still holds
		// DEFAULT_ADMIN_ROLE: BeginDefaultAdminTransfer is deployer-signed, so the deployer must be
		// the current admin. If it isn't (e.g. a customer admin already accepted), queueing a begin
		// would revert when the timelock executes it.
		deployerHasRole, err := tokenImpl.HasAdminRole(b, chain, tokenAddr, chain.DeployerKey.From)
		if err != nil {
			return nil, fmt.Errorf("failed to check deployer admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
		}
		if !deployerHasRole {
			b.Logger.Infof("deployer does not hold DEFAULT_ADMIN_ROLE on token %q on chain %d; skipping tidy", tokenAddr.Hex(), input.ChainSelector)
			return nil, nil
		}

		grantWrites, err := tokenImpl.GrantAdminRole(b, chain, tokenAddr, timelockAddr)
		if err != nil {
			return nil, fmt.Errorf("failed to grant timelock admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
		}
		acceptWrites, err := tokenImpl.AcceptAdminRole(b, chain, tokenAddr)
		if err != nil {
			return nil, fmt.Errorf("failed to prepare accept of timelock admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
		}
		return append(grantWrites, acceptWrites...), nil
	}

	// The handover below (grant admin to timelock, then revoke it from the deployer)
	// can only be performed by an account that currently holds the token admin role.
	// GrantAdminRole/RevokeAdminRole are deployer-signed only when the deployer is an
	// allowed caller; otherwise they are rerouted into the MCMS batch and executed by
	// the timelock. If the deployer does not hold the admin role, the token is
	// administered externally: there is nothing for CLD to hand over, and the emitted
	// writes would revert (the timelock does not hold the admin role either). Skip and
	// let the external admin perform any handover out-of-band. Mirrors the async path
	// above.
	deployerHasRole, err := tokenImpl.HasAdminRole(b, chain, tokenAddr, chain.DeployerKey.From)
	if err != nil {
		return nil, fmt.Errorf("failed to check deployer admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
	}
	if !deployerHasRole {
		b.Logger.Warnf(
			"deployer (%s) does not hold the admin role on token %q (type %q) on chain %d; skipping admin-role handover to the timelock — token is externally administered and its admin must hand over out-of-band",
			chain.DeployerKey.From.Hex(), tokenAddr.Hex(), tokenImpl.ContractType().String(), input.ChainSelector,
		)
		return nil, nil
	}

	grantWrites, err := tokenImpl.GrantAdminRole(b, chain, tokenAddr, timelockAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to grant timelock admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
	}
	revokeWrites, err := tokenImpl.RevokeAdminRole(b, chain, tokenAddr, chain.DeployerKey.From)
	if err != nil {
		return nil, fmt.Errorf("failed to revoke deployer admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
	}

	return append(grantWrites, revokeWrites...), nil
}

// canAdministerTokenRoles reports whether CLD can actually execute pool role grants on
// the token: either the deployer EOA (direct execution) or the CLL timelock (MCMS
// execution) currently holds the burn/mint admin role (the role that authorizes
// GrantPoolRoles). When neither does (e.g. a 3rd-party-administered TIP-20 whose
// DEFAULT_ADMIN is held by the token issuer), any grant/revoke writes we emit would
// revert on-chain, so callers must skip emitting them. Only call when
// tokenImpl.Capabilities().SupportsAdminRole is true.
func (a *EVMPoolAdapter) canAdministerTokenRoles(
	b cldf_ops.Bundle,
	chain evm.Chain,
	input tokensapi.DeployTokenPoolInput,
	tokenAddr common.Address,
	tokenImpl tokenimpl.Token,
) (bool, error) {
	hasDeployerAdmin, err := tokenImpl.HasBurnMintAdminRole(b, chain, tokenAddr, chain.DeployerKey.From)
	if err != nil {
		return false, fmt.Errorf("failed to check deployer admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
	}
	if hasDeployerAdmin {
		return true, nil
	}

	timelockAddr, err := a.GetTimelockAddressCLL(input.ExistingDataStore, input.ChainSelector)
	if errors.Is(err, ErrCLLTimelockNotConfigured) {
		// No CLL timelock configured: only the deployer path could have worked (and it didn't), so
		// CLD cannot administer the roles — a legitimate skip, not an error.
		return false, nil
	}
	if err != nil {
		// A CLL timelock ref exists but could not be resolved (ambiguous match or malformed/zero
		// address): a genuine misconfiguration worth surfacing rather than silently reporting
		// "neither holds the admin role", which would be inaccurate.
		return false, fmt.Errorf("failed to resolve CLL timelock address for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
	}
	hasTimelockAdmin, err := tokenImpl.HasBurnMintAdminRole(b, chain, tokenAddr, timelockAddr)
	if err != nil {
		return false, fmt.Errorf("failed to check timelock admin role for token %q on chain %d: %w", tokenAddr.Hex(), input.ChainSelector, err)
	}

	return hasTimelockAdmin, nil
}

// MatchingRemotePools returns the entries of stored (a pool's remote pools for remoteSelector) that
// encode address. An EVM remote pool can be stored raw (20 bytes) or left-padded to 32 bytes, and
// legacy pools may hold either or both, so an EVM address matches both forms; other families are
// matched in their single native encoding. Entries are returned as stored, so callers remove each
// one by its exact on-chain bytes.
func MatchingRemotePools(stored [][]byte, remoteSelector uint64, address string) ([][]byte, error) {
	family, err := chainsel.GetSelectorFamily(remoteSelector)
	if err != nil {
		return nil, fmt.Errorf("failed to get selector family for chain %d: %w", remoteSelector, err)
	}

	native, err := deployapi.StringToBytes(remoteSelector, address)
	if err != nil {
		return nil, fmt.Errorf("invalid remote pool address for chain %d: %s: %w", remoteSelector, address, err)
	}

	encodings := [][]byte{native}
	if family == chainsel.FamilyEVM {
		encodings = append(encodings, common.LeftPadBytes(native, 32))
	}

	var matches [][]byte
	for _, remote := range stored {
		if slices.ContainsFunc(encodings, func(encoding []byte) bool { return bytes.Equal(remote, encoding) }) {
			matches = append(matches, remote)
		}
	}

	return matches, nil
}
