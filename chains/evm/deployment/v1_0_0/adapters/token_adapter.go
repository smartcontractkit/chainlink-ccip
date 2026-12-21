package adapters

import (
	"errors"
	"fmt"

	"github.com/ethereum/go-ethereum/common"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils"
	datastore_utils_evm "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/datastore"
	bnmERC20Ops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20"
	bnmDripOpsV1_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20_with_drip"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/erc20"
	rmnproxyops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/rmn_proxy"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/type_and_version"
	v1_0_0_seq "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/sequences"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_2_0/operations/router"
	bnmDripOpsV1_5_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/burn_mint_erc20_with_drip"
	tarops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/token_admin_registry"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/token_pool"
	deployops "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	cciputils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

// ErrCLLTimelockNotConfigured indicates that no CLL RBACTimelock ref exists in the datastore for a
// chain. Callers use errors.Is to distinguish this legitimate "no timelock" state (skip) from an
// existing-but-unresolvable ref, which surfaces as a different error (fail closed). Without this the
// datastore lookup collapses both into one indistinguishable error.
var ErrCLLTimelockNotConfigured = errors.New("no CLL timelock configured")

var (
	_ tokensapi.TokenAdminRoleAdapter = &EVMTokenBase{}
	_ tokensapi.TokenRefResolver      = &EVMTokenBase{}
	_ tokensapi.TokenAdapter          = &EVMTokenBase{}
)

// EVMTokenBase provides version-agnostic EVM token adapter methods that are
// shared across all pool versions (v1.5.1, v1.6.0, v1.6.1, v2.0.0).
// It is also registered at v1.0.0 so callers that only need token deployment
// can obtain a valid adapter without importing a pool-version package.
type EVMTokenBase struct{}

func (a *EVMTokenBase) AddressRefToBytes(ref datastore.AddressRef) ([]byte, error) {
	if !common.IsHexAddress(ref.Address) {
		return nil, fmt.Errorf("address %q is not a valid hex address", ref.Address)
	}

	return common.HexToAddress(ref.Address).Bytes(), nil
}

func (a *EVMTokenBase) DeployToken() *cldf_ops.Sequence[tokensapi.DeployTokenInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return v1_0_0_seq.DeployToken
}

func (a *EVMTokenBase) RevokeTokenAdminRole() *cldf_ops.Sequence[tokensapi.RevokeTokenAdminRoleSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return v1_0_0_seq.RevokeTokenAdminRole
}

func (a *EVMTokenBase) GrantTokenAdminRole() *cldf_ops.Sequence[tokensapi.GrantTokenAdminRoleSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return v1_0_0_seq.GrantTokenAdminRole
}

func (a *EVMTokenBase) DeployTokenVerify(e deployment.Environment, input tokensapi.DeployTokenInput) error {
	tokenAddr, err := datastore_utils.FindAndFormatRef(input.ExistingDataStore,
		datastore.AddressRef{
			ChainSelector: input.ChainSelector,
			Type:          datastore.ContractType(input.Type),
			Qualifier:     input.Symbol,
		},
		input.ChainSelector,
		datastore_utils.FullRef,
	)
	if err == nil {
		e.Logger.Info("Token already deployed at address:", tokenAddr.Address)
		return nil
	}

	if err := errors.Join(
		utils.ValidateEVMAddress(input.CCIPAdmin, "CCIPAdmin"),
		utils.ValidateEVMAddress(input.ExternalAdmin, "ExternalAdmin"),
	); err != nil {
		return err
	}

	if input.Decimals > 18 {
		return fmt.Errorf("EVM tokens cannot have more than 18 decimals, got %d", input.Decimals)
	}

	if input.PreMint != nil && input.Supply != nil && *input.Supply != 0 && *input.PreMint > *input.Supply {
		return fmt.Errorf("pre-mint amount cannot be greater than max supply, got pre-mint %d and supply %d", *input.PreMint, *input.Supply)
	}

	return nil
}

// UpdateAuthorities transfers token pool ownership to the timelock via MCMS.
// It creates a self-contained EVMTransferOwnershipAdapter within the sequence
// closure so it works correctly regardless of how the embedding struct is initialized.
func (a *EVMTokenBase) UpdateAuthorities() *cldf_ops.Sequence[tokensapi.UpdateAuthoritiesInput, sequences.OnChainOutput, *deployment.Environment] {
	return cldf_ops.NewSequence(
		"evm-base:update-authorities",
		cciputils.Version_1_0_0,
		"Transfer token pool ownership to timelock on EVM chain",
		func(b cldf_ops.Bundle, e *deployment.Environment, input tokensapi.UpdateAuthoritiesInput) (sequences.OnChainOutput, error) {
			chain, ok := e.BlockChains.EVMChains()[input.ChainSelector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.ChainSelector)
			}

			adapter := &EVMTransferOwnershipAdapter{}
			if err := adapter.InitializeTimelockAddress(*e, mcms.Input{Qualifier: cciputils.CLLQualifier}); err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to initialize timelock address for chain %d: %w", input.ChainSelector, err)
			}
			timelockAddr, err := a.GetTimelockAddressCLL(e.DataStore, chain.Selector)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to get timelock address for chain %d: %w", input.ChainSelector, err)
			}

			ownershipInput := deployops.TransferOwnershipPerChainInput{
				ChainSelector:   chain.Selector,
				CurrentOwner:    chain.DeployerKey.From.Hex(),
				ProposedOwner:   timelockAddr.Hex(),
				TimelockAddress: timelockAddr.Hex(),
				ContractRef:     []datastore.AddressRef{input.TokenPoolRef},
			}

			var result sequences.OnChainOutput
			result, err = sequences.RunAndMergeSequence(b, e.BlockChains, adapter.SequenceTransferOwnershipViaMCMS(), ownershipInput, result)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to transfer ownership on chain %d: %w", input.ChainSelector, err)
			}
			result, err = sequences.RunAndMergeSequence(b, e.BlockChains, adapter.SequenceAcceptOwnership(), ownershipInput, result)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to accept ownership on chain %d: %w", input.ChainSelector, err)
			}

			return result, nil
		})
}

