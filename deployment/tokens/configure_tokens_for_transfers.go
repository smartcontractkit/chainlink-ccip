package tokens

import (
	"bytes"
	"fmt"
	"maps"
	"slices"

	"github.com/ethereum/go-ethereum/common"

	chain_selectors "github.com/smartcontractkit/chain-selectors"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	"github.com/smartcontractkit/chainlink-ccip/deployment/fees"
	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
)

// TokenTransferConfig specifies configuration for a token on one chain to enable transfers with other chains.
type TokenTransferConfig struct {
	// ChainSelector identifies the chain on which the token lives.
	ChainSelector uint64 `yaml:"chainSelector,string" json:"chainSelector,string"`
	// TokenPoolRef is a reference to the token pool in the datastore.
	// Populate the reference as needed to match the desired token pool.
	TokenPoolRef datastore.AddressRef `yaml:"tokenPoolRef" json:"tokenPoolRef"`
	// TokenRef is a reference to the token in the datastore. This is only needed if the token address cannot be derived from the pool reference.
	TokenRef datastore.AddressRef `yaml:"tokenRef" json:"tokenRef"`
	// ExternalAdmin is specified when we want to propose an admin that we don't control.
	// Leave empty to use internal administration.
	ExternalAdmin string `yaml:"externalAdmin" json:"externalAdmin"`
	// RegistryRef is a reference to the contract on which the token pool must be registered.
	// Populate the reference as needed to match the desired registry.
	RegistryRef datastore.AddressRef `yaml:"registryRef" json:"registryRef"`
	// RemoteChains specifies the remote chains to configure on the token pool.
	RemoteChains map[uint64]RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef] `yaml:"remoteChains" json:"remoteChains"`
	// AllowedFinalityConfig specifies the finality config to set on the token pool. If this is
	// the zero value, then the finality config will remain unchanged on-chain. Pre-v2 pools will
	// ignore this parameter as it is not supported on those versions.
	AllowedFinalityConfig finality.Config `yaml:"allowedFinalityConfig" json:"allowedFinalityConfig"`
	// AutoMigrateRemoteChains is only applicable when migrating a pre-V2 pool to V2. When true, the changeset
	// fetches the currently active pool from TAR, queries its supported remote chains, and populates RemoteChains
	// automatically with (token, pool, decimals, rate limits, and MigrationMetadata). Legacy lane fees are read
	// from the fee quoter (v1.6+) or onramp (v1.5) and merged with any user-provided tokenTransferFeeConfig on each
	// remote (set YAML fields win; unset fields are imported). Resolved connectivity, rate limits, and migration
	// metadata are passed to ConfigureTokenForTransfersSequence for on-chain apply. Forward migration runs only
	// for a genuine V2 upgrade (configured target pool is v2.0.0+) and requires the legacy (pre-V2 active pool)
	// adapter to implement the TokenPoolMigrator interface; discovery also requires the RateLimitReaderAdapter
	// interface. This knob has no effect if any of the following are true:
	//  (1) There is no active pool in TAR for the token
	//  (2) The active pool in TAR is already the target pool (extend mode)
	//  (3) The active pool in TAR is already v2.0.0 or higher
	//  (4) The configured target pool is not v2.0.0+ (i.e. there is no V2 pool to migrate to), so the knob is a no-op for that chain regardless of its adapter's interfaces
	//
	// When discovery is skipped, the changeset logs at info level and does not error. Remote chains,
	// connectivity, and fees are taken only from explicit RemoteChains YAML (same as autoMigrateRemoteChains: false).
	// Remove the flag after a one-time upgrade to avoid confusion.
	//
	// YAML precedence during upgrade (per remote chain):
	//  - Remote not listed: fully discovered from the active pool (token, pool, decimals, rate limits); fees are
	//    imported only when the legacy FeeQuoter/onRamp lane config is enabled for that token/lane.
	//  - Remote listed with empty remoteToken AND empty remotePool: backfill token, pool, and decimals
	//    from the active pool; YAML overrides fees and other fields when tokenTransferFeeConfig is set
	//    (isEnabled required).
	//  - Remote listed with only one of remoteToken or remotePool set: no connectivity backfill — the
	//    provided field is kept as-is and the missing field is not imported from the legacy pool.
	//    Provide both refs explicitly or leave both empty for full backfill.
	//  - Remote listed with both remoteToken and remotePool set: YAML wins (coordinated retarget);
	//    legacy active-pool refs are not overwritten.
	//  - Remote listed but not supported by the legacy active pool: not enriched by discovery; you must
	//    provide full connectivity in YAML.
	//
	// Fee discovery requires connected CCIP lanes (OnRamp/FeeQuoter resolvable per remote). Discovery failures
	// abort the entire changeset. If legacy lane fees are disabled and YAML omits tokenTransferFeeConfig,
	// no fee transactions are emitted on the new v2 pool.
	//
	// Connectivity is propagated in both directions across the existing web of pools. Given a fully connected
	// web A, B, C and migrating A to A_new:
	//  - Forward propagation: A_new's RemoteChains are populated with all remotes discovered from the
	//    active pool (A's legacy remotes B and C), so A_new is configured to reach B and C.
	//  - Reverse propagation: B and C are each told to add A_new as an additional remote pool, so the
	//    web stays reachable from B/C back to A_new. Same-batch peers that are being REPLACED in this
	//    changeset (their target pool differs from their active pool) are skipped for reverse
	//    propagation; forward config wires them instead. Same-batch peers that are not being replaced
	//    (e.g. non-V2 chains like Solana) are still reverse-propagated into so the web stays connected.
	//
	// Limitation: discovery calls getSupportedChains on the TAR-registered active pool. Pools that do not
	// implement that interface (e.g. USDCTokenPoolProxy) cause auto-migrate to fail; list remote chains
	// explicitly in that case.
	AutoMigrateRemoteChains bool `yaml:"autoMigrateRemoteChains" json:"autoMigrateRemoteChains"`
	// SkipTokenAdminRegistrySetup suppresses the TokenAdminRegistry registration and the token
	// admin role handover for this chain while still configuring the pool remote chains. Set it
	// when the token's registry setup ops were already emitted by an earlier changeset in the
	// same MCMS batch (the token is already recorded in the datastore but the registration has
	// not executed yet): a second identical proposeAdministrator would revert with
	// AlreadyRegistered at execution time and, because MCMS ops must run in per-chain nonce
	// order, block every later operation for that chain.
	SkipTokenAdminRegistrySetup bool `yaml:"skipTokenAdminRegistrySetup" json:"skipTokenAdminRegistrySetup"`
	// SkipIfMissingPermissions enables one-sided configuration when a pool touched by this config is
	// owned by a third party (neither the MCMS timelock nor the chain deployer). When true, such a pool
	// has all of its writes skipped with a warning instead of failing the changeset. This applies to the
	// target pool on this chain and to each counterpart pool reverse-propagated into by autoMigrateRemoteChains.
	// Failing to read a pool's owner is always fatal. Adapters that do not implement
	// TokenPoolOwnershipChecker are configured as if this flag were unset.
	SkipIfMissingPermissions bool `yaml:"skipIfMissingPermissions" json:"skipIfMissingPermissions"`
}

// ConfigureTokensForTransfersConfig is the configuration for the ConfigureTokensForTransfers changeset.
type ConfigureTokensForTransfersConfig struct {
	// Tokens specifies the tokens to configure for cross-chain transfers.
	Tokens []TokenTransferConfig
	// MCMS configures the resulting proposal.
	MCMS mcms.Input
}

// ConfigureTokensForTransfers returns a changeset that configures tokens on multiple chains for transfers with other chains.
func ConfigureTokensForTransfers(tokenRegistry *TokenAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) cldf.ChangeSetV2[ConfigureTokensForTransfersConfig] {
	return cldf.CreateChangeSet(makeApply(tokenRegistry, mcmsRegistry), makeVerify(tokenRegistry, mcmsRegistry))
}

func makeVerify(_ *TokenAdapterRegistry, _ *changesets.MCMSReaderRegistry) func(cldf.Environment, ConfigureTokensForTransfersConfig) error {
	return func(_ cldf.Environment, cfg ConfigureTokensForTransfersConfig) error {
		return nil
	}
}

func makeApply(_ *TokenAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) func(cldf.Environment, ConfigureTokensForTransfersConfig) (cldf.ChangesetOutput, error) {
	return func(e cldf.Environment, cfg ConfigureTokensForTransfersConfig) (cldf.ChangesetOutput, error) {
		configs := make(map[uint64]TokenTransferConfig, len(cfg.Tokens))
		for _, config := range cfg.Tokens {
			configs[config.ChainSelector] = config
		}
		batchOps, reports, ds, err := processTokenConfigForChain(e, configs)
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to process token configs for chains: %w", err)
		}
		return changesets.NewOutputBuilder(e, mcmsRegistry).
			WithReports(reports).
			WithBatchOps(batchOps).
			WithDataStore(ds).
			Build(cfg.MCMS)
	}
}

