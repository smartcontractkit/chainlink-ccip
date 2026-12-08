package cctp

import (
	"bytes"
	"fmt"
	"slices"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	chain_selectors "github.com/smartcontractkit/chain-selectors"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"

	contract_utils "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/operations/contract"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_2_0/operations/router"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/token_admin_registry"
	v1_6_1_tokens "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_1/sequences"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_5/operations/usdc_token_pool"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_5/operations/usdc_token_pool_cctp_v2"
	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	tokens_core "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	"github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/adapters"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/cctp_through_ccv_token_pool"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/siloed_usdc_token_pool"
	evm_token_pool "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/token_pool"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/usdc_token_pool_proxy"
	tokens_sequences "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/sequences/tokens"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/versioned_verifier_resolver"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_1_0/operations/cctp_verifier"
)

const (
	MechanismCCTPV1        = "CCTP_V1"
	MechanismCCTPV2        = "CCTP_V2"
	MechanismLockRelease   = "LOCK_RELEASE"
	MechanismCCTPV2WithCCV = "CCTP_V2_WITH_CCV"

	LockOrBurnMechanismInvalid     uint8 = 0
	LockOrBurnMechanismCCTPV1      uint8 = 1
	LockOrBurnMechanismCCTPV2      uint8 = 2
	LockOrBurnMechanismLockRelease uint8 = 3
	LockOrBurnMechanismCCV         uint8 = 4
)

var v162 = semver.MustParse("1.6.2")

// configureCCTPChainRefs holds resolved address refs for ConfigureCCTPChainForLanes.
type configureCCTPChainRefs struct {
	USDCTokenPoolProxy   datastore.AddressRef
	Router               datastore.AddressRef
	CCTPVerifier         datastore.AddressRef
	CCTPVerifierResolver datastore.AddressRef
	CCTPV2WithCCVsPool   datastore.AddressRef
	TokenAdminRegistry   datastore.AddressRef
	CCTPV2TokenPool      datastore.AddressRef
	RegisteredPool       datastore.AddressRef
	CCTPV1TokenPool      datastore.AddressRef
}