func (a *EVMTokenBase) ResolveTokenPoolRef(b cldf_ops.Bundle, chains cldf_chain.BlockChains, _ datastore.DataStore, chainSelector uint64, address string) (datastore.AddressRef, error) {
	var poolAddress common.Address
	if !common.IsHexAddress(address) {
		return datastore.AddressRef{}, fmt.Errorf("pool address %q is not a valid hex address", address)
	} else {
		poolAddress = common.HexToAddress(address)
	}

	chain, ok := chains.EVMChains()[chainSelector]
	if !ok {
		return datastore.AddressRef{}, fmt.Errorf("chain with selector %d not defined", chainSelector)
	}

	tv, err := cldf_ops.ExecuteOperation(b,
		type_and_version.GetTypeAndVersion, chain,
		contract.FunctionInput[struct{}]{
			ChainSelector: chainSelector,
			Address:       poolAddress,
		},
	)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf("failed to get typeAndVersion for pool %s: %w", address, err)
	}

	// NOTE: for EVM, the token pool qualifier is typically set to the token address
	// although this is not a hard requirement. We attempt to pull the token address
	// from the token pool on a best-effort basis, but if this fails for any reason,
	// then we will fallback to a placeholder qualifier. At the time of this writing
	// every token pool contract has a getToken( ) function with the same ABI across
	// all versions (v1.5.x, v1.6.x, v2.x.x) so we use the v1.5.x generated bindings
	// here for simplicity instead of overcomplicating the code with a switch on the
	// pool version.
	qualifier := cciputils.DefaultQualifier(poolAddress.Hex(), tv.Output.Type)
	if token, err := cldf_ops.ExecuteOperation(b,
		token_pool.GetToken, chain,
		contract.FunctionInput[any]{
			ChainSelector: chainSelector,
			Address:       poolAddress,
		},
	); err != nil {
		b.Logger.Warnf("failed to get token address from pool at %s: %v; using fallback qualifier %s", poolAddress, err, qualifier)
	} else {
		qualifier = token.Output.Hex()
	}

	return datastore.AddressRef{
		ChainSelector: chainSelector,
		Type:          datastore.ContractType(tv.Output.Type),
		Qualifier:     qualifier,
		Version:       tv.Output.Version,
		Address:       poolAddress.Hex(),
	}, nil
}

