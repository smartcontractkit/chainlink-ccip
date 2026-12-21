package deployment

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/stretchr/testify/require"

	evm_datastore_utils "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/datastore"
	bnmERC20ops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20"
	bnmERC20DripOps "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/burn_mint_erc20_with_drip"
	tpapOps "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/token_pool_and_proxy"
	bnmOpsV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/burn_mint_token_pool"
	token_pool_ops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/token_pool"
	evmtokensseq "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/sequences/tokens"
	tarbindings "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v1_5_0/token_admin_registry"
	erc20LockBoxBindings "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v2_0_0/erc20_lock_box"
	lnrpoolV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v2_0_0/lock_release_token_pool"
	tokenpoolV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v2_0_0/token_pool"
	"github.com/smartcontractkit/chainlink-ccip/deployment/fees"
	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-ccip/deployment/testhelpers"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	cciputils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	ccvadapters "github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/adapters"
	v2changesets "github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/changesets"
	ev_contract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	bnmERC20DripBindings "github.com/smartcontractkit/chainlink-evm/gethwrappers/shared/generated/1_5_0/burn_mint_erc20_with_drip"

	evmadpV1_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/adapters"
	evmseqV1_6_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_0/sequences"
	testsetupV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/testsetup"

	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_1/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_1/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_2/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/adapters"
)

// Chain A is 18 decimals, chain B is 6 decimals. The decimal mismatch exercises the pre-1.6.1 inbound
// rate-limit decimal rebasing in the auto-migrate import path.
const (
	migDecimalsA = 18
	migDecimalsB = 6
)

// legacyPairSpec captures what differs between legacy pool generations when standing up the
// starting state for an upgrade test.
type legacyPairSpec struct {
	poolType  deployment.ContractType
	tokenType deployment.ContractType
	decimalsA uint8
	decimalsB uint8
	// acceptLiquidity is required (non-nil) for lock-release pool types and must stay nil for
	// burn-mint ones. The v1.5.0 deploy sequence rejects a nil value for
	// LockReleaseTokenPoolAndProxy because the flag is immutable once constructed.
	acceptLiquidity *bool
	singlePool      bool
}

// legacyPairSpecFor derives the spec from the legacy pool version.
//
// v1.5.0's burn-mint pool is BurnMintTokenPoolAndProxy - one contract that is its own proxy - and
// is paired with BurnMintERC20WithDrip, whose decimals are fixed at 18 by its constructor. So the
// v1.5.0 case cannot carry the 18/6 decimal mismatch that the v1.5.1 and v1.6.1 cases use to
// exercise pre-1.6.1 inbound rate-limit rebasing; that path stays covered by those cases. What
// v1.5.0 adds instead is the narrower pool ABI (see singlePool).
func legacyPairSpecFor(oldPoolVersion *semver.Version) legacyPairSpec {
	if oldPoolVersion.Equal(cciputils.Version_1_5_0) {
		return legacyPairSpec{
			poolType:  cciputils.BurnMintTokenPoolAndProxy,
			tokenType: bnmERC20DripOps.ContractType,
			decimalsA: 18,
			decimalsB: 18,
			// v1.5.0 stores exactly ONE remote pool per lane: it has getRemotePool(uint64) and no
			// getRemotePools(). Retargeting therefore replaces rather than appends.
			singlePool: true,
		}
	}

	return legacyPairSpec{
		poolType:  cciputils.BurnMintTokenPool,
		tokenType: bnmERC20ops.ContractType,
		decimalsA: migDecimalsA,
		decimalsB: migDecimalsB,
	}
}

// legacyBnMPair is the result of deploying and connecting a legacy BurnMint pool pair across two chains,
// used as the starting point for v2.0 upgrade tests.
type legacyBnMPair struct {
	spec         legacyPairSpec
	env          *deployment.Environment
	selA, selB   uint64
	tokAddrA     common.Address
	tokAddrB     common.Address
	oldPoolAddrA common.Address
	oldPoolAddrB common.Address
	tarAddrA     common.Address
}

// autoMigrateUpgradeOpts configures optional YAML overrides for runAutoMigrateUpgrade.
type autoMigrateUpgradeOpts struct {
	feeOverrideCfg    *tokensapi.PartialTokenTransferFeeConfig
	explicitRemote    bool
	skipLegacyFeeSeed bool
	// legacyMinFeeUSDCents overrides the seeded legacy per-token fee (default 100). Set below the
	// lane's OnRamp network fee to exercise the clamp-to-zero path.
	legacyMinFeeUSDCents uint32
	// legacyPoolType overrides the legacy pool type legacyPairSpecFor picks for the version. Used
	// to start a v1.5.0 upgrade from the plain BurnMintTokenPool instead of the *AndProxy pool.
	legacyPoolType deployment.ContractType
}

// TestTokenExpansionMigration_AutoMigrate exercises AutoMigrateRemoteChains upgrades from legacy BnM
// pools to v2.0.0: full remote discovery from an empty RemoteChains map, partial YAML fee cfg merge,
// explicit remote token/pool refs, and no legacy fee import when legacy FQ lane fees aren't enabled.
// v1.5.0, v1.5.1 and v1.6.1 are covered. v1.5.1 vs v1.6.1 contrast inbound RL decimal rebasing
// against native local decimals; v1.5.0 additionally covers the BurnMintTokenPoolAndProxy ABI,
// whose single-remote-pool-per-lane storage makes reverse propagation a replace rather than an
// append. The v1_5_0_plain cases start from the plain (non-proxy) BurnMintTokenPool 1.5.0, which
// shares that ABI but is a distinct contract - they are what pin its upgrade path.
func TestTokenExpansionMigration_AutoMigrate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name           string
		oldPoolVersion *semver.Version
		autoMigrateOpt *autoMigrateUpgradeOpts
	}{
		{
			name:           "v1_5_0_to_v2_0_0/full_discovery",
			oldPoolVersion: cciputils.Version_1_5_0,
			autoMigrateOpt: nil,
		},
		{
			name:           "v1_5_0_to_v2_0_0/explicit_remote_refs",
			oldPoolVersion: cciputils.Version_1_5_0,
			autoMigrateOpt: &autoMigrateUpgradeOpts{explicitRemote: true},
		},
		{
			name:           "v1_5_0_to_v2_0_0/no_legacy_fees",
			oldPoolVersion: cciputils.Version_1_5_0,
			autoMigrateOpt: &autoMigrateUpgradeOpts{skipLegacyFeeSeed: true},
		},
		{
			name:           "v1_5_0_to_v2_0_0/partial_yaml_fee_merge",
			oldPoolVersion: cciputils.Version_1_5_0,
			autoMigrateOpt: &autoMigrateUpgradeOpts{
				feeOverrideCfg: &tokensapi.PartialTokenTransferFeeConfig{
					IsEnabled:                  cciputils.NewOptional(true),
					DefaultFinalityFeeUSDCents: cciputils.NewOptional(uint32(99)),
				},
			},
		},
		{
			name:           "v1_5_0_plain_to_v2_0_0/full_discovery",
			oldPoolVersion: cciputils.Version_1_5_0,
			autoMigrateOpt: &autoMigrateUpgradeOpts{legacyPoolType: cciputils.BurnMintTokenPool},
		},
		{
			name:           "v1_5_0_plain_to_v2_0_0/explicit_remote_refs",
			oldPoolVersion: cciputils.Version_1_5_0,
			autoMigrateOpt: &autoMigrateUpgradeOpts{legacyPoolType: cciputils.BurnMintTokenPool, explicitRemote: true},
		},
		{
			name:           "v1_5_1_to_v2_0_0/full_discovery",
			oldPoolVersion: cciputils.Version_1_5_1,
			autoMigrateOpt: nil,
		},
		{
			name:           "v1_6_1_to_v2_0_0/full_discovery",
			oldPoolVersion: cciputils.Version_1_6_1,
			autoMigrateOpt: nil,
		},
		{
			name:           "v1_5_1_to_v2_0_0/explicit_remote_refs",
			oldPoolVersion: cciputils.Version_1_5_1,
			autoMigrateOpt: &autoMigrateUpgradeOpts{explicitRemote: true},
		},
		{
			name:           "v1_6_1_to_v2_0_0/explicit_remote_refs",
			oldPoolVersion: cciputils.Version_1_6_1,
			autoMigrateOpt: &autoMigrateUpgradeOpts{explicitRemote: true},
		},
		{
			name:           "v1_5_1_to_v2_0_0/no_legacy_fees",
			oldPoolVersion: cciputils.Version_1_5_1,
			autoMigrateOpt: &autoMigrateUpgradeOpts{skipLegacyFeeSeed: true},
		},
		{
			name:           "v1_6_1_to_v2_0_0/no_legacy_fees",
			oldPoolVersion: cciputils.Version_1_6_1,
			autoMigrateOpt: &autoMigrateUpgradeOpts{skipLegacyFeeSeed: true},
		},
		{
			name:           "v1_5_1_to_v2_0_0/partial_yaml_fee_merge",
			oldPoolVersion: cciputils.Version_1_5_1,
			autoMigrateOpt: &autoMigrateUpgradeOpts{
				feeOverrideCfg: &tokensapi.PartialTokenTransferFeeConfig{
					IsEnabled:                  cciputils.NewOptional(true),
					DefaultFinalityFeeUSDCents: cciputils.NewOptional(uint32(99)),
				},
			},
		},
		{
			name:           "v1_6_1_to_v2_0_0/partial_yaml_fee_merge",
			oldPoolVersion: cciputils.Version_1_6_1,
			autoMigrateOpt: &autoMigrateUpgradeOpts{
				feeOverrideCfg: &tokensapi.PartialTokenTransferFeeConfig{
					IsEnabled:                  cciputils.NewOptional(true),
					DefaultFinalityFeeUSDCents: cciputils.NewOptional(uint32(99)),
				},
			},
		},
		{
			name:           "v1_6_1_to_v2_0_0/legacy_fee_below_network_fee",
			oldPoolVersion: cciputils.Version_1_6_1,
			autoMigrateOpt: &autoMigrateUpgradeOpts{legacyMinFeeUSDCents: 10},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runAutoMigrateUpgrade(t, tc.oldPoolVersion, tc.autoMigrateOpt)
		})
	}
}