var ConfigureCCTPChainForLanes = cldf_ops.NewSequence(
	"configure-cctp-chain-for-lanes",
	semver.MustParse("2.0.0"),
	"Configures the CCTP contracts on a chain for multiple remote chains",
	func(b cldf_ops.Bundle, dep adapters.ConfigureCCTPChainForLanesDeps, input adapters.ConfigureCCTPChainForLanesInput) (output sequences.OnChainOutput, err error) {
		addresses := make([]datastore.AddressRef, 0)
		writes := make([]contract_utils.WriteOutput, 0)
		batchOps := make([]mcms_types.BatchOperation, 0)

		// Resolve chain and validate
		chain, ok := dep.BlockChains.EVMChains()[input.ChainSelector]
		if !ok {
			return sequences.OnChainOutput{}, fmt.Errorf("chain with selector %d not found", input.ChainSelector)
		}
		lockReleaseSelectors := make([]uint64, 0)
		for sel, cfg := range input.RemoteChains {
			if cfg.LockOrBurnMechanism == MechanismLockRelease {
				lockReleaseSelectors = append(lockReleaseSelectors, sel)
			}
		}

		isHomeChain := chain.Selector == chain_selectors.ETHEREUM_MAINNET.Selector || chain.Selector == chain_selectors.ETHEREUM_TESTNET_SEPOLIA.Selector
		if !isHomeChain && len(lockReleaseSelectors) > 0 {
			return sequences.OnChainOutput{}, fmt.Errorf("lock-release configuration is only supported on home chains")
		}
		isHomeChainAndConfigureSiloedPool := isHomeChain && len(lockReleaseSelectors) > 0

		// Auto-resolved per Circle's Fast Transfer source list (see finality_defaults.go):
		// BlockDepth 1 for Fast Transfer chains, wait-for-finality elsewhere. Reconciled on
		// the CCTPVerifier and used as AllowedFinalityConfig on the CCTP-through-CCV pool.
		allowedFinality := defaultAllowedFinalityForChain(chain.Selector)

		// Resolve address refs
		refs, siloedUSDCRef, err := resolveConfigureCCTPChainRefs(dep.DataStore, chain.Selector, isHomeChainAndConfigureSiloedPool, dep.RegisteredPoolRef)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}

		// Build remote chain configs (used by siloed deploy, token pools, and configure token for transfers)
		remoteChainConfigs, err := buildRemoteChainConfigs(dep, input)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}

		// Siloed USDC pool (home chain + lock-release only)
		if isHomeChainAndConfigureSiloedPool {
			siloedRemoteChainConfigs := make(map[uint64]tokens_core.RemoteChainConfig[[]byte, string], len(lockReleaseSelectors))
			for _, sel := range lockReleaseSelectors {
				siloedRemoteChainConfigs[sel] = remoteChainConfigs[sel]
			}
			// Siloed USDC lock release will not be deployed here as it already exists.
			// One lockbox will be deployed per lock-release selector.
			existingAddresses := dep.DataStore.Addresses().Filter(
				datastore.AddressRefByChainSelector(input.ChainSelector),
			)
			siloedLockReleaseReport, err := cldf_ops.ExecuteSequence(b, DeploySiloedUSDCLockRelease, dep.BlockChains, DeploySiloedUSDCLockReleaseInput{
				ChainSelector:             input.ChainSelector,
				USDCToken:                 input.USDCToken,
				SiloedUSDCTokenPool:       siloedUSDCRef.Address,
				LockReleaseChainSelectors: lockReleaseSelectors,
				ExistingAddresses:         existingAddresses,
				RemoteChainConfigs:        siloedRemoteChainConfigs,
			})
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to deploy siloed USDC lock release stack: %w", err)
			}
			addresses = append(addresses, siloedLockReleaseReport.Output.Addresses...)
			batchOps = append(batchOps, siloedLockReleaseReport.Output.BatchOps...)
		}

		cctpVerifierAddress := common.HexToAddress(refs.CCTPVerifier.Address)
		routerAddress := common.HexToAddress(refs.Router.Address)

		// CCTPVerifierResolver: set outbound implementation per remote chain
		outboundImpls := buildVerifierResolverOutboundArgs(input, cctpVerifierAddress)
		if len(outboundImpls) > 0 {
			w, err := applyVerifierResolverOutboundWrites(b, chain, common.HexToAddress(refs.CCTPVerifierResolver.Address), outboundImpls)
			if err != nil {
				return sequences.OnChainOutput{}, err
			}
			writes = append(writes, w...)
		}

		// USDCTokenPoolProxy: lock/burn mechanism per remote chain
		remoteSelectors, mechanisms, err := buildUSDCTokenPoolProxyMechanismArgs(input)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		if len(remoteSelectors) > 0 {
			w, err := applyUSDCTokenPoolProxyMechanismWrites(b, chain, common.HexToAddress(refs.USDCTokenPoolProxy.Address), remoteSelectors, mechanisms)
			if err != nil {
				return sequences.OnChainOutput{}, err
			}
			writes = append(writes, w...)
		}

		// CCTPVerifier: remote chain config (fee, gas, payload) and domain args
		verifierSetDomainArgs, verifierRemoteChainConfigArgs, err := buildCCTPVerifierArgs(dep, input, routerAddress)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		if len(verifierSetDomainArgs) > 0 {
			w, err := applyCCTPVerifierWrites(b, chain, cctpVerifierAddress, verifierSetDomainArgs, verifierRemoteChainConfigArgs)
			if err != nil {
				return sequences.OnChainOutput{}, err
			}
			writes = append(writes, w...)
		}

		finalityWrites, err := applyCCTPVerifierFinality(b, chain, cctpVerifierAddress, allowedFinality)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		writes = append(writes, finalityWrites...)

		// The fast finality fee is only set at deploy time otherwise; a verifier that already exists keeps
		// whatever it was deployed with, so an explicit value is reconciled here.
		// The allowlist admin is reconciled the same way, in the same write.
		var allowlistAdmin *common.Address
		if input.AllowlistAdmin != "" {
			if !common.IsHexAddress(input.AllowlistAdmin) {
				return sequences.OnChainOutput{}, fmt.Errorf("invalid AllowlistAdmin %q on chain %d", input.AllowlistAdmin, chain.Selector)
			}
			addr := common.HexToAddress(input.AllowlistAdmin)
			allowlistAdmin = &addr
		}
		if input.FastFinalityBps != nil || allowlistAdmin != nil {
			dynamicConfigWrites, err := applyCCTPVerifierDynamicConfig(b, chain, cctpVerifierAddress, input.FastFinalityBps, allowlistAdmin)
			if err != nil {
				return sequences.OnChainOutput{}, err
			}
			writes = append(writes, dynamicConfigWrites...)
		}

		// CCTP V2 token pool: set domains
		cctpV2DomainUpdates, err := buildCCTPV2PoolDomainUpdates(dep, input)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		if len(cctpV2DomainUpdates) > 0 {
			w, err := applyCCTPV2PoolSetDomainsWrites(b, chain, common.HexToAddress(refs.CCTPV2TokenPool.Address), cctpV2DomainUpdates)
			if err != nil {
				return sequences.OnChainOutput{}, err
			}
			writes = append(writes, w...)
		}
		cctpV1DomainUpdates, err := buildCCTPV1PoolDomainUpdates(dep, input)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		if len(cctpV1DomainUpdates) > 0 {
			if refs.CCTPV1TokenPool.Address == "" {
				return sequences.OnChainOutput{}, fmt.Errorf("CCTP V1 token pool ref is required when configuring CCTP V1 lanes on chain %d", input.ChainSelector)
			}
			w, err := applyCCTPV1PoolSetDomainsWrites(b, chain, common.HexToAddress(refs.CCTPV1TokenPool.Address), cctpV1DomainUpdates)
			if err != nil {
				return sequences.OnChainOutput{}, err
			}
			writes = append(writes, w...)
		}

		// If a legacy USDCTokenPool v1.6.2 exists on this chain, register each supported
		// remote's USDCTokenPoolProxy on it via usdc_token_pool.AddRemotePool.
		v162Writes, err := addUSDCTokenPoolProxyAsRemotePoolOnLegacyPool(b, chain, dep, input)
		if err != nil {
			return sequences.OnChainOutput{}, err
		}
		writes = append(writes, v162Writes...)

		// Create batch operation from writes
		if len(writes) > 0 {
			batchOpFromWrites, err := contract_utils.NewBatchOperationFromWrites(writes)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to create batch operation from writes: %w", err)
			}
			batchOps = append(batchOps, batchOpFromWrites)
		}

		// Configure remote chains on CCTP V2 token pool (1.6.1 sequence)
		cctpV2TokenPoolAddress := common.HexToAddress(refs.CCTPV2TokenPool.Address)
		for remoteChainSelector, remoteChainConfig := range remoteChainConfigs {
			if !isV2Mechanism(input.RemoteChains[remoteChainSelector].LockOrBurnMechanism) {
				continue
			}
			report, err := cldf_ops.ExecuteSequence(b, v1_6_1_tokens.ConfigureTokenPoolForRemoteChain, chain, v1_6_1_tokens.ConfigureTokenPoolForRemoteChainInput{
				ChainSelector:       input.ChainSelector,
				TokenPoolAddress:    cctpV2TokenPoolAddress,
				RemoteChainSelector: remoteChainSelector,
				RemoteChainConfig:   remoteChainConfig,
			})
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to configure CCTP V2 token pool for remote chain %d: %w", remoteChainSelector, err)
			}
			batchOps = append(batchOps, report.Output.BatchOps...)
		}

		// Configure remote chains on CCTP V1 token pool (1.6.1 sequence).
		cctpV1TokenPoolAddress := common.HexToAddress(refs.CCTPV1TokenPool.Address)
		for remoteChainSelector, remoteChain := range input.RemoteChains {
			if remoteChain.LockOrBurnMechanism != MechanismCCTPV1 {
				continue
			}
			if refs.CCTPV1TokenPool.Address == "" {
				return sequences.OnChainOutput{}, fmt.Errorf("CCTP V1 token pool ref is required when configuring CCTP V1 lanes on chain %d", input.ChainSelector)
			}
			remoteChainConfig, ok := remoteChainConfigs[remoteChainSelector]
			if !ok {
				return sequences.OnChainOutput{}, fmt.Errorf("missing remote chain config for CCTP V1 remote chain %d", remoteChainSelector)
			}
			report, err := cldf_ops.ExecuteSequence(b, v1_6_1_tokens.ConfigureTokenPoolForRemoteChain, chain, v1_6_1_tokens.ConfigureTokenPoolForRemoteChainInput{
				ChainSelector:       input.ChainSelector,
				TokenPoolAddress:    cctpV1TokenPoolAddress,
				RemoteChainSelector: remoteChainSelector,
				RemoteChainConfig:   remoteChainConfig,
			})
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to configure CCTP V1 token pool for remote chain %d: %w", remoteChainSelector, err)
			}
			batchOps = append(batchOps, report.Output.BatchOps...)
		}

		// Proactively configure the CCTP-through-CCV pool for all CCTP-capable remotes.
		// This excludes lock-release lanes, but includes V1/V2 remotes so the CCV pool
		// is ready before proxy routing is switched to CCTP_V2_WITH_CCV.
		cctpThroughCCVRemoteChainConfigs := make(map[uint64]tokens_core.RemoteChainConfig[[]byte, string])
		for remoteChainSelector, remoteChainConfig := range remoteChainConfigs {
			if input.RemoteChains[remoteChainSelector].LockOrBurnMechanism == MechanismLockRelease {
				continue
			}
			cctpThroughCCVRemoteChainConfigs[remoteChainSelector] = remoteChainConfig
		}
		configureTokenForTransfersReport, err := cldf_ops.ExecuteSequence(b, tokens_sequences.ConfigureTokenForTransfers, dep.BlockChains, tokens_core.ConfigureTokenForTransfersInput{
			ChainSelector:            input.ChainSelector,
			TokenAddress:             input.USDCToken,
			TokenPoolAddress:         refs.CCTPV2WithCCVsPool.Address,
			RegistryTokenPoolAddress: refs.RegisteredPool.Address,
			RegistryAddress:          refs.TokenAdminRegistry.Address,
			AllowedFinalityConfig:    allowedFinality,
			RemoteChains:             cctpThroughCCVRemoteChainConfigs,
			// The CCTP-through-CCV pool is not a replacement for the USDCTokenPoolProxy; it is a
			// separate pool that runs alongside the proxy. The upgrade-safety check would incorrectly
			// require cctpThroughCCVRemoteChainConfigs to include lock-release chains, which the CCV
			// pool intentionally does not handle.
			SkipActivePoolSupportedChainsCheck: true,
		})
		if err != nil {
			return sequences.OnChainOutput{}, fmt.Errorf("failed to configure token for transfers: %w", err)
		}
		batchOps = append(batchOps, configureTokenForTransfersReport.Output.BatchOps...)

		// Apply the token transfer fee config on the FeeQuoter for every lane, so the fee logic is
		// the same regardless of USDC type. The v2 pool additionally carries its own per-lane fee
		// config (applied above); the FeeQuoter is always configured so a lane behaves identically
		// whether or not the pool holds the fee.
		feeTokenRef := datastore.AddressRef{ChainSelector: input.ChainSelector, Address: input.USDCToken}
		feeCfgByDst := make(map[uint64]tokens_core.PartialTokenTransferFeeConfig, len(input.RemoteChains))
		for remoteChainSelector, remoteChainConfig := range input.RemoteChains {
			if remoteChainConfig.TokenTransferFeeConfig != nil {
				feeCfgByDst[remoteChainSelector] = *remoteChainConfig.TokenTransferFeeConfig
			}
		}
		if len(feeCfgByDst) > 0 {
			feeBatchOps, _, err := tokens_core.ApplyTokenTransferFeeConfigOnFeeQuoter(
				b,
				dep.BlockChains,
				dep.DataStore,
				input.ChainSelector,
				feeTokenRef,
				feeCfgByDst,
			)
			if err != nil {
				return sequences.OnChainOutput{}, fmt.Errorf("failed to apply token transfer fee configs for chain selector %d: %w", input.ChainSelector, err)
			}
			batchOps = append(batchOps, feeBatchOps...)
		}

		return sequences.OnChainOutput{
			Addresses: addresses,
			BatchOps:  batchOps,
		}, nil
	},
)