func (a *EVMTokenBase) ResolveTokenRef(b cldf_ops.Bundle, chains cldf_chain.BlockChains, _ datastore.DataStore, chainSelector uint64, address string) (datastore.AddressRef, error) {
	var tokenAddress common.Address
	if !common.IsHexAddress(address) {
		return datastore.AddressRef{}, fmt.Errorf("token address %q is not a valid hex address", address)
	} else {
		tokenAddress = common.HexToAddress(address)
	}

	chain, ok := chains.EVMChains()[chainSelector]
	if !ok {
		return datastore.AddressRef{}, fmt.Errorf("chain with selector %d not defined", chainSelector)
	}

	symbolReport, err := cldf_ops.ExecuteOperation(b,
		erc20.GetSymbol, chain,
		contract.FunctionInput[struct{}]{
			ChainSelector: chainSelector,
			Address:       tokenAddress,
		},
	)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf("failed to read ERC20 symbol for token %s: %w", address, err)
	}

	// NOTE: at the moment, there's currently not an easy way to determine the exact
	// token type. For now, we simply return `ERC20Token` as the type for all tokens
	// but if needed we can add more specific logic here in the future.
	return datastore.AddressRef{
		ChainSelector: chainSelector,
		Type:          datastore.ContractType(erc20.ContractType),
		Version:       cciputils.Version_1_0_0,
		Qualifier:     symbolReport.Output,
		Address:       tokenAddress.Hex(),
	}, nil
}

// Pool-specific stubs -- these are overridden by per-version adapters (v1.5.1, v1.6.1, v2.0.0).
// EVMTokenBase is registered at v1.0.0 so callers that only need token deployment (DeployToken,
// DeployTokenVerify) can obtain a valid adapter without importing a pool-version package.

// MigrateLockReleasePoolLiquiditySequence returns nil: a pool version without its own liquidity
// migration source is rejected as an unsupported migration source.
func (a *EVMTokenBase) MigrateLockReleasePoolLiquiditySequence() *cldf_ops.Sequence[tokensapi.MigrateLockReleasePoolLiquidityInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return nil
}

func (a *EVMTokenBase) ConfigureTokenForTransfersSequence() *cldf_ops.Sequence[tokensapi.ConfigureTokenForTransfersInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return nil
}

func (a *EVMTokenBase) DeriveTokenPoolCounterpart(_ deployment.Environment, _ uint64, tokenPool []byte, _ []byte) ([]byte, error) {
	return tokenPool, nil
}

func (a *EVMTokenBase) DeriveTokenAddress(_ deployment.Environment, _ uint64, _ datastore.AddressRef) (string, error) {
	return "", fmt.Errorf("DeriveTokenAddress is not implemented on EVMTokenBase; use a pool-version adapter")
}

func (a *EVMTokenBase) DeriveTokenDecimals(_ deployment.Environment, _ uint64, _ datastore.AddressRef, _ []byte) (uint8, error) {
	return 0, fmt.Errorf("DeriveTokenDecimals is not implemented on EVMTokenBase; use a pool-version adapter")
}

func (a *EVMTokenBase) SetTokenPoolRateLimits() *cldf_ops.Sequence[tokensapi.TPRLRemotes, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return nil
}

func (a *EVMTokenBase) ManualRegistration() *cldf_ops.Sequence[tokensapi.ManualRegistrationSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return nil
}

func (a *EVMTokenBase) DeployTokenPoolForToken() *cldf_ops.Sequence[tokensapi.DeployTokenPoolInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return nil
}

// ================================================================
// === Version-agnostic helpers for all EVM token/pool versions ===
// ================================================================

// IsBurnMintPoolType returns true if the pool type is one of the burn-mint variants (standard or with from-mint).
func (a *EVMTokenBase) IsBurnMintPoolType(poolType string) bool {
	return cciputils.IsBurnMintPoolType(poolType)
}

// IsLockReleasePoolType returns true if the pool type is one of the lock-release variants (standard or siloed).
func (a *EVMTokenBase) IsLockReleasePoolType(poolType string) bool {
	return cciputils.IsLockReleasePoolType(poolType)
}

// IsLegacyLockReleasePoolType returns true if the pool type is a legacy lock-release variant that can be
// migrated from. It is broader than IsLockReleasePoolType: it also accepts the v1.5.0
// LockReleaseTokenPoolAndProxy and the v1.6.0 SiloedWithUnsiloedXERC20GroupTokenPool, both of which
// are valid migration sources but excluded from the deploy dispatch predicate.
func (a *EVMTokenBase) IsLegacyLockReleasePoolType(poolType string) bool {
	return a.IsLockReleasePoolType(poolType) ||
		poolType == cciputils.LockReleaseTokenPoolAndProxy.String() ||
		poolType == cciputils.SiloedWithUnsiloedXERC20GroupTokenPool.String()
}