// TestTokenExpansionMigration_RequiresAllChainsWithoutAutoMigrate is the negative case: when
// AutoMigrateRemoteChains is false (the default), configuring a v2.0.0 pool over an existing
// active pool must still error if `RemoteChains` doesn't include every chain that the active
// pool supports (i.e. the original behavior before the auto migrate flag was introduced). We
// invoke ConfigureTokenPoolForRemoteChains directly with an empty RemoteChains so the active
// pool's supported chain (B) is missing.
func TestTokenExpansionMigration_RequiresAllChainsWithoutAutoMigrate(t *testing.T) {
	t.Parallel()
	s := setupLegacyConnectedBnMPair(t, cciputils.Version_1_5_1)
	_, err := cldf_ops.ExecuteSequence(
		s.env.OperationsBundle,
		evmtokensseq.ConfigureTokenPoolForRemoteChains,
		s.env.BlockChains.EVMChains()[s.selA],
		evmtokensseq.ConfigureTokenPoolForRemoteChainsInput{
			ChainSelector:    s.selA,
			TokenPoolAddress: common.HexToAddress("0x000000000000000000000000000000000000dEaD"),
			RegistryAddress:  s.tarAddrA,
			TokenAddress:     s.tokAddrA,
			RemoteChains:     nil,
		},
	)
	require.Error(t, err)
	require.ErrorContains(t, err, "remoteChains must include all active pool supported chains")
}

// TestTokenExpansionMigration_ExtendPoolDoesNotRequireAllRemotes is the extend case: when the active
// pool in TAR is already the v2 pool being configured, RemoteChains may list only new remotes and
// must not be rejected for omitting chains the pool already supports.
func TestTokenExpansionMigration_ExtendPoolDoesNotRequireAllRemotes(t *testing.T) {
	t.Parallel()
	const newPoolQualA = "MIG_EXTEND_NEW_POOL_A"

	s := setupLegacyConnectedBnMPair(t, cciputils.Version_1_6_1)
	e, selA := s.env, s.selA

	// Migrate chain A's pool to v2.0 using AutoMigrateRemoteChains (remotes, rate limits, and legacy fees)
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	upgradeOut, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: cciputils.Version_2_0_0,
		MCMS:                mcms.Input{},
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			selA: {
				SkipOwnershipTransfer: true,
				TokenPoolVersion:      cciputils.Version_2_0_0,
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: newPoolQualA,
					PoolType:           bnmOpsV2_0_0.ContractType.String(),
					TokenRef:           &datastore.AddressRef{Address: s.tokAddrA.Hex()},
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					AutoMigrateRemoteChains: true,
					RemoteChains:            nil,
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, e, upgradeOut.DataStore)

	// Ensure the new v2.0 pool was added to the datastore.
	newPoolAddrA, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: selA,
		Type:          datastore.ContractType(bnmOpsV2_0_0.ContractType),
		Version:       bnmOpsV2_0_0.Version,
		Qualifier:     newPoolQualA,
	}, selA, evm_datastore_utils.ToEVMAddress)
	require.NoError(t, err)

	// At this point, the pool is already migrated, so calling ConfigureTokenPoolForRemoteChains again
	// on the pool should NOT require every remote chain to be listed. Instead, we are now in "extend"
	// mode (i.e. you only need to list the new remotes you want to add to the pool).
	chainA := e.BlockChains.EVMChains()[selA]
	_, err = cldf_ops.ExecuteSequence(
		e.OperationsBundle,
		evmtokensseq.ConfigureTokenPoolForRemoteChains,
		chainA,
		evmtokensseq.ConfigureTokenPoolForRemoteChainsInput{
			ChainSelector:    selA,
			TokenPoolAddress: newPoolAddrA,
			RegistryAddress:  s.tarAddrA,
			TokenAddress:     s.tokAddrA,
			RemoteChains:     nil,
		},
	)
	require.NoError(t, err)
}

// setupLegacyConnectedBnMPair deploys v2.0 core contracts on two chains, then deploys a legacy
// (oldPoolVersion) BurnMint token+pool pair, connects them bidirectionally, and registers each
// in its TokenAdminRegistry. It returns the resolved addresses for use in upgrade tests.
func setupLegacyConnectedBnMPair(t *testing.T, oldPoolVersion *semver.Version) legacyBnMPair {
	t.Helper()
	return setupLegacyConnectedPair(t, oldPoolVersion, legacyPairSpecFor(oldPoolVersion))
}

