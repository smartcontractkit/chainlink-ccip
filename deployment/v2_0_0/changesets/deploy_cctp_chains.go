package changesets

import (
	"fmt"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	"github.com/gagliardetto/solana-go"
	chain_selectors "github.com/smartcontractkit/chain-selectors"

	mcms_types "github.com/smartcontractkit/mcms/types"

	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"

	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/adapters"
	"github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/config"
)

// CCTPChainConfig specifies configuration required for a chain to deploy CCTP.
type CCTPChainConfig struct {
	// TokenMessengerV1 is the address of the CCTP v1 TokenMessenger contract.
	TokenMessengerV1 string
	// DisableCCTPV1 keeps CCTP V1 off: TokenMessengerV1 is not defaulted and must be empty.
	DisableCCTPV1 bool
	// TokenMessengerV2 is the address of the CCTP v2 TokenMessenger contract.
	TokenMessengerV2 string
	// USDCToken is the address of the USDCToken contract.
	USDCToken string
	// DeployerContract is a contract that can be used to deploy other contracts.
	// i.e. A CREATE2Factory contract on Ethereum can enable consistent deployments.
	DeployerContract string
	// FastFinalityBps are the basis points charged for fast finality.
	FastFinalityBps uint16
	// AllowlistAdmin is the address allowed, besides the owner, to edit the CCTP verifier's allowlists.
	// Optional: empty leaves the value the chain's CCTP verifier has now.
	AllowlistAdmin string
	// StorageLocations is the set of storage locations for the CCTPVerifier contract.
	StorageLocations []string
	// FeeAggregator is the address to which fees are withdrawn.
	FeeAggregator string
	// RemoteChains is the set of remote chains to configure.
	RemoteChains map[uint64]adapters.RemoteCCTPChainConfig
	// USDCType specifies the type of the USDC on the chain.
	USDCType adapters.USDCType
	// TokenDecimals is the number of decimals of the USDC on the chain.
	TokenDecimals uint8
	// SkipOwnershipTransfer leaves the CCTP contracts deployed by this changeset on the
	// deployer key instead of transferring ownership to the MCMS timelock.
	SkipOwnershipTransfer bool
}

// DeployCCTPChainsConfig is the configuration for the DeployCCTPChains changeset.
type DeployCCTPChainsConfig struct {
	// Chains specifies the chains to deploy CCTP to.
	Chains map[uint64]CCTPChainConfig
	// MCMS configures the resulting proposal.
	MCMS *mcms.Input
}

// DeployCCTPChains returns a changeset that deploys CCTP contracts on chains.
func DeployCCTPChains(cctpChainRegistry *adapters.CCTPChainRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) cldf.ChangeSetV2[DeployCCTPChainsConfig] {
	return cldf.CreateChangeSet(makeApplyDeployCCTPChains(cctpChainRegistry, mcmsRegistry), makeVerifyDeployCCTPChains(cctpChainRegistry, mcmsRegistry))
}

// lockReleaseMechanism is the LockOrBurnMechanism value for lock/release lanes. These
// are not native CCTP connections, so they are excluded from the native CCTP defaults.
const lockReleaseMechanism = "LOCK_RELEASE"

// create2FactoryContractType and create2FactoryVersion identify the CREATE2Factory
// deployment in the datastore used as the default DeployerContract.
const create2FactoryContractType = datastore.ContractType("CREATE2Factory")

var create2FactoryVersion = semver.MustParse("2.0.0")

// applyCCTPDefaults fills in any unset CCTPChainConfig fields with the
// Circle-defined defaults for the chain and its remote chains, defaults
// FeeAggregator to the chain's deployer key when the environment provides one,
// and resolves the DeployerContract from the datastore when omitted. Values that
// are explicitly provided take precedence, which allows test environments with
// their own chain selectors and mock CCTP/USDC contracts to override them. Fields
// for which no default exists are left unchanged.
func applyCCTPDefaults(blockChains cldf_chain.BlockChains, ds datastore.DataStore, cfg DeployCCTPChainsConfig) DeployCCTPChainsConfig {
	chains := make(map[uint64]CCTPChainConfig, len(cfg.Chains))
	for chainSel, chainCfg := range cfg.Chains {
		normalized := withCCTPChainDefaults(blockChains, chainSel, chainCfg)
		if normalized.DeployerContract == "" {
			normalized.DeployerContract = findDeployerContract(ds, chainSel)
		}
		chains[chainSel] = normalized
	}
	cfg.Chains = chains
	return cfg
}