// GetTypeAndVersion reads typeAndVersion() from addr.
func (a *EVMTokenBase) GetTypeAndVersion(b cldf_ops.Bundle, chain evm.Chain, addr common.Address) (type_and_version.TypeAndVersion, error) {
	report, err := cldf_ops.ExecuteOperation(b, type_and_version.GetTypeAndVersion, chain, contract.FunctionInput[struct{}]{
		ChainSelector: chain.Selector,
		Address:       addr,
	})
	if err != nil {
		return type_and_version.TypeAndVersion{}, fmt.Errorf("failed to get typeAndVersion from %s: %w", addr, err)
	}
	return report.Output, nil
}

// IsBurnMintTokenType returns true if the token type is one of the burn-mint variants (ERC20 or ERC677).
func (a *EVMTokenBase) IsBurnMintTokenType(tokenType string) bool {
	return tokenType == bnmERC20Ops.ContractType.String() ||
		tokenType == bnmDripOpsV1_0_0.ContractType.String() ||
		tokenType == bnmDripOpsV1_5_0.ContractType.String() ||
		a.IsBurnMintERC677TokenType(tokenType)
}

// IsBurnMintERC677TokenType returns true if the token type is one of the burn-mint ERC677 variants.
func (a *EVMTokenBase) IsBurnMintERC677TokenType(tokenType string) bool {
	return tokenType == cciputils.BurnMintToken.String() ||
		tokenType == cciputils.ERC677TokenHelper.String()
}

// resolveRouterAddress returns the router address to wire into the pool.
// If routerRef is nil, the chain's production Router is looked up in the datastore.
// If routerRef.Address is non-empty, it is used directly (no datastore lookup).
// Otherwise the ref is resolved against the datastore; ChainSelector is forced to
// the target chain and Type defaults to the production Router when unset, so callers
// targeting the TestRouter only need to set Type=router.TestRouterContractType.
func (a *EVMTokenBase) ResolveRouterAddress(ds datastore.DataStore, chainSelector uint64, routerRef *datastore.AddressRef) (common.Address, error) {
	filter := datastore.AddressRef{
		ChainSelector: chainSelector,
		Type:          datastore.ContractType(router.ContractType),
	}
	if routerRef != nil {
		filter = routerRef.Clone()
		filter.ChainSelector = chainSelector
		if filter.Type == "" {
			filter.Type = datastore.ContractType(router.ContractType)
		}
	}

	addr, err := a.ParseNonZeroAddressRef(ds, filter, chainSelector)
	if err != nil {
		return common.Address{}, fmt.Errorf("failed to resolve router address for chain %d: %w", chainSelector, err)
	}

	return addr, nil
}

// GetRMNProxyAddress looks up the RMNProxy address from the datastore using the provided selector and the RMNProxy contract type.
func (a *EVMTokenBase) GetRMNProxyAddress(ds datastore.DataStore, selector uint64) (common.Address, error) {
	filter := datastore.AddressRef{
		ChainSelector: selector,
		Type:          datastore.ContractType(rmnproxyops.ContractType),
	}

	addr, err := a.ParseNonZeroAddressRef(ds, filter, selector)
	if err != nil {
		return common.Address{}, fmt.Errorf("failed to find RMNProxy address on chain %d: %w", selector, err)
	}

	return addr, nil
}

// GetTokenAdminRegistryAddress looks up the TAR (v1.5.0) address from the datastore.
func (a *EVMTokenBase) GetTokenAdminRegistryAddress(ds datastore.DataStore, selector uint64) (common.Address, error) {
	filter := datastore.AddressRef{
		ChainSelector: selector,
		Type:          datastore.ContractType(tarops.ContractType),
		Version:       tarops.Version,
	}

	addr, err := a.ParseNonZeroAddressRef(ds, filter, selector)
	if err != nil {
		return common.Address{}, fmt.Errorf("failed to find token admin registry address on chain %d: %w", selector, err)
	}

	return addr, nil
}