// setupLegacyConnectedPair is setupLegacyConnectedBnMPair with the pool/token shape supplied
// directly, so a caller can stand up a non-burn-mint legacy pair (see the v1.5.0 lock-release test).
func setupLegacyConnectedPair(t *testing.T, oldPoolVersion *semver.Version, spec legacyPairSpec) legacyBnMPair {
	t.Helper()

	const oldPoolQualA = "MIG_OLD_POOL_A"
	const oldPoolQualB = "MIG_OLD_POOL_B"
	const tokenSymbolA = "MIG_TOK_A"
	const tokenSymbolB = "MIG_TOK_B"

	selA := chainsel.TEST_90000001.Selector
	selB := chainsel.TEST_90000002.Selector
	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{selA, selB}))
	require.NoError(t, err)

	// Deploy v2.0 core contracts (deployer-owned, so changesets run with the deployer key and no MCMS).
	cumulative := datastore.NewMemoryDataStore()
	DeployChainContractsV2_0_0(t, e, cumulative, selA)
	DeployChainContractsV2_0_0(t, e, cumulative, selB)
	e.DataStore = cumulative.Seal()

	// Wire CCIP lanes between the test chains. Required for legacy fee import during auto-migrate
	// (ResolveFeeAdapter / FeeQuoter reads on A → B).
	// DeployChainContracts caches proxy GetTarget reads from before SetTarget; refresh the bundle
	// so lane configuration observes the updated on-chain executor target.
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	deployer := e.BlockChains.EVMChains()[selA].DeployerKey.From.Hex()
	connectOut, err := v2changesets.ConfigureChainsForLanesFromTopology(
		ccvadapters.GetCommitteeVerifierContractRegistry(),
		ccvadapters.GetChainFamilyRegistry(),
		changesets.GetRegistry(),
	).Apply(*e, v2changesets.ConfigureChainsForLanesFromTopologyConfig{
		Topology: NewLaneTopologyForV2(deployer, selA, selB),
		BuildLanesCrossFamilyConfig: v2changesets.BuildLanesCrossFamilyConfig{
			MCMS: mcms.Input{},
			Lanes: []v2changesets.CrossFamilyLanePair{
				{
					ChainA:          selA,
					ChainB:          selB,
					ChainAOverrides: NewLaneOverridesForV2(selA),
					ChainBOverrides: NewLaneOverridesForV2(selB),
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, e, connectOut.DataStore)

	// Deploy a legacy BurnMint pool pair (token + pool on each chain), connect them, and register in TAR.
	tokenPoolRL := tokensapi.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 100, Rate: 10}
	bnmPoolType := spec.poolType
	oldOut, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: cciputils.Version_1_6_0,
		MCMS:                mcms.Input{},
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			selA: {
				SkipOwnershipTransfer: true,
				TokenPoolVersion:      oldPoolVersion,
				DeployTokenInput: &tokensapi.DeployTokenInput{
					Name: "Migration Token A", Symbol: tokenSymbolA, Decimals: spec.decimalsA,
					Type: spec.tokenType, Supply: nil,
				},
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: oldPoolQualA,
					PoolType:           bnmPoolType.String(),
					AcceptLiquidity:    spec.acceptLiquidity,
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
						selB: {OutboundRateLimiterConfig: &tokenPoolRL},
					},
				},
			},
			selB: {
				SkipOwnershipTransfer: true,
				TokenPoolVersion:      oldPoolVersion,
				DeployTokenInput: &tokensapi.DeployTokenInput{
					Name: "Migration Token B", Symbol: tokenSymbolB, Decimals: spec.decimalsB,
					Type: spec.tokenType, Supply: nil,
				},
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: oldPoolQualB,
					PoolType:           bnmPoolType.String(),
					AcceptLiquidity:    spec.acceptLiquidity,
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
						selA: {OutboundRateLimiterConfig: &tokenPoolRL},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, e, oldOut.DataStore)

	// Fetch the pool and token addresses from the datastore.
	evmAdapter := evmseqV1_6_0.EVMAdapter{}
	oldPoolAddrA, err := evmAdapter.FindLatestAddressRef(e.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: oldPoolQualA, Type: datastore.ContractType(bnmPoolType)})
	require.NoError(t, err)
	oldPoolAddrB, err := evmAdapter.FindLatestAddressRef(e.DataStore, datastore.AddressRef{ChainSelector: selB, Qualifier: oldPoolQualB, Type: datastore.ContractType(bnmPoolType)})
	require.NoError(t, err)
	tokAddrA, err := evmAdapter.FindOneTokenAddress(e.DataStore, selA, &datastore.AddressRef{Qualifier: tokenSymbolA})
	require.NoError(t, err)
	tokAddrB, err := evmAdapter.FindOneTokenAddress(e.DataStore, selB, &datastore.AddressRef{Qualifier: tokenSymbolB})
	require.NoError(t, err)

	// Sanity-check: old pool A is connected to B and is the active pool in the TAR.
	// getSupportedChains is ABI-identical across pool versions, so the v2.0 binding reads any version.
	chainA := e.BlockChains.EVMChains()[selA]
	oldPoolA, err := tokenpoolV2_0_0.NewTokenPool(oldPoolAddrA, chainA.Client)
	require.NoError(t, err)
	oldSupported, err := oldPoolA.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Contains(t, oldSupported, selB, "old pool A should support chain B before upgrade")

	// Ensure the TokenAdminRegistry points at the old pool before upgrade.
	tarAddrA, err := evmAdapter.GetTokenAdminRegistryAddress(e.DataStore, selA)
	require.NoError(t, err)
	tarA, err := tarbindings.NewTokenAdminRegistry(tarAddrA, chainA.Client)
	require.NoError(t, err)
	cfgBefore, err := tarA.GetTokenConfig(&bind.CallOpts{Context: t.Context()}, tokAddrA)
	require.NoError(t, err)
	require.Equal(t, oldPoolAddrA, cfgBefore.TokenPool, "active pool before upgrade should be the legacy pool")

	return legacyBnMPair{
		spec:         spec,
		env:          e,
		selA:         selA,
		selB:         selB,
		tokAddrA:     tokAddrA,
		tokAddrB:     tokAddrB,
		oldPoolAddrA: oldPoolAddrA,
		oldPoolAddrB: oldPoolAddrB,
		tarAddrA:     tarAddrA,
	}
}