func processTokenConfigForChain(e cldf.Environment, cfg map[uint64]TokenTransferConfig) ([]mcms_types.BatchOperation, []cldf_ops.Report[any, any], *datastore.MemoryDataStore, error) {
	normalizerRegistry := deploy.GetAddressNormalizerRegistry()
	tokenRegistry := GetTokenAdapterRegistry()
	batchOps := make([]mcms_types.BatchOperation, 0)
	reports := make([]cldf_ops.Report[any, any], 0)
	ds := datastore.NewMemoryDataStore()

	// If autoMigrateRemoteChains is enabled for any chain then we need to take a snapshot of
	// the currently active pools for reverse propagation purposes. We *SHOULDN'T* do this in
	// the loop below because the active pool may be updated in the same batch and we need to
	// know the pre-batch state.
	activePoolsSnapshot, err := snapshotActivePools(e, tokenRegistry, cfg)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to snapshot active pools for auto-migrate: %w", err)
	}

	// Process chains in deterministic (sorted) selector order (Go map iteration is randomized)
	for _, selector := range slices.Sorted(maps.Keys(cfg)) {
		token := cfg[selector]

		token.RegistryRef, err = deploy.TryNormalizeAddressRef(selector, token.RegistryRef)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to normalize registry ref address for chain selector %d: %w", selector, err)
		}
		cfg[selector] = token

		var registryAddr string
		if datastore_utils.IsAddressRefEmpty(token.RegistryRef) {
			e.Logger.Warnf("Registry ref is empty for chain selector %d. We will rely on the underlying adapter to resolve this field.", selector)
		} else {
			if registry, err := datastore_utils.FindAndFormatRef(e.DataStore, token.RegistryRef, selector, datastore_utils.FullRef); err != nil {
				return nil, nil, nil, fmt.Errorf("failed to resolve registry ref on chain with selector %d: %w", selector, err)
			} else {
				registryAddr = registry.Address
			}
		}

		adapter, family, tokenPool, fullTokenRef, err := ResolveAdapterAndRefs(e, tokenRegistry, selector, token.TokenPoolRef, token.TokenRef)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to resolve adapter and refs for chain selector %d: %w", selector, err)
		}
		skipExternallyOwned, err := poolIsExternallyOwned(e, adapter, selector, tokenPool, fullTokenRef, token.SkipIfMissingPermissions)
		if err != nil {
			return nil, nil, nil, err
		}
		if skipExternallyOwned {
			continue
		}

		remoteChains := make(map[uint64]RemoteChainConfig[[]byte, string], len(token.RemoteChains))
		for remoteChainSelector, inCfg := range token.RemoteChains {
			counterpart, ok := cfg[remoteChainSelector]
			if !ok {
				return nil, nil, nil, fmt.Errorf("missing token transfer config for remote chain selector %d", remoteChainSelector)
			}
			counterpartRemoteChainCfg, ok := counterpart.RemoteChains[selector]
			if !ok {
				return nil, nil, nil, fmt.Errorf("missing remote chain config for chain selector %d in token transfer config for remote chain selector %d", selector, remoteChainSelector)
			}
			remoteChains[remoteChainSelector], err = convertRemoteChainConfig(
				e,
				selector,
				tokenRegistry,
				remoteChainSelector,
				inCfg,
				counterpartRemoteChainCfg,
			)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to process remote chain config for remote chain selector %d: %w", remoteChainSelector, err)
			}
		}

		type DiscoveredRemoteChain struct {
			remoteNormalizer deploy.AddressNormalizer
			remoteSelector   uint64
			remoteTokenRef   datastore.AddressRef
			remotePoolRef    datastore.AddressRef
			remoteAdapter    TokenAdapter
			remoteFamily     string
		}

		// When AutoMigrateRemoteChains = true, we read the legacy pool's remote chains and import them into
		// the new pool. Example: if pools A, B, and C form a fully connected web and we migrate B to B_new,
		// then the code below will discover that remote pools A and C need to be added to B_new to maintain
		// connectivity from B_new to A and C. The reverse propagation is handled later in the code.
		var discoveredRemotes []DiscoveredRemoteChain
		if token.AutoMigrateRemoteChains {
			tarReader, ok := tokenRegistry.GetTokenAdminRegistryReader(family)
			if !ok {
				return nil, nil, nil, fmt.Errorf("no token admin registry reader for chain family %s", family)
			}
			activePool, err := tarReader.GetActivePool(e, selector, fullTokenRef, token.RegistryRef)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to get active pool for token pool on chain selector %d: %w", selector, err)
			}
			var (
				legacyRateLimitReader RateLimitReaderAdapter
				legacyPoolMigrator    TokenPoolMigrator
				allRemoteSelectors    []uint64
				activePoolRef         datastore.AddressRef
				localDecimals         uint8
				localTokenBytes       []byte
			)
			if len(activePool) > 0 {
				targetPoolBytes, err := adapter.AddressRefToBytes(tokenPool)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to convert target pool ref to bytes on chain selector %d: %w", selector, err)
				}
				if !bytes.Equal(activePool, targetPoolBytes) {
					localNormalizer, ok := normalizerRegistry.GetAddressNormalizer(family)
					if !ok {
						return nil, nil, nil, fmt.Errorf("no address normalizer found for chain family %s on chain selector %d", family, selector)
					}
					activePoolAddr, err := localNormalizer.BytesToString(activePool)
					if err != nil {
						return nil, nil, nil, fmt.Errorf("failed to normalize active pool address on chain selector %d: %w", selector, err)
					}
					activePoolRef, err = ResolveTokenPoolRef(e, tokenRegistry, selector, datastore.AddressRef{Address: activePoolAddr})
					if err != nil {
						return nil, nil, nil, fmt.Errorf("failed to resolve active pool ref on chain selector %d: %w", selector, err)
					}
					if activePoolRef.Version == nil {
						return nil, nil, nil, fmt.Errorf("active pool version is required for auto-migrate on chain selector %d", selector)
					}
					if activePoolRef.Version.LessThan(utils.Version_2_0_0) {
						legacyAdapter, _, err := ResolveAdapter(tokenRegistry, selector, activePoolRef.Version)
						if err != nil {
							return nil, nil, nil, fmt.Errorf("failed to resolve adapter for active pool on chain selector %d: %w", selector, err)
						}
						if tokenPool.Version != nil && tokenPool.Version.GreaterThanEqual(utils.Version_2_0_0) {
							// If TokenPoolMigrator is not implemented, then we intentionally won't treat this as
							// a hard fail. Some pools (e.g. USDCTokenPoolProxy) cannot implement this interface,
							// so operators should be allowed to manually list the remotes to workaround this.
							if legacyPoolMigrator, ok = legacyAdapter.(TokenPoolMigrator); ok {
								if legacyRateLimitReader, ok = legacyAdapter.(RateLimitReaderAdapter); !ok {
									return nil, nil, nil, fmt.Errorf(
										"adapter for active pool version %s on chain selector %d does not implement RateLimitReaderAdapter",
										activePoolRef.Version, selector,
									)
								}
								localTokenBytes, err = legacyAdapter.AddressRefToBytes(fullTokenRef)
								if err != nil {
									return nil, nil, nil, fmt.Errorf("failed to convert token ref to bytes on chain selector %d: %w", selector, err)
								}
								localDecimals, err = legacyAdapter.DeriveTokenDecimals(e, selector, activePoolRef, localTokenBytes)
								if err != nil {
									return nil, nil, nil, fmt.Errorf("failed to derive local token decimals on chain selector %d: %w", selector, err)
								}
								if supported, err := legacyPoolMigrator.GetSupportedChains(e, selector, activePool, localTokenBytes); err != nil {
									return nil, nil, nil, fmt.Errorf("failed to get supported remote chains for token pool on chain selector %d: %w", selector, err)
								} else {
									allRemoteSelectors = supported
								}
							} else {
								e.Logger.Infof("adapter for active pool version %s on chain selector %d does not support token pool migration, skipping auto-migration of remote chains", activePoolRef.Version, selector)
							}
						} else {
							e.Logger.Infof("Active pool version %s on chain selector %d has no v2.0.0+ migration target, skipping auto-migration of remote chains", activePoolRef.Version, selector)
						}
					} else {
						e.Logger.Infof("Active pool on chain selector %d is already v2.0.0 or higher, skipping auto-migration of remote chains", selector)
					}
				} else {
					e.Logger.Infof("Active pool on chain selector %d is already the target pool, skipping auto-migration of remote chains", selector)
				}
			}
			for _, remoteSelector := range allRemoteSelectors {
				isDeprecated, err := chain_selectors.IsDeprecated(remoteSelector)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to check if remote chain selector %d is deprecated: %w", remoteSelector, err)
				}
				if isDeprecated {
					e.Logger.Infof("skipping deprecated remote chain selector %d", remoteSelector)
					continue
				}
				remoteFamily, err := chain_selectors.GetSelectorFamily(remoteSelector)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to get chain family for remote chain selector %d: %w", remoteSelector, err)
				}
				remoteNormalizer, ok := normalizerRegistry.GetAddressNormalizer(remoteFamily)
				if !ok {
					return nil, nil, nil, fmt.Errorf("no address normalizer found for chain family %s of remote chain selector %d", remoteFamily, remoteSelector)
				}
				unnormalizedRemoteTokenBytes, err := legacyPoolMigrator.GetRemoteToken(e, selector, activePool, localTokenBytes, remoteSelector)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to get remote token for remote chain selector %d: %w", remoteSelector, err)
				}
				normalizedRemoteTokenAddr, err := remoteNormalizer.BytesToString(unnormalizedRemoteTokenBytes)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to normalize remote token address for remote chain selector %d: %w", remoteSelector, err)
				}
				var remotePoolBytes []byte
				if counterpartCfg, alsoMigrating := cfg[remoteSelector]; alsoMigrating {
					fullRemotePoolRef, err := ResolveTokenPoolRef(e, tokenRegistry, remoteSelector, counterpartCfg.TokenPoolRef)
					if err != nil {
						return nil, nil, nil, fmt.Errorf("failed to resolve counterpart pool ref for remote chain selector %d: %w", remoteSelector, err)
					}
					remotePoolBytes, err = remoteNormalizer.StringToBytes(fullRemotePoolRef.Address)
					if err != nil {
						return nil, nil, nil, fmt.Errorf("failed to convert counterpart pool ref to bytes for chain selector %d: %w", remoteSelector, err)
					}
				} else {
					remoteRegReader, ok := tokenRegistry.GetTokenAdminRegistryReader(remoteFamily)
					if !ok {
						return nil, nil, nil, fmt.Errorf("no admin registry reader for remote chain family %s", remoteFamily)
					}
					remotePoolBytes, err = remoteRegReader.GetActivePool(e, remoteSelector, datastore.AddressRef{Address: normalizedRemoteTokenAddr})
					if err != nil {
						return nil, nil, nil, fmt.Errorf("failed to get active pool for remote chain selector %d: %w", remoteSelector, err)
					}
				}
				remotePoolAddr, err := remoteNormalizer.BytesToString(remotePoolBytes)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to normalize remote pool address for remote chain selector %d: %w", remoteSelector, err)
				}
				remoteAdapter, _, remotePoolRef, remoteTokenRef, err := ResolveAdapterAndRefs(e, tokenRegistry, remoteSelector, datastore.AddressRef{Address: remotePoolAddr}, datastore.AddressRef{Address: normalizedRemoteTokenAddr})
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to resolve adapter and refs for remote chain selector %d: %w", remoteSelector, err)
				}
				// The derivation APIs operate on the remote family's native token bytes, not the
				// legacy pool's stored bytes.
				nativeRemoteTokenBytes, err := remoteAdapter.AddressRefToBytes(remoteTokenRef)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to convert remote token to native bytes for remote chain selector %d: %w", remoteSelector, err)
				}
				remoteTokenDecimals, err := remoteAdapter.DeriveTokenDecimals(e, remoteSelector, remotePoolRef, nativeRemoteTokenBytes)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to derive remote token decimals for remote chain selector %d: %w", remoteSelector, err)
				}
				remotePools, err := legacyPoolMigrator.GetRemotePools(e, selector, activePool, localTokenBytes, remoteSelector)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to get remote pools for remote chain selector %d: %w", remoteSelector, err)
				}
				discoveredRemotes = append(discoveredRemotes, DiscoveredRemoteChain{
					remoteNormalizer: remoteNormalizer,
					remoteSelector:   remoteSelector,
					remoteTokenRef:   remoteTokenRef,
					remotePoolRef:    remotePoolRef,
					remoteAdapter:    remoteAdapter,
					remoteFamily:     remoteFamily,
				})

				// The new local pool's RemotePool / RemoteToken needs to use the remote family's encoding
				// (i.e. deriveTokenCounterpart / DeriveTokenPoolCounterpart) not the legacy pool's stored
				// bytes
				remoteTokenBytes, err := deriveTokenCounterpart(e, remoteSelector, remoteAdapter, remotePoolBytes, nativeRemoteTokenBytes)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to convert remote token to dest bytes for remote chain selector %d: %w", remoteSelector, err)
				}
				remotePoolBytes, err = remoteAdapter.DeriveTokenPoolCounterpart(e, remoteSelector, remotePoolBytes, nativeRemoteTokenBytes)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("failed to derive remote pool counterpart for remote chain selector %d: %w", remoteSelector, err)
				}

				remoteTokenBytes = common.LeftPadBytes(remoteTokenBytes, 32)
				var rc RemoteChainConfig[[]byte, string]
				if rc, ok = remoteChains[remoteSelector]; ok {
					if len(rc.RemoteToken) == 0 && len(rc.RemotePool) == 0 {
						rc.RemoteDecimals = remoteTokenDecimals
						rc.RemoteToken = remoteTokenBytes
						rc.RemotePool = remotePoolBytes
					}
				} else {
					rc = RemoteChainConfig[[]byte, string]{
						RemoteDecimals: remoteTokenDecimals,
						RemoteToken:    remoteTokenBytes,
						RemotePool:     remotePoolBytes,
					}
				}
				legacyRL, err := LegacyRateLimitsForAutoMigrate(e, legacyRateLimitReader, selector, remoteSelector, activePoolRef, fullTokenRef, localDecimals, rc)
				if err != nil {
					return nil, nil, nil, fmt.Errorf(
						"failed to resolve auto-migrated rate limits for chain selector %d and remote chain selector %d: %w",
						selector, remoteSelector, err,
					)
				}
				legacyFC, err := LegacyFeesForAutoMigrate(e, selector, remoteSelector, fullTokenRef.Address, rc)
				if err != nil {
					return nil, nil, nil, fmt.Errorf(
						"failed to resolve auto-migrated fee config for chain selector %d and remote chain selector %d: %w",
						selector, remoteSelector, err,
					)
				}
				rc.MigrationMetadata = MigrationMetadata{
					LegacyPoolVersion:            activePoolRef.Version,
					LegacyPoolType:               activePoolRef.Type.String(),
					LegacyPoolAddress:            activePool,
					LegacyRemotePools:            remotePools,
					LegacyTokenTransferFeeConfig: legacyFC,
					LegacyRateLimits:             legacyRL,
				}
				remoteChains[remoteSelector] = rc
			}
		}

		// NOTE: this changeset is already responsible for applying the fee configs
		// so we set `TokenTransferFeeConfig` to nil BEFORE calling the lower-level
		// ConfigureTokenForTransfersSequence - this prevents any type of duplicate
		// work from being done at a lower-level.
		remoteChainsWithoutFeeConfigs := make(map[uint64]RemoteChainConfig[[]byte, string], len(remoteChains))
		for sel, rc := range remoteChains {
			rc.TokenTransferFeeConfig = nil
			remoteChainsWithoutFeeConfigs[sel] = rc
		}

		// Configure pool remotes (fee configs are excluded as they require
		// special handling see comment below)
		configureTokenReport, err := cldf_ops.ExecuteSequence(e.OperationsBundle, adapter.ConfigureTokenForTransfersSequence(), e.BlockChains, ConfigureTokenForTransfersInput{
			ChainSelector:               selector,
			TokenPoolAddress:            tokenPool.Address,
			TokenPoolVersion:            tokenPool.Version,
			RemoteChains:                remoteChainsWithoutFeeConfigs,
			ExternalAdmin:               token.ExternalAdmin,
			RegistryAddress:             registryAddr,
			TokenRef:                    fullTokenRef,
			PoolType:                    tokenPool.Type.String(),
			ExistingDataStore:           e.DataStore,
			AllowedFinalityConfig:       token.AllowedFinalityConfig,
			SkipTokenAdminRegistrySetup: token.SkipTokenAdminRegistrySetup,
		})
		if err != nil {
			return batchOps, reports, nil, fmt.Errorf("failed to configure token pool on chain with selector %d: %w", selector, err)
		}
		batchOps = append(batchOps, configureTokenReport.Output.BatchOps...)
		reports = append(reports, configureTokenReport.ExecutionReports...)
		for _, r := range configureTokenReport.Output.Addresses {
			if err := ds.Addresses().Add(r); err != nil {
				return nil, nil, nil, fmt.Errorf("failed to add address %s to datastore: %w", r.Address, err)
			}
		}

		// Fee configs require special handling - determining the correct
		// fee contract to configure is a multi-step process that usually
		// involves invoking the bindings for multiple contract versions.
		// Technically speaking this could be done inside the lower level
		// sequence, but it defeats the whole purpose of having versioned
		// adapters (i.e. the v2 adapter would need to know how to do pre
		// v2 operations). To avoid this anti-pattern, it would be better
		// to do this type of resolution here, in the top level changeset
		// as it's already responsible for multi-version orchestration.
		feeCfgByDst := make(map[uint64]PartialTokenTransferFeeConfig, len(remoteChains))
		for remoteSelector, inCfg := range remoteChains {
			var feeCfg *PartialTokenTransferFeeConfig
			if inCfg.MigrationMetadata.IsPopulated() {
				feeCfg = inCfg.MigrationMetadata.LegacyTokenTransferFeeConfig
			} else {
				feeCfg = inCfg.TokenTransferFeeConfig
			}
			if feeCfg != nil {
				feeCfgByDst[remoteSelector] = *feeCfg
			}
		}
		if len(feeCfgByDst) > 0 {
			feeBatchOps, feeReports, err := applyTokenTransferFeeConfigs(e, selector, tokenPool, fullTokenRef, feeCfgByDst)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to apply token transfer fee configs for chain selector %d: %w", selector, err)
			}
			batchOps = append(batchOps, feeBatchOps...)
			reports = append(reports, feeReports...)
		}

		// Reverse-propagate the new pool address to every counterpart discovered by autoMigrateRemoteChains.
		// Example: if pools A, B, and C form a fully connected web and we migrate B to B_new, then this step
		// tells A and C to add B_new as an additional remote pool, so that web remains fully connected after
		// the migration is performed. Without this, the forward direction (A → B_new) works, but the reverse
		// (B_new → A) would fail because A's pool still only knows about B_old.
		//
		// This loop doesn't need to import rate limits, fee configs, or any other per-chain configs onto the
		// counterpart pools (A, C). If a counterpart is itself migrated later then `autoMigrateRemoteChains`
		// on that upgrade will discover B_new as the active pool on chain B and handle those imports at that
		// time through the normal forward flow.
		if len(discoveredRemotes) > 0 {
			// Native form: the counterpart derivations operate on native bytes.
			localTokenBytes, err := adapter.AddressRefToBytes(fullTokenRef)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to convert token ref to bytes for reverse propagation on chain selector %d: %w", selector, err)
			}
			localPoolBytes, err := adapter.AddressRefToBytes(tokenPool)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to convert new pool ref to bytes for reverse propagation on chain selector %d: %w", selector, err)
			}

			// Stored form: the bytes a peer pool stores as its RemoteToken for sends to this chain (see deriveTokenCounterpart).
			// Counterparts must store the new pool in its counterpart form (e.g. the Solana pool config PDA as opposed to the pool
			// program), mirroring convertRemoteChainConfig.
			migratedTokenBytes, err := deriveTokenCounterpart(e, selector, adapter, localPoolBytes, localTokenBytes)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to convert token ref to dest bytes for reverse propagation on chain selector %d: %w", selector, err)
			}
			migratedPoolBytes, err := adapter.DeriveTokenPoolCounterpart(e, selector, localPoolBytes, localTokenBytes)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("failed to derive new pool counterpart for reverse propagation on chain selector %d: %w", selector, err)
			}

			for _, ru := range discoveredRemotes {
				// After a pool is migrated, we need to tell every connected chain about the new pool so that the
				// web stays reachable in both directions. One edge case to consider - suppose we have a web with
				// pools A1, B1, C1, where A1 + B1 are being migrated to A2 and B2. When A2's reverse propagation
				// runs, it should *skip* B2 otherwise it would prematurely activate it and breaks B's migration.
				// Instead we let B2's own forward propagation handle this case. One nuance to keep in mind: it's
				// also possible that we could have a web like A1, B2, C1 where B2 is already migrated. If we are
				// migrating A1 to A2, then A2's reverse propagation should *not skip* B2 since it's already live
				// and we want to tell it about A2. To differentiate between these two cases, we compare the pool
				// that the counterpart chain is currently using (from the pre-batch snapshot) with the pool that
				// it is being migrated to in this changeset. If they differ, or it has no current pool then it's
				// getting a new pool and we leave it alone. If they are the same, then it keeps its current pool
				// and should be told about the new pool.
				if peerCfg, alsoMigrating := cfg[ru.remoteSelector]; alsoMigrating {
					targetBytes, err := ru.remoteNormalizer.StringToBytes(ru.remotePoolRef.Address)
					if err != nil {
						return nil, nil, nil, fmt.Errorf("failed to convert remote pool ref to bytes for chain selector %d: %w", ru.remoteSelector, err)
					}

					// A peer that's being replaced this batch gets a brand-new pool that isn't live yet so reverse
					// propagation into it would prematurely activate it and break its own migration - instead, its
					// forward config wires the web instead.
					activeBytes := activePoolsSnapshot[ru.remoteSelector]
					if len(activeBytes) == 0 || !bytes.Equal(activeBytes, targetBytes) {
						continue
					}

					// If the peer is configured to connect to the migrating chain (selector), then its own forward
					// config in this batch already adds this migration's pool as an additional remote, so reverse-
					// propagation would add it a second time and revert with PoolAlreadyAdded. For these cases, we
					// need to skip reverse propagation into that peer.
					_, peerConnectsToMigratingChain := peerCfg.RemoteChains[selector]
					if peerConnectsToMigratingChain {
						continue
					}
				}
				skipExternallyOwned, err := poolIsExternallyOwned(e, ru.remoteAdapter, ru.remoteSelector, ru.remotePoolRef, ru.remoteTokenRef, token.SkipIfMissingPermissions)
				if err != nil {
					return nil, nil, nil, err
				}
				if skipExternallyOwned {
					continue
				}
				reverseInput := ConfigureTokenForTransfersInput{
					// Reverse propagation only *ADDS* this migration's new pool as an additional remote to an
					// existing active pool including pools that may already be migrated and currently support
					// many chains. The upgrade-safety check that requires remoteChains to cover all supported
					// chains is therefore not applicable here — we are extending, not replacing the pool.
					SkipActivePoolSupportedChainsCheck: true,
					// Reverse propagation only adds this migration's pool as a remote on a pool that is
					// already registered and active, so it must not write the peer's TokenAdminRegistry:
					// not the registration (a no-op anyway) and not the per-mint interface version, which
					// belongs to that token's own configuration.
					SkipTokenAdminRegistrySetup: true,
					ExistingDataStore:           e.DataStore,
					TokenPoolAddress:            ru.remotePoolRef.Address,
					// No TokenPoolVersion: reverse propagation does not write the registry, so it needs
					// no instance version — and this ref, resolved from the pool address alone, would
					// describe the shared program rather than this token's instance anyway.
					ChainSelector: ru.remoteSelector,
					TokenRef:      ru.remoteTokenRef,
					PoolType:      ru.remotePoolRef.Type.String(),
					RemoteChains: map[uint64]RemoteChainConfig[[]byte, string]{
						selector: {
							// The remote TOKEN is left-padded to 32 bytes to match the forward-path convention (see
							// `convertRemoteChainConfig` and `deriveTokenCounterpart`). However, the remote POOL is
							// intentionally NOT padded here - each counterpart adapter normalizes the RemotePool to
							// its own expected on-chain form. For example, the EVM code left-pads pool addresses to
							// *32-bytes* for `addRemotePool()` whereas Solana passes raw *20-byte* EVM addresses to
							// `AppendRemotePoolAddresses()`. As a result it would be incorrect to pad the pool here
							// since it would leak *32-byte-padded* addresses into Solana's append and break EVM -->
							// Solana transfers with an error such as `InvalidSourcePoolAddress`.
							RemoteToken: common.LeftPadBytes(migratedTokenBytes, 32),
							RemotePool:  migratedPoolBytes,
						},
					},
				}
				reverseReport, err := cldf_ops.ExecuteSequence(e.OperationsBundle, ru.remoteAdapter.ConfigureTokenForTransfersSequence(), e.BlockChains, reverseInput)
				if err != nil {
					return nil, nil, nil, fmt.Errorf(
						"failed to propagate new pool to counterpart chain selector %d for chain selector %d: %w",
						ru.remoteSelector, selector, err,
					)
				}
				batchOps = append(batchOps, reverseReport.Output.BatchOps...)
				reports = append(reports, reverseReport.ExecutionReports...)
				for _, r := range reverseReport.Output.Addresses {
					if err := ds.Addresses().Add(r); err != nil {
						return nil, nil, nil, fmt.Errorf("failed to add address %s to datastore: %w", r.Address, err)
					}
				}
			}
		}
	}

	return batchOps, reports, ds, nil
}