// resolveConfigureCCTPChainRefs resolves all address refs needed for ConfigureCCTPChainForLanes.
func resolveConfigureCCTPChainRefs(
	ds datastore.DataStore,
	chainSelector uint64,
	needSiloedUSDC bool,
	registeredPoolRef datastore.AddressRef,
) (configureCCTPChainRefs, *datastore.AddressRef, error) {
	refs := configureCCTPChainRefs{}
	var err error
	refs.USDCTokenPoolProxy, err = datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
		Type:    datastore.ContractType(usdc_token_pool_proxy.ContractType),
		Version: usdc_token_pool_proxy.Version,
	}, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find USDCTokenPoolProxy ref on chain %d: %w", chainSelector, err)
	}
	refs.Router, err = datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
		Type:    datastore.ContractType(router.ContractType),
		Version: router.Version,
	}, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find Router ref on chain %d: %w", chainSelector, err)
	}
	refs.CCTPVerifier, err = datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
		Type:    datastore.ContractType(cctp_verifier.ContractType),
		Version: cctp_verifier.Version,
	}, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find CCTPVerifier ref on chain %d: %w", chainSelector, err)
	}
	refs.CCTPVerifierResolver, err = datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
		Type:    datastore.ContractType(versioned_verifier_resolver.CCTPVerifierResolverType),
		Version: versioned_verifier_resolver.Version,
	}, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find CCTPVerifierResolver ref on chain %d: %w", chainSelector, err)
	}
	refs.CCTPV2WithCCVsPool, err = datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
		Type:    datastore.ContractType(cctp_through_ccv_token_pool.ContractType),
		Version: cctp_through_ccv_token_pool.Version,
	}, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find CCTPTokenPool ref on chain %d: %w", chainSelector, err)
	}
	refs.TokenAdminRegistry, err = datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
		Type:    datastore.ContractType(token_admin_registry.ContractType),
		Version: token_admin_registry.Version,
	}, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find TokenAdminRegistry ref on chain %d: %w", chainSelector, err)
	}
	refs.CCTPV2TokenPool, err = datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
		Type:    datastore.ContractType(usdc_token_pool_cctp_v2.ContractType),
		Version: usdc_token_pool_cctp_v2.Version,
	}, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find CCTP V2 token pool ref on chain %d: %w", chainSelector, err)
	}
	refs.RegisteredPool, err = datastore_utils.FindAndFormatRef(ds, registeredPoolRef, chainSelector, datastore_utils.FullRef)
	if err != nil {
		return refs, nil, fmt.Errorf("failed to find RegisteredPool ref on chain %d: %w", chainSelector, err)
	}
	cctpV1PoolRefs := ds.Addresses().Filter(
		datastore.AddressRefByChainSelector(chainSelector),
		datastore.AddressRefByType(datastore.ContractType(cctpV1ContractType)),
		datastore.AddressRefByVersion(cctpV1Version),
	)
	if len(cctpV1PoolRefs) > 1 {
		return refs, nil, fmt.Errorf("expected at most 1 CCTP V1 token pool ref on chain %d, found %d", chainSelector, len(cctpV1PoolRefs))
	}
	if len(cctpV1PoolRefs) == 1 {
		refs.CCTPV1TokenPool = cctpV1PoolRefs[0]
	}
	var siloedRef *datastore.AddressRef
	if needSiloedUSDC {
		siloed, err := datastore_utils.FindAndFormatRef(ds, datastore.AddressRef{
			Type:    datastore.ContractType(siloed_usdc_token_pool.ContractType),
			Version: siloed_usdc_token_pool.Version,
		}, chainSelector, datastore_utils.FullRef)
		if err != nil {
			return refs, nil, fmt.Errorf("failed to find siloed USDC token pool ref on chain %d: %w", chainSelector, err)
		}
		siloedRef = &siloed
	}
	return refs, siloedRef, nil
}