func runAutoMigrateUpgrade(t *testing.T, oldPoolVersion *semver.Version, opts *autoMigrateUpgradeOpts) {
	t.Helper()

	const newPoolQualA = "MIG_NEW_POOL_A"

	skipLegacyFeeSeed := opts != nil && opts.skipLegacyFeeSeed
	spec := legacyPairSpecFor(oldPoolVersion)
	if opts != nil && opts.legacyPoolType != "" {
		spec.poolType = opts.legacyPoolType
	}
	s := setupLegacyConnectedPair(t, oldPoolVersion, spec)
	e, selA, selB := s.env, s.selA, s.selB
	chainA := e.BlockChains.EVMChains()[selA]

	// ConnectChains + token expansion may have cached pre-lane router reads; refresh before fee I/O.
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)

	// Get fee adapter for chain A -> B.
	onRampAdapter, onRampRef, feeAdapter, fqRef, err := fees.ResolveOnRampAndFeeQuoter(e.OperationsBundle, e.BlockChains, e.DataStore, selA, selB)
	require.NoError(t, err)

	var legacyFee fees.TokenTransferFeeArgs
	if skipLegacyFeeSeed {
		legacyFee, err = feeAdapter.GetOnchainTokenTransferFeeConfig(e.OperationsBundle, e.BlockChains, fqRef, selA, selB, s.tokAddrA.Hex())
		require.NoError(t, err)
		require.False(t, legacyFee.IsEnabled, "legacy lane fees should be disabled before upgrade")
	} else {
		legacyMinFeeUSDCents := uint32(100)
		if opts != nil && opts.legacyMinFeeUSDCents != 0 {
			legacyMinFeeUSDCents = opts.legacyMinFeeUSDCents
		}
		partialFee := fees.UnresolvedTokenTransferFeeArgs{
			DestBytesOverhead: cciputils.NewOptional(uint32(150_000)),
			DestGasOverhead:   cciputils.NewOptional(uint32(50_000)),
			MinFeeUSDCents:    cciputils.NewOptional(legacyMinFeeUSDCents),
			IsEnabled:         cciputils.NewOptional(true),
		}

		// Seed legacy lane fees for chain A -> B (direct sequence, no MCMS — deployer-owned contracts).
		resolvedFee := partialFee.Resolve(feeAdapter.GetDefaultTokenTransferFeeConfig(selA, selB))
		_, err = cldf_ops.ExecuteSequence(
			e.OperationsBundle,
			feeAdapter.SetTokenTransferFee(e.DataStore, fqRef),
			e.BlockChains,
			fees.SetTokenTransferFeeSequenceInput{
				Selector: selA,
				Settings: map[uint64]map[string]*fees.TokenTransferFeeArgs{
					selB: {s.tokAddrA.Hex(): resolvedFee},
				},
			},
		)
		require.NoError(t, err)

		// FeeQuoter should have been seeded with the values above for chain A -> B.
		legacyFee, err = feeAdapter.GetOnchainTokenTransferFeeConfig(e.OperationsBundle, e.BlockChains, fqRef, selA, selB, s.tokAddrA.Hex())
		require.NoError(t, err)
		require.Equal(t, resolvedFee.MinFeeUSDCents, legacyFee.MinFeeUSDCents)
		require.Equal(t, resolvedFee.DestGasOverhead, legacyFee.DestGasOverhead)
		require.Equal(t, resolvedFee.DestBytesOverhead, legacyFee.DestBytesOverhead)
		require.Equal(t, resolvedFee.IsEnabled, legacyFee.IsEnabled)
		require.True(t, legacyFee.IsEnabled, "seeded legacy fee config should be enabled")
	}
	perChain := map[uint64]tokensapi.TokenExpansionInputPerChain{
		selA: {
			SkipOwnershipTransfer: true,
			TokenPoolVersion:      cciputils.Version_2_0_0,
			DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
				TokenPoolQualifier: newPoolQualA,
				PoolType:           bnmOpsV2_0_0.ContractType.String(),
				TokenRef:           &datastore.AddressRef{Address: s.tokAddrA.Hex()},
			},
			TokenTransferConfig: &tokensapi.TokenTransferConfig{
				AutoMigrateRemoteChains: true,
				RemoteChains:            nil,
			},
		},
	}

	// Handle additional test options: fee override and/or explicit remoteToken/remotePool
	if opts != nil && (opts.feeOverrideCfg != nil || opts.explicitRemote) {
		rc := tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{}
		if opts.feeOverrideCfg != nil {
			rc.TokenTransferFeeConfig = opts.feeOverrideCfg
		}
		if opts.explicitRemote {
			rc.RemoteToken = &datastore.AddressRef{Address: s.tokAddrB.Hex()}
			rc.RemotePool = &datastore.AddressRef{Address: s.oldPoolAddrB.Hex()}
		}
		// ConfigureTokensForTransfers requires a counterpart entry for chain B when A lists B in RemoteChains.
		perChain[selA].TokenTransferConfig.RemoteChains = map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
			selB: rc,
		}
		perChain[selB] = tokensapi.TokenExpansionInputPerChain{
			SkipOwnershipTransfer: true,
			TokenTransferConfig: &tokensapi.TokenTransferConfig{
				TokenPoolRef: datastore.AddressRef{Address: s.oldPoolAddrB.Hex()},
				TokenRef:     datastore.AddressRef{Address: s.tokAddrB.Hex()},
				RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
					selA: {},
				},
			},
		}
	}

	// Migrate chain A's pool to v2.0 using AutoMigrateRemoteChains (remotes, rate limits, and legacy fees
	// imported automatically). Refresh the bundle so fee discovery sees post-lane-connect router state.
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	upgradeOut, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
		ChainAdapterVersion:         cciputils.Version_2_0_0,
		MCMS:                        mcms.Input{},
		TokenExpansionInputPerChain: perChain,
	})
	require.NoError(t, err)
	MergeAddresses(t, e, upgradeOut.DataStore)

	// Ensure the new v2.0 pool was added to the datastore.
	newPoolRef := datastore.AddressRef{ChainSelector: selA, Type: datastore.ContractType(bnmOpsV2_0_0.ContractType), Version: bnmOpsV2_0_0.Version, Qualifier: newPoolQualA}
	newPoolAddrA, err := datastore_utils.FindAndFormatRef(e.DataStore, newPoolRef, selA, evm_datastore_utils.ToEVMAddress)
	require.NoError(t, err)
	require.NotEqual(t, s.oldPoolAddrA, newPoolAddrA, "new pool must be a distinct contract from the old pool")
	newPoolA, err := tokenpoolV2_0_0.NewTokenPool(newPoolAddrA, chainA.Client)
	require.NoError(t, err)

	// Apply the fee override (if any) to the legacy lane fee to compute the expected merged result.
	gotFee, err := newPoolA.GetTokenTransferFeeConfig(&bind.CallOpts{Context: t.Context()}, common.Address{}, selB, finality.RawWaitForFinality, []byte{})
	require.NoError(t, err)
	if skipLegacyFeeSeed {
		require.False(t, gotFee.IsEnabled, "pool fee should stay disabled when legacy fees were never enabled")
	} else {
		var yamlPartial tokensapi.PartialTokenTransferFeeConfig
		if opts != nil && opts.feeOverrideCfg != nil {
			yamlPartial = *opts.feeOverrideCfg
		}

		// On 2.0 lanes the migration imports the legacy fee minus the OnRamp token network fee so the
		// total charged (network + pool) equals the legacy fee.
		onRampReader, ok := onRampAdapter.(fees.OnRampDestChainConfigReader)
		require.True(t, ok, "OnRamp adapter must implement OnRampDestChainConfigReader")
		onRampCfg, err := onRampReader.GetOnchainOnRampDestChainConfig(e.OperationsBundle, e.BlockChains, onRampRef, selA, selB)
		require.NoError(t, err)

		networkFeeUSDCents := uint32(onRampCfg.TokenNetworkFeeUSDCents)
		importedFeeUSDCents := uint32(0)
		switch {
		case legacyFee.MinFeeUSDCents > networkFeeUSDCents:
			importedFeeUSDCents = legacyFee.MinFeeUSDCents - networkFeeUSDCents
		case opts != nil && opts.legacyMinFeeUSDCents != 0:
			// Clamp case: the seeded legacy fee must actually be below the network fee.
			require.Less(t, legacyFee.MinFeeUSDCents, networkFeeUSDCents,
				"clamp case requires the legacy fee to be below the OnRamp network fee")
		}

		legacyTpCfg := tokensapi.TokenTransferFeeConfig{
			DestGasOverhead:               legacyFee.DestGasOverhead,
			DestBytesOverhead:             legacyFee.DestBytesOverhead,
			DefaultFinalityFeeUSDCents:    importedFeeUSDCents,
			CustomFinalityFeeUSDCents:     0,
			DefaultFinalityTransferFeeBps: legacyFee.DeciBps,
			CustomFinalityTransferFeeBps:  0,
			IsEnabled:                     legacyFee.IsEnabled,
		}

		// expectedFee mirrors the discovery merge (YAML + legacy lane). Apply merges again with on-chain pool
		// state or defaults, but auto-migrate Populate sets every field so that second merge is a no-op for values.
		expectedFee := yamlPartial.MergeWith(legacyTpCfg)

		require.Equal(t, expectedFee.DefaultFinalityFeeUSDCents, gotFee.FinalityFeeUSDCents, "finality fee USD cents")
		require.Equal(t, expectedFee.DestGasOverhead, gotFee.DestGasOverhead, "dest gas overhead")
		require.Equal(t, expectedFee.DestBytesOverhead, gotFee.DestBytesOverhead, "dest bytes overhead")
		require.Equal(t, expectedFee.IsEnabled, gotFee.IsEnabled, "fee config enabled")
		require.Equal(t, expectedFee.DefaultFinalityTransferFeeBps, gotFee.FinalityTransferFeeBps, "finality transfer fee bps")
		require.Equal(t, expectedFee.CustomFinalityTransferFeeBps, gotFee.FastFinalityTransferFeeBps, "fast finality transfer fee bps")
		require.Equal(t, expectedFee.CustomFinalityFeeUSDCents, gotFee.FastFinalityFeeUSDCents, "fast finality fee USD cents")
		if opts != nil && opts.feeOverrideCfg != nil {
			legacyOnlyFee := tokensapi.PartialTokenTransferFeeConfig{}.MergeWith(legacyTpCfg)
			require.NotEqual(t, legacyOnlyFee, expectedFee, "YAML fee override should change at least one resolved field vs legacy-only import")
		}
	}

	// The new pool supports chain B (discovered from the active pool, or backfilled when listed for a fee override).
	newSupported, err := newPoolA.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Contains(t, newSupported, selB, "auto-migrated new pool A should support chain B")

	// Remote token carried forward from the active pool.
	gotRemoteToken, err := newPoolA.GetRemoteToken(&bind.CallOpts{Context: t.Context()}, selB)
	require.NoError(t, err)
	require.Equal(t, common.LeftPadBytes(s.tokAddrB.Bytes(), 32), gotRemoteToken, "remote token for chain B should be carried forward")

	// Remote pool carried forward — the old remote pool (pool B) must be among the registered remotes.
	gotRemotePools, err := newPoolA.GetRemotePools(&bind.CallOpts{Context: t.Context()}, selB)
	require.NoError(t, err)
	require.Contains(t, gotRemotePools, common.LeftPadBytes(s.oldPoolAddrB.Bytes(), 32), "remote pool B should be carried forward")

	// Rate limits carried forward and decimal-correct (all expressed in chain A's 18 decimals).
	// Outbound is scaled by local decimals with no premium, so it is exact for both versions. Inbound is
	// the counterpart's outbound + 10%; the x1.1 introduces a float64 rounding artifact in GenerateTPRLConfigs
	// whose magnitude differs between the rebased (v1.5.1) and native (v1.6.1) paths, so we assert inbound
	// within a tolerance far below 1 token yet far above any decimal-magnitude error (which would be off by
	// factors of 10^6 or more).
	e18 := new(big.Int).Exp(big.NewInt(10), big.NewInt(migDecimalsA), nil)
	const rlTolerance = int64(1e9) // ~1e-9 tokens at 18 decimals; absorbs float ULP, catches decimal bugs
	rl, err := newPoolA.GetCurrentRateLimiterState(&bind.CallOpts{Context: t.Context()}, selB, false)
	require.NoError(t, err)
	require.True(t, rl.OutboundRateLimiterState.IsEnabled, "outbound rate limit should be enabled")
	RequireBigIntsEqual(t, new(big.Int).Mul(big.NewInt(100), e18), rl.OutboundRateLimiterState.Capacity, "outbound capacity")
	RequireBigIntsEqual(t, new(big.Int).Mul(big.NewInt(10), e18), rl.OutboundRateLimiterState.Rate, "outbound rate")
	require.True(t, rl.InboundRateLimiterState.IsEnabled, "inbound rate limit should be enabled")
	RequireBigIntsApprox(t, new(big.Int).Mul(big.NewInt(110), e18), rl.InboundRateLimiterState.Capacity, rlTolerance, "inbound capacity")
	RequireBigIntsApprox(t, new(big.Int).Mul(big.NewInt(11), e18), rl.InboundRateLimiterState.Rate, rlTolerance, "inbound rate")

	// The TokenAdminRegistry now points at the new pool.
	tarA, err := tarbindings.NewTokenAdminRegistry(s.tarAddrA, chainA.Client)
	require.NoError(t, err)
	cfgAfter, err := tarA.GetTokenConfig(&bind.CallOpts{Context: t.Context()}, s.tokAddrA)
	require.NoError(t, err)
	require.Equal(t, newPoolAddrA, cfgAfter.TokenPool, "TAR should be switched to the new v2.0 pool")

	// Reverse propagation: the legacy pool on the remote chain (B_old) should now have the new pool (A_new)
	// in its remote pool list for chain A. This is the counterpart direction of autoMigrateRemoteChains —
	// handled by autoMigrateRemoteChains reverse propagation in processTokenConfigForChain.
	chainB := e.BlockChains.EVMChains()[selB]
	wantRemotePoolA := common.LeftPadBytes(newPoolAddrA.Bytes(), 32)
	if s.spec.singlePool {
		// A v1.5.0 pool has no getRemotePools() and holds a single remote pool per lane, so reverse
		// propagation goes through setRemotePool and REPLACES the entry rather than appending to it.
		// That is a real behavioural difference from v1.5.1+: there is no window in which the old and
		// new pool A are both accepted by pool B, so messages already in flight from old pool A are
		// rejected with InvalidSourcePoolAddress. Asserted here so the cutover is pinned, not implied.
		oldPoolB, err := tpapOps.NewTokenPoolAndProxyContract(s.oldPoolAddrB, chainB.Client)
		require.NoError(t, err)
		gotRemotePoolB, err := oldPoolB.GetRemotePool(&bind.CallOpts{Context: t.Context()}, selA)
		require.NoError(t, err)
		require.Equal(t, wantRemotePoolA, gotRemotePoolB,
			"reverse propagation: v1.5.0 pool B should now point at new pool A for chain A")
		require.NotEqual(t, common.LeftPadBytes(s.oldPoolAddrA.Bytes(), 32), gotRemotePoolB,
			"v1.5.0 stores one remote pool per lane, so the old pool A entry must have been replaced")

		return
	}

	oldPoolB, err := tokenpoolV2_0_0.NewTokenPool(s.oldPoolAddrB, chainB.Client)
	require.NoError(t, err)
	gotRemotePoolsB, err := oldPoolB.GetRemotePools(&bind.CallOpts{Context: t.Context()}, selA)
	require.NoError(t, err)
	require.Contains(t, gotRemotePoolsB, wantRemotePoolA,
		"reverse propagation: legacy pool B should have new pool A in remote pools for chain A")
}