// poolIsExternallyOwned reports whether the pool should be skipped because SkipIfMissingPermissions is
// enabled and the pool is owned by a third party. It returns false when the flag is off or the adapter
// does not implement TokenPoolOwnershipChecker. A failure to read the owner is returned as an error.
func poolIsExternallyOwned(e cldf.Environment, adapter TokenAdapter, chainSelector uint64, poolRef, tokenRef datastore.AddressRef, skipIfMissingPermissions bool) (bool, error) {
	if !skipIfMissingPermissions {
		return false, nil
	}
	ownershipChecker, ok := adapter.(TokenPoolOwnershipChecker)
	if !ok {
		return false, nil
	}
	externallyOwned, err := ownershipChecker.IsPoolExternallyOwned(e, chainSelector, poolRef, tokenRef)
	if err != nil {
		return false, fmt.Errorf("failed to check ownership of pool (%s) on chain selector %d: %w", datastore_utils.SprintRef(poolRef), chainSelector, err)
	}
	if externallyOwned {
		e.Logger.Warnf("Pool (%s) on chain selector %d is externally owned; skipping its configuration (skipIfMissingPermissions enabled).", datastore_utils.SprintRef(poolRef), chainSelector)
	}
	return externallyOwned, nil
}

// snapshotActivePools reads each chain's active pool from its TokenAdminRegistry. This must run before
// any peer is forward-configured (see the call site)
func snapshotActivePools(e cldf.Environment, tokenRegistry *TokenAdapterRegistry, cfg map[uint64]TokenTransferConfig) (map[uint64][]byte, error) {
	var needsSnapshot bool
	for _, tc := range cfg {
		if tc.AutoMigrateRemoteChains {
			needsSnapshot = true
			break
		}
	}
	if !needsSnapshot {
		return nil, nil
	}

	snapshot := make(map[uint64][]byte, len(cfg))
	for selector, tc := range cfg {
		family, err := chain_selectors.GetSelectorFamily(selector)
		if err != nil {
			return nil, fmt.Errorf("failed to get chain family for selector %d: %w", selector, err)
		}
		reader, ok := tokenRegistry.GetTokenAdminRegistryReader(family)
		if !ok {
			return nil, fmt.Errorf("no token admin registry reader for chain family %s", family)
		}
		_, _, _, fullTokenRef, err := ResolveAdapterAndRefs(e, tokenRegistry, selector, tc.TokenPoolRef, tc.TokenRef)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve token for pre-batch snapshot of chain selector %d: %w", selector, err)
		}
		activePool, err := reader.GetActivePool(e, selector, fullTokenRef, tc.RegistryRef)
		if err != nil {
			return nil, fmt.Errorf("failed to read pre-batch active pool for chain selector %d: %w", selector, err)
		}
		snapshot[selector] = activePool
	}

	return snapshot, nil
}