// chainDeployerKey returns the hex (EVM) or base58 (Solana) deployer address for a chain, if the
// environment carries a deployer key for it. Used to default FeeAggregator to the chain's own
// deployer. Returns "" when the chain is absent from the environment or has no deployer key. A
// present-but-zero deployer key yields the zero address rather than "".
func chainDeployerKey(blockChains cldf_chain.BlockChains, chainSel uint64) string {
	if evmChain, ok := blockChains.EVMChains()[chainSel]; ok && evmChain.DeployerKey != nil {
		return evmChain.DeployerKey.From.Hex()
	}
	if solChain, ok := blockChains.SolanaChains()[chainSel]; ok && solChain.DeployerKey != nil {
		return solChain.DeployerKey.PublicKey().String()
	}
	return ""
}

// findDeployerContract returns the CREATE2Factory address for the chain from the
// datastore, if one is registered. The lookup is best-effort: an empty result
// leaves DeployerContract unset so the downstream sequence can report whether it
// is actually required.
func findDeployerContract(ds datastore.DataStore, chainSel uint64) string {
	if ds == nil {
		return ""
	}
	refs := ds.Addresses().Filter(
		datastore.AddressRefByChainSelector(chainSel),
		datastore.AddressRefByType(create2FactoryContractType),
		datastore.AddressRefByVersion(create2FactoryVersion),
	)
	if len(refs) == 0 {
		return ""
	}
	return refs[0].Address
}

func withCCTPChainDefaults(blockChains cldf_chain.BlockChains, chainSel uint64, chainCfg CCTPChainConfig) CCTPChainConfig {
	// Circle-defined addresses only apply to canonical USDC chains. Non-canonical
	// chains use their own token and do not interact with Circle's contracts.
	if chainCfg.USDCType == adapters.Canonical {
		// FeeAggregator defaults to the chain's own deployer key so operators do not have
		// to supply it per chain. Only applied for canonical chains (non-canonical has no
		// fee aggregation via CCTP). Left unset when the environment has no deployer key.
		if chainCfg.FeeAggregator == "" {
			chainCfg.FeeAggregator = chainDeployerKey(blockChains, chainSel)
		}
		if defaults, ok := config.GetCCTPChainDefaults(chainSel); ok {
			if chainCfg.TokenMessengerV1 == "" && !chainCfg.DisableCCTPV1 {
				chainCfg.TokenMessengerV1 = defaults.TokenMessengerV1
			}
			if chainCfg.TokenMessengerV2 == "" {
				chainCfg.TokenMessengerV2 = defaults.TokenMessengerV2
			}
			if chainCfg.USDCToken == "" {
				chainCfg.USDCToken = defaults.USDCToken
			}
		}
		// Canonical USDC is 6-decimal on every CCTP-enabled EVM chain (the CCTP standard).
		// Hardcoding this for EVM avoids an RPC round-trip to read decimals() on every deploy.
		// Solana and non-canonical tokens are not guaranteed to be 6-decimal, so they still
		// resolve decimals on-chain (see makeApplyDeployCCTPChains).
		if family, err := chain_selectors.GetSelectorFamily(chainSel); err == nil && family == chain_selectors.FamilyEVM {
			if chainCfg.TokenDecimals == 0 {
				chainCfg.TokenDecimals = config.CanonicalUSDCDecimals
			}
		}
	}
	// Domain identifiers are CCTP routing metadata rather than Circle contract
	// addresses, so they are defaulted for every USDC type. Skipping this for
	// non-canonical chains would silently leave an omitted domain as 0 (Ethereum),
	// producing incorrect routing with no error.
	if len(chainCfg.RemoteChains) > 0 {
		remoteChains := make(map[uint64]adapters.RemoteCCTPChainConfig, len(chainCfg.RemoteChains))
		for remoteSel, remoteCfg := range chainCfg.RemoteChains {
			// A zero domain identifier is treated as unset. This is safe because
			// domain 0 (Ethereum) resolves to the same value from the defaults.
			if remoteCfg.DomainIdentifier == 0 {
				if remoteDefaults, ok := config.GetCCTPChainDefaults(remoteSel); ok {
					remoteCfg.DomainIdentifier = remoteDefaults.DomainIdentifier
				}
			}
			// For Native CCTP lanes, if a verifier gas/payload or token transfer fee value
			// is not provided we write the default. The fee config also drives the
			// CCTP-through-CCV pool. Lock-release lanes move USDC by locking it on the
			// source, so they are excluded.
			if remoteCfg.LockOrBurnMechanism != lockReleaseMechanism {
				if remoteCfg.GasForVerification == 0 {
					remoteCfg.GasForVerification = config.DefaultGasForVerification
				}
				if remoteCfg.PayloadSizeBytes == 0 {
					remoteCfg.PayloadSizeBytes = config.DefaultPayloadSizeBytes
				}
				if remoteCfg.TokenTransferFeeConfig == nil {
					remoteCfg.TokenTransferFeeConfig = config.NativeCCTPTokenTransferFeeConfig()
				}
			}
			remoteChains[remoteSel] = remoteCfg
		}
		chainCfg.RemoteChains = remoteChains
	}
	return chainCfg
}