// addUSDCTokenPoolProxyAsRemotePoolOnLegacyPool registers each remote chain's USDCTokenPoolProxy
// on the legacy USDCTokenPool v1.6.2 via usdc_token_pool.AddRemotePool.
// Skips when there is no v1.6.2 pool on this chain (net new lane), the remote chain has no deployed
// USDCTokenPoolProxy v2.0.0 yet, the remote chain is not yet supported on the v1.6.2 pool, or the
// proxy is already listed as a remote pool.
func addUSDCTokenPoolProxyAsRemotePoolOnLegacyPool(
	b cldf_ops.Bundle,
	chain evm.Chain,
	dep adapters.ConfigureCCTPChainForLanesDeps,
	input adapters.ConfigureCCTPChainForLanesInput,
) ([]contract_utils.WriteOutput, error) {
	refs := dep.DataStore.Addresses().Filter(
		datastore.AddressRefByChainSelector(input.ChainSelector),
		datastore.AddressRefByType(datastore.ContractType(usdc_token_pool.ContractType)),
		datastore.AddressRefByVersion(v162),
	)
	if len(refs) == 0 {
		return nil, nil
	}
	if len(refs) > 1 {
		return nil, fmt.Errorf("expected at most one USDCTokenPool v%s on chain %d, found %d", v162.String(), input.ChainSelector, len(refs))
	}
	localV162 := common.HexToAddress(refs[0].Address)

	supportedChainsReport, err := cldf_ops.ExecuteOperation[contract_utils.FunctionInput[struct{}], []uint64, evm.Chain](
		b, evm_token_pool.GetSupportedChains, chain, contract_utils.FunctionInput[struct{}]{
			ChainSelector: input.ChainSelector,
			Address:       localV162,
		})
	if err != nil {
		return nil, fmt.Errorf("getSupportedChains on USDCTokenPool v1.6.2 %s: %w", localV162.Hex(), err)
	}
	supportedChains := supportedChainsReport.Output

	var writes []contract_utils.WriteOutput
	for remoteSel := range input.RemoteChains {
		if !slices.Contains(supportedChains, remoteSel) {
			continue
		}
		remoteProxyRefs := dep.DataStore.Addresses().Filter(
			datastore.AddressRefByChainSelector(remoteSel),
			datastore.AddressRefByType(datastore.ContractType(usdc_token_pool_proxy.ContractType)),
			datastore.AddressRefByVersion(usdc_token_pool_proxy.Version),
		)
		if len(remoteProxyRefs) == 0 {
			continue
		}
		if len(remoteProxyRefs) > 1 {
			return nil, fmt.Errorf("expected at most one USDCTokenPoolProxy v%s on chain %d, found %d", usdc_token_pool_proxy.Version.String(), remoteSel, len(remoteProxyRefs))
		}
		remoteProxyAddress := common.HexToAddress(remoteProxyRefs[0].Address)

		w, err := maybeAddRemotePoolUSDCTokenPoolV162(b, chain, input.ChainSelector, localV162, remoteSel, common.LeftPadBytes(remoteProxyAddress.Bytes(), 32))
		if err != nil {
			return nil, err
		}
		if w.ChainSelector != 0 {
			writes = append(writes, w)
		}
	}
	return writes, nil
}

func maybeAddRemotePoolUSDCTokenPoolV162(
	b cldf_ops.Bundle,
	chain evm.Chain,
	chainSelector uint64,
	localPool common.Address,
	remoteChainSelector uint64,
	remotePoolPadded []byte,
) (contract_utils.WriteOutput, error) {
	poolsRep, err := cldf_ops.ExecuteOperation[contract_utils.FunctionInput[uint64], [][]byte, evm.Chain](
		b, evm_token_pool.GetRemotePools, chain, contract_utils.FunctionInput[uint64]{
			ChainSelector: chainSelector,
			Address:       localPool,
			Args:          remoteChainSelector,
		})
	if err != nil {
		return contract_utils.WriteOutput{}, fmt.Errorf("getRemotePools on USDCTokenPool v1.6.2 %s for remote %d: %w", localPool.Hex(), remoteChainSelector, err)
	}
	if slices.ContainsFunc(poolsRep.Output, func(p []byte) bool { return bytes.Equal(p, remotePoolPadded) }) {
		return contract_utils.WriteOutput{}, nil
	}
	addRep, err := cldf_ops.ExecuteOperation[contract_utils.FunctionInput[usdc_token_pool.AddRemotePoolArgs], contract_utils.WriteOutput, evm.Chain](
		b, usdc_token_pool.AddRemotePool, chain, contract_utils.FunctionInput[usdc_token_pool.AddRemotePoolArgs]{
			ChainSelector: chainSelector,
			Address:       localPool,
			Args: usdc_token_pool.AddRemotePoolArgs{
				RemoteChainSelector: remoteChainSelector,
				RemotePoolAddress:   remotePoolPadded,
			},
		})
	if err != nil {
		return contract_utils.WriteOutput{}, fmt.Errorf("addRemotePool on USDCTokenPool v1.6.2 %s for remote %d: %w", localPool.Hex(), remoteChainSelector, err)
	}
	return addRep.Output, nil
}