// applyTokenTransferFeeConfigs applies the requested fee configs for every src→dst lane of a
// source chain. FeeQuoter and token-pool writes are each grouped by target contract, so each
// contract is called once.
//
// NOTE: fees can be configured on either the pool or fee quoter. If a v1.6 OnRamp
// is being used, then the FeeQuoter has precedence and the pool fees are ignored.
// If a v2.0 OnRamp is being used, then the pool fees have precedence, and if they
// are disabled, then the FeeQuoter fees are used as a fallback. Both are written so
// the effective fee is the same regardless of which OnRamp version is live.
func applyTokenTransferFeeConfigs(
	e cldf.Environment,
	src uint64,
	fullSrcPoolRef datastore.AddressRef,
	fullSrcTokenRef datastore.AddressRef,
	srcToDstFeeCfgs map[uint64]PartialTokenTransferFeeConfig,
) ([]mcms_types.BatchOperation, []cldf_ops.Report[any, any], error) {
	if fullSrcPoolRef.Version == nil {
		return nil, nil, fmt.Errorf("token pool version is required to apply token transfer fee config for chain selector %d", src)
	}

	var batches []mcms_types.BatchOperation
	var reports []cldf_ops.Report[any, any]

	fqBatches, fqReports, err := ApplyTokenTransferFeeConfigOnFeeQuoter(e.OperationsBundle, e.BlockChains, e.DataStore, src, fullSrcTokenRef, srcToDstFeeCfgs)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to apply token transfer fee config on fee quoter for chain selector %d: %w", src, err)
	}
	batches = append(batches, fqBatches...)
	reports = append(reports, fqReports...)

	if fullSrcPoolRef.Version.GreaterThanEqual(utils.Version_2_0_0) {
		poolBatches, poolReports, err := applyTokenTransferFeeConfigOnTokenPool(e, src, fullSrcPoolRef, fullSrcTokenRef, srcToDstFeeCfgs)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to apply token transfer fee config on token pool for chain selector %d: %w", src, err)
		}
		batches = append(batches, poolBatches...)
		reports = append(reports, poolReports...)
	}

	return batches, reports, nil
}