func makeVerifyDeployCCTPChains(_ *adapters.CCTPChainRegistry, _ *changesets.MCMSReaderRegistry) func(cldf.Environment, DeployCCTPChainsConfig) error {
	return func(e cldf.Environment, cfg DeployCCTPChainsConfig) error {
		cfg = applyCCTPDefaults(e.BlockChains, e.DataStore, cfg)
		if cfg.MCMS != nil {
			err := cfg.MCMS.Validate()
			if err != nil {
				return fmt.Errorf("failed to validate MCMS input: %w", err)
			}
		}

		for chainSel, chainCfg := range cfg.Chains {
			if !chainCfg.USDCType.IsValid() {
				return fmt.Errorf("invalid CCTP type for chain %d: %s", chainSel, chainCfg.USDCType)
			}
			family, err := chain_selectors.GetSelectorFamily(chainSel)
			if err != nil {
				return err
			}
			if family == chain_selectors.FamilySolana {
				if chainCfg.USDCToken == "" {
					return fmt.Errorf("invalid USDCToken for Solana chain %d", chainSel)
				}
				if _, err := solana.PublicKeyFromBase58(chainCfg.USDCToken); err != nil {
					return fmt.Errorf("invalid USDCToken for Solana chain %d", chainSel)
				}
			} else {
				// TokenMessengerV2 is only required for canonical chains; non-canonical
				// chains do not use Circle's contracts.
				if chainCfg.USDCType == adapters.Canonical && !common.IsHexAddress(chainCfg.TokenMessengerV2) {
					return fmt.Errorf("invalid TokenMessengerV2 for chain %d", chainSel)
				}
				if chainCfg.TokenMessengerV1 != "" && !common.IsHexAddress(chainCfg.TokenMessengerV1) {
					return fmt.Errorf("invalid TokenMessengerV1 for chain %d", chainSel)
				}
				if chainCfg.DisableCCTPV1 && chainCfg.TokenMessengerV1 != "" {
					return fmt.Errorf("TokenMessengerV1 must be empty when DisableCCTPV1 is set for chain %d", chainSel)
				}
			}
			for remoteChainSelector := range chainCfg.RemoteChains {
				remoteChainCfg, ok := cfg.Chains[remoteChainSelector]
				if !ok {
					return fmt.Errorf("remote chain selector %d not found in chains", remoteChainSelector)
				}
				if _, ok = remoteChainCfg.RemoteChains[chainSel]; !ok {
					return fmt.Errorf("chain %d has remote %d but chain %d does not define a remote chain config for %d (each remote must point back to the current chain)", chainSel, remoteChainSelector, remoteChainSelector, chainSel)
				}
			}
		}

		return nil
	}
}