// TestTokenExpansionMigration_LiquidityMigration exercises the full token pool liquidity migration
// for a LockRelease pool on a single chain: seed (partial liquidity from the legacy pool into the
// new lockbox), activate (configure new pool + setPool on TAR + transfer pool/lockbox ownership to
// the timelock, including autoMigrateRemoteChains) and cleanup (drain the orphaned legacy pool via
// the standalone MigrateLockReleasePoolLiquidity changeset through real MCMS). The cleanup phase
// exercises moving funds into a timelock-owned lockbox, where the add-auth step routes through MCMS.
func TestTokenExpansionMigration_LiquidityMigration(t *testing.T) {
	t.Parallel()
	const (
		totalLiquidity = 1
		oldPoolQual    = "MIG_LNR_A_V1"
		dummyPoolQual  = "MIG_LNR_B_V1"
		tokenSymbol    = "MIG_SEED_TOK"
		newPoolQual    = "MIG_LNR_A_V2"
		migrateHalf    = uint16(5000) // seed 50%, leave the rest for cleanup
	)

	// Setup test environment
	selA := chainsel.TEST_90000001.Selector
	selB := chainsel.TEST_90000002.Selector
	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{selA, selB}))
	require.NoError(t, err)
	chainA, ok := e.BlockChains.EVMChains()[selA]
	require.True(t, ok)

	// Deploy chain contracts
	SeedUltraFastCurseMCMS(t, e)
	cumulative := datastore.NewMemoryDataStore()
	DeployChainContractsV2_0_0(t, e, cumulative, selA)
	DeployChainContractsV2_0_0(t, e, cumulative, selB)
	e.DataStore = cumulative.Seal()
	DeployMCMS(t, e, selA, []string{cciputils.CLLQualifier})
	DeployMCMS(t, e, selB, []string{cciputils.CLLQualifier})

	// Wire CCIP lanes between the test chains. Required for the Activate step's autoMigrateRemoteChains
	// to resolve the fee adapter and import legacy lane fees for the A → B lane (no OnRamp = fee import
	// fail).
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	deployer := e.BlockChains.EVMChains()[selA].DeployerKey.From.Hex()
	connectOut, err := v2changesets.ConfigureChainsForLanesFromTopology(
		ccvadapters.GetCommitteeVerifierContractRegistry(),
		ccvadapters.GetChainFamilyRegistry(),
		changesets.GetRegistry(),
	).Apply(*e, v2changesets.ConfigureChainsForLanesFromTopologyConfig{
		Topology: NewLaneTopologyForV2(deployer, selA, selB),
		BuildLanesCrossFamilyConfig: v2changesets.BuildLanesCrossFamilyConfig{
			MCMS: mcms.Input{},
			Lanes: []v2changesets.CrossFamilyLanePair{
				{
					ChainA:          selA,
					ChainB:          selB,
					ChainAOverrides: NewLaneOverridesForV2(selA),
					ChainBOverrides: NewLaneOverridesForV2(selB),
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, e, connectOut.DataStore)

	// Deploy legacy pools and tokens - RemoteChains naturally registers both pools on TAR
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	out1, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: cciputils.Version_1_6_1,
		MCMS:                mcms.Input{},
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			selA: {
				SkipOwnershipTransfer: false,
				TokenPoolVersion:      cciputils.Version_1_6_1,
				DeployTokenInput: &tokensapi.DeployTokenInput{
					Name:          "Seed Test Token",
					Type:          bnmERC20DripOps.ContractType,
					Symbol:        tokenSymbol,
					Decimals:      18,
					Supply:        new(uint64(totalLiquidity * 100)),
					ExternalAdmin: chainA.DeployerKey.From.Hex(),
				},
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: oldPoolQual,
					PoolType:           cciputils.LockReleaseTokenPool.String(),
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
						selB: {OutboundRateLimiterConfig: &tokensapi.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 100, Rate: 10}},
					},
				},
			},
			selB: {
				SkipOwnershipTransfer: true,
				TokenPoolVersion:      cciputils.Version_1_6_1,
				DeployTokenInput: &tokensapi.DeployTokenInput{
					Name:          "Dummy Test Token",
					Type:          bnmERC20DripOps.ContractType,
					Symbol:        tokenSymbol,
					Decimals:      18,
					Supply:        new(uint64(totalLiquidity * 100)),
					ExternalAdmin: chainA.DeployerKey.From.Hex(),
				},
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: dummyPoolQual,
					PoolType:           cciputils.LockReleaseTokenPool.String(),
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
						selA: {OutboundRateLimiterConfig: &tokensapi.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 100, Rate: 10}},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	testhelpers.ProcessTimelockProposals(t, *e, out1.MCMSTimelockProposals, false)
	MergeAddresses(t, e, out1.DataStore)

	// Resolve the deployed token and old pool A
	tokenFilter := datastore.AddressRef{
		Type:          datastore.ContractType(bnmERC20DripOps.ContractType),
		Qualifier:     tokenSymbol,
		ChainSelector: selA,
	}
	tokenResults := e.DataStore.Addresses().Filter(datastore_utils.AddressRefToFilters(tokenFilter)...)
	require.Len(t, tokenResults, 1)
	tokenAddr := common.HexToAddress(tokenResults[0].Address)

	oldPoolFilterA := datastore.AddressRef{
		Type:          datastore.ContractType(cciputils.LockReleaseTokenPool.String()),
		Qualifier:     oldPoolQual,
		ChainSelector: selA,
		Version:       cciputils.Version_1_6_1,
	}
	oldPoolResultsA := e.DataStore.Addresses().Filter(datastore_utils.AddressRefToFilters(oldPoolFilterA)...)
	require.Len(t, oldPoolResultsA, 1)
	oldPoolAddrA := common.HexToAddress(oldPoolResultsA[0].Address)

	// Resolve old pool B for the reverse-propagation assertion after activate
	oldPoolFilterB := datastore.AddressRef{
		Type:          datastore.ContractType(cciputils.LockReleaseTokenPool.String()),
		Qualifier:     dummyPoolQual,
		ChainSelector: selB,
		Version:       cciputils.Version_1_6_1,
	}
	oldPoolResultsB := e.DataStore.Addresses().Filter(datastore_utils.AddressRefToFilters(oldPoolFilterB)...)
	require.Len(t, oldPoolResultsB, 1)
	oldPoolAddrB := common.HexToAddress(oldPoolResultsB[0].Address)

	// Fund the old pool A with tokens
	bnmERC20Drip, err := bnmERC20DripBindings.NewBurnMintERC20WithDrip(tokenAddr, chainA.Client)
	require.NoError(t, err)
	tx, err := bnmERC20Drip.Drip(chainA.DeployerKey, oldPoolAddrA)
	require.NoError(t, err)
	_, err = chainA.Confirm(tx)
	require.NoError(t, err)

	// ---- Phase 1: Deploy the new pool and seed 50% of the liquidity into the new lockbox (deployer-owned lockbox) ----
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	out2, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: cciputils.Version_2_0_0,
		MCMS:                NewDefaultInputForMCMS("Deploy v2 pool with seed"),
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			selA: {
				SkipOwnershipTransfer: true,
				TokenPoolVersion:      cciputils.Version_2_0_0,
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: newPoolQual,
					PoolType:           cciputils.LockReleaseTokenPool.String(),
					TokenRef:           &datastore.AddressRef{Address: tokenAddr.Hex()},
					LiquidityMigrationAmount: &tokensapi.LockReleasePoolLiquidityMigrationAmount{
						Format: tokensapi.LiquidityMigrationAmountFormatBPS,
						Value:  fmt.Sprintf("%d", migrateHalf),
					},
				},
			},
		},
	})
	require.NoError(t, err)
	testhelpers.ProcessTimelockProposals(t, *e, out2.MCMSTimelockProposals, false)
	MergeAddresses(t, e, out2.DataStore)

	// Resolve the deployed token and new pool A
	newPoolFilterA := datastore.AddressRef{
		Type:          datastore.ContractType(cciputils.LockReleaseTokenPool.String()),
		Qualifier:     newPoolQual,
		ChainSelector: selA,
		Version:       cciputils.Version_2_0_0,
	}
	newPoolResultsA := e.DataStore.Addresses().Filter(datastore_utils.AddressRefToFilters(newPoolFilterA)...)
	require.Len(t, newPoolResultsA, 1)
	newPoolAddr := common.HexToAddress(newPoolResultsA[0].Address)

	// Get new pool A's lockbox
	v2Pool, err := lnrpoolV2_0_0.NewLockReleaseTokenPool(newPoolAddr, chainA.Client)
	require.NoError(t, err)
	lockboxAddr, err := v2Pool.GetLockBox(&bind.CallOpts{})
	require.NoError(t, err)
	require.NotEqual(t, common.Address{}, lockboxAddr)

	// Ensure the liquidity seed was correct: 50% of the total liquidity should have been transferred from the old pool to the new lockbox
	halfLiquidity := new(big.Int).SetUint64(5e17)
	lockboxBal, err := bnmERC20Drip.BalanceOf(&bind.CallOpts{Context: t.Context()}, lockboxAddr)
	require.NoError(t, err)
	require.Equal(t, halfLiquidity, lockboxBal, "lockbox should hold the 50% seed amount")

	// The deployer should still own the new pool after the seed step, since ownership transfer hasn't been applied yet
	seedOwner, err := v2Pool.Owner(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, chainA.DeployerKey.From, seedOwner, "new pool should be deployer-owned after seed")

	// Ensure the old pool retained the other 50% of the liquidity
	oldPoolBal, err := bnmERC20Drip.BalanceOf(&bind.CallOpts{Context: t.Context()}, oldPoolAddrA)
	require.NoError(t, err)
	require.Equal(t, halfLiquidity, oldPoolBal, "old pool should retain 50% after partial seed")

	// The TokenAdminRegistry should still point at the old pool after the seed step, since ownership transfer was skipped
	tarAddr, err := (&evmadpV1_0_0.EVMTokenBase{}).GetTokenAdminRegistryAddress(e.DataStore, selA)
	require.NoError(t, err)
	tar, err := tarbindings.NewTokenAdminRegistry(tarAddr, chainA.Client)
	require.NoError(t, err)
	tarPool, err := tar.GetPool(&bind.CallOpts{Context: t.Context()}, tokenAddr)
	require.NoError(t, err)
	require.Equal(t, oldPoolAddrA, tarPool, "TAR should still point at old pool after seed")

	// ---- Phase 2: Activate - configure new pool, switch TAR, transfer ownership to timelock ----
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	out3, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: cciputils.Version_2_0_0,
		MCMS:                NewDefaultInputForMCMS("Activate v2 pool"),
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			selA: {
				SkipOwnershipTransfer: false,
				TokenPoolVersion:      cciputils.Version_2_0_0,
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					TokenPoolRef:            datastore.AddressRef{Address: newPoolAddr.Hex()},
					TokenRef:                datastore.AddressRef{Address: tokenAddr.Hex()},
					AutoMigrateRemoteChains: true,
				},
			},
		},
	})
	require.NoError(t, err)
	testhelpers.ProcessTimelockProposals(t, *e, out3.MCMSTimelockProposals, false)
	MergeAddresses(t, e, out3.DataStore)

	// TAR should now point at the new pool
	tarPool, err = tar.GetPool(&bind.CallOpts{Context: t.Context()}, tokenAddr)
	require.NoError(t, err)
	require.Equal(t, newPoolAddr, tarPool, "TAR should point at new pool after activate")

	// Resolve the CLL timelock address
	mcmsReader, ok := changesets.GetRegistry().GetMCMSReader(chainsel.FamilyEVM)
	require.True(t, ok)
	timelockRef, err := mcmsReader.GetTimelockRef(*e, selA, mcms.Input{Qualifier: cciputils.CLLQualifier})
	require.NoError(t, err)
	timelockAddr := common.HexToAddress(timelockRef.Address)

	// Confirm that the new pool is owned by timelock after the activate step
	poolOwner, err := v2Pool.Owner(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, timelockAddr, poolOwner, "new pool should be timelock-owned after activate")

	// Confirm that the lockbox is owned by timelock after the activate step
	lockboxBindings, err := erc20LockBoxBindings.NewERC20LockBox(lockboxAddr, chainA.Client)
	require.NoError(t, err)
	lockboxOwner, err := lockboxBindings.Owner(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, timelockAddr, lockboxOwner, "lockbox should be timelock-owned after activate")

	// Reverse propagation: autoMigrateRemoteChains must have told the legacy pool B about the new A pool
	chainB, ok := e.BlockChains.EVMChains()[selB]
	require.True(t, ok)
	oldPoolB, err := tokenpoolV2_0_0.NewTokenPool(oldPoolAddrB, chainB.Client)
	require.NoError(t, err)
	gotRemotePoolsB, err := oldPoolB.GetRemotePools(&bind.CallOpts{Context: t.Context()}, selA)
	require.NoError(t, err)
	require.Contains(t, gotRemotePoolsB, common.LeftPadBytes(newPoolAddr.Bytes(), 32),
		"reverse propagation: legacy pool B should have new pool A in remote pools for chain A")

	// ---- Phase 3: Cleanup - drain the orphaned legacy pool via the standalone changeset (MCMS) ----
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	cleanupChangeset := tokensapi.MigrateLockReleasePoolLiquidity(tokensapi.GetTokenAdapterRegistry(), changesets.GetRegistry())
	cleanupOut, err := cleanupChangeset.Apply(*e, tokensapi.MigrateLockReleasePoolLiquidityConfig{
		MCMS: NewDefaultInputForMCMS("Drain orphaned legacy pool"),
		Migrations: []tokensapi.LockReleasePoolMigration{
			{
				ChainSelector: selA,
				OldPoolRef: datastore.AddressRef{
					ChainSelector: selA,
					Qualifier:     oldPoolQual,
					Type:          datastore.ContractType(cciputils.LockReleaseTokenPool.String()),
					Version:       cciputils.Version_1_6_1,
				},
				NewPoolRef: datastore.AddressRef{
					ChainSelector: selA,
					Qualifier:     newPoolQual,
					Type:          datastore.ContractType(cciputils.LockReleaseTokenPool.String()),
					Version:       cciputils.Version_2_0_0,
				},
				LiquidityMigrationAmount: &tokensapi.LockReleasePoolLiquidityMigrationAmount{
					Format: tokensapi.LiquidityMigrationAmountFormatBPS,
					Value:  "10000",
				},
			},
		},
	})
	require.NoError(t, err)
	testhelpers.ProcessTimelockProposals(t, *e, cleanupOut.MCMSTimelockProposals, false)
	MergeAddresses(t, e, cleanupOut.DataStore)

	// Old pool fully drained, lockbox holds all liquidity
	oldPoolBal, err = bnmERC20Drip.BalanceOf(&bind.CallOpts{Context: t.Context()}, oldPoolAddrA)
	require.NoError(t, err)
	require.Zero(t, oldPoolBal.Uint64(), "old pool should be fully drained after cleanup")
	lockboxBal, err = bnmERC20Drip.BalanceOf(&bind.CallOpts{Context: t.Context()}, lockboxAddr)
	require.NoError(t, err)
	require.Equal(t, new(big.Int).SetUint64(1e18), lockboxBal, "lockbox should hold all liquidity after cleanup")

	// Lockbox remains timelock-owned and the timelock is now an authorized caller (deposit flow)
	lockboxOwner, err = lockboxBindings.Owner(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, timelockAddr, lockboxOwner, "lockbox should remain timelock-owned after cleanup")
	authCallers, err := lockboxBindings.GetAllAuthorizedCallers(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Contains(t, authCallers, timelockAddr, "timelock should be an authorized caller after deposit")
}