func applyTokenTransferFeeConfigOnTokenPool(
	e cldf.Environment,
	src uint64,
	fullSrcPoolRef datastore.AddressRef,
	fullSrcTokenRef datastore.AddressRef,
	srcToDstFeeCfgs map[uint64]PartialTokenTransferFeeConfig,
) ([]mcms_types.BatchOperation, []cldf_ops.Report[any, any], error) {
	feeAdapter, err := ResolveTokenFeeAdapter(e, src, fullSrcPoolRef)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to resolve token fee adapter for chain selector %d and token pool address %s: %w", src, fullSrcPoolRef.Address, err)
	}
	if fullSrcPoolRef.Address == "" {
		return nil, nil, fmt.Errorf("token pool address is required to apply token transfer fee config for chain selector %d", src)
	}
	poolAddress, err := TokenPoolCounterpartAddress(e, src, fullSrcPoolRef, fullSrcTokenRef)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to derive token pool address for chain selector %d: %w", src, err)
	}

	settings := make(map[uint64]*TokenTransferFeeConfig, len(srcToDstFeeCfgs))
	for _, dst := range slices.Sorted(maps.Keys(srcToDstFeeCfgs)) {
		partial := srcToDstFeeCfgs[dst]

		onChainConfig, err := feeAdapter.GetOnchainTokenTransferFeeConfig(e, poolAddress, src, dst)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to get on-chain token transfer fee config for pool %s on chain selector %d and remote chain selector %d: %w", poolAddress, src, dst, err)
		}
		defaultConfig := GetDefaultChainAgnosticTokenTransferFeeConfig(
			src,
			dst,
		)

		// Resolution strategy:
		// (1) If on-chain config is enabled, merge it with the user's provided config (giving precedence to user's config)
		// (2) Fall back to sensible defaults merged with user's provided config (giving precedence to user's config)
		var requestedConfig TokenTransferFeeConfig
		if onChainConfig.IsEnabled {
			requestedConfig = partial.MergeWith(onChainConfig)
		} else {
			requestedConfig = partial.MergeWith(defaultConfig)
		}

		if !requestedConfig.IsEnabled && !onChainConfig.IsEnabled {
			e.Logger.Infof("Skipping token transfer fee config for chain selector %d and remote chain selector %d since pool fee override is already disabled", src, dst)
			continue
		}

		if requestedConfig == onChainConfig {
			e.Logger.Infof("Skipping token transfer fee config for chain selector %d and remote chain selector %d since the desired config is the same as the current on-chain config", src, dst)
			continue
		}

		settings[dst] = &requestedConfig
	}

	if len(settings) == 0 {
		return nil, nil, nil
	}

	result, err := cldf_ops.ExecuteSequence(
		e.OperationsBundle,
		feeAdapter.SetTokenTransferFee(&e),
		e.BlockChains,
		SetTokenTransferFeeSequenceInput{
			Selector: src,
			Settings: map[string]map[uint64]*TokenTransferFeeConfig{
				poolAddress: settings,
			},
		},
	)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to execute set token transfer fee sequence for chain selector %d: %w", src, err)
	}

	return result.Output.BatchOps, result.ExecutionReports, nil
}