// GetActivePool returns the pool currently registered for tokenRef in the TokenAdminRegistry as raw
// address bytes, or empty bytes when none is registered. Overrides are optional registry refs — the
// first one that resolves from the datastore is used; when none are provided or none resolve, the
// default TAR from the datastore is used. The read uses WithForceExecute because it reflects mutable
// on-chain state that may have been read (and cached) earlier in this bundle.
func (a *EVMTokenBase) GetActivePool(e deployment.Environment, chainSelector uint64, tokenRef datastore.AddressRef, overrides ...datastore.AddressRef) ([]byte, error) {
	evmChain, ok := e.BlockChains.EVMChains()[chainSelector]
	if !ok {
		return nil, fmt.Errorf("chain with selector %d not found", chainSelector)
	}

	token, err := a.ParseNonZeroAddressRef(e.DataStore, tokenRef, chainSelector)
	if err != nil {
		return nil, fmt.Errorf("failed to parse token address from ref %v on chain %d: %w", tokenRef, chainSelector, err)
	}

	var registryAddr common.Address
	for _, override := range overrides {
		if !datastore_utils.IsAddressRefEmpty(override) {
			if addr, err := datastore_utils.FindAndFormatRef(e.DataStore, override, chainSelector, datastore_utils_evm.ToNonZeroEVMAddress); err == nil {
				registryAddr = addr
				break
			}
		}
	}
	if registryAddr == (common.Address{}) {
		registryAddr, err = a.GetTokenAdminRegistryAddress(e.DataStore, chainSelector)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve TokenAdminRegistry on chain %d: %w", chainSelector, err)
		}
	}

	report, err := cldf_ops.ExecuteOperation(
		e.OperationsBundle,
		tarops.GetTokenConfig, evmChain,
		contract.FunctionInput[common.Address]{ChainSelector: chainSelector, Address: registryAddr, Args: token},
		cldf_ops.WithForceExecute[contract.FunctionInput[common.Address], evm.Chain](),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get token config from registry %s for token %s on chain %d: %w", registryAddr.Hex(), token.Hex(), chainSelector, err)
	}

	activePool := report.Output.TokenPool
	if activePool == (common.Address{}) {
		return nil, nil // no active pool registered
	}

	return activePool.Bytes(), nil
}

// GetTokenAdminRegistryRef resolves the TokenAdminRegistry ref from the datastore.
func (a *EVMTokenBase) GetTokenAdminRegistryRef(e deployment.Environment, chainSelector uint64) (datastore.AddressRef, error) {
	filter := datastore.AddressRef{
		ChainSelector: chainSelector,
		Type:          datastore.ContractType(tarops.ContractType),
		Version:       tarops.Version,
	}

	ref, err := datastore_utils.FindAndFormatRef(e.DataStore, filter, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf("failed to find token admin registry ref on chain %d: %w", chainSelector, err)
	}

	return ref, nil
}

// UnregisterToken unregisters a token from the TokenAdminRegistry by setting its pool to
// address(0). The write is gated by the token's TAR Administrator via the SetPool operation's
// IsAllowedCaller. The caller is responsible for the read-check guard (only unregister when the
// token's current active pool is the pool being removed) before executing this sequence.
func (a *EVMTokenBase) UnregisterToken() *cldf_ops.Sequence[tokensapi.UnregisterTokenSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"evm-base:unregister-token",
		cciputils.Version_1_0_0,
		"Unregister a token from the TokenAdminRegistry by setting its pool to address(0)",
		func(b cldf_ops.Bundle, chains cldf_chain.BlockChains, input tokensapi.UnregisterTokenSequenceInput) (sequences.OnChainOutput, error) {
			chain, ok := chains.EVMChains()[input.Selector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not defined", input.Selector)
			}

			token, err := a.ParseNonZeroAddressRef(input.ExistingDataStore, input.TokenRef, input.Selector)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to parse token address from ref %v on chain %d: %w", input.TokenRef, input.Selector, err)
			}

			var registryAddr common.Address
			for _, override := range []datastore.AddressRef{input.RegistryRef} {
				if !datastore_utils.IsAddressRefEmpty(override) {
					if addr, err := datastore_utils.FindAndFormatRef(input.ExistingDataStore, override, input.Selector, datastore_utils_evm.ToNonZeroEVMAddress); err == nil {
						registryAddr = addr
						break
					}
				}
			}
			if registryAddr == (common.Address{}) {
				registryAddr, err = a.GetTokenAdminRegistryAddress(input.ExistingDataStore, input.Selector)
				if err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to resolve TokenAdminRegistry on chain %d: %w", input.Selector, err)
				}
			}

			report, err := cldf_ops.ExecuteOperation(
				b,
				tarops.SetPool, chain,
				contract.FunctionInput[tarops.SetPoolArgs]{
					ChainSelector: input.Selector,
					Address:       registryAddr,
					Args: tarops.SetPoolArgs{
						TokenAddress:     token,
						TokenPoolAddress: common.Address{},
					},
				},
			)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to unregister token %s from registry %s on chain %d: %w", token.Hex(), registryAddr.Hex(), input.Selector, err)
			}

			var result sequences.OnChainOutput
			batchOp, err := contract.NewBatchOperationFromWrites([]contract.WriteOutput{report.Output})
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation from unregister write: %w", err)
			}
			result.BatchOps = append(result.BatchOps, batchOp)
			return result, nil
		},
	)
}