// incrementalMigrationWeb is a fully-connected BurnMint web (A, B, C) migrated incrementally:
// A first (A1->A2), then B+C (B1->B2, C1->C2), where each migration uses autoMigrateRemoteChains
// (remotes discovered from the active legacy pool).
type incrementalMigrationWeb struct {
	e          *deployment.Environment
	tokenA     datastore.AddressRef
	tokenB     datastore.AddressRef
	tokenC     datastore.AddressRef
	v1PoolRefs map[uint64]datastore.AddressRef // legacy pools A1, B1, C1 keyed by chain selector
	v2PoolRefs []datastore.AddressRef          // migrated pools A2, B2, C2, in that order
	// aMigrationReports are the execution reports from the A1 -> A2 migration (A2 discovers B and C).
	aMigrationReports []cldf_ops.Report[any, any]
}

// setupIncrementalMigrationWeb deploys the v1 web and migrates it incrementally (see
// incrementalMigrationWeb).
func setupIncrementalMigrationWeb(t *testing.T) incrementalMigrationWeb {
	// Set up a new env with 3 chains
	selA := chainsel.TEST_90000001.Selector
	selB := chainsel.TEST_90000002.Selector
	selC := chainsel.TEST_90000003.Selector
	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{selA, selB, selC}))
	require.NoError(t, err)

	// Deploy chain contracts
	SeedUltraFastCurseMCMS(t, e)
	cumulative := datastore.NewMemoryDataStore()
	DeployChainContractsV2_0_0(t, e, cumulative, selA)
	DeployChainContractsV2_0_0(t, e, cumulative, selB)
	DeployChainContractsV2_0_0(t, e, cumulative, selC)
	e.DataStore = cumulative.Seal()

	// Deploy MCMS
	DeployMCMS(t, e, selA, []string{cciputils.CLLQualifier})
	DeployMCMS(t, e, selB, []string{cciputils.CLLQualifier})
	DeployMCMS(t, e, selC, []string{cciputils.CLLQualifier})

	// Create lanes
	deployerA := e.BlockChains.EVMChains()[selA].DeployerKey.From.Hex()
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	connectOut, err := v2changesets.ConfigureChainsForLanesFromTopology(
		ccvadapters.GetCommitteeVerifierContractRegistry(),
		ccvadapters.GetChainFamilyRegistry(),
		changesets.GetRegistry(),
	).Apply(*e, v2changesets.ConfigureChainsForLanesFromTopologyConfig{
		Topology: NewLaneTopologyForV2(deployerA, selA, selB, selC),
		BuildLanesCrossFamilyConfig: v2changesets.BuildLanesCrossFamilyConfig{
			MCMS: mcms.Input{},
			Lanes: []v2changesets.CrossFamilyLanePair{
				{ChainA: selA, ChainB: selB, ChainAOverrides: NewLaneOverridesForV2(selA), ChainBOverrides: NewLaneOverridesForV2(selB)},
				{ChainA: selA, ChainB: selC, ChainAOverrides: NewLaneOverridesForV2(selA), ChainBOverrides: NewLaneOverridesForV2(selC)},
				{ChainA: selB, ChainB: selC, ChainAOverrides: NewLaneOverridesForV2(selB), ChainBOverrides: NewLaneOverridesForV2(selC)},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, e, connectOut.DataStore)

	// Build a v1 token pool web
	legacyWeb := map[uint64]tokensapi.TokenExpansionInputPerChain{}
	for _, src := range []uint64{selA, selB, selC} {
		tokenQual := fmt.Sprintf("SEQWEB_TOKEN_%d", src)
		poolQual := fmt.Sprintf("SEQWEB_POOL_V1_%d", src)
		legacyWeb[src] = tokensapi.TokenExpansionInputPerChain{
			SkipOwnershipTransfer: true,
			TokenPoolVersion:      cciputils.Version_1_6_1,
			DeployTokenInput: &tokensapi.DeployTokenInput{
				Name: tokenQual, Symbol: tokenQual, Decimals: 18,
				Type: bnmERC20ops.ContractType, Supply: nil,
			},
			DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
				TokenPoolQualifier: poolQual,
				PoolType:           cciputils.BurnMintTokenPool.String(),
			},
			TokenTransferConfig: &tokensapi.TokenTransferConfig{
				RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{},
			},
		}
		for _, dst := range []uint64{selA, selB, selC} {
			if src != dst {
				legacyWeb[src].TokenTransferConfig.RemoteChains[dst] = tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{}
			}
		}
	}

	// Deploy the v1 BurnMint pool web (A, B, C all fully connected)
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	webOut, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
		TokenExpansionInputPerChain: legacyWeb,
		ChainAdapterVersion:         cciputils.Version_1_6_0,
		MCMS:                        mcms.Input{},
	})
	require.NoError(t, err)
	MergeAddresses(t, e, webOut.DataStore)

	// Fetch the deployed token addresses
	tokenRefA, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{Qualifier: legacyWeb[selA].DeployTokenInput.Symbol}, selA, datastore_utils.FullRef)
	require.NoError(t, err)
	tokenRefB, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{Qualifier: legacyWeb[selB].DeployTokenInput.Symbol}, selB, datastore_utils.FullRef)
	require.NoError(t, err)
	tokenRefC, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{Qualifier: legacyWeb[selC].DeployTokenInput.Symbol}, selC, datastore_utils.FullRef)
	require.NoError(t, err)

	// Seed legacy lane fees on A's FeeQuoter for A->B and A->C, so the A migration discovers two
	// fee-bearing lanes and exercises fee batching.
	e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
	_, _, feeAdapterA, fqRefA, err := fees.ResolveOnRampAndFeeQuoter(e.OperationsBundle, e.BlockChains, e.DataStore, selA, selB)
	require.NoError(t, err)
	seedLegacyFee := func(dst uint64) {
		partialFee := fees.UnresolvedTokenTransferFeeArgs{
			DestBytesOverhead: cciputils.NewOptional(uint32(150_000)),
			DestGasOverhead:   cciputils.NewOptional(uint32(50_000)),
			MinFeeUSDCents:    cciputils.NewOptional(uint32(100)),
			IsEnabled:         cciputils.NewOptional(true),
		}
		resolved := partialFee.Resolve(feeAdapterA.GetDefaultTokenTransferFeeConfig(selA, dst))
		_, err := cldf_ops.ExecuteSequence(
			e.OperationsBundle,
			feeAdapterA.SetTokenTransferFee(e.DataStore, fqRefA),
			e.BlockChains,
			fees.SetTokenTransferFeeSequenceInput{
				Selector: selA,
				Settings: map[uint64]map[string]*fees.TokenTransferFeeArgs{
					dst: {tokenRefA.Address: resolved},
				},
			},
		)
		require.NoError(t, err)
	}
	seedLegacyFee(selB)
	seedLegacyFee(selC)

	// Migrate a pool to v2 with autoMigrateRemoteChains (remotes discovered from the active pool)
	migrate := func(tokens []datastore.AddressRef) ([]datastore.AddressRef, []cldf_ops.Report[any, any]) {
		perChain := map[uint64]tokensapi.TokenExpansionInputPerChain{}
		for _, token := range tokens {
			sel := token.ChainSelector
			perChain[sel] = tokensapi.TokenExpansionInputPerChain{
				SkipOwnershipTransfer: true,
				TokenPoolVersion:      cciputils.Version_2_0_0,
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: fmt.Sprintf("SEQWEB_POOL_V2_%d", sel),
					PoolType:           cciputils.BurnMintTokenPool.String(),
					TokenRef:           &token,
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					AutoMigrateRemoteChains: true,
					RemoteChains:            nil,
				},
			}
		}
		e.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(e.OperationsBundle)
		out, err := tokensapi.TokenExpansion().Apply(*e, tokensapi.TokenExpansionInput{
			ChainAdapterVersion:         cciputils.Version_2_0_0,
			MCMS:                        NewDefaultInputForMCMS("migrate pools to v2"),
			TokenExpansionInputPerChain: perChain,
		})
		require.NoError(t, err)
		testhelpers.ProcessTimelockProposals(t, *e, out.MCMSTimelockProposals, false)
		MergeAddresses(t, e, out.DataStore)

		v2PoolRefs := []datastore.AddressRef{}
		for _, token := range tokens {
			v2PoolRefs = append(v2PoolRefs,
				out.DataStore.Addresses().Filter(
					datastore.AddressRefByType(datastore.ContractType(cciputils.BurnMintTokenPool)),
					datastore.AddressRefByChainSelector(token.ChainSelector),
					datastore.AddressRefByVersion(cciputils.Version_2_0_0),
				)...,
			)
		}

		return v2PoolRefs, out.Reports
	}

	// Capture the legacy v1 pools before migrating
	v1PoolRefs := map[uint64]datastore.AddressRef{}
	for _, sel := range []uint64{selA, selB, selC} {
		ref, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
			Type:      datastore.ContractType(cciputils.BurnMintTokenPool),
			Version:   cciputils.Version_1_6_1,
			Qualifier: legacyWeb[sel].DeployTokenPoolInput.TokenPoolQualifier,
		}, sel, datastore_utils.FullRef)
		require.NoError(t, err)
		v1PoolRefs[sel] = ref
	}

	// Migrate A (A1 -> A2), then migrate B+C (batched)
	poolRefs := []datastore.AddressRef{}
	poolRefsA, aMigrationReports := migrate([]datastore.AddressRef{tokenRefA})
	poolRefs = append(poolRefs, poolRefsA...)
	poolRefsBC, _ := migrate([]datastore.AddressRef{tokenRefB, tokenRefC})
	poolRefs = append(poolRefs, poolRefsBC...)
	require.Len(t, poolRefs, 3, "should have 3 migrated pools")

	return incrementalMigrationWeb{
		e:                 e,
		tokenA:            tokenRefA,
		tokenB:            tokenRefB,
		tokenC:            tokenRefC,
		v1PoolRefs:        v1PoolRefs,
		v2PoolRefs:        poolRefs,
		aMigrationReports: aMigrationReports,
	}
}