// ApplyTokenTransferFeeConfigOnFeeQuoter resolves and applies token transfer fee configs for the
// given src→dst lanes on the chain's FeeQuoter. Writes are grouped by fee-quoter contract so each
// contract is called once. It takes the bundle/blockchains/datastore directly so versioned
// sequences can call it without constructing a deployment.Environment.
func ApplyTokenTransferFeeConfigOnFeeQuoter(
	b cldf_ops.Bundle,
	chains cldf_chain.BlockChains,
	ds datastore.DataStore,
	src uint64,
	fullSrcTokenRef datastore.AddressRef,
	srcToDstFeeCfgs map[uint64]PartialTokenTransferFeeConfig,
) ([]mcms_types.BatchOperation, []cldf_ops.Report[any, any], error) {
	tokAddress := fullSrcTokenRef.Address
	if tokAddress == "" {
		return nil, nil, fmt.Errorf("source token address is required to apply token transfer fee config for chain selector %d", src)
	}

	type feeQuoterGroup struct {
		settings map[uint64]map[string]*fees.TokenTransferFeeArgs
		adapter  fees.FeeAdapter
		fqRef    datastore.AddressRef
	}
	// Group by the string form of the key: datastore.AddressRefKey is an interface whose struct holds
	// a *semver.Version pointer, so using it directly as a map key compares pointers and would split
	// the same FeeQuoter into one group per resolution.
	groups := make(map[string]*feeQuoterGroup)

	var order []string
	for _, dst := range slices.Sorted(maps.Keys(srcToDstFeeCfgs)) {
		partial := srcToDstFeeCfgs[dst]

		onRampAdapter, _, feeAdapter, fqRef, err := fees.ResolveOnRampAndFeeQuoter(b, chains, ds, src, dst)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to resolve fee adapter for chain selector %d and remote chain selector %d: %w", src, dst, err)
		}

		// NOTE: the TokenTransferFeeConfig for token pools is V2-focused and
		// does NOT have MaxFeeUSDCents fields. As a result we will reuse the
		// existing value from the chain or fallback to a sensible default if
		// it isn't set on chain. It can't be configured directly by the user
		// at the moment, but realistically speaking this should not an issue
		// since we've never had the need to modify it after we initially set
		// it to MaxUint32.
		onChainConfig, err := feeAdapter.GetOnchainTokenTransferFeeConfig(b, chains, fqRef, src, dst, tokAddress)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to get current on-chain token transfer fee config for chain selector %d and remote chain selector %d: %w", src, dst, err)
		}

		// The default depends on the OnRamp version, not the FeeQuoter version, so resolve it from the
		// OnRamp adapter (a 2.0 OnRamp zeroes the FeeQuoter fee; a 1.x OnRamp keeps the 1.x lane default).
		defaultConfig := onRampAdapter.GetDefaultTokenTransferFeeConfig(src, dst)

		// Resolution strategy:
		// (1) If on-chain config is enabled, merge it with the user's provided config (giving precedence to user's config)
		// (2) Fall back to sensible defaults merged with user's provided config (giving precedence to user's config)
		var requestedConfig fees.TokenTransferFeeArgs
		if onChainConfig.IsEnabled {
			requestedConfig = fees.TokenTransferFeeArgs{
				MinFeeUSDCents:    partial.DefaultFinalityFeeUSDCents.GetOrDefault(onChainConfig.MinFeeUSDCents),
				DeciBps:           partial.DefaultFinalityTransferFeeBps.GetOrDefault(onChainConfig.DeciBps),
				DestBytesOverhead: partial.DestBytesOverhead.GetOrDefault(onChainConfig.DestBytesOverhead),
				DestGasOverhead:   partial.DestGasOverhead.GetOrDefault(onChainConfig.DestGasOverhead),
				IsEnabled:         partial.IsEnabled.GetOrDefault(onChainConfig.IsEnabled),
				MaxFeeUSDCents:    onChainConfig.MaxFeeUSDCents,
			}
		} else {
			requestedConfig = fees.TokenTransferFeeArgs{
				MinFeeUSDCents:    partial.DefaultFinalityFeeUSDCents.GetOrDefault(defaultConfig.MinFeeUSDCents),
				DeciBps:           partial.DefaultFinalityTransferFeeBps.GetOrDefault(defaultConfig.DeciBps),
				DestBytesOverhead: partial.DestBytesOverhead.GetOrDefault(defaultConfig.DestBytesOverhead),
				DestGasOverhead:   partial.DestGasOverhead.GetOrDefault(defaultConfig.DestGasOverhead),
				IsEnabled:         partial.IsEnabled.GetOrDefault(defaultConfig.IsEnabled),
				MaxFeeUSDCents:    defaultConfig.MaxFeeUSDCents,
			}
		}

		if !requestedConfig.IsEnabled && !onChainConfig.IsEnabled {
			b.Logger.Infof("Skipping token transfer fee config for chain selector %d and remote chain selector %d since legacy lane fee config is already disabled", src, dst)
			continue
		}

		if requestedConfig == onChainConfig {
			b.Logger.Infof("Skipping token transfer fee config for chain selector %d and remote chain selector %d since the desired config is the same as the current on-chain config", src, dst)
			continue
		}

		key := fqRef.Key().String()
		group, ok := groups[key]
		if !ok {
			group = &feeQuoterGroup{
				settings: make(map[uint64]map[string]*fees.TokenTransferFeeArgs),
				adapter:  feeAdapter,
				fqRef:    fqRef,
			}
			groups[key] = group
			order = append(order, key)
		}
		group.settings[dst] = map[string]*fees.TokenTransferFeeArgs{tokAddress: &requestedConfig}
	}

	var batches []mcms_types.BatchOperation
	var reports []cldf_ops.Report[any, any]
	for _, key := range order {
		group := groups[key]
		result, err := cldf_ops.ExecuteSequence(
			b,
			group.adapter.SetTokenTransferFee(ds, group.fqRef),
			chains,
			fees.SetTokenTransferFeeSequenceInput{
				Selector: src,
				Settings: group.settings,
			},
		)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to execute set token transfer fee sequence for chain selector %d: %w", src, err)
		}
		batches = append(batches, result.Output.BatchOps...)
		reports = append(reports, result.ExecutionReports...)
	}

	return batches, reports, nil
}

// deriveTokenCounterpart returns the bytes a local pool stores as its remote
// token: DeriveTokenCounterpart when the adapter provides one, else the native
// token bytes unchanged. Remote POOL entries store DeriveTokenPoolCounterpart's
// output.
func deriveTokenCounterpart(e cldf.Environment, chainSelector uint64, adapter TokenAdapter, nativePool, nativeToken []byte) ([]byte, error) {
	if d, ok := adapter.(TokenCounterpartDeriver); ok {
		return d.DeriveTokenCounterpart(e, chainSelector, nativePool, nativeToken)
	}
	return nativeToken, nil
}