// buildRemoteChainConfigs builds the remote chain config map used by token pools and configure-token-for-transfers.
func buildRemoteChainConfigs(dep adapters.ConfigureCCTPChainForLanesDeps, input adapters.ConfigureCCTPChainForLanesInput) (map[uint64]tokens_core.RemoteChainConfig[[]byte, string], error) {
	configs := make(map[uint64]tokens_core.RemoteChainConfig[[]byte, string], len(input.RemoteChains))
	for remoteChainSelector, remoteChain := range input.RemoteChains {
		remotePoolAddress, err := dep.RemoteChains[remoteChainSelector].PoolAddress(dep.DataStore, dep.BlockChains, remoteChainSelector, dep.RemoteRegisteredPoolRefs[remoteChainSelector])
		if err != nil {
			return nil, fmt.Errorf("failed to get remote pool address: %w", err)
		}
		remoteTokenAddress, err := dep.RemoteChains[remoteChainSelector].TokenAddress(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, fmt.Errorf("failed to get remote token address: %w", err)
		}

		configs[remoteChainSelector] = tokens_core.RemoteChainConfig[[]byte, string]{
			RemotePool:                common.LeftPadBytes(remotePoolAddress, 32),
			RemoteToken:               common.LeftPadBytes(remoteTokenAddress, 32),
			TokenTransferFeeConfig:    remoteChain.TokenTransferFeeConfig,
			OutboundRateLimiterConfig: &remoteChain.OutboundRateLimiterConfig,
			InboundRateLimiterConfig:  &remoteChain.InboundRateLimiterConfig,
		}
	}
	return configs, nil
}

// buildVerifierResolverOutboundArgs builds outbound implementation args for the CCTPVerifierResolver.
// Includes every CCTP-capable remote (V1, V2, V2_WITH_CCV) and excludes lock-release lanes, matching the
// set of chains preconfigured on the CCTP-through-CCV pool. This keeps CCTPThroughCCVTokenPool.getTokenTransferFeeConfig
// from reverting on V1 remotes before proxy routing is switched to CCTP_V2_WITH_CCV.
func buildVerifierResolverOutboundArgs(input adapters.ConfigureCCTPChainForLanesInput, cctpVerifierAddress common.Address) []versioned_verifier_resolver.OutboundImplementationArgs {
	out := make([]versioned_verifier_resolver.OutboundImplementationArgs, 0, len(input.RemoteChains))
	for remoteChainSelector, remoteChain := range input.RemoteChains {
		if remoteChain.LockOrBurnMechanism == MechanismLockRelease {
			continue
		}
		out = append(out, versioned_verifier_resolver.OutboundImplementationArgs{
			DestChainSelector: remoteChainSelector,
			Verifier:          cctpVerifierAddress,
		})
	}
	return out
}

// buildUSDCTokenPoolProxyMechanismArgs builds remote chain selectors and lock/burn mechanisms for the USDCTokenPoolProxy.
func buildUSDCTokenPoolProxyMechanismArgs(input adapters.ConfigureCCTPChainForLanesInput) (remoteChainSelectors []uint64, mechanisms []uint8, err error) {
	remoteChainSelectors = make([]uint64, 0, len(input.RemoteChains))
	mechanisms = make([]uint8, 0, len(input.RemoteChains))
	for remoteChainSelector, remoteChain := range input.RemoteChains {
		mechanism, err := convertMechanismToUint8(remoteChain.LockOrBurnMechanism)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to convert lock or burn mechanism to uint8: %w", err)
		}
		remoteChainSelectors = append(remoteChainSelectors, remoteChainSelector)
		mechanisms = append(mechanisms, mechanism)
	}
	return remoteChainSelectors, mechanisms, nil
}

// buildCCTPVerifierArgs builds set-domain args and remote-chain-config args for the CCTPVerifier.
// allowedCallerOnSource is the current chain's verifier (source chain when sending to remote).
func buildCCTPVerifierArgs(dep adapters.ConfigureCCTPChainForLanesDeps, input adapters.ConfigureCCTPChainForLanesInput, routerAddress common.Address) ([]cctp_verifier.SetDomainArgs, []cctp_verifier.RemoteChainConfigArgs, error) {
	setDomainArgs := make([]cctp_verifier.SetDomainArgs, 0)
	remoteChainConfigArgs := make([]cctp_verifier.RemoteChainConfigArgs, 0)
	for remoteChainSelector, remoteChain := range input.RemoteChains {
		if dep.RemoteChains[remoteChainSelector].USDCType() == adapters.NonCanonical {
			// Non-canonical USDC chains do not support CCTP, so we don't need to perform any CCTP-specific operations.
			continue
		}
		allowedCallerOnDest, err := dep.RemoteChains[remoteChainSelector].CCTPV2AllowedCallerOnDest(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, nil, err
		}
		mintRecipientOnDest, err := dep.RemoteChains[remoteChainSelector].MintRecipientOnDest(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, nil, err
		}
		allowedCallerOnSource, err := dep.RemoteChains[remoteChainSelector].AllowedCallerOnSource(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, nil, err
		}
		allowedCallerOnDest = common.LeftPadBytes(allowedCallerOnDest, 32)
		allowedCallerOnSource = common.LeftPadBytes(allowedCallerOnSource, 32)
		mintRecipientOnDest = common.LeftPadBytes(mintRecipientOnDest, 32)
		var allowedCallerOnDestBytes32, allowedCallerOnSourceBytes32, mintRecipientOnDestBytes32 [32]byte
		copy(allowedCallerOnDestBytes32[32-len(allowedCallerOnDest):], allowedCallerOnDest)
		copy(allowedCallerOnSourceBytes32[32-len(allowedCallerOnSource):], allowedCallerOnSource)
		copy(mintRecipientOnDestBytes32[32-len(mintRecipientOnDest):], mintRecipientOnDest)
		setDomainArgs = append(setDomainArgs, cctp_verifier.SetDomainArgs{
			AllowedCallerOnDest:   allowedCallerOnDestBytes32,
			AllowedCallerOnSource: allowedCallerOnSourceBytes32,
			MintRecipientOnDest:   mintRecipientOnDestBytes32,
			DomainIdentifier:      remoteChain.DomainIdentifier,
			Enabled:               true,
			ChainSelector:         remoteChainSelector,
		})
		remoteChainConfigArgs = append(remoteChainConfigArgs, cctp_verifier.RemoteChainConfigArgs{
			Router:              routerAddress,
			RemoteChainSelector: remoteChainSelector,
			FeeUSDCents:         remoteChain.FeeUSDCents,
			GasForVerification:  remoteChain.GasForVerification,
			PayloadSizeBytes:    remoteChain.PayloadSizeBytes,
		})
	}
	return setDomainArgs, remoteChainConfigArgs, nil
}