// TestTokenExpansionMigration_IncrementalMigration reproduces an incremental migration of a
// fully-connected BurnMint web (see incrementalMigrationWeb). This is the sequential-migration
// shape: reverse-propagation is expected to keep every already-migrated active v2 pools' accept
// lists up to date (A2 should learn B2 and C2 as remote pools).
func TestTokenExpansionMigration_IncrementalMigration(t *testing.T) {
	t.Parallel()
	web := setupIncrementalMigrationWeb(t)
	e := web.e
	tokenRefA, tokenRefB, tokenRefC := web.tokenA, web.tokenB, web.tokenC
	poolRefs := web.v2PoolRefs

	// Get EVM adapter implementations
	adp, ok := tokensapi.GetTokenAdapterRegistry().GetTokenAdapter(chainsel.FamilyEVM, cciputils.Version_2_0_0)
	require.True(t, ok)
	mig, ok := adp.(tokensapi.TokenPoolMigrator)
	require.True(t, ok)

	// Get pool addresses for A2, B2, C2
	poolA2, err := adp.AddressRefToBytes(poolRefs[0])
	require.NoError(t, err)
	poolB2, err := adp.AddressRefToBytes(poolRefs[1])
	require.NoError(t, err)
	poolC2, err := adp.AddressRefToBytes(poolRefs[2])
	require.NoError(t, err)

	// Get the remote pools for A2 on chains B and C. These should include the newly-migrated B2 and C2 pools, respectively, due to reverse propagation.
	tokenA2, err := adp.AddressRefToBytes(tokenRefA)
	require.NoError(t, err)
	a2b, err := mig.GetRemotePools(*e, tokenRefA.ChainSelector, poolA2, tokenA2, tokenRefB.ChainSelector)
	require.NoError(t, err)
	a2c, err := mig.GetRemotePools(*e, tokenRefA.ChainSelector, poolA2, tokenA2, tokenRefC.ChainSelector)
	require.NoError(t, err)

	// Check that A2's remote pools for B and C include the newly-migrated B2 and C2 pools, respectively. This is the reverse propagation check.
	require.Contains(t, a2b, common.LeftPadBytes(poolB2, 32),
		"A2 should have the migrated B2 as a remote pool for chain B (reverse propagation); got=%v", a2b)
	require.Contains(t, a2c, common.LeftPadBytes(poolC2, 32),
		"A2 should have the migrated C2 as a remote pool for chain C (reverse propagation); got=%v", a2c)

	// The A2 migration discovers B and C. Assert the writes are coalesced: one applyChainUpdates
	// carrying both chains, no redundant default-bucket setRateLimitConfig, and one FeeQuoter + one
	// pool fee call carrying both lanes.
	updates := applyChainUpdatesArgsFromReports(web.aMigrationReports)
	require.Len(t, updates, 1, "expected a single applyChainUpdates call for A2")
	require.Len(t, updates[0].ChainsToAdd, 2, "A2 should add B and C in one applyChainUpdates call")

	require.Empty(t, defaultRateLimitArgsFromReports(web.aMigrationReports),
		"applyChainUpdates already writes the default bucket; no default setRateLimitConfig expected")

	fqFees := feeQuoterFeeInputsFromReports(web.aMigrationReports)
	require.Len(t, fqFees, 1, "expected a single FeeQuoter fee call for A2")
	require.Len(t, fqFees[0].Settings, 2, "both A2 lanes should be in one FeeQuoter call")

	poolFees := poolFeeInputsFromReports(web.aMigrationReports)
	require.Len(t, poolFees, 1, "expected a single pool fee call for A2")
	require.Len(t, poolFees[0].Settings, 1, "expected one pool in the pool fee call")
	for _, dsts := range poolFees[0].Settings {
		require.Len(t, dsts, 2, "both A2 lanes should be in one pool call")
	}
}