func convertRemoteChainConfig(
	e cldf.Environment,
	chainSelector uint64,
	tokenAdapterRegistry *TokenAdapterRegistry,
	remoteChainSelector uint64,
	inCfg RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef],
	cpCfg RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef],
) (RemoteChainConfig[[]byte, string], error) {
	if err := inCfg.Validate(); err != nil {
		return RemoteChainConfig[[]byte, string]{}, fmt.Errorf("invalid remote chain config (chain %d → %d): %w", chainSelector, remoteChainSelector, err)
	}
	if err := cpCfg.Validate(); err != nil {
		return RemoteChainConfig[[]byte, string]{}, fmt.Errorf("invalid counterpart remote chain config (chain %d → %d): %w", remoteChainSelector, chainSelector, err)
	}

	var outbound, inbound *RateLimiterConfigFloatInput
	if ob, inOk := inCfg.GetOutboundRateLimitBuckets().DefaultBucket(); inOk {
		outbound = &ob.RateLimit
	}
	if ib, cpOk := cpCfg.GetOutboundRateLimitBuckets().DefaultBucket(); cpOk {
		inbound = &ib.RateLimit
	}

	// a chain's inbound rate limiter config should be based on the remote chain's outbound rate limiter config
	// to ensure that the remote chain is configured to allow the desired traffic from this chain.
	// The values here should NOT be passed in decimal adjusted but rather the adapters should be responsible for performing
	// any necessary decimal adjustments based on the token decimals on each chain.
	outCfg := RemoteChainConfig[[]byte, string]{
		InboundRateLimiterConfig:  inbound,
		OutboundRateLimiterConfig: outbound,
		InboundRateLimits:         cpCfg.OutboundRateLimits,
		OutboundRateLimits:        inCfg.OutboundRateLimits,
		TokenTransferFeeConfig:    inCfg.TokenTransferFeeConfig,
	}

	if inCfg.RemotePool != nil {
		fullRemotePoolRef, err := ResolveTokenPoolRef(e, tokenAdapterRegistry, remoteChainSelector, *inCfg.RemotePool)
		if err != nil {
			return outCfg, fmt.Errorf("failed to resolve remote pool ref %s: %w", datastore_utils.SprintRef(*inCfg.RemotePool), err)
		}
		remoteAdapter, _, err := ResolveAdapter(tokenAdapterRegistry, remoteChainSelector, fullRemotePoolRef.Version)
		if err != nil {
			return outCfg, fmt.Errorf("failed to resolve remote adapter for remote chain selector %d: %w", remoteChainSelector, err)
		}
		outCfg.RemotePool, err = remoteAdapter.AddressRefToBytes(fullRemotePoolRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to convert remote pool ref %s to bytes: %w", datastore_utils.SprintRef(*inCfg.RemotePool), err)
		}

		// If DeriveTokenAddress succeeds, then this has higher precedence than the token ref provided in the input since it is
		// derived from on chain data (and hence more reliable). If it fails, then we fall back to using the token ref provided
		// in the input and try to resolve it from the datastore first (to avoid RPC calls) then fall back to on chain data.
		derivedTokenAddr, deriveErr := remoteAdapter.DeriveTokenAddress(e, remoteChainSelector, fullRemotePoolRef)
		var resolvedTokenRef datastore.AddressRef
		switch {
		case deriveErr == nil:
			e.Logger.Infof("Successfully derived remote token address %s for remote chain selector %d from remote pool ref %s", derivedTokenAddr, remoteChainSelector, datastore_utils.SprintRef(fullRemotePoolRef))
			resolvedTokenRef, err = ResolveTokenRef(e, tokenAdapterRegistry, remoteChainSelector, datastore.AddressRef{ChainSelector: remoteChainSelector, Address: derivedTokenAddr})
			if err != nil {
				return outCfg, fmt.Errorf("failed to resolve remote token after derivation %s: %w", derivedTokenAddr, err)
			}
		case inCfg.RemoteToken != nil:
			e.Logger.Infof("Derivation of remote token address failed for remote chain selector %d (%s). Falling back to resolving remote token from provided token ref %s", remoteChainSelector, deriveErr.Error(), datastore_utils.SprintRef(*inCfg.RemoteToken))
			resolvedTokenRef, err = ResolveTokenRef(e, tokenAdapterRegistry, remoteChainSelector, *inCfg.RemoteToken)
			if err != nil {
				return outCfg, fmt.Errorf("failed to resolve remote token ref %s: %w", datastore_utils.SprintRef(*inCfg.RemoteToken), err)
			}
		default:
			return outCfg, fmt.Errorf("failed to derive remote token address and no remote token ref provided for remote chain selector %d: %w", remoteChainSelector, deriveErr)
		}
		// The derivation APIs operate on the remote family's native token
		// bytes; only the stored RemoteToken field uses the dest form.
		nativeRemoteToken, err := remoteAdapter.AddressRefToBytes(resolvedTokenRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to convert remote token to native bytes for remote chain selector %d: %w", remoteChainSelector, err)
		}
		outCfg.RemoteToken, err = deriveTokenCounterpart(e, remoteChainSelector, remoteAdapter, outCfg.RemotePool, nativeRemoteToken)
		if err != nil {
			return outCfg, fmt.Errorf("failed to convert remote token to bytes for remote chain selector %d: %w", remoteChainSelector, err)
		}

		outCfg.RemoteToken = common.LeftPadBytes(outCfg.RemoteToken, 32)
		outCfg.RemoteDecimals, err = remoteAdapter.DeriveTokenDecimals(e, remoteChainSelector, fullRemotePoolRef, nativeRemoteToken)
		if err != nil {
			return outCfg, fmt.Errorf("failed to get remote token decimals for remote chain selector %d: %w", remoteChainSelector, err)
		}
		outCfg.RemotePool, err = remoteAdapter.DeriveTokenPoolCounterpart(e, remoteChainSelector, outCfg.RemotePool, nativeRemoteToken)
		if err != nil {
			return outCfg, fmt.Errorf("failed to derive remote pool counterpart for remote chain selector %d: %w", remoteChainSelector, err)
		}
	}
	for _, ccvRef := range inCfg.OutboundCCVs {
		ref, err := deploy.TryNormalizeAddressRef(chainSelector, ccvRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to normalize outbound CCV ref address for chain selector %d: %w", chainSelector, err)
		}
		fullCCVRef, err := datastore_utils.FindAndFormatRef(e.DataStore, ref, chainSelector, datastore_utils.FullRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to resolve outbound CCV ref %s: %w", datastore_utils.SprintRef(ref), err)
		}
		outCfg.OutboundCCVs = append(outCfg.OutboundCCVs, fullCCVRef.Address)
	}
	for _, ccvRef := range inCfg.InboundCCVs {
		ref, err := deploy.TryNormalizeAddressRef(chainSelector, ccvRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to normalize inbound CCV ref address for chain selector %d: %w", chainSelector, err)
		}
		fullCCVRef, err := datastore_utils.FindAndFormatRef(e.DataStore, ref, chainSelector, datastore_utils.FullRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to resolve inbound CCV ref %s: %w", datastore_utils.SprintRef(ref), err)
		}
		outCfg.InboundCCVs = append(outCfg.InboundCCVs, fullCCVRef.Address)
	}
	for _, ccvRef := range inCfg.OutboundCCVsToAddAboveThreshold {
		ref, err := deploy.TryNormalizeAddressRef(chainSelector, ccvRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to normalize outbound CCV-above-threshold ref address for chain selector %d: %w", chainSelector, err)
		}
		fullCCVRef, err := datastore_utils.FindAndFormatRef(e.DataStore, ref, chainSelector, datastore_utils.FullRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to resolve outbound CCV to add above threshold ref %s: %w", datastore_utils.SprintRef(ref), err)
		}
		outCfg.OutboundCCVsToAddAboveThreshold = append(outCfg.OutboundCCVsToAddAboveThreshold, fullCCVRef.Address)
	}
	for _, ccvRef := range inCfg.InboundCCVsToAddAboveThreshold {
		ref, err := deploy.TryNormalizeAddressRef(chainSelector, ccvRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to normalize inbound CCV-above-threshold ref address for chain selector %d: %w", chainSelector, err)
		}
		fullCCVRef, err := datastore_utils.FindAndFormatRef(e.DataStore, ref, chainSelector, datastore_utils.FullRef)
		if err != nil {
			return outCfg, fmt.Errorf("failed to resolve inbound CCV to add above threshold ref %s: %w", datastore_utils.SprintRef(ref), err)
		}
		outCfg.InboundCCVsToAddAboveThreshold = append(outCfg.InboundCCVsToAddAboveThreshold, fullCCVRef.Address)
	}
	return outCfg, nil
}

// LegacyFeesForAutoMigrate reads legacy lane fees from the fee quoter or onramp and resolves them
// against rc's YAML input. When YAML specifies tokenTransferFeeConfig, fields merge with legacy;
// when YAML omits fees, legacy is imported when enabled. Returns nil when legacy is disabled and
// YAML omits fees. Partial YAML without isEnabled is rejected.
//
// On CCIP 2.0 lanes the OnRamp charges a flat token network fee on top of any V2 pool fee. The legacy
// FeeQuoter/OnRamp token fee already includes the old lane default, which is what the 2.0 OnRamp's
// token network fee was seeded from, so we subtract it before importing the legacy fee onto the pool
// (clamped at zero). Without this the same fee is charged twice.
func LegacyFeesForAutoMigrate[R any, CCV any](
	e cldf.Environment,
	localSelector uint64,
	remoteSelector uint64,
	tokenAddress string,
	rc RemoteChainConfig[R, CCV],
) (*PartialTokenTransferFeeConfig, error) {
	input := rc.TokenTransferFeeConfig
	if input != nil {
		if enabled, ok := input.IsEnabled.Get(); ok && !enabled {
			return input, nil
		}
	}

	onRampAdapter, onRampRef, feeAdapter, fqRef, err := fees.ResolveOnRampAndFeeQuoter(e.OperationsBundle, e.BlockChains, e.DataStore, localSelector, remoteSelector)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to resolve fee adapter for chain selector %d and remote chain selector %d: %w",
			localSelector, remoteSelector, err,
		)
	}

	legacyTTFC, err := feeAdapter.GetOnchainTokenTransferFeeConfig(e.OperationsBundle, e.BlockChains, fqRef, localSelector, remoteSelector, tokenAddress)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to discover token transfer fee config for remote chain selector %d on chain selector %d: %w",
			remoteSelector, localSelector, err,
		)
	}

	// On 2.0 lanes the OnRamp token network fee must be subtracted from the legacy fee. This only
	// matters when there is a legacy fee to import and the lane's OnRamp is actually 2.0: a 1.x OnRamp
	// charges no token network fee, so its legacy fee is imported as-is. If a 2.0 OnRamp's adapter cannot
	// read the fee, refuse rather than import the full legacy fee and reintroduce the double charge.
	var networkFeeUSDCents uint32
	if legacyTTFC.IsEnabled && onRampRef.Version != nil && onRampRef.Version.GreaterThanEqual(utils.Version_2_0_0) {
		onRampReader, hasOnRampReader := onRampAdapter.(fees.OnRampDestChainConfigReader)
		if !hasOnRampReader {
			return nil, fmt.Errorf(
				"OnRamp adapter for version %s cannot read the token network fee; refusing to import the legacy fee without subtracting it",
				onRampRef.Version,
			)
		}
		if onRampCfg, err := onRampReader.GetOnchainOnRampDestChainConfig(e.OperationsBundle, e.BlockChains, onRampRef, localSelector, remoteSelector); err != nil {
			return nil, fmt.Errorf("failed to read OnRamp dest chain config for chain selector %d and remote chain selector %d: %w", localSelector, remoteSelector, err)
		} else {
			networkFeeUSDCents = uint32(onRampCfg.TokenNetworkFeeUSDCents)
		}
	}

	// Import the legacy per-token fee minus the OnRamp's token network fee so the total charged stays
	// equal to the legacy fee. Let L be the legacy per-token fee (`legacyTTFC.MinFeeUSDCents`) and N the
	// OnRamp token network fee (`networkFeeUSDCents`) — the flat lane fee a 2.0 OnRamp adds on top of the
	// pool/FeeQuoter fee:
	//
	//   - L > N: import L - N, so the total charged is (L - N) + N = L.
	//   - 0 < L < N: L - N would be negative, and the pool fee cannot be negative, so clamp to 0 and log
	//     it. The total charged becomes N, which is above the legacy fee.
	//   - L == 0: import 0 unchanged. The OnRamp still charges N, so the total charged becomes N; that is
	//     the OnRamp network fee applying on its own, not a clamp of the import, so it is not logged.
	importedFeeUSDCents := uint32(0)
	if legacyTTFC.MinFeeUSDCents > 0 {
		switch {
		case legacyTTFC.MinFeeUSDCents > networkFeeUSDCents:
			importedFeeUSDCents = legacyTTFC.MinFeeUSDCents - networkFeeUSDCents
		case legacyTTFC.MinFeeUSDCents < networkFeeUSDCents:
			e.Logger.Warnf(
				"legacy token fee (%d cents) for token %s on %d->%d is below the OnRamp token network fee (%d cents); clamping the imported pool fee to 0",
				legacyTTFC.MinFeeUSDCents, tokenAddress, localSelector, remoteSelector, networkFeeUSDCents,
			)
		}
	}

	legacy := TokenTransferFeeConfig{
		DestGasOverhead:               legacyTTFC.DestGasOverhead,
		DestBytesOverhead:             legacyTTFC.DestBytesOverhead,
		DefaultFinalityFeeUSDCents:    importedFeeUSDCents,
		CustomFinalityFeeUSDCents:     0,
		DefaultFinalityTransferFeeBps: legacyTTFC.DeciBps,
		CustomFinalityTransferFeeBps:  0,
		IsEnabled:                     legacyTTFC.IsEnabled,
	}

	if legacy.IsEnabled {
		var partial PartialTokenTransferFeeConfig
		if input == nil {
			partial = partial.Populate(legacy)
			return &partial, nil
		}
		if _, ok := input.IsEnabled.Get(); ok {
			partial = partial.Populate(input.MergeWith(legacy))
			return &partial, nil
		}
		return nil, fmt.Errorf("tokenTransferFeeConfig must set isEnabled")
	}
	if input == nil {
		return nil, nil
	}
	if _, ok := input.IsEnabled.Get(); !ok {
		return nil, fmt.Errorf("tokenTransferFeeConfig must set isEnabled")
	}

	return input, nil
}