func makeApplyDeployCCTPChains(cctpChainRegistry *adapters.CCTPChainRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) func(cldf.Environment, DeployCCTPChainsConfig) (cldf.ChangesetOutput, error) {
	return func(e cldf.Environment, cfg DeployCCTPChainsConfig) (cldf.ChangesetOutput, error) {
		cfg = applyCCTPDefaults(e.BlockChains, e.DataStore, cfg)
		batchOps := make([]mcms_types.BatchOperation, 0)
		reports := make([]cldf_ops.Report[any, any], 0)

		adaptersByChain := make(map[uint64]adapters.CCTPChain)
		for chainSel, chainCfg := range cfg.Chains {
			family, err := chain_selectors.GetSelectorFamily(chainSel)
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("failed to get chain family for chain selector %d: %w", chainSel, err)
			}
			adapter, ok := cctpChainRegistry.GetCCTPChain(family, chainCfg.USDCType)
			if !ok {
				return cldf.ChangesetOutput{}, fmt.Errorf("no CCTP adapter registered for chain family '%s' and type '%s'", family, chainCfg.USDCType)
			}
			adaptersByChain[chainSel] = adapter
		}

		// Deploy across all chains.
		newDS := datastore.NewMemoryDataStore()
		// chainContractRefs tracks the contracts deployed or configured per chain so ownership
		// can be transferred to the MCMS timelock afterwards.
		chainContractRefs := make(map[uint64][]datastore.AddressRef, len(cfg.Chains))
		// registeredPoolRefs maps chain selector -> the pool that should be registered on the
		// chain's TokenAdminRegistry. It is derived from each chain's CCTP deploy output, whose
		// first address is, by convention, the registered pool ref.
		registeredPoolRefs := make(map[uint64]datastore.AddressRef, len(cfg.Chains))
		for chainSel, chainCfg := range cfg.Chains {
			dep := adapters.DeployCCTPChainDeps{
				BlockChains: e.BlockChains,
				DataStore:   e.DataStore,
			}
			// TokenDecimals is consumed by the CCTP token pool constructors on both the canonical
			// and non-canonical EVM deploys, where it must equal the token's ERC20 decimals (the
			// pool constructor reverts on a mismatch). Canonical EVM chains already have this
			// defaulted to 6 by applyCCTPDefaults; remaining cases (non-canonical, or Solana)
			// resolve it on-chain here when it is not supplied.
			tokenDecimals := chainCfg.TokenDecimals
			if tokenDecimals == 0 {
				resolvedDecimals, err := adaptersByChain[chainSel].TokenDecimals(e.OperationsBundle, e.DataStore, e.BlockChains, chainSel, chainCfg.USDCToken)
				if err != nil {
					return cldf.ChangesetOutput{}, fmt.Errorf("failed to resolve token decimals for chain %d: %w", chainSel, err)
				}
				tokenDecimals = resolvedDecimals
			}
			in := adapters.DeployCCTPInput{
				ChainSelector:    chainSel,
				TokenMessengerV1: chainCfg.TokenMessengerV1,
				TokenMessengerV2: chainCfg.TokenMessengerV2,
				USDCToken:        chainCfg.USDCToken,
				DeployerContract: chainCfg.DeployerContract,
				FastFinalityBps:  chainCfg.FastFinalityBps,
				StorageLocations: chainCfg.StorageLocations,
				FeeAggregator:    chainCfg.FeeAggregator,
				TokenDecimals:    tokenDecimals,
			}
			deployCCTPChainReport, err := cldf_ops.ExecuteSequence(e.OperationsBundle, adaptersByChain[chainSel].DeployCCTPChain(), dep, in)
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("failed to deploy CCTP on chain with selector %d: %w", chainSel, err)
			}

			batchOps = append(batchOps, deployCCTPChainReport.Output.BatchOps...)
			reports = append(reports, deployCCTPChainReport.ExecutionReports...)
			for _, r := range deployCCTPChainReport.Output.Addresses {
				if err := newDS.Addresses().Add(r); err != nil {
					return deployment.ChangesetOutput{}, fmt.Errorf("failed to add %s %s with address %s on chain with selector %d to datastore: %w", r.Type, r.Version, r.Address, r.ChainSelector, err)
				}
			}
			// The deploy output's first address is the registered pool ref (convention).
			if len(deployCCTPChainReport.Output.Addresses) == 0 {
				return cldf.ChangesetOutput{}, fmt.Errorf("CCTP deploy for chain %d produced no addresses; cannot derive the registered pool ref", chainSel)
			}
			registeredPoolRefs[chainSel] = deployCCTPChainReport.Output.Addresses[0]
			chainContractRefs[chainSel] = append(chainContractRefs[chainSel], deployCCTPChainReport.Output.Addresses...)
		}

		// Configure across all chains.
		// Create a new datastore that merges the existing datastore with the new datastore.
		// Enables the configuration sequence to have all existing and new addresses.
		combinedDS := datastore.NewMemoryDataStore()
		err := combinedDS.Merge(e.DataStore)
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to merge datastore: %w", err)
		}
		err = combinedDS.Merge(newDS.Seal())
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to merge datastore: %w", err)
		}
		for chainSel, chainCfg := range cfg.Chains {
			remoteChains := make(map[uint64]adapters.RemoteCCTPChain)
			remoteRegisteredPoolRefs := make(map[uint64]datastore.AddressRef)
			// Build remote chain configs with inbound rate limits derived from the counterpart's outbound
			// (same as configure_tokens_for_transfers: a chain's inbound from remote = remote's outbound to this chain).
			remoteChainConfigs := make(map[uint64]adapters.RemoteCCTPChainConfig, len(chainCfg.RemoteChains))
			for remoteChainSelector, remoteCfg := range chainCfg.RemoteChains {
				remoteFamily, err := chain_selectors.GetSelectorFamily(remoteChainSelector)
				if err != nil {
					return cldf.ChangesetOutput{}, fmt.Errorf("failed to get chain family for remote chain selector %d: %w", remoteChainSelector, err)
				}
				remoteUSDCType := cfg.Chains[remoteChainSelector].USDCType
				remoteAdapter, ok := cctpChainRegistry.GetCCTPChain(remoteFamily, remoteUSDCType)
				if !ok {
					return cldf.ChangesetOutput{}, fmt.Errorf("no CCTP adapter registered for chain family '%s' and type '%s'", remoteFamily, remoteUSDCType)
				}
				remoteChains[remoteChainSelector] = remoteAdapter
				remoteRegisteredPoolRefs[remoteChainSelector] = registeredPoolRefs[remoteChainSelector]

				// Derive the inbound rate limiter configs from the counterpart's outbound rate limiter configs.
				derived := remoteCfg
				counterpartCfg := cfg.Chains[remoteChainSelector].RemoteChains[chainSel]
				derived.InboundRateLimiterConfig = counterpartCfg.OutboundRateLimiterConfig
				remoteChainConfigs[remoteChainSelector] = derived
			}
			dep := adapters.ConfigureCCTPChainForLanesDeps{
				BlockChains:              e.BlockChains,
				DataStore:                combinedDS.Seal(),
				RemoteChains:             remoteChains,
				RegisteredPoolRef:        registeredPoolRefs[chainSel],
				RemoteRegisteredPoolRefs: remoteRegisteredPoolRefs,
			}
			in := adapters.ConfigureCCTPChainForLanesInput{
				ChainSelector:  chainSel,
				USDCToken:      chainCfg.USDCToken,
				RemoteChains:   remoteChainConfigs,
				AllowlistAdmin: chainCfg.AllowlistAdmin,
			}
			// The fast finality fee is only set at deploy time otherwise, so a verifier that already exists keeps
			// the one it was deployed with. A non-zero value is reconciled onto it.
			if chainCfg.FastFinalityBps != 0 {
				bps := chainCfg.FastFinalityBps
				in.FastFinalityBps = &bps
			}
			configureCCTPChainForLanesReport, err := cldf_ops.ExecuteSequence(e.OperationsBundle, adaptersByChain[chainSel].ConfigureCCTPChainForLanes(), dep, in)
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("failed to configure CCTP on chain with selector %d: %w", chainSel, err)
			}
			batchOps = append(batchOps, configureCCTPChainForLanesReport.Output.BatchOps...)
			reports = append(reports, configureCCTPChainForLanesReport.ExecutionReports...)
			for _, r := range configureCCTPChainForLanesReport.Output.Addresses {
				if err := newDS.Addresses().Add(r); err != nil {
					return deployment.ChangesetOutput{}, fmt.Errorf("failed to add %s %s with address %s on chain with selector %d to datastore: %w", r.Type, r.Version, r.Address, r.ChainSelector, err)
				}
			}
			chainContractRefs[chainSel] = append(chainContractRefs[chainSel], configureCCTPChainForLanesReport.Output.Addresses...)
		}

		// Transfer ownership of the deployed CCTP contracts to the MCMS timelock. The adapter
		// filters the refs to those that actually require a transfer, so this is a no-op when
		// everything is already owned by the timelock.
		for chainSel, chainCfg := range cfg.Chains {
			if chainCfg.SkipOwnershipTransfer {
				if e.Logger != nil {
					e.Logger.Infof("skipping CCTP ownership transfer for chain with selector %d", chainSel)
				}
				continue
			}
			// Ownership is transferred via an MCMS proposal, so there is nothing to do without MCMS.
			if cfg.MCMS == nil {
				continue
			}
			refs := chainContractRefs[chainSel]
			if len(refs) == 0 {
				continue
			}
			ownershipReport, err := cldf_ops.ExecuteSequence(e.OperationsBundle, adaptersByChain[chainSel].UpdateAuthorities(), &e, adapters.UpdateAuthoritiesInput{
				ChainSelector: chainSel,
				ContractRefs:  refs,
			})
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("failed to transfer CCTP contract ownership on chain with selector %d: %w", chainSel, err)
			}
			batchOps = append(batchOps, ownershipReport.Output.BatchOps...)
			reports = append(reports, ownershipReport.ExecutionReports...)
		}

		// Return the output.
		var mcmsInput mcms.Input
		if cfg.MCMS != nil {
			mcmsInput = *cfg.MCMS
		}

		return changesets.NewOutputBuilder(e, mcmsRegistry).
			WithReports(reports).
			WithBatchOps(batchOps).
			WithDataStore(newDS). // We still only want to return the new addresses.
			Build(mcmsInput)
	}
}