// buildCCTPV2PoolDomainUpdates builds domain updates for the CCTP V2 token pool.
func buildCCTPV2PoolDomainUpdates(dep adapters.ConfigureCCTPChainForLanesDeps, input adapters.ConfigureCCTPChainForLanesInput) ([]usdc_token_pool_cctp_v2.DomainUpdate, error) {
	out := make([]usdc_token_pool_cctp_v2.DomainUpdate, 0)
	for remoteChainSelector, remoteChain := range input.RemoteChains {
		if dep.RemoteChains[remoteChainSelector].USDCType() == adapters.NonCanonical {
			// Non-canonical USDC chains do not support CCTP, so we don't need to perform any CCTP-specific operations.
			continue
		}
		if !isV2Mechanism(remoteChain.LockOrBurnMechanism) {
			continue
		}
		allowedCallerOnDest, err := dep.RemoteChains[remoteChainSelector].CCTPV2AllowedCallerOnDest(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, fmt.Errorf("failed to get allowed caller on dest: %w", err)
		}
		mintRecipientOnDest, err := dep.RemoteChains[remoteChainSelector].MintRecipientOnDest(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, fmt.Errorf("failed to get mint recipient on dest: %w", err)
		}
		allowedCallerOnDest = common.LeftPadBytes(allowedCallerOnDest, 32)
		mintRecipientOnDest = common.LeftPadBytes(mintRecipientOnDest, 32)
		var allowedCallerBytes32, mintRecipientBytes32 [32]byte
		copy(allowedCallerBytes32[32-len(allowedCallerOnDest):], allowedCallerOnDest)
		copy(mintRecipientBytes32[32-len(mintRecipientOnDest):], mintRecipientOnDest)
		out = append(out, usdc_token_pool_cctp_v2.DomainUpdate{
			AllowedCaller:     allowedCallerBytes32,
			MintRecipient:     mintRecipientBytes32,
			DomainIdentifier:  remoteChain.DomainIdentifier,
			DestChainSelector: remoteChainSelector,
			Enabled:           true,
		})
	}
	return out, nil
}

// buildCCTPV1PoolDomainUpdates builds domain updates for the CCTP V1 token pool.
// Only chains configured with CCTP_V1 mechanism are included.
func buildCCTPV1PoolDomainUpdates(dep adapters.ConfigureCCTPChainForLanesDeps, input adapters.ConfigureCCTPChainForLanesInput) ([]usdc_token_pool.DomainUpdate, error) {
	out := make([]usdc_token_pool.DomainUpdate, 0)
	for remoteChainSelector, remoteChain := range input.RemoteChains {
		if dep.RemoteChains[remoteChainSelector].USDCType() == adapters.NonCanonical {
			// Non-canonical USDC chains do not support CCTP, so we don't need to perform any CCTP-specific operations.
			continue
		}
		if remoteChain.LockOrBurnMechanism != MechanismCCTPV1 {
			continue
		}
		allowedCallerOnDest, err := dep.RemoteChains[remoteChainSelector].CCTPV1AllowedCallerOnDest(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, fmt.Errorf("failed to get allowed caller on dest: %w", err)
		}
		mintRecipientOnDest, err := dep.RemoteChains[remoteChainSelector].MintRecipientOnDest(dep.DataStore, dep.BlockChains, remoteChainSelector)
		if err != nil {
			return nil, fmt.Errorf("failed to get mint recipient on dest: %w", err)
		}
		allowedCallerOnDest = common.LeftPadBytes(allowedCallerOnDest, 32)
		mintRecipientOnDest = common.LeftPadBytes(mintRecipientOnDest, 32)
		var allowedCallerBytes32, mintRecipientBytes32 [32]byte
		copy(allowedCallerBytes32[32-len(allowedCallerOnDest):], allowedCallerOnDest)
		copy(mintRecipientBytes32[32-len(mintRecipientOnDest):], mintRecipientOnDest)
		out = append(out, usdc_token_pool.DomainUpdate{
			AllowedCaller:     allowedCallerBytes32,
			MintRecipient:     mintRecipientBytes32,
			DomainIdentifier:  remoteChain.DomainIdentifier,
			DestChainSelector: remoteChainSelector,
			Enabled:           true,
		})
	}
	return out, nil
}