// GetTimelockAddressCLL looks up the timelock (RBACTimelock) address from the datastore using the CLL
// qualifier. It returns ErrCLLTimelockNotConfigured (matchable via errors.Is) when no such ref exists,
// and a distinct wrapped error when a ref exists but cannot be resolved (ambiguous/malformed/zero).
func (a *EVMTokenBase) GetTimelockAddressCLL(ds datastore.DataStore, selector uint64) (common.Address, error) {
	filter := datastore.AddressRef{
		ChainSelector: selector,
		Type:          datastore.ContractType(cciputils.RBACTimelock),
		Version:       cciputils.Version_1_0_0,
		Qualifier:     cciputils.CLLQualifier,
	}

	if len(ds.Addresses().Filter(
		datastore.AddressRefByChainSelector(selector),
		datastore.AddressRefByType(filter.Type),
		datastore.AddressRefByVersion(filter.Version),
		datastore.AddressRefByQualifier(filter.Qualifier),
	)) == 0 {
		return common.Address{}, fmt.Errorf("%w on chain %d", ErrCLLTimelockNotConfigured, selector)
	}

	addr, err := a.ParseNonZeroAddressRef(ds, filter, selector)
	if err != nil {
		return common.Address{}, fmt.Errorf("failed to find timelock address on chain %d: %w", selector, err)
	}

	return addr, nil
}

// ParseNonZeroAddressRef attempts to parse an address from the given ref. If ref.Address is non-empty, then the datastore
// lookup is skipped and the provided address is parsed as an EVM address and returned directly. Otherwise, the ref
// is resolved against the datastore and parsed as a hex address.
func (a *EVMTokenBase) ParseNonZeroAddressRef(ds datastore.DataStore, ref datastore.AddressRef, sel uint64) (common.Address, error) {
	if ref.Address != "" {
		refAddr := ref.Address
		if !common.IsHexAddress(refAddr) {
			return common.Address{}, fmt.Errorf("invalid address %q: not a hex address", refAddr)
		}
		evmAddr := common.HexToAddress(refAddr)
		if evmAddr == (common.Address{}) {
			return common.Address{}, fmt.Errorf("invalid address %q: zero address is not allowed", refAddr)
		}
		return evmAddr, nil
	}

	evmAddr, err := datastore_utils.FindAndFormatRef(ds, ref, sel, datastore_utils_evm.ToNonZeroEVMAddress)
	if err != nil {
		return common.Address{}, fmt.Errorf("failed to resolve address from datastore using ref filter (%s): %w", datastore_utils.SprintRef(ref), err)
	}

	return evmAddr, nil
}

// ParseAddressStrings parses a list of hex address strings into a slice of common.Address, validating each address in the process.
func (a *EVMTokenBase) ParseAddressStrings(allowed []string) ([]common.Address, error) {
	addresses := make([]common.Address, 0, len(allowed))
	for _, addrStr := range allowed {
		if !common.IsHexAddress(addrStr) {
			return nil, fmt.Errorf("invalid address %q in allow list: not a hex address", addrStr)
		} else {
			addresses = append(addresses, common.HexToAddress(addrStr))
		}
	}
	return addresses, nil
}

// ERC20Decimals returns the decimals of an ERC20 token by calling the getDecimals operation.
func (a *EVMTokenBase) ERC20Decimals(b cldf_ops.Bundle, ds datastore.DataStore, chain evm.Chain, tokenAddress common.Address) (uint8, error) {
	decimals, err := cldf_ops.ExecuteOperation(
		b, erc20.GetDecimals, chain,
		contract.FunctionInput[struct{}]{
			ChainSelector: chain.Selector,
			Address:       tokenAddress,
			Args:          struct{}{},
		},
	)
	if err != nil {
		return 0, fmt.Errorf("failed to read ERC20 decimals for token at address %s: %w", tokenAddress, err)
	}

	return decimals.Output, nil
}