// LegacyRateLimitsForAutoMigrate reads default-bucket rate limits from the legacy active pool and
// resolves them against rc's YAML input. When YAML specifies both directions, limits are validated
// and nil is returned. When YAML omits both, on-chain limits are returned for MigrationMetadata
// (bigint passthrough, including disabled or mixed enablement). Partial YAML is rejected.
// legacyPoolRef supplies version/type for inbound decimal-basis normalization; rc supplies remote decimals.
func LegacyRateLimitsForAutoMigrate[R any, CCV any](
	e cldf.Environment,
	reader RateLimitReaderAdapter,
	localSelector uint64,
	remoteSelector uint64,
	legacyPoolRef datastore.AddressRef,
	tokenRef datastore.AddressRef,
	localDecimals uint8,
	rc RemoteChainConfig[R, CCV],
) (*OnchainRateLimits, error) {
	defaultOutbound, defaultOutboundOk := rc.GetOutboundRateLimitBuckets().DefaultBucket()
	defaultInbound, defaultInboundOk := rc.GetInboundRateLimitBuckets().DefaultBucket()
	if defaultOutboundOk != defaultInboundOk {
		return nil, fmt.Errorf(
			"default outbound and inbound rate limits must both be specified together in deployment input or fully omitted",
		)
	}

	if defaultOutboundOk && defaultInboundOk {
		if err := defaultOutbound.RateLimit.Validate(); err != nil {
			return nil, fmt.Errorf("outbound rate limiter config: %w", err)
		}
		if err := defaultInbound.RateLimit.Validate(); err != nil {
			return nil, fmt.Errorf("inbound rate limiter config: %w", err)
		}
		return nil, nil
	}

	legacy, err := reader.GetOnchainRateLimits(
		e.OperationsBundle,
		e.BlockChains,
		e.DataStore,
		localSelector,
		legacyPoolRef,
		tokenRef,
		remoteSelector,
		false,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to read on-chain rate limits from legacy pool for remote chain %d: %w",
			remoteSelector, err,
		)
	}

	chainFamily, err := chain_selectors.GetSelectorFamily(localSelector)
	if err != nil {
		return nil, fmt.Errorf("failed to get chain family for chain selector %d: %w", localSelector, err)
	}

	inboundLegacy := legacy.Inbound
	if !DoesPoolUseLocalDecimals(chainFamily, legacyPoolRef.Version, legacyPoolRef.Type.String()) && rc.RemoteDecimals != 0 {
		inboundLegacy = RebaseRateLimiterConfig(legacy.Inbound, rc.RemoteDecimals, localDecimals)
	}

	return &OnchainRateLimits{
		Outbound: legacy.Outbound,
		Inbound:  inboundLegacy,
	}, nil
}

// TokenPoolCounterpartAddress returns the address that identifies the pool for this token in the
// pool's own family, as TokenFeeAdapter expects it. That is the pool address itself on EVM, and the
// pool config PDA on Solana, where one pool program serves many mints. When the counterpart is the
// pool itself, poolRef.Address is returned unchanged.
func TokenPoolCounterpartAddress(e cldf.Environment, sel uint64, poolRef, tokenRef datastore.AddressRef) (string, error) {
	adapter, _, err := ResolveAdapter(GetTokenAdapterRegistry(), sel, poolRef.Version)
	if err != nil {
		return "", fmt.Errorf("failed to resolve token adapter: %w", err)
	}
	poolBytes, err := adapter.AddressRefToBytes(poolRef)
	if err != nil {
		return "", fmt.Errorf("failed to convert token pool ref to bytes: %w", err)
	}
	tokenBytes, err := adapter.AddressRefToBytes(tokenRef)
	if err != nil {
		return "", fmt.Errorf("failed to convert token ref to bytes: %w", err)
	}
	counterpart, err := adapter.DeriveTokenPoolCounterpart(e, sel, poolBytes, tokenBytes)
	if err != nil {
		return "", fmt.Errorf("failed to derive token pool counterpart: %w", err)
	}
	if bytes.Equal(counterpart, poolBytes) {
		return poolRef.Address, nil
	}
	return deploy.BytesToString(sel, counterpart)
}

func ResolveTokenFeeAdapter(e cldf.Environment, sel uint64, poolRef datastore.AddressRef) (TokenFeeAdapter, error) {
	registry := GetTokenAdapterRegistry()

	fam, err := chain_selectors.GetSelectorFamily(sel)
	if err != nil {
		return nil, fmt.Errorf("failed to get chain selector family for selector %d: %w", sel, err)
	}

	ref, err := ResolveTokenPoolRef(e, registry, sel, poolRef)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve token pool ref: %w", err)
	}

	tokAdapter, ok := registry.GetTokenAdapter(fam, ref.Version)
	if !ok {
		return nil, fmt.Errorf("no token adapter found for chain family %s and pool ref %s", fam, datastore_utils.SprintRef(poolRef))
	}

	feeAdapter, ok := tokAdapter.(TokenFeeAdapter)
	if !ok {
		return nil, fmt.Errorf("token adapter for chain family %s and pool ref %s does not implement TokenFeeAdapter", fam, datastore_utils.SprintRef(poolRef))
	}

	return feeAdapter, nil
}

// GetDefaultChainAgnosticTokenTransferFeeConfig returns the default token transfer fee configuration
// for a V2 token pool on the given source and destination chains. On CCIP 2.0 the OnRamp already charges
// the lane's token network fee (tokenNetworkFeeUSDCents) in addition to any pool fee, so the pool fee
// defaults to zero to avoid double charging. Only the gas/bytes overheads are populated; callers that
// need a non-zero pool fee (e.g. an agreed fee share with an asset issuer) must set it explicitly via
// the optional overrides argument. Unlike the FeeQuoter default, the V2 pool default is lane-independent,
// so src and dst are accepted for signature parity but not used.
func GetDefaultChainAgnosticTokenTransferFeeConfig(src uint64, dst uint64, overrides ...func(*TokenTransferFeeConfig)) TokenTransferFeeConfig {
	cfg := TokenTransferFeeConfig{
		DefaultFinalityTransferFeeBps: 0,
		CustomFinalityTransferFeeBps:  0,
		DefaultFinalityFeeUSDCents:    0,
		CustomFinalityFeeUSDCents:     0,
		DestBytesOverhead:             32,
		DestGasOverhead:               90_000,
		IsEnabled:                     true,
	}

	for _, override := range overrides {
		override(&cfg)
	}

	return cfg
}