// uniqueReports deduplicates reports by ID. The same operation report can be referenced from more
// than one sequence in the output report list, but it still represents a single execution.
func uniqueReports(reports []cldf_ops.Report[any, any]) []cldf_ops.Report[any, any] {
	seen := make(map[string]struct{}, len(reports))
	out := make([]cldf_ops.Report[any, any], 0, len(reports))
	for _, r := range reports {
		if _, ok := seen[r.ID]; ok {
			continue
		}
		seen[r.ID] = struct{}{}
		out = append(out, r)
	}
	return out
}

// applyChainUpdatesArgsFromReports collects every applyChainUpdates invocation in a report list.
func applyChainUpdatesArgsFromReports(reports []cldf_ops.Report[any, any]) []token_pool_ops.ApplyChainUpdatesArgs {
	var out []token_pool_ops.ApplyChainUpdatesArgs
	for _, r := range uniqueReports(reports) {
		if in, ok := r.Input.(ev_contract.FunctionInput[token_pool_ops.ApplyChainUpdatesArgs]); ok {
			out = append(out, in.Args)
		}
	}
	return out
}

// defaultRateLimitArgsFromReports collects setRateLimitConfig args for the default (non fast-finality)
// bucket. A coalesced migration should never emit these.
func defaultRateLimitArgsFromReports(reports []cldf_ops.Report[any, any]) []token_pool_ops.RateLimitConfigArgs {
	var out []token_pool_ops.RateLimitConfigArgs
	for _, r := range uniqueReports(reports) {
		if in, ok := r.Input.(ev_contract.FunctionInput[[]token_pool_ops.RateLimitConfigArgs]); ok {
			for _, arg := range in.Args {
				if !arg.FastFinality {
					out = append(out, arg)
				}
			}
		}
	}
	return out
}

// feeQuoterFeeInputsFromReports collects every FeeQuoter SetTokenTransferFee invocation.
func feeQuoterFeeInputsFromReports(reports []cldf_ops.Report[any, any]) []fees.SetTokenTransferFeeSequenceInput {
	var out []fees.SetTokenTransferFeeSequenceInput
	for _, r := range uniqueReports(reports) {
		if in, ok := r.Input.(fees.SetTokenTransferFeeSequenceInput); ok {
			out = append(out, in)
		}
	}
	return out
}

// poolFeeInputsFromReports collects every token-pool SetTokenTransferFee invocation.
func poolFeeInputsFromReports(reports []cldf_ops.Report[any, any]) []tokensapi.SetTokenTransferFeeSequenceInput {
	var out []tokensapi.SetTokenTransferFeeSequenceInput
	for _, r := range uniqueReports(reports) {
		if in, ok := r.Input.(tokensapi.SetTokenTransferFeeSequenceInput); ok {
			out = append(out, in)
		}
	}
	return out
}