// applyVerifierResolverOutboundWrites sets the outbound implementation on the CCTPVerifierResolver,
// skipping entries that are already at the desired state.
func applyVerifierResolverOutboundWrites(b cldf_ops.Bundle, chain evm.Chain, resolverAddress common.Address, args []versioned_verifier_resolver.OutboundImplementationArgs) ([]contract_utils.WriteOutput, error) {
	currentReport, err := cldf_ops.ExecuteOperation(b, versioned_verifier_resolver.GetAllOutboundImplementations, chain, contract_utils.FunctionInput[any]{
		ChainSelector: chain.Selector,
		Address:       resolverAddress,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get outbound implementations from CCTPVerifierResolver: %w", err)
	}
	existing := make(map[uint64]common.Address, len(currentReport.Output))
	for _, impl := range currentReport.Output {
		existing[impl.DestChainSelector] = impl.Verifier
	}
	toApply := make([]versioned_verifier_resolver.OutboundImplementationArgs, 0, len(args))
	for _, arg := range args {
		if v, ok := existing[arg.DestChainSelector]; ok && v == arg.Verifier {
			continue
		}
		toApply = append(toApply, arg)
	}
	if len(toApply) == 0 {
		return nil, nil
	}
	report, err := cldf_ops.ExecuteOperation(b, versioned_verifier_resolver.ApplyOutboundImplementationUpdates, chain, contract_utils.FunctionInput[[]versioned_verifier_resolver.OutboundImplementationArgs]{
		ChainSelector: chain.Selector,
		Address:       resolverAddress,
		Args:          toApply,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to set outbound implementation on CCTPVerifierResolver: %w", err)
	}
	return []contract_utils.WriteOutput{report.Output}, nil
}

// applyUSDCTokenPoolProxyMechanismWrites updates lock/burn mechanisms on the USDCTokenPoolProxy,
// skipping selectors whose on-chain mechanism already matches the desired value.
func applyUSDCTokenPoolProxyMechanismWrites(b cldf_ops.Bundle, chain evm.Chain, proxyAddress common.Address, remoteChainSelectors []uint64, mechanisms []uint8) ([]contract_utils.WriteOutput, error) {
	toUpdateSelectors := make([]uint64, 0, len(remoteChainSelectors))
	toUpdateMechanisms := make([]uint8, 0, len(mechanisms))
	for i, sel := range remoteChainSelectors {
		currentReport, err := cldf_ops.ExecuteOperation(b, usdc_token_pool_proxy.GetLockOrBurnMechanism, chain, contract_utils.FunctionInput[uint64]{
			ChainSelector: chain.Selector,
			Address:       proxyAddress,
			Args:          sel,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get lock or burn mechanism for remote chain %d: %w", sel, err)
		}
		if currentReport.Output == mechanisms[i] {
			continue
		}
		toUpdateSelectors = append(toUpdateSelectors, sel)
		toUpdateMechanisms = append(toUpdateMechanisms, mechanisms[i])
	}
	if len(toUpdateSelectors) == 0 {
		return nil, nil
	}
	report, err := cldf_ops.ExecuteOperation(b, usdc_token_pool_proxy.UpdateLockOrBurnMechanisms, chain, contract_utils.FunctionInput[usdc_token_pool_proxy.UpdateLockOrBurnMechanismsArgs]{
		ChainSelector: chain.Selector,
		Address:       proxyAddress,
		Args: usdc_token_pool_proxy.UpdateLockOrBurnMechanismsArgs{
			RemoteChainSelectors: toUpdateSelectors,
			Mechanisms:           toUpdateMechanisms,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to update lock or burn mechanisms on USDCTokenPoolProxy: %w", err)
	}
	return []contract_utils.WriteOutput{report.Output}, nil
}

// applyCCTPVerifierWrites applies remote chain config and set-domains on the CCTPVerifier,
// skipping entries whose on-chain state already matches the desired config.
func applyCCTPVerifierWrites(b cldf_ops.Bundle, chain evm.Chain, verifierAddress common.Address, setDomainArgs []cctp_verifier.SetDomainArgs, remoteChainConfigArgs []cctp_verifier.RemoteChainConfigArgs) ([]contract_utils.WriteOutput, error) {
	writes := make([]contract_utils.WriteOutput, 0)

	toUpdateConfigs := make([]cctp_verifier.RemoteChainConfigArgs, 0, len(remoteChainConfigArgs))
	for _, arg := range remoteChainConfigArgs {
		currentReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.GetRemoteChainConfig, chain, contract_utils.FunctionInput[uint64]{
			ChainSelector: chain.Selector,
			Address:       verifierAddress,
			Args:          arg.RemoteChainSelector,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get remote chain config for selector %d from CCTPVerifier: %w", arg.RemoteChainSelector, err)
		}
		current := currentReport.Output.RemoteChainConfig
		if current.Router != arg.Router ||
			current.FeeUSDCents != arg.FeeUSDCents ||
			current.GasForVerification != arg.GasForVerification ||
			current.PayloadSizeBytes != arg.PayloadSizeBytes {
			toUpdateConfigs = append(toUpdateConfigs, arg)
		}
	}
	if len(toUpdateConfigs) > 0 {
		remoteConfigReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.ApplyRemoteChainConfigUpdates, chain, contract_utils.FunctionInput[[]cctp_verifier.RemoteChainConfigArgs]{
			ChainSelector: chain.Selector,
			Address:       verifierAddress,
			Args:          toUpdateConfigs,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to apply remote chain config updates on CCTPVerifier: %w", err)
		}
		writes = append(writes, remoteConfigReport.Output)
	}

	toUpdateDomains := make([]cctp_verifier.SetDomainArgs, 0, len(setDomainArgs))
	for _, arg := range setDomainArgs {
		currentReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.GetDomain, chain, contract_utils.FunctionInput[uint64]{
			ChainSelector: chain.Selector,
			Address:       verifierAddress,
			Args:          arg.ChainSelector,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get domain for chain %d from CCTPVerifier: %w", arg.ChainSelector, err)
		}
		current := currentReport.Output
		if current.AllowedCallerOnDest != arg.AllowedCallerOnDest ||
			current.AllowedCallerOnSource != arg.AllowedCallerOnSource ||
			current.MintRecipientOnDest != arg.MintRecipientOnDest ||
			current.DomainIdentifier != arg.DomainIdentifier ||
			current.Enabled != arg.Enabled {
			toUpdateDomains = append(toUpdateDomains, arg)
		}
	}
	if len(toUpdateDomains) > 0 {
		domainsReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.SetDomains, chain, contract_utils.FunctionInput[[]cctp_verifier.SetDomainArgs]{
			ChainSelector: chain.Selector,
			Address:       verifierAddress,
			Args:          toUpdateDomains,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to set domains on CCTPVerifier: %w", err)
		}
		writes = append(writes, domainsReport.Output)
	}

	return writes, nil
}

// applyCCTPVerifierFinality applies the CCTPVerifier's allowed-finality bitmask with
// the requested config.
func applyCCTPVerifierFinality(b cldf_ops.Bundle, chain evm.Chain, verifierAddress common.Address, allowedFinality finality.Config) ([]contract_utils.WriteOutput, error) {
	desiredFinality := allowedFinality.Raw()
	currentFinalityReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.GetAllowedFinalityConfig, chain, contract_utils.FunctionInput[struct{}]{
		ChainSelector: chain.Selector,
		Address:       verifierAddress,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get allowed finality config from CCTPVerifier: %w", err)
	}
	if currentFinalityReport.Output == desiredFinality {
		return nil, nil
	}
	setFinalityReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.SetAllowedFinalityConfig, chain, contract_utils.FunctionInput[[4]byte]{
		ChainSelector: chain.Selector,
		Address:       verifierAddress,
		Args:          desiredFinality,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to set allowed finality config on CCTPVerifier: %w", err)
	}
	return []contract_utils.WriteOutput{setFinalityReport.Output}, nil
}

// applyCCTPVerifierDynamicConfig sets the CCTPVerifier's fast finality fee (in basis points) and allowlist admin
// when they differ from the ones on chain; a nil value leaves that field alone. The rest of the dynamic config is
// read back and written unchanged, because setDynamicConfig replaces the whole struct.
func applyCCTPVerifierDynamicConfig(b cldf_ops.Bundle, chain evm.Chain, verifierAddress common.Address, fastFinalityBps *uint16, allowlistAdmin *common.Address) ([]contract_utils.WriteOutput, error) {
	currentReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.GetDynamicConfig, chain, contract_utils.FunctionInput[struct{}]{
		ChainSelector: chain.Selector,
		Address:       verifierAddress,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get dynamic config from CCTPVerifier: %w", err)
	}
	return desiredDynamicConfigWrites(b, chain, verifierAddress, currentReport.Output, fastFinalityBps, allowlistAdmin)
}

// desiredDynamicConfigWrites returns the write that moves the dynamic config to the desired fast finality fee and
// allowlist admin, or none when it already is there.
func desiredDynamicConfigWrites(b cldf_ops.Bundle, chain evm.Chain, verifierAddress common.Address, current cctp_verifier.DynamicConfig, fastFinalityBps *uint16, allowlistAdmin *common.Address) ([]contract_utils.WriteOutput, error) {
	next := current
	if fastFinalityBps != nil {
		next.FastFinalityBps = *fastFinalityBps
	}
	if allowlistAdmin != nil {
		next.AllowlistAdmin = *allowlistAdmin
	}
	if next == current {
		return nil, nil
	}
	setReport, err := cldf_ops.ExecuteOperation(b, cctp_verifier.SetDynamicConfig, chain, contract_utils.FunctionInput[cctp_verifier.DynamicConfig]{
		ChainSelector: chain.Selector,
		Address:       verifierAddress,
		Args:          next,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to set dynamic config on CCTPVerifier: %w", err)
	}
	return []contract_utils.WriteOutput{setReport.Output}, nil
}

// applyCCTPV2PoolSetDomainsWrites sets domains on the CCTP V2 token pool,
// skipping entries whose on-chain state already matches the desired config.
func applyCCTPV2PoolSetDomainsWrites(b cldf_ops.Bundle, chain evm.Chain, poolAddress common.Address, domainUpdates []usdc_token_pool_cctp_v2.DomainUpdate) ([]contract_utils.WriteOutput, error) {
	toUpdate := make([]usdc_token_pool_cctp_v2.DomainUpdate, 0, len(domainUpdates))
	for _, update := range domainUpdates {
		currentReport, err := cldf_ops.ExecuteOperation(b, usdc_token_pool_cctp_v2.GetDomain, chain, contract_utils.FunctionInput[uint64]{
			ChainSelector: chain.Selector,
			Address:       poolAddress,
			Args:          update.DestChainSelector,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get domain for chain %d from CCTP V2 token pool: %w", update.DestChainSelector, err)
		}
		current := currentReport.Output
		if current.AllowedCaller == update.AllowedCaller &&
			current.MintRecipient == update.MintRecipient &&
			current.DomainIdentifier == update.DomainIdentifier &&
			current.Enabled == update.Enabled {
			continue
		}
		toUpdate = append(toUpdate, update)
	}
	if len(toUpdate) == 0 {
		return nil, nil
	}
	report, err := cldf_ops.ExecuteOperation(b, usdc_token_pool_cctp_v2.SetDomains, chain, contract_utils.FunctionInput[[]usdc_token_pool_cctp_v2.DomainUpdate]{
		ChainSelector: chain.Selector,
		Address:       poolAddress,
		Args:          toUpdate,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to set domains on CCTP V2 token pool: %w", err)
	}
	return []contract_utils.WriteOutput{report.Output}, nil
}

// applyCCTPV1PoolSetDomainsWrites sets domains on the CCTP V1 token pool,
// skipping entries whose on-chain state already matches the desired config.
func applyCCTPV1PoolSetDomainsWrites(b cldf_ops.Bundle, chain evm.Chain, poolAddress common.Address, domainUpdates []usdc_token_pool.DomainUpdate) ([]contract_utils.WriteOutput, error) {
	toUpdate := make([]usdc_token_pool.DomainUpdate, 0, len(domainUpdates))
	for _, update := range domainUpdates {
		currentReport, err := cldf_ops.ExecuteOperation(b, usdc_token_pool.GetDomain, chain, contract_utils.FunctionInput[uint64]{
			ChainSelector: chain.Selector,
			Address:       poolAddress,
			Args:          update.DestChainSelector,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get domain for chain %d from CCTP V1 token pool: %w", update.DestChainSelector, err)
		}
		current := currentReport.Output
		if current.AllowedCaller == update.AllowedCaller &&
			current.MintRecipient == update.MintRecipient &&
			current.DomainIdentifier == update.DomainIdentifier &&
			current.Enabled == update.Enabled {
			continue
		}
		toUpdate = append(toUpdate, update)
	}
	if len(toUpdate) == 0 {
		return nil, nil
	}
	report, err := cldf_ops.ExecuteOperation(b, usdc_token_pool.SetDomains, chain, contract_utils.FunctionInput[[]usdc_token_pool.DomainUpdate]{
		ChainSelector: chain.Selector,
		Address:       poolAddress,
		Args:          toUpdate,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to set domains on CCTP V1 token pool: %w", err)
	}
	return []contract_utils.WriteOutput{report.Output}, nil
}

func convertMechanismToUint8(mechanism string) (uint8, error) {
	switch mechanism {
	case MechanismCCTPV1:
		return LockOrBurnMechanismCCTPV1, nil
	case MechanismCCTPV2:
		return LockOrBurnMechanismCCTPV2, nil
	case MechanismLockRelease:
		return LockOrBurnMechanismLockRelease, nil
	case MechanismCCTPV2WithCCV:
		return LockOrBurnMechanismCCV, nil
	default:
		return 0, fmt.Errorf("invalid mechanism, must be %s, %s, %s, or %s: %s", MechanismCCTPV1, MechanismCCTPV2, MechanismLockRelease, MechanismCCTPV2WithCCV, mechanism)
	}
}

func isV2Mechanism(mechanism string) bool {
	return mechanism == MechanismCCTPV2 || mechanism == MechanismCCTPV2WithCCV
}
