package deployment

import (
	"bytes"
	"fmt"
	"math/big"
	"slices"
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
	chainsel "github.com/smartcontractkit/chain-selectors"
	solchain "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	"github.com/stretchr/testify/require"

	evm_datastore_utils "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/datastore"
	evmadapters "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/adapters"
	bnmERC20ops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20"
	bnmPausableFreezableTransparentOps "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20_pausable_freezable_transparent"
	bnmTransparentOps "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20_transparent"
	erc20ops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/erc20"
	evmseqV1_6_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_0/sequences"
	testsetupV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/testsetup"
	tarbindings "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v1_5_0/token_admin_registry"
	bnmpool "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v1_5_1/burn_mint_token_pool"
	lrpool "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v1_5_1/lock_release_token_pool"
	tokenpoolV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v2_0_0/token_pool"
	solanautils "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/utils"
	routerops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/router"
	tokenpoolops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/token_pools"
	solseqV1_6_0 "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/sequences"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/burnmint_token_pool"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/ccip_common"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/lockrelease_token_pool"
	solcommon "github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/common"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/state"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/testhelpers"
	cciputils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"

	deployapi "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	"github.com/smartcontractkit/chainlink-ccip/deployment/fees"
	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-ccip/deployment/lanes"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/mcms/timelockdelay"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/onchain"

	bnmERC20gen "github.com/smartcontractkit/chainlink-evm/gethwrappers/shared/generated/initial/burn_mint_erc20"
	bnmPausableFreezableTransparentGen "github.com/smartcontractkit/chainlink-evm/gethwrappers/shared/generated/latest/burn_mint_erc20_pausable_freezable_transparent"
	bnmTransparentGen "github.com/smartcontractkit/chainlink-evm/gethwrappers/shared/generated/latest/burn_mint_erc20_transparent"

	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_1/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_1/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/adapters"

	// Registers SolanaAddressNormalizer (v1_6_0 sequences do not import v1_0_0 adapters).
	_ "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_0_0/adapters"
)

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

var (
	v1_6_0_scenarios = cciputils.Version_1_6_0
	v1_5_1_scenarios = cciputils.Version_1_5_1
)

// setupEVMOnlyEnv creates a 2-chain EVM test environment with core contracts,
// MCMS, and ownership transferred. Returns the env + both chain selectors.
func setupEVMOnlyEnv(t *testing.T) (*deployment.Environment, uint64, uint64) {
	t.Helper()

	selA := chainsel.TEST_90000001.Selector
	selB := chainsel.TEST_90000002.Selector

	// One additional funded account per chain serves as a foreign (non-CLL) EOA in scenarios
	// that need a third-party pool owner.
	env, err := environment.New(
		t.Context(),
		environment.WithEVMSimulatedWithConfig(t, []uint64{selA, selB}, onchain.EVMSimLoaderConfig{NumAdditionalAccounts: 1}),
	)
	require.NoError(t, err)

	evmAdapter := evmseqV1_6_0.EVMAdapter{}

	deployRegistry := deployapi.GetRegistry()
	deployRegistry.RegisterDeployer(chainsel.FamilyEVM, deployapi.MCMSVersion, &evmadapters.EVMDeployer{})

	mcmsRegistry := changesets.GetRegistry()
	mcmsRegistry.RegisterMCMSReader(chainsel.FamilyEVM, &evmadapters.EVMMCMSReader{})

	deployInput := map[uint64]deployapi.ContractDeploymentConfigPerChain{
		selA: NewDefaultDeploymentConfigForEVM(v1_6_0_scenarios),
		selB: NewDefaultDeploymentConfigForEVM(v1_6_0_scenarios),
	}
	SeedUltraFastCurseMCMS(t, env)
	output, err := deployapi.DeployContracts(deployRegistry).Apply(*env, deployapi.ContractDeploymentConfig{
		Chains: deployInput,
		MCMS:   mcms.Input{},
	})
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)

	for _, sel := range []uint64{selA, selB} {
		DeployMCMS(t, env, sel, []string{cciputils.CLLQualifier})
	}
	for _, sel := range []uint64{selA, selB} {
		EVMTransferOwnership(t, env, sel)
	}

	// Sanity-check TAR deployed
	for _, sel := range []uint64{selA, selB} {
		_, err := evmAdapter.GetTokenAdminRegistryAddress(env.DataStore, sel)
		require.NoError(t, err)
	}

	return env, selA, selB
}

// assertTokenOnlyExistsOnChain verifies a token does not exist in the datastore
// yet, but does exist on-chain with the expected name, symbol, and decimals.
func assertTokenOnlyExistsOnChain(
	t *testing.T,
	out deployment.ChangesetOutput,
	env *deployment.Environment,
	chainSel uint64,
	symbol string,
	expectedName string,
	expectedDecimals uint8,
) common.Address {
	t.Helper()

	evmAdapter := evmseqV1_6_0.EVMAdapter{}
	_, err := evmAdapter.FindOneTokenAddress(env.DataStore, chainSel, &datastore.AddressRef{Qualifier: symbol})
	require.Error(t, err, "token %q should not exist in datastore on chain %d", symbol, chainSel)
	tokAddress, err := evmAdapter.FindOneTokenAddress(out.DataStore.Seal(), chainSel, &datastore.AddressRef{Qualifier: symbol})
	require.NoError(t, err, "token %q should exist in output datastore on chain %d", symbol, chainSel)

	chain, ok := env.BlockChains.EVMChains()[chainSel]
	require.True(t, ok)
	tokn, err := bnmERC20gen.NewBurnMintERC20(tokAddress, chain.Client)
	require.NoError(t, err)
	name, err := tokn.Name(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, expectedName, name)
	symb, err := tokn.Symbol(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, symbol, symb)
	deci, err := tokn.Decimals(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, expectedDecimals, deci)

	return tokAddress
}

// assertTokenExists verifies a token exists in the datastore and matches
// expected name, symbol, and decimals on-chain.
func assertTokenExists(
	t *testing.T,
	env *deployment.Environment,
	chainSel uint64,
	symbol string,
	expectedName string,
	expectedDecimals uint8,
) common.Address {
	t.Helper()

	evmAdapter := evmseqV1_6_0.EVMAdapter{}
	tokAddress, err := evmAdapter.FindOneTokenAddress(env.DataStore, chainSel, &datastore.AddressRef{Qualifier: symbol})
	require.NoError(t, err, "token %q should exist in datastore on chain %d", symbol, chainSel)

	chain, ok := env.BlockChains.EVMChains()[chainSel]
	require.True(t, ok)
	tokn, err := bnmERC20gen.NewBurnMintERC20(tokAddress, chain.Client)
	require.NoError(t, err)
	name, err := tokn.Name(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, expectedName, name)
	symb, err := tokn.Symbol(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, symbol, symb)
	deci, err := tokn.Decimals(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Equal(t, expectedDecimals, deci)

	return tokAddress
}

type poolContract interface {
	GetToken(opts *bind.CallOpts) (common.Address, error)
	GetTokenDecimals(opts *bind.CallOpts) (uint8, error)
	GetSupportedChains(opts *bind.CallOpts) ([]uint64, error)
	GetRemotePools(opts *bind.CallOpts, remoteChainSelector uint64) ([][]byte, error)
	GetRemoteToken(opts *bind.CallOpts, remoteChainSelector uint64) ([]byte, error)
}

// assertPoolConnected verifies that a pool on chainSel has remoteChainSel as a
// supported chain, and that the remote pool and remote token bytes match.
func assertPoolConnected(
	t *testing.T,
	pool poolContract,
	chainSel uint64,
	remoteChainSel uint64,
	expectedRemotePoolAddr common.Address,
	expectedRemoteTokenAddr common.Address,
) {
	t.Helper()
	ctx := t.Context()

	supportedChains, err := pool.GetSupportedChains(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	require.Contains(t, supportedChains, remoteChainSel, "pool on chain %d should support remote chain %d", chainSel, remoteChainSel)

	remotePools, err := pool.GetRemotePools(&bind.CallOpts{Context: ctx}, remoteChainSel)
	require.NoError(t, err)
	require.Len(t, remotePools, 1)
	require.True(t, bytes.Equal(remotePools[0], common.LeftPadBytes(expectedRemotePoolAddr.Bytes(), 32)),
		"remote pool on chain %d should be %s", chainSel, expectedRemotePoolAddr.Hex())

	remoteToken, err := pool.GetRemoteToken(&bind.CallOpts{Context: ctx}, remoteChainSel)
	require.NoError(t, err)
	require.True(t, bytes.Equal(remoteToken, common.LeftPadBytes(expectedRemoteTokenAddr.Bytes(), 32)),
		"remote token on chain %d should be %s", chainSel, expectedRemoteTokenAddr.Hex())
}

// assertBMRateLimitsEnabled verifies rate limits on a BurnMint pool.
func assertBMRateLimitsEnabled(t *testing.T, pool *bnmpool.BurnMintTokenPool, remoteChainSel uint64) {
	t.Helper()
	ctx := t.Context()
	outbound, err := pool.GetCurrentOutboundRateLimiterState(&bind.CallOpts{Context: ctx}, remoteChainSel)
	require.NoError(t, err)
	require.True(t, outbound.IsEnabled, "outbound rate limit should be enabled for remote chain %d", remoteChainSel)
	inbound, err := pool.GetCurrentInboundRateLimiterState(&bind.CallOpts{Context: ctx}, remoteChainSel)
	require.NoError(t, err)
	require.True(t, inbound.IsEnabled, "inbound rate limit should be enabled for remote chain %d", remoteChainSel)
}

// assertLRRateLimitsEnabled verifies rate limits on a LockRelease pool.
func assertLRRateLimitsEnabled(t *testing.T, pool *lrpool.LockReleaseTokenPool, remoteChainSel uint64) {
	t.Helper()
	ctx := t.Context()
	outbound, err := pool.GetCurrentOutboundRateLimiterState(&bind.CallOpts{Context: ctx}, remoteChainSel)
	require.NoError(t, err)
	require.True(t, outbound.IsEnabled, "outbound rate limit should be enabled for remote chain %d", remoteChainSel)
	inbound, err := pool.GetCurrentInboundRateLimiterState(&bind.CallOpts{Context: ctx}, remoteChainSel)
	require.NoError(t, err)
	require.True(t, inbound.IsEnabled, "inbound rate limit should be enabled for remote chain %d", remoteChainSel)
}

// assertPoolNotConnected verifies a pool has no supported remote chains.
func assertPoolNotConnected(t *testing.T, pool poolContract) {
	t.Helper()
	supportedChains, err := pool.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
	require.NoError(t, err)
	require.Empty(t, supportedChains, "pool should have no supported chains yet")
}

// ---------------------------------------------------------------------------
// EVM-only scenarios (1-4)
// ---------------------------------------------------------------------------

func TestTokenExpansionScenariosEVM(t *testing.T) {
	env, selA, selB := setupEVMOnlyEnv(t)
	evmAdapter := evmseqV1_6_0.EVMAdapter{}

	defaultRL := tokensapi.RateLimiterConfigFloatInput{
		Capacity:  100,
		Rate:      10,
		IsEnabled: true,
	}
	defaultMaxSupply := uint64(1e6)
	defaultPreMint := uint64(1e5)

	bmPoolType := cciputils.BurnMintTokenPool
	lrPoolType := cciputils.LockReleaseTokenPool

	// -----------------------------------------------------------------------
	// Scenario 1: Fresh deploy token + pool on two chains, connect in one call
	// -----------------------------------------------------------------------
	t.Run("Scenario1_FreshDeployAndConnect", func(t *testing.T) {
		tokenSymbolA := "S1_TOK_A"
		tokenSymbolB := "S1_TOK_B"
		poolQualA := "S1_POOL_A"
		poolQualB := "S1_POOL_B"

		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 1"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name:     "Scenario1 Token A",
						Symbol:   tokenSymbolA,
						Decimals: 18,
						Type:     bnmERC20ops.ContractType,
						Supply:   &defaultMaxSupply,
						PreMint:  &defaultPreMint,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualA,
						PoolType:           bmPoolType.String(),
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selB: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
				selB: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name:     "Scenario1 Token B",
						Symbol:   tokenSymbolB,
						Decimals: 18,
						Type:     bnmERC20ops.ContractType,
						Supply:   &defaultMaxSupply,
						PreMint:  &defaultPreMint,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualB,
						PoolType:           bmPoolType.String(),
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selA: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// Assert tokens exist
		tokAddrA := assertTokenExists(t, env, selA, tokenSymbolA, "Scenario1 Token A", 18)
		tokAddrB := assertTokenExists(t, env, selB, tokenSymbolB, "Scenario1 Token B", 18)

		// Get pool instances
		chainA := env.BlockChains.EVMChains()[selA]
		chainB := env.BlockChains.EVMChains()[selB]
		poolAddrA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: poolQualA, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		poolAddrB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selB, Qualifier: poolQualB, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)

		poolA, err := bnmpool.NewBurnMintTokenPool(poolAddrA, chainA.Client)
		require.NoError(t, err)
		poolB, err := bnmpool.NewBurnMintTokenPool(poolAddrB, chainB.Client)
		require.NoError(t, err)

		// Verify pool token binding
		gotTokA, err := poolA.GetToken(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, tokAddrA, gotTokA)
		gotTokB, err := poolB.GetToken(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, tokAddrB, gotTokB)

		// Verify bidirectional connectivity
		assertPoolConnected(t, poolA, selA, selB, poolAddrB, tokAddrB)
		assertPoolConnected(t, poolB, selB, selA, poolAddrA, tokAddrA)

		// Verify rate limits
		assertBMRateLimitsEnabled(t, poolA, selB)
		assertBMRateLimitsEnabled(t, poolB, selA)
	})

	// -----------------------------------------------------------------------
	// Scenario 2: Add new LockRelease pools to existing BurnMint setup
	// -----------------------------------------------------------------------
	t.Run("Scenario2_AddLRPoolsToExistingBMSetup", func(t *testing.T) {
		// First, deploy BurnMint tokens + pools and connect them (baseline)
		tokenSymbolA := "S2_TOK_A"
		tokenSymbolB := "S2_TOK_B"
		bmPoolQualA := "S2_BM_POOL_A"
		bmPoolQualB := "S2_BM_POOL_B"

		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 2 BM setup"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario2 Token A", Symbol: tokenSymbolA, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: bmPoolQualA, PoolType: bmPoolType.String(),
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selB: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
				selB: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario2 Token B", Symbol: tokenSymbolB, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: bmPoolQualB, PoolType: bmPoolType.String(),
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selA: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// Get BM pool addresses for later comparison
		bmPoolAddrA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: bmPoolQualA, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		bmPoolAddrB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selB, Qualifier: bmPoolQualB, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		tokAddrA := assertTokenExists(t, env, selA, tokenSymbolA, "Scenario2 Token A", 18)
		tokAddrB := assertTokenExists(t, env, selB, tokenSymbolB, "Scenario2 Token B", 18)

		// Now deploy LockRelease pools backed by the same tokens
		lrPoolQualA := "S2_LR_POOL_A"
		lrPoolQualB := "S2_LR_POOL_B"
		acceptLiquidity := true

		output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 2 LR addition"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: lrPoolQualA,
						PoolType:           lrPoolType.String(),
						AcceptLiquidity:    &acceptLiquidity,
						TokenRef: &datastore.AddressRef{
							Qualifier: tokenSymbolA,
							Type:      datastore.ContractType(bnmERC20ops.ContractType),
						},
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selB: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
				selB: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: lrPoolQualB,
						PoolType:           lrPoolType.String(),
						AcceptLiquidity:    &acceptLiquidity,
						TokenRef: &datastore.AddressRef{
							Qualifier: tokenSymbolB,
							Type:      datastore.ContractType(bnmERC20ops.ContractType),
						},
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selA: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// Verify new LR pools exist and are backed by the same token
		chainA := env.BlockChains.EVMChains()[selA]
		chainB := env.BlockChains.EVMChains()[selB]

		lrPoolAddrA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: lrPoolQualA, Type: datastore.ContractType(lrPoolType)})
		require.NoError(t, err)
		lrPoolAddrB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selB, Qualifier: lrPoolQualB, Type: datastore.ContractType(lrPoolType)})
		require.NoError(t, err)

		lrA, err := lrpool.NewLockReleaseTokenPool(lrPoolAddrA, chainA.Client)
		require.NoError(t, err)
		lrB, err := lrpool.NewLockReleaseTokenPool(lrPoolAddrB, chainB.Client)
		require.NoError(t, err)

		gotTokA, err := lrA.GetToken(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, tokAddrA, gotTokA, "LR pool on A should be backed by the same token")
		gotTokB, err := lrB.GetToken(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, tokAddrB, gotTokB, "LR pool on B should be backed by the same token")

		// LR pools should be connected to each other
		assertPoolConnected(t, lrA, selA, selB, lrPoolAddrB, tokAddrB)
		assertPoolConnected(t, lrB, selB, selA, lrPoolAddrA, tokAddrA)
		assertLRRateLimitsEnabled(t, lrA, selB)
		assertLRRateLimitsEnabled(t, lrB, selA)

		// Original BM pools should still be connected and unaffected
		bmA, err := bnmpool.NewBurnMintTokenPool(bmPoolAddrA, chainA.Client)
		require.NoError(t, err)
		bmB, err := bnmpool.NewBurnMintTokenPool(bmPoolAddrB, chainB.Client)
		require.NoError(t, err)
		assertPoolConnected(t, bmA, selA, selB, bmPoolAddrB, tokAddrB)
		assertPoolConnected(t, bmB, selB, selA, bmPoolAddrA, tokAddrA)
	})

	// -----------------------------------------------------------------------
	// Scenario 3: Deploy pool backed by pre-existing token
	// -----------------------------------------------------------------------
	t.Run("Scenario3_PoolBackedByExistingToken", func(t *testing.T) {
		tokenSymbolA := "S3_TOK_A"
		tokenSymbolB := "S3_TOK_B"

		// First call: deploy token A but do NOT merge it into the environment datastore
		output1, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 3 tokens"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario3 Token A", Symbol: tokenSymbolA, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
				},
			},
		})
		require.NoError(t, err)
		testhelpers.ProcessTimelockProposals(t, *env, output1.MCMSTimelockProposals, false)

		// Second call: deploy token B and add it to the datastore
		output2, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 3 tokens"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selB: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario3 Token B", Symbol: tokenSymbolB, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output2.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output2.MCMSTimelockProposals, false)

		// Tokens should exist, no pools yet
		tokAddrA := assertTokenOnlyExistsOnChain(t, output1, env, selA, tokenSymbolA, "Scenario3 Token A", 18)
		tokAddrB := assertTokenExists(t, env, selB, tokenSymbolB, "Scenario3 Token B", 18)
		_, err = evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: "S3_POOL_A", Type: datastore.ContractType(bmPoolType)})
		require.Error(t, err, "pool should not exist after token-only deploy")

		// Third call: deploy pools referencing existing tokens, and connect
		poolQualA := "S3_POOL_A"
		poolQualB := "S3_POOL_B"

		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 3 pools"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualA,
						PoolType:           bmPoolType.String(),
						TokenRef: &datastore.AddressRef{
							// A pool deployment should still be possible even if the token ref
							// is not in the datastore and the input only provides the address.
							Address: tokAddrA.Hex(),
						},
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selB: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
				selB: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualB,
						PoolType:           bmPoolType.String(),
						TokenRef: &datastore.AddressRef{
							Qualifier: tokenSymbolB,
							Type:      datastore.ContractType(bnmERC20ops.ContractType),
						},
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selA: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		chainA := env.BlockChains.EVMChains()[selA]
		chainB := env.BlockChains.EVMChains()[selB]
		poolAddrA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: poolQualA, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		poolAddrB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selB, Qualifier: poolQualB, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)

		poolA, err := bnmpool.NewBurnMintTokenPool(poolAddrA, chainA.Client)
		require.NoError(t, err)
		poolB, err := bnmpool.NewBurnMintTokenPool(poolAddrB, chainB.Client)
		require.NoError(t, err)

		// Pools backed by pre-existing tokens
		gotTokA, err := poolA.GetToken(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, tokAddrA, gotTokA)
		gotTokB, err := poolB.GetToken(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, tokAddrB, gotTokB)

		assertPoolConnected(t, poolA, selA, selB, poolAddrB, tokAddrB)
		assertPoolConnected(t, poolB, selB, selA, poolAddrA, tokAddrA)
		assertBMRateLimitsEnabled(t, poolA, selB)
		assertBMRateLimitsEnabled(t, poolB, selA)
	})

	// -----------------------------------------------------------------------
	// Scenario 4: Deploy without connecting, then connect in separate call
	// -----------------------------------------------------------------------
	t.Run("Scenario4_DeferredConnection", func(t *testing.T) {
		tokenSymbolA := "S4_TOK_A"
		tokenSymbolB := "S4_TOK_B"
		poolQualA := "S4_POOL_A"
		poolQualB := "S4_POOL_B"

		// First call: deploy token+pool, no connection
		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 4 deploy"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario4 Token A", Symbol: tokenSymbolA, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualA,
						PoolType:           bmPoolType.String(),
					},
				},
				selB: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario4 Token B", Symbol: tokenSymbolB, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualB,
						PoolType:           bmPoolType.String(),
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)

		// Pools exist but should have no remote chains configured
		chainA := env.BlockChains.EVMChains()[selA]
		chainB := env.BlockChains.EVMChains()[selB]
		poolAddrA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: poolQualA, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		poolAddrB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selB, Qualifier: poolQualB, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		poolA, err := bnmpool.NewBurnMintTokenPool(poolAddrA, chainA.Client)
		require.NoError(t, err)
		poolB, err := bnmpool.NewBurnMintTokenPool(poolAddrB, chainB.Client)
		require.NoError(t, err)

		assertPoolNotConnected(t, poolA)
		assertPoolNotConnected(t, poolB)

		tokAddrA := assertTokenExists(t, env, selA, tokenSymbolA, "Scenario4 Token A", 18)
		tokAddrB := assertTokenExists(t, env, selB, tokenSymbolB, "Scenario4 Token B", 18)

		// Second call: connect only (no new deploys)
		output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 4 connect"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						TokenPoolRef: datastore.AddressRef{
							ChainSelector: selA,
							Qualifier:     poolQualA,
							Type:          datastore.ContractType(bmPoolType),
							Version:       v1_5_1_scenarios,
						},
						TokenRef: datastore.AddressRef{
							Qualifier: tokenSymbolA,
							Type:      datastore.ContractType(bnmERC20ops.ContractType),
						},
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selB: {
								OutboundRateLimiterConfig: &defaultRL,
								RemoteToken: &datastore.AddressRef{
									ChainSelector: selB,
									Qualifier:     tokenSymbolB,
									Type:          datastore.ContractType(bnmERC20ops.ContractType),
								},
								RemotePool: &datastore.AddressRef{
									ChainSelector: selB,
									Qualifier:     poolQualB,
									Type:          datastore.ContractType(bmPoolType),
									Version:       v1_5_1_scenarios,
								},
							},
						},
					},
				},
				selB: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						TokenPoolRef: datastore.AddressRef{
							ChainSelector: selB,
							Qualifier:     poolQualB,
							Type:          datastore.ContractType(bmPoolType),
							Version:       v1_5_1_scenarios,
						},
						TokenRef: datastore.AddressRef{
							Qualifier: tokenSymbolB,
							Type:      datastore.ContractType(bnmERC20ops.ContractType),
						},
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selA: {
								OutboundRateLimiterConfig: &defaultRL,
								RemoteToken: &datastore.AddressRef{
									ChainSelector: selA,
									Qualifier:     tokenSymbolA,
									Type:          datastore.ContractType(bnmERC20ops.ContractType),
								},
								RemotePool: &datastore.AddressRef{
									ChainSelector: selA,
									Qualifier:     poolQualA,
									Type:          datastore.ContractType(bmPoolType),
									Version:       v1_5_1_scenarios,
								},
							},
						},
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// Pools should now be connected
		assertPoolConnected(t, poolA, selA, selB, poolAddrB, tokAddrB)
		assertPoolConnected(t, poolB, selB, selA, poolAddrA, tokAddrA)
		assertBMRateLimitsEnabled(t, poolA, selB)
		assertBMRateLimitsEnabled(t, poolB, selA)
	})

	// -----------------------------------------------------------------------
	// Scenario 5: Re-run on pools seeded with unpadded 20-byte remote pool
	// addresses (regression test for the ChainAlreadyExists / padding bug fix)
	// -----------------------------------------------------------------------
	t.Run("Scenario5_RemotePoolPaddingMigration", func(t *testing.T) {
		tokenSymbolA := "S5E_TOK_A"
		tokenSymbolB := "S5E_TOK_B"
		poolQualA := "S5E_POOL_A"
		poolQualB := "S5E_POOL_B"

		// Deploy tokens + pools on both chains without connecting them yet.
		// SkipOwnershipTransfer keeps the deployer as pool owner so we can
		// directly seed the buggy 20-byte address state in the next step.
		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 5E deploy"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario5E Token A", Symbol: tokenSymbolA, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualA,
						PoolType:           bmPoolType.String(),
					},
				},
				selB: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario5E Token B", Symbol: tokenSymbolB, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualB,
						PoolType:           bmPoolType.String(),
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)

		chainA := env.BlockChains.EVMChains()[selA]
		chainB := env.BlockChains.EVMChains()[selB]

		poolAddrA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
			ChainSelector: selA, Qualifier: poolQualA, Type: datastore.ContractType(bmPoolType),
		})
		require.NoError(t, err)
		poolAddrB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
			ChainSelector: selB, Qualifier: poolQualB, Type: datastore.ContractType(bmPoolType),
		})
		require.NoError(t, err)

		tokAddrA := assertTokenExists(t, env, selA, tokenSymbolA, "Scenario5E Token A", 18)
		tokAddrB := assertTokenExists(t, env, selB, tokenSymbolB, "Scenario5E Token B", 18)

		poolA, err := bnmpool.NewBurnMintTokenPool(poolAddrA, chainA.Client)
		require.NoError(t, err)
		poolB, err := bnmpool.NewBurnMintTokenPool(poolAddrB, chainB.Client)
		require.NoError(t, err)

		// Simulate the buggy prior state: call ApplyChainUpdates directly with raw 20-byte
		// (unpadded) pool addresses. CCIP expects 32-byte ABI-encoded (left-padded) addresses,
		// so this mimics what a pre-fix deployment would have stored on-chain.
		disabledRL := bnmpool.RateLimiterConfig{IsEnabled: false, Capacity: big.NewInt(0), Rate: big.NewInt(0)}
		tx, err := poolA.ApplyChainUpdates(chainA.DeployerKey, []uint64{}, []bnmpool.TokenPoolChainUpdate{
			{
				RemoteChainSelector:       selB,
				RemotePoolAddresses:       [][]byte{poolAddrB.Bytes()}, // 20-byte, not left-padded
				RemoteTokenAddress:        common.LeftPadBytes(tokAddrB.Bytes(), 32),
				OutboundRateLimiterConfig: disabledRL,
				InboundRateLimiterConfig:  disabledRL,
			},
		})
		require.NoError(t, err)
		_, err = chainA.Confirm(tx)
		require.NoError(t, err)

		tx, err = poolB.ApplyChainUpdates(chainB.DeployerKey, []uint64{}, []bnmpool.TokenPoolChainUpdate{
			{
				RemoteChainSelector:       selA,
				RemotePoolAddresses:       [][]byte{poolAddrA.Bytes()}, // 20-byte, not left-padded
				RemoteTokenAddress:        common.LeftPadBytes(tokAddrA.Bytes(), 32),
				OutboundRateLimiterConfig: disabledRL,
				InboundRateLimiterConfig:  disabledRL,
			},
		})
		require.NoError(t, err)
		_, err = chainB.Confirm(tx)
		require.NoError(t, err)

		// Verify the seed: only the raw 20-byte entry exists on each pool.
		remotePoolsOnA, err := poolA.GetRemotePools(&bind.CallOpts{Context: t.Context()}, selB)
		require.NoError(t, err)
		require.Len(t, remotePoolsOnA, 1)
		require.Equal(t, poolAddrB.Bytes(), remotePoolsOnA[0], "seed: only the 20-byte entry should exist")

		// Build the connect input once; it is reused for both the fix run and idempotency run.
		disabledOutboundTPRL := tokensapi.RateLimiterConfigFloatInput{IsEnabled: false}
		connectInput := tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 5E connect"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						TokenPoolRef: datastore.AddressRef{
							ChainSelector: selA, Qualifier: poolQualA,
							Type: datastore.ContractType(bmPoolType), Version: v1_5_1_scenarios,
						},
						TokenRef: datastore.AddressRef{
							Qualifier: tokenSymbolA,
							Type:      datastore.ContractType(bnmERC20ops.ContractType),
						},
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selB: {
								OutboundRateLimiterConfig: &disabledOutboundTPRL,
								RemoteToken: &datastore.AddressRef{
									ChainSelector: selB, Qualifier: tokenSymbolB,
									Type: datastore.ContractType(bnmERC20ops.ContractType),
								},
								RemotePool: &datastore.AddressRef{
									ChainSelector: selB, Qualifier: poolQualB,
									Type: datastore.ContractType(bmPoolType), Version: v1_5_1_scenarios,
								},
							},
						},
					},
				},
				selB: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						TokenPoolRef: datastore.AddressRef{
							ChainSelector: selB, Qualifier: poolQualB,
							Type: datastore.ContractType(bmPoolType), Version: v1_5_1_scenarios,
						},
						TokenRef: datastore.AddressRef{
							Qualifier: tokenSymbolB,
							Type:      datastore.ContractType(bnmERC20ops.ContractType),
						},
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							selA: {
								OutboundRateLimiterConfig: &disabledOutboundTPRL,
								RemoteToken: &datastore.AddressRef{
									ChainSelector: selA, Qualifier: tokenSymbolA,
									Type: datastore.ContractType(bnmERC20ops.ContractType),
								},
								RemotePool: &datastore.AddressRef{
									ChainSelector: selA, Qualifier: poolQualA,
									Type: datastore.ContractType(bmPoolType), Version: v1_5_1_scenarios,
								},
							},
						},
					},
				},
			},
		}

		// Run TokenExpansion to connect the pools. The exact-comparison fix ensures the sequence
		// recognises that the stored 20-byte entry does not match the required 32-byte padded
		// form and calls AddRemotePool rather than returning early — all without reverting with
		// ChainAlreadyExists.
		output, err = tokensapi.TokenExpansion().Apply(*env, connectInput)
		require.NoError(t, err, "re-configuring pools seeded with 20-byte addresses must not return ChainAlreadyExists")
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// The 32-byte padded address must now be registered (alongside the legacy 20-byte entry).
		paddedPoolAddrB := common.LeftPadBytes(poolAddrB.Bytes(), 32)
		remotePoolsOnA, err = poolA.GetRemotePools(&bind.CallOpts{Context: t.Context()}, selB)
		require.NoError(t, err)
		require.True(t, slices.ContainsFunc(remotePoolsOnA, func(rp []byte) bool {
			return bytes.Equal(rp, paddedPoolAddrB)
		}), "32-byte padded pool B address should be registered on pool A after re-configuration")

		paddedPoolAddrA := common.LeftPadBytes(poolAddrA.Bytes(), 32)
		remotePoolsOnB, err := poolB.GetRemotePools(&bind.CallOpts{Context: t.Context()}, selA)
		require.NoError(t, err)
		require.True(t, slices.ContainsFunc(remotePoolsOnB, func(rp []byte) bool {
			return bytes.Equal(rp, paddedPoolAddrA)
		}), "32-byte padded pool A address should be registered on pool B after re-configuration")

		// Idempotency: re-run the same connect config. The 32-byte address is now registered
		// and rate limits are unchanged, so the sequence must return early (no-op). Without the
		// early-return fix this path reverted with ChainAlreadyExists.
		output, err = tokensapi.TokenExpansion().Apply(*env, connectInput)
		require.NoError(t, err, "idempotent re-run must not revert with ChainAlreadyExists")
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)
	})

	// -----------------------------------------------------------------------------------------
	// Scenario 6: Upgradeable BurnMintERC20Transparent token (impl + TransparentUpgradeableProxy)
	// -----------------------------------------------------------------------------------------
	t.Run("Scenario6_UpgradeableBurnMintTransparentToken", func(t *testing.T) {
		tokenSymbol := "S6_TOK_TRANS"
		poolQual := "S6_POOL_TRANS"

		// ExternalAdmin is left unset, so TokenExpansion resolves it to the chain's CLL timelock
		// and sets TimelockAddress to the same value (see deployment/tokens/token_expansion.go),
		// letting the deploy sequence queue the DEFAULT_ADMIN_ROLE acceptance into the same MCMS
		// proposal that ProcessTimelockProposals executes below - completing the transfer end-to-end.
		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 6"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name:     "Scenario6 Upgradeable Token",
						Symbol:   tokenSymbol,
						Decimals: 18,
						Type:     bnmTransparentOps.ContractType,
						Supply:   &defaultMaxSupply,
						PreMint:  &defaultPreMint,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQual,
						PoolType:           bmPoolType.String(),
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// Token exists, deployed behind a proxy, with the expected ERC20 metadata.
		tokAddr := assertTokenExists(t, env, selA, tokenSymbol, "Scenario6 Upgradeable Token", 18)

		chainA := env.BlockChains.EVMChains()[selA]
		token, err := bnmTransparentGen.NewBurnMintERC20Transparent(tokAddr, chainA.Client)
		require.NoError(t, err)

		// initialize(...) ran through the proxy: maxSupply/preMint were set correctly.
		expectedMaxSupply := tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(defaultMaxSupply), 18)
		onChainMaxSupply, err := token.MaxSupply(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, expectedMaxSupply.String(), onChainMaxSupply.String())

		expectedPreMint := tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(defaultPreMint), 18)
		onChainTotalSupply, err := token.TotalSupply(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, expectedPreMint.String(), onChainTotalSupply.String())

		// Resolve the CLL timelock address for chain A the same way the deploy pipeline does.
		timelockFltr := datastore.AddressRef{Type: datastore.ContractType(cciputils.RBACTimelock), ChainSelector: selA, Qualifier: cciputils.CLLQualifier}
		timelockAddr, err := datastore_utils.FindAndFormatRef(env.DataStore, timelockFltr, selA, evm_datastore_utils.ToNonZeroEVMAddress)
		require.NoError(t, err)

		// ccipAdmin defaults to ExternalAdmin, i.e. the timelock (see sequences/token.go).
		onChainCCIPAdmin, err := token.GetCCIPAdmin(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, timelockAddr, onChainCCIPAdmin)

		// DEFAULT_ADMIN_ROLE: begin (deployer-signed) + accept (queued, executed by the timelock
		// via the MCMS proposal above) should have completed the transfer atomically - the
		// timelock now holds the role, and the deployer no longer does.
		defaultAdminRole, err := token.DEFAULTADMINROLE(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		timelockHasRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, defaultAdminRole, timelockAddr)
		require.NoError(t, err)
		require.True(t, timelockHasRole, "timelock should hold DEFAULT_ADMIN_ROLE after the queued accept executes")
		deployerHasRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, defaultAdminRole, chainA.DeployerKey.From)
		require.NoError(t, err)
		require.False(t, deployerHasRole, "deployer should no longer hold DEFAULT_ADMIN_ROLE once the timelock accepted")

		// Pool minter/burner roles were granted (ParticipatesInPoolRoleGrant).
		evmAdapter := evmseqV1_6_0.EVMAdapter{}
		poolAddr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: poolQual, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		minterRole, err := token.MINTERROLE(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		burnerRole, err := token.BURNERROLE(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		hasMinterRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, minterRole, poolAddr)
		require.NoError(t, err)
		require.True(t, hasMinterRole, "pool should hold MINTER_ROLE")
		hasBurnerRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, burnerRole, poolAddr)
		require.NoError(t, err)
		require.True(t, hasBurnerRole, "pool should hold BURNER_ROLE")
	})

	// -----------------------------------------------------------------------
	// Scenario 7: Upgradeable BurnMintERC20PausableFreezableTransparent token, with Pauser/Freezer
	// -----------------------------------------------------------------------
	t.Run("Scenario7_UpgradeableBurnMintPausableFreezableTransparentToken", func(t *testing.T) {
		tokenSymbol := "S7_TOK_PFT"
		poolQual := "S7_POOL_PFT"
		pauserAddr := common.HexToAddress("0x6666666666666666666666666666666666666666")
		freezerAddr := common.HexToAddress("0x7777777777777777777777777777777777777777")

		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 7"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name:     "Scenario7 Pausable Freezable Token",
						Symbol:   tokenSymbol,
						Decimals: 18,
						Type:     bnmPausableFreezableTransparentOps.ContractType,
						Supply:   &defaultMaxSupply,
						PreMint:  &defaultPreMint,
						Pauser:   pauserAddr.Hex(),
						Freezer:  freezerAddr.Hex(),
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQual,
						PoolType:           bmPoolType.String(),
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// Token exists, deployed behind a proxy, with the expected ERC20 metadata.
		tokAddr := assertTokenExists(t, env, selA, tokenSymbol, "Scenario7 Pausable Freezable Token", 18)

		chainA := env.BlockChains.EVMChains()[selA]
		token, err := bnmPausableFreezableTransparentGen.NewBurnMintERC20PausableFreezableTransparent(tokAddr, chainA.Client)
		require.NoError(t, err)

		// initialize(...) ran through the proxy: maxSupply/preMint were set correctly - same
		// initialize() signature as BurnMintERC20Transparent (see Scenario6).
		expectedMaxSupply := tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(defaultMaxSupply), 18)
		onChainMaxSupply, err := token.MaxSupply(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, expectedMaxSupply.String(), onChainMaxSupply.String())

		expectedPreMint := tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(defaultPreMint), 18)
		onChainTotalSupply, err := token.TotalSupply(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, expectedPreMint.String(), onChainTotalSupply.String())

		// Pauser/Freezer were granted PAUSER_ROLE/FREEZER_ROLE at deploy time.
		pauserRole, err := token.PAUSERROLE(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		hasPauserRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, pauserRole, pauserAddr)
		require.NoError(t, err)
		require.True(t, hasPauserRole, "pauser should hold PAUSER_ROLE")

		freezerRole, err := token.FREEZERROLE(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		hasFreezerRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, freezerRole, freezerAddr)
		require.NoError(t, err)
		require.True(t, hasFreezerRole, "freezer should hold FREEZER_ROLE")

		// The pool address never accidentally received the Pausable/Freezable roles.
		evmAdapter := evmseqV1_6_0.EVMAdapter{}
		poolAddr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: poolQual, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		poolHasPauserRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, pauserRole, poolAddr)
		require.NoError(t, err)
		require.False(t, poolHasPauserRole, "pool should not hold PAUSER_ROLE")
		poolHasFreezerRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, freezerRole, poolAddr)
		require.NoError(t, err)
		require.False(t, poolHasFreezerRole, "pool should not hold FREEZER_ROLE")

		// Pool minter/burner roles were granted (ParticipatesInPoolRoleGrant), same as Scenario6.
		minterRole, err := token.MINTERROLE(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		burnerRole, err := token.BURNERROLE(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		hasMinterRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, minterRole, poolAddr)
		require.NoError(t, err)
		require.True(t, hasMinterRole, "pool should hold MINTER_ROLE")
		hasBurnerRole, err := token.HasRole(&bind.CallOpts{Context: t.Context()}, burnerRole, poolAddr)
		require.NoError(t, err)
		require.True(t, hasBurnerRole, "pool should hold BURNER_ROLE")
	})

	// -----------------------------------------------------------------------
	// Scenario 8: SkipIfMissingPermissions produces a one-sided config when the
	// counterpart pool is owned by a third party (a foreign EOA)
	// -----------------------------------------------------------------------
	t.Run("Scenario8_SkipIfMissingPermissions", func(t *testing.T) {
		tokenSymbolA := "S8_TOK_A"
		tokenSymbolB := "S8_TOK_B"
		poolQualA := "S8_POOL_A"
		poolQualB := "S8_POOL_B"

		// Deploy token+pool on both chains without connecting. SkipOwnershipTransfer keeps the
		// deployer as pool owner so we can hand pool B to a foreign EOA below.
		output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 8 deploy"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				selA: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario8 Token A", Symbol: tokenSymbolA, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualA,
						PoolType:           bmPoolType.String(),
					},
				},
				selB: {
					SkipOwnershipTransfer: true,
					TokenPoolVersion:      v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario8 Token B", Symbol: tokenSymbolB, Decimals: 18,
						Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: poolQualB,
						PoolType:           bmPoolType.String(),
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)

		chainA := env.BlockChains.EVMChains()[selA]
		chainB := env.BlockChains.EVMChains()[selB]
		poolAddrA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selA, Qualifier: poolQualA, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		poolAddrB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: selB, Qualifier: poolQualB, Type: datastore.ContractType(bmPoolType)})
		require.NoError(t, err)
		poolA, err := bnmpool.NewBurnMintTokenPool(poolAddrA, chainA.Client)
		require.NoError(t, err)
		poolB, err := bnmpool.NewBurnMintTokenPool(poolAddrB, chainB.Client)
		require.NoError(t, err)
		tokAddrB := assertTokenExists(t, env, selB, tokenSymbolB, "Scenario8 Token B", 18)

		// Hand pool B to a foreign EOA (2-step ownership: deployer proposes, EOA accepts)
		require.NotEmpty(t, chainB.Users, "simulated chain B should expose funded user accounts")
		foreignEOA := chainB.Users[0]
		tx, err := poolB.TransferOwnership(chainB.DeployerKey, foreignEOA.From)
		require.NoError(t, err)
		_, err = chainB.Confirm(tx)
		require.NoError(t, err)
		tx, err = poolB.AcceptOwnership(foreignEOA)
		require.NoError(t, err)
		_, err = chainB.Confirm(tx)
		require.NoError(t, err)
		ownerB, err := poolB.Owner(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, foreignEOA.From, ownerB)

		connectInput := func(skipIfMissingPermissions bool, desc string) tokensapi.TokenExpansionInput {
			transferCfg := func(sel, remoteSel uint64, poolQual, tokenSymbol, remotePoolQual, remoteTokenSymbol string) *tokensapi.TokenTransferConfig {
				return &tokensapi.TokenTransferConfig{
					SkipIfMissingPermissions: skipIfMissingPermissions,
					TokenPoolRef: datastore.AddressRef{
						ChainSelector: sel,
						Qualifier:     poolQual,
						Type:          datastore.ContractType(bmPoolType),
						Version:       v1_5_1_scenarios,
					},
					TokenRef: datastore.AddressRef{
						Qualifier: tokenSymbol,
						Type:      datastore.ContractType(bnmERC20ops.ContractType),
					},
					RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
						remoteSel: {
							OutboundRateLimiterConfig: &defaultRL,
							RemoteToken: &datastore.AddressRef{
								ChainSelector: remoteSel,
								Qualifier:     remoteTokenSymbol,
								Type:          datastore.ContractType(bnmERC20ops.ContractType),
							},
							RemotePool: &datastore.AddressRef{
								ChainSelector: remoteSel,
								Qualifier:     remotePoolQual,
								Type:          datastore.ContractType(bmPoolType),
								Version:       v1_5_1_scenarios,
							},
						},
					},
				}
			}
			return tokensapi.TokenExpansionInput{
				ChainAdapterVersion: v1_6_0_scenarios,
				MCMS:                NewDefaultInputForMCMS(desc),
				TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
					selA: {
						SkipOwnershipTransfer: true,
						TokenPoolVersion:      v1_5_1_scenarios,
						TokenTransferConfig:   transferCfg(selA, selB, poolQualA, tokenSymbolA, poolQualB, tokenSymbolB),
					},
					selB: {
						SkipOwnershipTransfer: true,
						TokenPoolVersion:      v1_5_1_scenarios,
						TokenTransferConfig:   transferCfg(selB, selA, poolQualB, tokenSymbolB, poolQualA, tokenSymbolA),
					},
				},
			}
		}

		// Flag on: pool A (deployer-owned) is configured, pool B (EOA-owned) is skipped
		output, err = tokensapi.TokenExpansion().Apply(*env, connectInput(true, "Scenario 8 connect one-sided"))
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		for _, prop := range output.MCMSTimelockProposals {
			for _, op := range prop.Operations {
				require.NotEqual(t, selB, uint64(op.ChainSelector), "no ops should target chain B whose pool is externally owned")
			}
		}
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		assertPoolConnected(t, poolA, selA, selB, poolAddrB, tokAddrB)
		assertPoolNotConnected(t, poolB)

		// Flag off (control): pool B's writes are emitted eagerly and revert on execution since
		// the timelock is not the owner of pool B
		output, err = tokensapi.TokenExpansion().Apply(*env, connectInput(false, "Scenario 8 connect eager"))
		require.NoError(t, err)
		require.NotEmpty(t, output.MCMSTimelockProposals)
		err = timelockdelay.CorrectTimelockDelays(env.GetContext(), env.Logger, env.BlockChains, output.MCMSTimelockProposals)
		require.NoError(t, err)
		var execErr error
		for _, prop := range output.MCMSTimelockProposals {
			p := testhelpers.SignMCMSTimelockProposal(t, *env, &prop, false)
			require.NoError(t, testhelpers.ExecuteMCMSProposal(t, *env, p))
			if err := testhelpers.ExecuteMCMSTimelockProposal(t, *env, &prop); err != nil {
				execErr = err
			}
		}
		require.Error(t, execErr, "configuring the externally owned pool B without skipIfMissingPermissions should fail")
		assertPoolNotConnected(t, poolB)
	})
}

// --------------------------------------------------------------------------------------------------
// Scenario 5: Solana LockRelease + EVM BurnMint cross-chain + Rate Limits (with asymmetric decimals)
// --------------------------------------------------------------------------------------------------

func TestTokenExpansionScenariosSolana(t *testing.T) {
	newChainSel := chainsel.TEST_90000002.Selector
	evmChainSel := chainsel.TEST_90000001.Selector
	solChainSel := chainsel.SOLANA_DEVNET.Selector

	programsPath, ds, err := PreloadSolanaEnvironment(t, solChainSel)
	require.NoError(t, err)

	env, err := environment.New(
		t.Context(),
		environment.WithSolanaContainerWithConfig(t, []uint64{solChainSel}, programsPath, solanaProgramIDs, solanaContainerConfig),
		environment.WithEVMSimulated(t, []uint64{evmChainSel, newChainSel}),
	)
	require.NoError(t, err)
	env.DataStore = ds.Seal()

	evmChain, ok := env.BlockChains.EVMChains()[evmChainSel]
	require.True(t, ok)
	solChain, ok := env.BlockChains.SolanaChains()[solChainSel]
	require.True(t, ok)

	solAdapter := solseqV1_6_0.SolanaAdapter{}
	evmAdapter := evmseqV1_6_0.EVMAdapter{}

	deployRegistry := deployapi.GetRegistry()
	deployRegistry.RegisterDeployer(chainsel.FamilyEVM, deployapi.MCMSVersion, &evmadapters.EVMDeployer{})
	deployRegistry.RegisterDeployer(chainsel.FamilySolana, deployapi.MCMSVersion, &solAdapter)

	mcmsRegistry := changesets.GetRegistry()
	mcmsRegistry.RegisterMCMSReader(chainsel.FamilyEVM, &evmadapters.EVMMCMSReader{})

	// Deploy core contracts
	deployInput := map[uint64]deployapi.ContractDeploymentConfigPerChain{
		newChainSel: NewDefaultDeploymentConfigForEVM(v1_6_0_scenarios),
		evmChainSel: NewDefaultDeploymentConfigForEVM(v1_6_0_scenarios),
		solChainSel: NewDefaultDeploymentConfigForSolana(v1_6_0_scenarios),
	}
	SeedUltraFastCurseMCMS(t, env)
	output, err := deployapi.DeployContracts(deployRegistry).Apply(*env, deployapi.ContractDeploymentConfig{Chains: deployInput, MCMS: mcms.Input{}})
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)

	DeployMCMS(t, env, newChainSel, []string{cciputils.CLLQualifier})
	DeployMCMS(t, env, evmChainSel, []string{cciputils.CLLQualifier})
	DeployMCMS(t, env, solChainSel, []string{cciputils.CLLQualifier})
	EVMTransferOwnership(t, env, newChainSel)
	EVMTransferOwnership(t, env, evmChainSel)
	SolanaTransferOwnership(t, env, solChainSel)

	t.Run("Scenario5_SolanaLRToEVMBM", func(t *testing.T) {
		defaultMaxSupply := uint64(1e6)
		defaultPreMint := uint64(1e5)
		evmDecimals := uint8(18)
		svmDecimals := uint8(9)

		defaultRL := tokensapi.RateLimiterConfigFloatInput{
			Capacity:  100,
			Rate:      10,
			IsEnabled: true,
		}

		t.Run("BasicDeploymentAndConnection", func(t *testing.T) {
			const evmTokenSymbol = "S5_EVM_TOK"
			const solTokenSymbol = "S5_SOL_TOK"
			const evmPoolQual = "S5_EVM_POOL"

			output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
				ChainAdapterVersion: v1_6_0_scenarios,
				MCMS:                NewDefaultInputForMCMS("Scenario 5"),
				TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
					evmChainSel: {
						TokenPoolVersion: v1_5_1_scenarios,
						DeployTokenInput: &tokensapi.DeployTokenInput{
							Name: "Scenario5 EVM Token", Symbol: evmTokenSymbol, Decimals: evmDecimals,
							Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply, PreMint: &defaultPreMint,
						},
						DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
							TokenPoolQualifier: evmPoolQual,
							PoolType:           cciputils.BurnMintTokenPool.String(),
						},
						TokenTransferConfig: &tokensapi.TokenTransferConfig{
							RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
								solChainSel: {OutboundRateLimiterConfig: &defaultRL},
							},
						},
					},
					solChainSel: {
						TokenPoolVersion: v1_6_0_scenarios,
						DeployTokenInput: &tokensapi.DeployTokenInput{
							Name: "Scenario5 SOL Token", Symbol: solTokenSymbol, Decimals: svmDecimals,
							Type:                   solanautils.SPLTokens,
							ExternalAdmin:          solana.NewWallet().PublicKey().String(),
							DisableFreezeAuthority: true,
							Senders:                []string{solChain.DeployerKey.PublicKey().String()},
							PreMint:                &defaultPreMint,
						},
						DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
							TokenPoolQualifier: "",
							PoolType:           cciputils.LockReleaseTokenPool.String(),
						},
						TokenTransferConfig: &tokensapi.TokenTransferConfig{
							RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
								evmChainSel: {OutboundRateLimiterConfig: &defaultRL},
							},
						},
					},
				},
			})
			require.NoError(t, err)
			MergeAddresses(t, env, output.DataStore)
			testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

			// ---- EVM assertions ----
			evmTokAddr := assertTokenExists(t, env, evmChainSel, evmTokenSymbol, "Scenario5 EVM Token", 18)
			evmPoolAddr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
				ChainSelector: evmChainSel,
				Qualifier:     evmPoolQual,
				Type:          datastore.ContractType(cciputils.BurnMintTokenPool),
			})
			require.NoError(t, err)
			evmPool, err := bnmpool.NewBurnMintTokenPool(evmPoolAddr, evmChain.Client)
			require.NoError(t, err)

			gotTok, err := evmPool.GetToken(&bind.CallOpts{Context: t.Context()})
			require.NoError(t, err)
			require.Equal(t, evmTokAddr, gotTok)

			supportedChains, err := evmPool.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
			require.NoError(t, err)
			require.Contains(t, supportedChains, solChainSel, "EVM pool should support Solana as remote chain")

			assertBMRateLimitsEnabled(t, evmPool, solChainSel)

			// ---- Solana assertions ----
			solTokenRef, err := datastore_utils.FindAndFormatRef(
				env.DataStore,
				datastore.AddressRef{Qualifier: solTokenSymbol},
				solChainSel,
				datastore_utils.FullRef,
			)
			require.NoError(t, err)
			require.NotEmpty(t, solTokenRef.Address, "Solana token should exist in datastore")

			// Find the LockRelease pool program for Solana
			solPoolRef, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solChainSel,
				Type:          datastore.ContractType(cciputils.LockReleaseTokenPool),
				Version:       v1_6_0_scenarios,
			}, solChainSel, datastore_utils.FullRef)
			require.NoError(t, err)
			solPoolProgramID := solana.MustPublicKeyFromBase58(solPoolRef.Address)
			solTokenMint := solana.MustPublicKeyFromBase58(solTokenRef.Address)

			// Verify Solana pool PDA state
			tokenPoolStatePDA, _ := tokens.TokenPoolConfigAddress(solTokenMint, solPoolProgramID)
			var solPoolState lockrelease_token_pool.State
			err = solChain.GetAccountDataBorshInto(t.Context(), tokenPoolStatePDA, &solPoolState)
			require.NoError(t, err, "Solana LockRelease pool state PDA should be initialized")
			require.Equal(t, solTokenMint, solPoolState.Config.Mint,
				fmt.Sprintf("Solana pool mint should match token %s", solTokenRef.Address))

			timelockSigner, err := solanautils.GetTimelockSignerPDA(
				env.DataStore.Addresses().Filter(),
				solChainSel,
				cciputils.CLLQualifier,
			)
			require.NoError(t, err)
			require.Equal(t, timelockSigner, solPoolState.Config.RateLimitAdmin,
				"empty DeployTokenPoolInput.RateLimitAdmin should set RL admin to MCMS timelock signer PDA on Solana")

			// Verify Solana router address is set
			routerAddr, err := solAdapter.GetRouterAddress(env.DataStore, solChainSel)
			require.NoError(t, err)
			require.NotEmpty(t, routerAddr, "Solana router should be deployed")

			// Regression: SolanaAdapter.GetOnchainRateLimits used to decode the on-chain
			// ChainConfig PDA into a bare base_token_pool.BaseChain, ignoring the 8-byte Anchor
			// discriminator. The decode would silently fail and the function would return a
			// zero RateLimiterConfig, which in OutboundOnly mode then overwrote the bucket's
			// InboundRateLimiterConfig with zeros — clobbering a previously-enabled inbound
			// rate limit on chain. Solana's inbound is already enabled and non-zero from the
			// symmetric OutboundRateLimiterConfig on both sides in TokenExpansion().Apply above
			// (BasicDeploymentAndConnection). This subtest runs an OutboundOnly apply on Solana
			// and verifies that inbound is preserved by pass-through.
			t.Run("SetTokenPoolRateLimits_OutboundOnly_PreservesSolanaInbound", func(t *testing.T) {
				chainCfgPDA, _, err := tokens.TokenPoolChainConfigPDA(evmChainSel, solTokenMint, solPoolProgramID)
				require.NoError(t, err)

				// Snapshot Solana's current rate limits — both directions should be enabled with
				// non-zero values from the TokenExpansion lane setup above.
				var preCfg lockrelease_token_pool.ChainConfig
				require.NoError(t, solChain.GetAccountDataBorshInto(t.Context(), chainCfgPDA, &preCfg))
				require.True(t, preCfg.Base.InboundRateLimit.Cfg.Enabled, "seed: Solana inbound from EVM should be enabled before OutboundOnly apply")
				require.NotZero(t, preCfg.Base.InboundRateLimit.Cfg.Capacity, "seed: Solana inbound capacity should be non-zero before OutboundOnly apply")
				require.NotZero(t, preCfg.Base.InboundRateLimit.Cfg.Rate, "seed: Solana inbound rate should be non-zero before OutboundOnly apply")

				// Snapshot EVM rate limits too so we can assert they're untouched without
				// depending on which specific values the TokenExpansion seed left on-chain.
				preOutboundEVM, err := evmPool.GetCurrentOutboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)
				preInboundEVM, err := evmPool.GetCurrentInboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)

				// Pick a new outbound that's safely below the counterpart's existing inbound
				// headroom: counterpart inbound (in svmDecimals) >= 1.10 * new_outbound. Use a
				// small value relative to anything the TokenExpansion seed could have set.
				newSVMOutbound := tokensapi.RemoteOutbounds{
					OutboundOnly: true,
					Outbounds: []tokensapi.RateLimitConfig{{
						RateLimit: tokensapi.RateLimiterConfigFloatInput{Capacity: 50, Rate: 5, IsEnabled: true},
					}},
				}

				tprlOut, err := tokensapi.SetTokenPoolRateLimits().Apply(*env, tokensapi.TPRLInput{
					MCMS: NewDefaultInputForMCMS("Scenario 5 TPRL OutboundOnly"),
					Configs: map[uint64]tokensapi.TPRLConfig{
						solChainSel: {
							ChainAdapterVersion: v1_6_0_scenarios,
							TokenPoolRef:        datastore.AddressRef{Address: solPoolProgramID.String()},
							TokenRef:            datastore.AddressRef{Address: solTokenMint.String()},
							RemoteOutbounds: map[uint64]tokensapi.RemoteOutbounds{
								evmChainSel: newSVMOutbound,
							},
						},
						// Counterpart EVM config is refs-only — no RemoteOutbounds entry — which is
						// exactly the shape OutboundOnly is designed for.
						evmChainSel: {
							ChainAdapterVersion: v1_6_0_scenarios,
							TokenPoolRef:        datastore.AddressRef{Address: evmPoolAddr.Hex()},
							TokenRef:            datastore.AddressRef{Address: evmTokAddr.Hex()},
						},
					},
				})
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, tprlOut.MCMSTimelockProposals, false)

				// Re-read Solana's chain config.
				var postCfg lockrelease_token_pool.ChainConfig
				require.NoError(t, solChain.GetAccountDataBorshInto(t.Context(), chainCfgPDA, &postCfg))

				// Solana inbound must be preserved bit-for-bit (the OutboundOnly pass-through).
				// Before the fix, GetOnchainRateLimits silently returned a zero inbound
				// RateLimiterConfig, the bucket's InboundRateLimiterConfig was overwritten
				// with zeros, and these three assertions failed.
				require.Equal(t, preCfg.Base.InboundRateLimit.Cfg.Enabled, postCfg.Base.InboundRateLimit.Cfg.Enabled, "Solana inbound IsEnabled must be unchanged by OutboundOnly apply")
				require.Equal(t, preCfg.Base.InboundRateLimit.Cfg.Capacity, postCfg.Base.InboundRateLimit.Cfg.Capacity, "Solana inbound capacity must be unchanged by OutboundOnly apply")
				require.Equal(t, preCfg.Base.InboundRateLimit.Cfg.Rate, postCfg.Base.InboundRateLimit.Cfg.Rate, "Solana inbound rate must be unchanged by OutboundOnly apply")

				// Solana outbound was rewritten to the new value.
				expOutCap := tokensapi.ScaleFloatToBigInt(newSVMOutbound.Outbounds[0].RateLimit.Capacity, int(svmDecimals), 0)
				expOutRate := tokensapi.ScaleFloatToBigInt(newSVMOutbound.Outbounds[0].RateLimit.Rate, int(svmDecimals), 0)
				require.True(t, postCfg.Base.OutboundRateLimit.Cfg.Enabled)
				require.Equal(t, expOutCap.Uint64(), postCfg.Base.OutboundRateLimit.Cfg.Capacity, "Solana outbound capacity after OutboundOnly apply")
				require.Equal(t, expOutRate.Uint64(), postCfg.Base.OutboundRateLimit.Cfg.Rate, "Solana outbound rate after OutboundOnly apply")

				// EVM pool was not touched by this OutboundOnly apply (no RemoteOutbounds entry
				// for solChainSel was provided on the EVM side).
				postOutboundEVM, err := evmPool.GetCurrentOutboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)
				postInboundEVM, err := evmPool.GetCurrentInboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)
				require.Equal(t, preOutboundEVM.IsEnabled, postOutboundEVM.IsEnabled, "EVM outbound IsEnabled should be unchanged after OutboundOnly apply on Solana")
				require.Zero(t, preOutboundEVM.Capacity.Cmp(postOutboundEVM.Capacity), "EVM outbound capacity should be unchanged after OutboundOnly apply on Solana")
				require.Zero(t, preOutboundEVM.Rate.Cmp(postOutboundEVM.Rate), "EVM outbound rate should be unchanged after OutboundOnly apply on Solana")
				require.Equal(t, preInboundEVM.IsEnabled, postInboundEVM.IsEnabled, "EVM inbound IsEnabled should be unchanged after OutboundOnly apply on Solana")
				require.Zero(t, preInboundEVM.Capacity.Cmp(postInboundEVM.Capacity), "EVM inbound capacity should be unchanged after OutboundOnly apply on Solana")
				require.Zero(t, preInboundEVM.Rate.Cmp(postInboundEVM.Rate), "EVM inbound rate should be unchanged after OutboundOnly apply on Solana")
			})

			// RemoveRemotePools removes the EVM remote pool entry from the Solana LockRelease pool
			// and verifies the on-chain remote chain config no longer lists it. This exercises the
			// cross-family path where the remote pool is an EVM address (stored raw, not padded).
			t.Run("RemoveRemotePools", func(t *testing.T) {
				chainCfgPDA, _, err := tokens.TokenPoolChainConfigPDA(evmChainSel, solTokenMint, solPoolProgramID)
				require.NoError(t, err)

				// The Solana pool is referenced by its config PDA (not the program ID), which is
				// what the adapter needs to derive the token mint.
				solPoolPDA, _ := tokens.TokenPoolConfigAddress(solTokenMint, solPoolProgramID)

				// Sanity: the Solana pool currently lists the EVM pool as a remote, and the EVM
				// pool lists the Solana pool as a remote (bidirectional cross-family lane).
				var preCfg lockrelease_token_pool.ChainConfig
				require.NoError(t, solChain.GetAccountDataBorshInto(t.Context(), chainCfgPDA, &preCfg))
				require.NotEmpty(t, preCfg.Base.Remote.PoolAddresses, "Solana pool should have a remote pool for EVM before removal")

				preEVMRemotes, err := evmPool.GetRemotePools(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)
				require.NotEmpty(t, preEVMRemotes, "EVM pool should have a remote pool for Solana before removal")

				// Bidirectional removal: remove the EVM remote pool from the Solana pool (forward
				// pass) AND remove the Solana pool from the EVM pool's remote list (reverse pass).
				// This exercises the cross-family reverse pass where the peer is on a different
				// chain family.
				out, err := tokensapi.RemoveRemotePools().Apply(*env, tokensapi.RemoveRemotePoolsInput{
					MCMS: NewDefaultInputForMCMS("Scenario 5 RemoveRemotePools"),
					Pools: []tokensapi.RemoveRemotePoolsPerPool{{
						ChainSelector: solChainSel,
						Pool:          datastore.AddressRef{Address: solPoolPDA.String()},
						Bidirectional: true,
						RemotePoolsToRemove: []tokensapi.RemotePoolToRemove{{
							Selector: evmChainSel,
							Remote:   datastore.AddressRef{Address: evmPoolAddr.Hex()},
						}},
					}},
				})
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, out.MCMSTimelockProposals, false)

				// The EVM remote pool must no longer be listed on the Solana pool (forward pass).
				var postCfg lockrelease_token_pool.ChainConfig
				require.NoError(t, solChain.GetAccountDataBorshInto(t.Context(), chainCfgPDA, &postCfg))
				require.Empty(t, postCfg.Base.Remote.PoolAddresses, "Solana pool should have no remote pool for EVM after removal")

				// The Solana pool must no longer be listed on the EVM pool (reverse pass).
				postEVMRemotes, err := evmPool.GetRemotePools(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)
				require.Empty(t, postEVMRemotes, "EVM pool should have no remote pool for Solana after bidirectional removal")

				// Refresh the operations bundle so the second apply re-reads on-chain state instead
				// of returning the cached result of the first (identical) apply.
				env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)

				// Re-running the removal is idempotent: both pairings are already absent, so it is
				// skipped (with a warn log) rather than erroring.
				_, err = tokensapi.RemoveRemotePools().Apply(*env, tokensapi.RemoveRemotePoolsInput{
					MCMS: NewDefaultInputForMCMS("Scenario 5 RemoveRemotePools idempotency"),
					Pools: []tokensapi.RemoveRemotePoolsPerPool{{
						ChainSelector: solChainSel,
						Pool:          datastore.AddressRef{Address: solPoolPDA.String()},
						Bidirectional: true,
						RemotePoolsToRemove: []tokensapi.RemotePoolToRemove{{
							Selector: evmChainSel,
							Remote:   datastore.AddressRef{Address: evmPoolAddr.Hex()},
						}},
					}},
				})
				require.NoError(t, err)
			})

			// WipeChainConfigs deletes the whole remote chain config. After RemoveRemotePools the
			// Solana pool still supports EVM with an empty pool list, so a standalone wipe sweeps it
			// and the chain config account is removed. This exercises the Solana delete_chain_config
			// path end to end.
			t.Run("WipeChainConfigs", func(t *testing.T) {
				chainCfgPDA, _, err := tokens.TokenPoolChainConfigPDA(evmChainSel, solTokenMint, solPoolProgramID)
				require.NoError(t, err)
				solPoolPDA, _ := tokens.TokenPoolConfigAddress(solTokenMint, solPoolProgramID)

				var preCfg lockrelease_token_pool.ChainConfig
				require.NoError(t, solChain.GetAccountDataBorshInto(t.Context(), chainCfgPDA, &preCfg))
				require.Empty(t, preCfg.Base.Remote.PoolAddresses, "Solana pool should still support EVM with an empty pool list")

				out, err := tokensapi.RemoveRemotePools().Apply(*env, tokensapi.RemoveRemotePoolsInput{
					MCMS: NewDefaultInputForMCMS("Scenario 5 WipeChainConfigs"),
					Pools: []tokensapi.RemoveRemotePoolsPerPool{{
						ChainSelector:    solChainSel,
						Pool:             datastore.AddressRef{Address: solPoolPDA.String()},
						WipeChainConfigs: true,
					}},
				})
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, out.MCMSTimelockProposals, false)

				// The chain config account is deleted, so the pool no longer supports EVM.
				var postCfg lockrelease_token_pool.ChainConfig
				require.ErrorIs(t, solChain.GetAccountDataBorshInto(t.Context(), chainCfgPDA, &postCfg), rpc.ErrNotFound)

				// Refresh the bundle so the re-run re-reads on-chain state.
				env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)

				// Idempotent re-run: the selector is no longer supported, so no delete is emitted.
				_, err = tokensapi.RemoveRemotePools().Apply(*env, tokensapi.RemoveRemotePoolsInput{
					MCMS: NewDefaultInputForMCMS("Scenario 5 WipeChainConfigs idempotency"),
					Pools: []tokensapi.RemoveRemotePoolsPerPool{{
						ChainSelector:    solChainSel,
						Pool:             datastore.AddressRef{Address: solPoolPDA.String()},
						WipeChainConfigs: true,
					}},
				})
				require.NoError(t, err)
			})
		})

		// SkipIfMissingPermissions on Solana: the Solana pool's per-mint config is handed to a foreign
		// wallet, so connecting with skipIfMissingPermissions configures only the EVM side.
		t.Run("SkipIfMissingPermissions", func(t *testing.T) {
			const evmTokenSymbol = "S5_SKIP_EVM_TOK"
			const solTokenSymbol = "S5_SKIP_SOL_TOK"
			const evmPoolQual = "S5_SKIP_EVM_POOL"

			// Deploy token+pool on both chains without connecting. SkipOwnershipTransfer keeps the
			// deployer as pool owner so we can hand the Solana pool to a foreign wallet below.
			out, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
				ChainAdapterVersion: v1_6_0_scenarios,
				MCMS:                NewDefaultInputForMCMS("Scenario 5 skip deploy"),
				TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
					evmChainSel: {
						SkipOwnershipTransfer: true,
						TokenPoolVersion:      v1_5_1_scenarios,
						DeployTokenInput: &tokensapi.DeployTokenInput{
							Name: "Scenario5 skip EVM Token", Symbol: evmTokenSymbol, Decimals: evmDecimals,
							Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply, PreMint: &defaultPreMint,
						},
						DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
							TokenPoolQualifier: evmPoolQual,
							PoolType:           cciputils.BurnMintTokenPool.String(),
						},
					},
					solChainSel: {
						SkipOwnershipTransfer: true,
						TokenPoolVersion:      v1_6_0_scenarios,
						DeployTokenInput: &tokensapi.DeployTokenInput{
							Name: "Scenario5 skip SOL Token", Symbol: solTokenSymbol, Decimals: svmDecimals,
							Type:          solanautils.SPLTokens,
							ExternalAdmin: solana.NewWallet().PublicKey().String(),
							Senders:       []string{solChain.DeployerKey.PublicKey().String()},
							PreMint:       &defaultPreMint,
						},
						DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
							TokenPoolQualifier: "",
							PoolType:           cciputils.LockReleaseTokenPool.String(),
						},
					},
				},
			})
			require.NoError(t, err)
			MergeAddresses(t, env, out.DataStore)
			testhelpers.ProcessTimelockProposals(t, *env, out.MCMSTimelockProposals, false)

			evmPoolAddr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
				ChainSelector: evmChainSel,
				Qualifier:     evmPoolQual,
				Type:          datastore.ContractType(cciputils.BurnMintTokenPool),
			})
			require.NoError(t, err)
			evmPool, err := bnmpool.NewBurnMintTokenPool(evmPoolAddr, evmChain.Client)
			require.NoError(t, err)
			solTokenRef, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{Qualifier: solTokenSymbol}, solChainSel, datastore_utils.FullRef)
			require.NoError(t, err)
			solPoolRef, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solChainSel,
				Type:          datastore.ContractType(cciputils.LockReleaseTokenPool),
				Version:       v1_6_0_scenarios,
			}, solChainSel, datastore_utils.FullRef)
			require.NoError(t, err)
			solPoolProgramID := solana.MustPublicKeyFromBase58(solPoolRef.Address)
			solTokenMint := solana.MustPublicKeyFromBase58(solTokenRef.Address)
			solPoolPDA, _ := tokens.TokenPoolConfigAddress(solTokenMint, solPoolProgramID)
			solChainCfgPDA, _, err := tokens.TokenPoolChainConfigPDA(evmChainSel, solTokenMint, solPoolProgramID)
			require.NoError(t, err)

			// Hand the Solana pool to a foreign wallet (2-step ownership: deployer proposes, wallet
			// accepts). The deployer pays the fees so the foreign wallet needs no funding.
			owner, err := tokenpoolops.GetAuthorityLockRelease(solChain, solPoolProgramID, solTokenMint)
			require.NoError(t, err)
			require.Equal(t, solChain.DeployerKey.PublicKey(), owner, "fresh Solana pool should be owned by the deployer")
			foreignWallet := solana.NewWallet()
			transferReport, err := operations.ExecuteOperation(env.OperationsBundle, tokenpoolops.TransferOwnershipLockRelease, solChain, tokenpoolops.TokenPoolTransferOwnershipInput{
				Program:   solPoolProgramID,
				NewOwner:  foreignWallet.PublicKey(),
				TokenMint: solTokenMint,
			})
			require.NoError(t, err)
			require.Empty(t, transferReport.Output.BatchOps, "deployer-owned pool should transfer ownership directly")
			lockrelease_token_pool.SetProgramID(solPoolProgramID)
			acceptIx, err := lockrelease_token_pool.NewAcceptOwnershipInstruction(solPoolPDA, solTokenMint, foreignWallet.PublicKey()).ValidateAndBuild()
			require.NoError(t, err)
			require.NoError(t, solChain.Confirm([]solana.Instruction{acceptIx}, solcommon.AddSigners(foreignWallet.PrivateKey)))
			owner, err = tokenpoolops.GetAuthorityLockRelease(solChain, solPoolProgramID, solTokenMint)
			require.NoError(t, err)
			require.Equal(t, foreignWallet.PublicKey(), owner)

			connectInput := func(skipIfMissingPermissions bool, desc string) tokensapi.TokenExpansionInput {
				return tokensapi.TokenExpansionInput{
					ChainAdapterVersion: v1_6_0_scenarios,
					MCMS:                NewDefaultInputForMCMS(desc),
					TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
						evmChainSel: {
							SkipOwnershipTransfer: true,
							TokenTransferConfig: &tokensapi.TokenTransferConfig{
								SkipIfMissingPermissions: skipIfMissingPermissions,
								TokenPoolRef:             datastore.AddressRef{Address: evmPoolAddr.Hex()},
								RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
									solChainSel: {OutboundRateLimiterConfig: &defaultRL},
								},
							},
						},
						solChainSel: {
							SkipOwnershipTransfer: true,
							TokenTransferConfig: &tokensapi.TokenTransferConfig{
								SkipIfMissingPermissions: skipIfMissingPermissions,
								TokenPoolRef:             datastore.AddressRef{Address: solPoolPDA.String()},
								RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
									evmChainSel: {OutboundRateLimiterConfig: &defaultRL},
								},
							},
						},
					},
				}
			}

			// Flag on: the EVM pool (deployer-owned) is configured, the Solana pool (foreign-owned) is skipped
			out, err = tokensapi.TokenExpansion().Apply(*env, connectInput(true, "Scenario 5 skip connect one-sided"))
			require.NoError(t, err)
			MergeAddresses(t, env, out.DataStore)
			for _, prop := range out.MCMSTimelockProposals {
				for _, op := range prop.Operations {
					require.NotEqual(t, solChainSel, uint64(op.ChainSelector), "no ops should target Solana whose pool is externally owned")
				}
			}
			testhelpers.ProcessTimelockProposals(t, *env, out.MCMSTimelockProposals, false)

			supportedChains, err := evmPool.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
			require.NoError(t, err)
			require.Contains(t, supportedChains, solChainSel, "EVM pool should support Solana after the one-sided connect")
			_, err = solChain.Client.GetAccountInfo(t.Context(), solChainCfgPDA)
			require.ErrorIs(t, err, rpc.ErrNotFound, "Solana pool should have no chain config for EVM")

			// Flag off (control): the Solana pool's writes are emitted eagerly as MCMS ops and fail
			// on execution since the timelock is not the owner of the Solana pool
			out, err = tokensapi.TokenExpansion().Apply(*env, connectInput(false, "Scenario 5 skip connect eager"))
			require.NoError(t, err)
			require.NotEmpty(t, out.MCMSTimelockProposals)
			require.NoError(t, timelockdelay.CorrectTimelockDelays(env.GetContext(), env.Logger, env.BlockChains, out.MCMSTimelockProposals))
			var execErr error
			for _, prop := range out.MCMSTimelockProposals {
				p := testhelpers.SignMCMSTimelockProposal(t, *env, &prop, false)
				if err := testhelpers.ExecuteMCMSProposal(t, *env, p); err != nil {
					execErr = err
					continue
				}
				if err := testhelpers.ExecuteMCMSTimelockProposal(t, *env, &prop); err != nil {
					execErr = err
				}
			}
			require.Error(t, execErr, "configuring the externally owned Solana pool without skipIfMissingPermissions should fail")
			_, err = solChain.Client.GetAccountInfo(t.Context(), solChainCfgPDA)
			require.ErrorIs(t, err, rpc.ErrNotFound, "Solana pool should still have no chain config for EVM")
		})

		// Test address ref inference
		t.Run("TokenRefResolver", func(t *testing.T) {
			// Helper vars
			refReader := tokensapi.GetTokenAdapterRegistry()
			svmSymbol := "S5_TR_SVM"
			evmSymbol := "S5_TR_EVM"

			// Make sure tokens aren't in the datastore yet
			refs := env.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(solChainSel), datastore.AddressRefByQualifier(svmSymbol))
			require.Empty(t, refs, "SVM token symbol should not exist in env.DataStore before test")
			refs = env.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(evmChainSel), datastore.AddressRefByQualifier(evmSymbol))
			require.Empty(t, refs, "EVM token symbol should not exist in env.DataStore before test")

			// Deploy some tokens and pools
			acceptLiquidity := true
			teOut, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
				ChainAdapterVersion: v1_6_0_scenarios,
				MCMS:                NewDefaultInputForMCMS("Scenario5 AddressRefInference"),
				TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
					evmChainSel: {
						TokenPoolVersion: v1_5_1_scenarios,
						DeployTokenInput: &tokensapi.DeployTokenInput{
							Name: "Scenario5 try-resolve EVM token", Symbol: evmSymbol, Decimals: 18,
							Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply, PreMint: &defaultPreMint,
						},
						DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
							TokenPoolQualifier: "", // use sensible default
							PoolType:           cciputils.LockReleaseTokenPool.String(),
							AcceptLiquidity:    &acceptLiquidity,
						},
					},
					solChainSel: {
						TokenPoolVersion: v1_6_0_scenarios,
						DeployTokenInput: &tokensapi.DeployTokenInput{
							Name: "Scenario5 try-resolve SVM token", Symbol: svmSymbol, Decimals: svmDecimals,
							Type: solanautils.SPLTokens, ExternalAdmin: solana.NewWallet().PublicKey().String(),
							Senders: []string{solChain.DeployerKey.PublicKey().String()},
						},
						DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
							TokenPoolQualifier: "",
							PoolType:           cciputils.BurnMintTokenPool.String(),
						},
					},
				},
			})
			require.NoError(t, err)
			testhelpers.ProcessTimelockProposals(t, *env, teOut.MCMSTimelockProposals, false)

			// Get SVM token address from changeset output
			svmTokRefs := teOut.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(solChainSel), datastore.AddressRefByQualifier(svmSymbol))
			require.Len(t, svmTokRefs, 1, "token expansion output should record the new Solana token")
			svmTokAddr := svmTokRefs[0].Address

			// Get SVM pool address from environment datastore
			svmPoolRefs := env.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(solChainSel), datastore.AddressRefByType(datastore.ContractType(cciputils.BurnMintTokenPool)))
			require.Len(t, svmPoolRefs, 1, "preloaded BurnMint token pool program should exist in env.DataStore on Solana (TokenExpansion registers tokens under existing programs, not new pool programs)")
			svmPoolAddr := svmPoolRefs[0].Address

			// Get EVM token address from changeset output
			evmTokRefs := teOut.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(evmChainSel), datastore.AddressRefByQualifier(evmSymbol))
			require.Len(t, evmTokRefs, 1, "token expansion output should record the new EVM token")
			evmTokAddr := evmTokRefs[0].Address

			// Get EVM pool address from changeset output
			evmPoolRefs := teOut.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(evmChainSel), datastore.AddressRefByQualifier(evmTokAddr))
			require.Len(t, evmPoolRefs, 1, "token expansion output should record the new EVM pool")
			evmPoolAddr := evmPoolRefs[0].Address

			// We did not call MergeAddresses on teOut, so the environment datastore should NOT have the deployed tokens yet
			refs = env.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(solChainSel), datastore.AddressRefByQualifier(svmSymbol), datastore.AddressRefByAddress(svmTokAddr))
			require.Empty(t, refs, "new SVM mint must not be in env.DataStore before ResolveTokenRef")
			refs = env.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(evmChainSel), datastore.AddressRefByQualifier(evmSymbol), datastore.AddressRefByAddress(evmTokAddr))
			require.Empty(t, refs, "new EVM token address must not be in env.DataStore before ResolveTokenRef")

			// Get the Solana pool PDA and verify it exists on chain
			svmPoolProgID := solana.MustPublicKeyFromBase58(svmPoolAddr)
			svmMintPubKey := solana.MustPublicKeyFromBase58(svmTokAddr)
			svmPoolCfgPDA, _ := tokens.TokenPoolConfigAddress(svmMintPubKey, svmPoolProgID)
			var solPoolStateBnM burnmint_token_pool.State
			err = solChain.GetAccountDataBorshInto(t.Context(), svmPoolCfgPDA, &solPoolStateBnM)
			require.NoError(t, err, "Solana BnM pool state PDA should be initialized for the new pool")

			// Check that we can resolve the new pool and token refs even though they are not in the environment datastore
			t.Run("ResolveRef", func(t *testing.T) {
				// Token expansion for Solana now supports either the pool program ID or the pool PDA:
				// (1) if the user provides a pool PDA, then the initial DS look up will fail -> code will check if it's a PDA and resolve its program ID from the chain -> datastore lookup is re-attempted
				// (2) if the user provides a prog ID, then the ref must be in the datastore (no onchain resolution is possible)
				resolvedSvmPool, err := tokensapi.ResolveTokenPoolRef(*env, refReader, solChainSel, datastore.AddressRef{Address: svmPoolCfgPDA.String()})
				require.NoError(t, err)
				require.Equal(t, datastore.ContractType(cciputils.BurnMintTokenPool), resolvedSvmPool.Type)
				require.Equal(t, svmPoolProgID.String(), resolvedSvmPool.Address)
				require.Equal(t, "", resolvedSvmPool.Qualifier)
				require.True(t, v1_6_0_scenarios.Equal(resolvedSvmPool.Version))

				// Since the SVM token does not exist in the environment datastore yet, ResolveTokenRef will resolve it from on chain data
				resolvedSvmTok, err := tokensapi.ResolveTokenRef(*env, refReader, solChainSel, datastore.AddressRef{Address: svmTokAddr})
				require.NoError(t, err)
				require.Equal(t, svmTokAddr, resolvedSvmTok.Address)
				require.Equal(t, fmt.Sprintf("%s-%s", svmTokAddr, solanautils.SPLTokens), resolvedSvmTok.Qualifier)
				require.Equal(t, datastore.ContractType(solanautils.SPLTokens), resolvedSvmTok.Type)
				require.True(t, v1_6_0_scenarios.Equal(resolvedSvmTok.Version))

				// Since the EVM pool does not exist in the environment datastore yet, ResolveTokenPoolRef will resolve it from on chain data
				resolvedEvmPool, err := tokensapi.ResolveTokenPoolRef(*env, refReader, evmChainSel, datastore.AddressRef{Address: evmPoolAddr})
				require.NoError(t, err)
				require.Equal(t, datastore.ContractType(cciputils.LockReleaseTokenPool), resolvedEvmPool.Type)
				require.Equal(t, evmPoolAddr, resolvedEvmPool.Address)
				require.Equal(t, evmTokAddr, resolvedEvmPool.Qualifier)
				require.True(t, v1_5_1_scenarios.Equal(resolvedEvmPool.Version))

				// Since the EVM token does not exist in the environment datastore yet, ResolveTokenRef will resolve it from on chain data
				resolvedEvmTok, err := tokensapi.ResolveTokenRef(*env, refReader, evmChainSel, datastore.AddressRef{Address: evmTokAddr})
				require.NoError(t, err)
				require.Equal(t, common.HexToAddress(evmTokAddr).Hex(), resolvedEvmTok.Address)
				require.Equal(t, evmSymbol, resolvedEvmTok.Qualifier)
				require.Equal(t, datastore.ContractType(erc20ops.ContractType), resolvedEvmTok.Type)
				require.True(t, cciputils.Version_1_0_0.Equal(resolvedEvmTok.Version))
			})

			// The deployed tokens are not in the datastore yet so calling TokenExpansion again would normally result in an error.
			// However, the new TokenRefResolver interface allows us to source tokens and pools from the chain so now we no longer
			// need to worry about the datastore containing these token/pool refs - the tooling is smart enough to infer them.
			t.Run("TokenExpansionWithInferredRefs", func(t *testing.T) {
				teOut, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
					ChainAdapterVersion: v1_6_0_scenarios,
					MCMS:                NewDefaultInputForMCMS("Scenario5 AddressRefInference"),
					TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
						newChainSel: {
							TokenPoolVersion: cciputils.Version_1_6_1,
							DeployTokenInput: &tokensapi.DeployTokenInput{
								Name: "Scenario5 try-resolve EVM token", Symbol: evmSymbol, Decimals: 18,
								Type: bnmERC20ops.ContractType, Supply: &defaultMaxSupply, PreMint: &defaultPreMint,
							},
							DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
								TokenPoolQualifier: "", // use sensible default
								PoolType:           cciputils.BurnWithFromMintTokenPool.String(),
							},
							TokenTransferConfig: &tokensapi.TokenTransferConfig{
								RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
									evmChainSel: {OutboundRateLimiterConfig: &defaultRL},
									solChainSel: {OutboundRateLimiterConfig: &defaultRL},
								},
							},
						},
						evmChainSel: {
							// TokenRef is not needed - DeriveTokenAddress can resolve the whole ref from the chain
							TokenTransferConfig: &tokensapi.TokenTransferConfig{
								TokenPoolRef: datastore.AddressRef{Address: evmPoolAddr},
								RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
									newChainSel: {OutboundRateLimiterConfig: &defaultRL},
									solChainSel: {OutboundRateLimiterConfig: &defaultRL},
								},
							},
						},
						solChainSel: {
							// TokenRef is not needed - DeriveTokenAddress can resolve the whole ref from the chain since we're using the pool PDA
							TokenTransferConfig: &tokensapi.TokenTransferConfig{
								TokenPoolRef: datastore.AddressRef{Address: svmPoolCfgPDA.String()},
								RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
									newChainSel: {OutboundRateLimiterConfig: &defaultRL},
									evmChainSel: {OutboundRateLimiterConfig: &defaultRL},
								},
							},
						},
					},
				})
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, teOut.MCMSTimelockProposals, false)
			})

			// Next, we try updating the rate limits in both directions without providing the token refs (the ref resolver should be able to infer them)
			t.Run("TPRLWithInferredRefs", func(t *testing.T) {
				evmTowardSVM := tokensapi.RemoteOutbounds{RateLimit: &tokensapi.RateLimiterConfigFloatInput{Capacity: 111, Rate: 11, IsEnabled: true}}
				svmTowardEVM := tokensapi.RemoteOutbounds{RateLimit: &tokensapi.RateLimiterConfigFloatInput{Capacity: 222, Rate: 22, IsEnabled: true}}
				tprlOut, err := tokensapi.SetTokenPoolRateLimits().Apply(*env, tokensapi.TPRLInput{
					MCMS: NewDefaultInputForMCMS("Scenario 5 TPRL"),
					Configs: map[uint64]tokensapi.TPRLConfig{
						evmChainSel: {
							TokenPoolRef: datastore.AddressRef{Address: evmPoolAddr},
							RemoteOutbounds: map[uint64]tokensapi.RemoteOutbounds{
								solChainSel: evmTowardSVM,
							},
						},
						solChainSel: {
							TokenPoolRef: datastore.AddressRef{Address: svmPoolCfgPDA.String()},
							RemoteOutbounds: map[uint64]tokensapi.RemoteOutbounds{
								evmChainSel: svmTowardEVM,
							},
						},
					},
				})
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, tprlOut.MCMSTimelockProposals, false)

				// Read EVM rate limits from the chain
				evmPool, err := lrpool.NewLockReleaseTokenPool(common.HexToAddress(evmPoolAddr), evmChain.Client)
				require.NoError(t, err)
				outboundEVM, err := evmPool.GetCurrentOutboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)
				inboundEVM, err := evmPool.GetCurrentInboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, solChainSel)
				require.NoError(t, err)

				// Verify EVM rate limit state matches expected values (with correct scaling for decimals). The
				// inbound on legacy EVM pools (<v1.6.1 non-external-minter) scales using remote token decimals
				// (see tokensapi.GenerateTPRLConfigs); counterpart outbound is Solana -> use svmDecimals.
				expInboundCapEVM := tokensapi.ScaleFloatToBigInt(svmTowardEVM.RateLimit.Capacity, int(svmDecimals), 0.10)
				expInboundRateEVM := tokensapi.ScaleFloatToBigInt(svmTowardEVM.RateLimit.Rate, int(svmDecimals), 0.10)
				expOutboundCapEVM := tokensapi.ScaleFloatToBigInt(evmTowardSVM.RateLimit.Capacity, int(evmDecimals), 0)
				expOutboundRateEVM := tokensapi.ScaleFloatToBigInt(evmTowardSVM.RateLimit.Rate, int(evmDecimals), 0)
				require.Zero(t, expOutboundCapEVM.Cmp(outboundEVM.Capacity), "EVM outbound capacity toward Solana should match TPRL input after scaling (want %s, got %s)", expOutboundCapEVM.String(), outboundEVM.Capacity.String())
				require.Zero(t, expOutboundRateEVM.Cmp(outboundEVM.Rate), "EVM outbound rate toward Solana should match TPRL input after scaling (want %s, got %s)", expOutboundRateEVM.String(), outboundEVM.Rate.String())
				require.Zero(t, expInboundCapEVM.Cmp(inboundEVM.Capacity), "EVM inbound capacity from Solana should match counterpart outbound TPRL input + inbound scaling (want %s, got %s)", expInboundCapEVM.String(), inboundEVM.Capacity.String())
				require.Zero(t, expInboundRateEVM.Cmp(inboundEVM.Rate), "EVM inbound rate from Solana should match counterpart outbound TPRL input + inbound scaling (want %s, got %s)", expInboundRateEVM.String(), inboundEVM.Rate.String())
				require.True(t, outboundEVM.IsEnabled)
				require.True(t, inboundEVM.IsEnabled)

				// Read Solana rate limits from the chain
				chainCfgPDA, _, err := tokens.TokenPoolChainConfigPDA(evmChainSel, svmMintPubKey, svmPoolProgID)
				require.NoError(t, err)
				var chainCfg lockrelease_token_pool.ChainConfig
				require.NoError(t, solChain.GetAccountDataBorshInto(t.Context(), chainCfgPDA, &chainCfg))
				outboundCapSVM := big.NewInt(0).SetUint64(chainCfg.Base.OutboundRateLimit.Cfg.Capacity)
				outboundRateSVM := big.NewInt(0).SetUint64(chainCfg.Base.OutboundRateLimit.Cfg.Rate)
				inboundCapSVM := big.NewInt(0).SetUint64(chainCfg.Base.InboundRateLimit.Cfg.Capacity)
				inboundRateSVM := big.NewInt(0).SetUint64(chainCfg.Base.InboundRateLimit.Cfg.Rate)

				// Verify Solana rate limit state matches expected values (with correct scaling for decimals)
				expInboundCapSVM := tokensapi.ScaleFloatToBigInt(evmTowardSVM.RateLimit.Capacity, int(svmDecimals), 0.10)
				expInboundRateSVM := tokensapi.ScaleFloatToBigInt(evmTowardSVM.RateLimit.Rate, int(svmDecimals), 0.10)
				expOutboundCapSVM := tokensapi.ScaleFloatToBigInt(svmTowardEVM.RateLimit.Capacity, int(svmDecimals), 0)
				expOutboundRateSVM := tokensapi.ScaleFloatToBigInt(svmTowardEVM.RateLimit.Rate, int(svmDecimals), 0)
				require.Zero(t, expOutboundCapSVM.Cmp(outboundCapSVM), "Solana outbound capacity toward EVM should match TPRL input after scaling (want %s, got %s)", expOutboundCapSVM.String(), outboundCapSVM.String())
				require.Zero(t, expOutboundRateSVM.Cmp(outboundRateSVM), "Solana outbound rate toward EVM should match TPRL input after scaling (want %s, got %s)", expOutboundRateSVM.String(), outboundRateSVM.String())
				require.Zero(t, expInboundCapSVM.Cmp(inboundCapSVM), "Solana inbound capacity from EVM should match counterpart outbound TPRL input + inbound scaling (want %s, got %s)", expInboundCapSVM.String(), inboundCapSVM.String())
				require.Zero(t, expInboundRateSVM.Cmp(inboundRateSVM), "Solana inbound rate from EVM should match counterpart outbound TPRL input + inbound scaling (want %s, got %s)", expInboundRateSVM.String(), inboundRateSVM.String())
				require.True(t, chainCfg.Base.OutboundRateLimit.Cfg.Enabled)
				require.True(t, chainCfg.Base.InboundRateLimit.Cfg.Enabled)
			})
		})
	})

	// Scenario6 exercises AutoMigrateRemoteChains end-to-end across chain families: a legacy EVM pool connected
	// to a Solana remote is upgraded to v2.0 with an empty RemoteChains map; the changeset must discover the Solana
	// remote (token, pool, decimals, rate limits, and legacy lane fees) and carry it forward onto the new pool.
	// Scenario6 exercises batched cross-family auto-migration of a fully-connected 3-chain web: evm1 (TEST_90000001)
	// and evm2 (TEST_90000002) both upgrade their legacy v1.5.1 pools to v2.0, while Solana (not on V2) stays on its
	// v1.6.0 pool but is present in the same batch. The batched reverse-propagation must reach the non-replaced Solana
	// peer (adding both new EVM pools as remotes) while skipping reverse-propagation into the being-replaced EVM peers
	// (wired by their own forward configs).
	t.Run("Scenario6_AutoMigrateBatchedWebReversePropagatesToSolana", func(t *testing.T) {
		evm1ChainSel := evmChainSel
		evm2ChainSel := newChainSel
		const (
			evm1TokenSymbol = "S6_EVM1_TOK"
			evm2TokenSymbol = "S6_EVM2_TOK"
			solTokenSymbol  = "S6_SOL_TOK"
			evm1PoolQual    = "S6_EVM1_POOL"
			evm1NewPoolQual = "S6_NEW_EVM1_POOL"
			evm2PoolQual    = "S6_EVM2_POOL"
			evm2NewPoolQual = "S6_NEW_EVM2_POOL"
		)
		evmDecimals := uint8(18)
		svmDecimals := uint8(9)
		maxSupply := uint64(1e6)
		preMint := uint64(1e5)
		defaultRL := tokensapi.RateLimiterConfigFloatInput{Capacity: 100, Rate: 10, IsEnabled: true}

		// v2.0 pool deployment requires v2.0 core on both EVM chains (migration-test order).
		v2CoreDS := datastore.NewMemoryDataStore()
		DeployChainContractsV2_0_0(t, env, v2CoreDS, evm1ChainSel)
		DeployChainContractsV2_0_0(t, env, v2CoreDS, evm2ChainSel)
		MergeAddresses(t, env, v2CoreDS)

		// Wire the full triangle of CCIP lanes (evm1<->sol, evm2<->sol, evm1<->evm2). Required for legacy fee
		// import during auto-migrate (ResolveFeeAdapter / FeeQuoter reads on each source chain).
		env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)
		laneConnectOut, err := lanes.ConnectChains(lanes.GetLaneAdapterRegistry(), changesets.GetRegistry(), nil).Apply(*env, lanes.ConnectChainsConfig{
			MCMS: NewDefaultInputForMCMS("Scenario 6 lanes"),
			Lanes: []lanes.LaneConfig{
				{Version: v1_6_0_scenarios, ChainA: lanes.ChainDefinition{Selector: solChainSel}, ChainB: lanes.ChainDefinition{Selector: evm1ChainSel}},
				{Version: v1_6_0_scenarios, ChainA: lanes.ChainDefinition{Selector: solChainSel}, ChainB: lanes.ChainDefinition{Selector: evm2ChainSel}},
				{Version: v1_6_0_scenarios, ChainA: lanes.ChainDefinition{Selector: evm1ChainSel}, ChainB: lanes.ChainDefinition{Selector: evm2ChainSel}},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, laneConnectOut.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, laneConnectOut.MCMSTimelockProposals, false)

		// Deploy legacy EVM v1.5.1 BurnMint pools on both EVM chains connected to a Solana v1.6.0 LockRelease
		// pool, each registered in its chain's TokenAdminRegistry. The web is fully connected so every active
		// pool already lists all other web members.
		connectOut, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("Scenario 6 connect"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				evm1ChainSel: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario6 EVM1 Token", Symbol: evm1TokenSymbol, Decimals: evmDecimals,
						Type: bnmERC20ops.ContractType, Supply: &maxSupply, PreMint: &preMint,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: evm1PoolQual,
						PoolType:           cciputils.BurnMintTokenPool.String(),
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							solChainSel:  {OutboundRateLimiterConfig: &defaultRL},
							evm2ChainSel: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
				evm2ChainSel: {
					TokenPoolVersion: v1_5_1_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario6 EVM2 Token", Symbol: evm2TokenSymbol, Decimals: evmDecimals,
						Type: bnmERC20ops.ContractType, Supply: &maxSupply, PreMint: &preMint,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: evm2PoolQual,
						PoolType:           cciputils.BurnMintTokenPool.String(),
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							solChainSel:  {OutboundRateLimiterConfig: &defaultRL},
							evm1ChainSel: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
				solChainSel: {
					TokenPoolVersion: v1_6_0_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "Scenario6 SOL Token", Symbol: solTokenSymbol, Decimals: svmDecimals,
						Type:                   solanautils.SPLTokens,
						ExternalAdmin:          solana.NewWallet().PublicKey().String(),
						DisableFreezeAuthority: true,
						Senders:                []string{solChain.DeployerKey.PublicKey().String()},
						PreMint:                &preMint,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: "",
						PoolType:           cciputils.LockReleaseTokenPool.String(),
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							evm1ChainSel: {OutboundRateLimiterConfig: &defaultRL},
							evm2ChainSel: {OutboundRateLimiterConfig: &defaultRL},
						},
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, connectOut.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, connectOut.MCMSTimelockProposals, false)

		// Validate that the token and pool addresses were saved to the datastore.
		evm1TokAddr := assertTokenExists(t, env, evm1ChainSel, evm1TokenSymbol, "Scenario6 EVM1 Token", evmDecimals)
		evm2TokAddr := assertTokenExists(t, env, evm2ChainSel, evm2TokenSymbol, "Scenario6 EVM2 Token", evmDecimals)
		oldPool1Addr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
			ChainSelector: evm1ChainSel,
			Qualifier:     evm1PoolQual,
			Type:          datastore.ContractType(cciputils.BurnMintTokenPool),
		})
		require.NoError(t, err)
		oldPool2Addr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
			ChainSelector: evm2ChainSel,
			Qualifier:     evm2PoolQual,
			Type:          datastore.ContractType(cciputils.BurnMintTokenPool),
		})
		require.NoError(t, err)

		evm1Ch, ok := env.BlockChains.EVMChains()[evm1ChainSel]
		require.True(t, ok)
		evm2Ch, ok := env.BlockChains.EVMChains()[evm2ChainSel]
		require.True(t, ok)

		// Validate that both old pools have the expected remote token and pool for their lane partners before
		// the upgrade (the pre-batch "fully connected" web).
		oldPool1, err := bnmpool.NewBurnMintTokenPool(oldPool1Addr, evm1Ch.Client)
		require.NoError(t, err)
		oldRemoteToken, err := oldPool1.GetRemoteToken(&bind.CallOpts{Context: t.Context()}, solChainSel)
		require.NoError(t, err)
		require.NotEmpty(t, oldRemoteToken)
		oldRemotePools, err := oldPool1.GetRemotePools(&bind.CallOpts{Context: t.Context()}, solChainSel)
		require.NoError(t, err)
		require.NotEmpty(t, oldRemotePools)
		oldPool2, err := bnmpool.NewBurnMintTokenPool(oldPool2Addr, evm2Ch.Client)
		require.NoError(t, err)
		oldPool1Supported, err := oldPool1.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Contains(t, oldPool1Supported, evm2ChainSel, "pre-batch evm1 should know evm2")
		oldPool2Supported, err := oldPool2.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Contains(t, oldPool2Supported, evm1ChainSel, "pre-batch evm2 should know evm1")

		// Resolve the Solana token + pool program so we can assert reverse-propagation on-chain.
		solPoolRefs := env.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(solChainSel), datastore.AddressRefByType(datastore.ContractType(cciputils.LockReleaseTokenPool)))
		require.Len(t, solPoolRefs, 1, "Solana LockRelease token pool program should exist in env.DataStore")
		solMintRefs := env.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(solChainSel), datastore.AddressRefByQualifier(solTokenSymbol))
		require.Len(t, solMintRefs, 1, "Solana token should exist in env.DataStore")
		solPoolProgID := solana.MustPublicKeyFromBase58(solPoolRefs[0].Address)
		solMint := solana.MustPublicKeyFromBase58(solMintRefs[0].Address)

		// Seed legacy lane fees for EVM1 → Solana before upgrade (auto-migrate imports from FeeQuoter).
		env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)
		feeSeedOut, err := fees.SetTokenTransferFee().Apply(*env, fees.SetTokenTransferFeeInput{
			MCMS: NewDefaultInputForMCMS("Scenario 6 seed fees"),
			Args: []fees.TokenTransferFeeForSrc{
				{
					Selector: evm1ChainSel,
					Settings: []fees.TokenTransferFeeForDst{
						{
							Selector: solChainSel,
							Settings: []fees.TokenTransferFee{
								{
									Address: evm1TokAddr.Hex(),
									FeeArgs: fees.UnresolvedTokenTransferFeeArgs{
										DestBytesOverhead: cciputils.NewOptional(uint32(150_000)),
										DestGasOverhead:   cciputils.NewOptional(uint32(50_000)),
										MinFeeUSDCents:    cciputils.NewOptional(uint32(17)),
										IsEnabled:         cciputils.NewOptional(true),
									},
								},
							},
						},
					},
				},
			},
		})
		require.NoError(t, err)
		testhelpers.ProcessTimelockProposals(t, *env, feeSeedOut.MCMSTimelockProposals, false)

		// Ensure the fee config was set
		feeAdapter, fqRef, err := fees.ResolveFeeAdapter(env.OperationsBundle, env.BlockChains, env.DataStore, evm1ChainSel, solChainSel)
		require.NoError(t, err)
		legacyFee, err := feeAdapter.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqRef, evm1ChainSel, solChainSel, evm1TokAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, uint32(150_000), legacyFee.DestBytesOverhead)
		require.Equal(t, uint32(50_000), legacyFee.DestGasOverhead)
		require.Equal(t, uint32(17), legacyFee.MinFeeUSDCents)
		require.True(t, legacyFee.IsEnabled)

		// Upgrade both EVM pools to v2.0 in a single batch, with Solana present but NOT being migrated (it
		// stays on v1.6.0). The v2 entries carry no explicit RemoteChains: AutoMigrateRemoteChains replays the
		// active pool's actual remotes (re-entering all pre-existing web lanes by hand is error-prone), and each
		// EVM pool will reach its same-batch EVM peer (via target-pool resolution) and Solana (via discovery),
		// while Solana learns the two new EVM pools via reverse-propagation.
		env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)
		upgradeOut, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: cciputils.Version_2_0_0,
			MCMS:                NewDefaultInputForMCMS("Scenario 6 upgrade"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				evm1ChainSel: {
					TokenPoolVersion: cciputils.Version_2_0_0,
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: evm1NewPoolQual,
						PoolType:           cciputils.BurnMintTokenPool.String(),
						TokenRef:           &datastore.AddressRef{Address: evm1TokAddr.Hex()},
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						AutoMigrateRemoteChains: true,
					},
				},
				evm2ChainSel: {
					TokenPoolVersion: cciputils.Version_2_0_0,
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
						TokenPoolQualifier: evm2NewPoolQual,
						PoolType:           cciputils.BurnMintTokenPool.String(),
						TokenRef:           &datastore.AddressRef{Address: evm2TokAddr.Hex()},
					},
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						AutoMigrateRemoteChains: true,
					},
				},
				solChainSel: {
					// Solana is not on V2 so it is not migrated; it is present in the batch so its entry is
					// processed, but AutoMigrateRemoteChains is a no-op for it (no TokenPoolMigrator). No explicit
					// remote chains: the pre-batch web already wired it to both EVM chains, and it learns the two
					// new EVM pools via reverse-propagation instead.
					TokenPoolVersion: v1_6_0_scenarios,
					TokenTransferConfig: &tokensapi.TokenTransferConfig{
						AutoMigrateRemoteChains: true,
						TokenPoolRef:            datastore.AddressRef{Address: solPoolRefs[0].Address},
						TokenRef:                datastore.AddressRef{Address: solMint.String()},
					},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, upgradeOut.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, upgradeOut.MCMSTimelockProposals, false)

		// Resolve the newly migrated EVM pools from the datastore.
		newPool1Ref := datastore.AddressRef{ChainSelector: evm1ChainSel, Type: datastore.ContractType(cciputils.BurnMintTokenPool), Version: cciputils.Version_2_0_0, Qualifier: evm1NewPoolQual}
		newPool2Ref := datastore.AddressRef{ChainSelector: evm2ChainSel, Type: datastore.ContractType(cciputils.BurnMintTokenPool), Version: cciputils.Version_2_0_0, Qualifier: evm2NewPoolQual}
		newPool1Addr, err := datastore_utils.FindAndFormatRef(env.DataStore, newPool1Ref, evm1ChainSel, evm_datastore_utils.ToEVMAddress)
		require.NoError(t, err)
		require.NotEqual(t, oldPool1Addr, newPool1Addr, "evm1 new pool must be a distinct contract from the old pool")
		newPool2Addr, err := datastore_utils.FindAndFormatRef(env.DataStore, newPool2Ref, evm2ChainSel, evm_datastore_utils.ToEVMAddress)
		require.NoError(t, err)
		require.NotEqual(t, oldPool2Addr, newPool2Addr, "evm2 new pool must be a distinct contract from the old pool")

		// Forward: evm1_new must carry forward the Solana remote and know evm2_new (same-batch replaced peer
		// wired via its target pool ref).
		newPool1, err := tokenpoolV2_0_0.NewTokenPool(newPool1Addr, evm1Ch.Client)
		require.NoError(t, err)
		new1Supported, err := newPool1.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Contains(t, new1Supported, solChainSel, "auto-migrated evm1 pool should support Solana")
		require.Contains(t, new1Supported, evm2ChainSel, "auto-migrated evm1 pool should support evm2")
		gotRemoteToken, err := newPool1.GetRemoteToken(&bind.CallOpts{Context: t.Context()}, solChainSel)
		require.NoError(t, err)
		require.True(t, bytes.Equal(oldRemoteToken, gotRemoteToken), "remote Solana token should be carried forward onto evm1_new")
		gotRemotePools, err := newPool1.GetRemotePools(&bind.CallOpts{Context: t.Context()}, solChainSel)
		require.NoError(t, err)
		require.ElementsMatch(t, oldRemotePools, gotRemotePools, "remote Solana pools on evm1_new should match evm1_old exactly")
		evm2RemotePools, err := newPool1.GetRemotePools(&bind.CallOpts{Context: t.Context()}, evm2ChainSel)
		require.NoError(t, err)
		require.Contains(t, evm2RemotePools, common.LeftPadBytes(newPool2Addr.Bytes(), 32), "evm1_new should know evm2_new")

		// Forward: evm2_new must know Solana and evm1_new.
		newPool2, err := tokenpoolV2_0_0.NewTokenPool(newPool2Addr, evm2Ch.Client)
		require.NoError(t, err)
		new2Supported, err := newPool2.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Contains(t, new2Supported, solChainSel, "auto-migrated evm2 pool should support Solana")
		require.Contains(t, new2Supported, evm1ChainSel, "auto-migrated evm2 pool should support evm1")
		evm1RemotePools, err := newPool2.GetRemotePools(&bind.CallOpts{Context: t.Context()}, evm1ChainSel)
		require.NoError(t, err)
		require.Contains(t, evm1RemotePools, common.LeftPadBytes(newPool1Addr.Bytes(), 32), "evm2_new should know evm1_new")

		// Legacy lane fees should be imported from FeeQuoter onto evm1_new for EVM1 -> Solana.
		expectedFee := tokensapi.PartialTokenTransferFeeConfig{}.MergeWith(tokensapi.TokenTransferFeeConfig{
			DestGasOverhead:               legacyFee.DestGasOverhead,
			DestBytesOverhead:             legacyFee.DestBytesOverhead,
			DefaultFinalityFeeUSDCents:    legacyFee.MinFeeUSDCents,
			CustomFinalityFeeUSDCents:     0,
			DefaultFinalityTransferFeeBps: legacyFee.DeciBps,
			CustomFinalityTransferFeeBps:  0,
			IsEnabled:                     legacyFee.IsEnabled,
		})
		gotFee, err := newPool1.GetTokenTransferFeeConfig(&bind.CallOpts{Context: t.Context()}, common.Address{}, solChainSel, finality.RawWaitForFinality, []byte{})
		require.NoError(t, err)
		require.Equal(t, expectedFee.DefaultFinalityFeeUSDCents, gotFee.FinalityFeeUSDCents, "finality fee USD cents")
		require.Equal(t, expectedFee.DestGasOverhead, gotFee.DestGasOverhead, "dest gas overhead")
		require.Equal(t, expectedFee.DestBytesOverhead, gotFee.DestBytesOverhead, "dest bytes overhead")
		require.Equal(t, expectedFee.IsEnabled, gotFee.IsEnabled, "fee config enabled")
		require.Equal(t, expectedFee.DefaultFinalityTransferFeeBps, gotFee.FinalityTransferFeeBps, "finality transfer fee bps")
		require.Equal(t, expectedFee.CustomFinalityTransferFeeBps, gotFee.FastFinalityTransferFeeBps, "fast finality transfer fee bps")
		require.Equal(t, expectedFee.CustomFinalityFeeUSDCents, gotFee.FastFinalityFeeUSDCents, "fast finality fee USD cents")

		// Outbound is exact in local (18) decimals. Inbound is imported from the v1.5.1 active pool (stored in
		// remote 9-decimal units) and rebased to local decimals; allow float ULP like the EVM-only migration test.
		const rlTolerance = int64(1e9)
		rl, err := newPool1.GetCurrentRateLimiterState(&bind.CallOpts{Context: t.Context()}, solChainSel, false)
		require.NoError(t, err)
		require.True(t, rl.OutboundRateLimiterState.IsEnabled, "outbound rate limit should be enabled")
		RequireBigIntsEqual(t, tokensapi.ScaleFloatToBigInt(defaultRL.Capacity, int(evmDecimals), 0), rl.OutboundRateLimiterState.Capacity, "outbound capacity")
		RequireBigIntsEqual(t, tokensapi.ScaleFloatToBigInt(defaultRL.Rate, int(evmDecimals), 0), rl.OutboundRateLimiterState.Rate, "outbound rate")
		require.True(t, rl.InboundRateLimiterState.IsEnabled, "inbound rate limit should be enabled")
		expInboundCap := tokensapi.ScaleFloatToBigInt(defaultRL.Capacity, int(svmDecimals), 0.10)
		expInboundRate := tokensapi.ScaleFloatToBigInt(defaultRL.Rate, int(svmDecimals), 0.10)
		svmToEvm := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(evmDecimals-svmDecimals)), nil)
		expInboundCap.Mul(expInboundCap, svmToEvm)
		expInboundRate.Mul(expInboundRate, svmToEvm)
		RequireBigIntsApprox(t, expInboundCap, rl.InboundRateLimiterState.Capacity, rlTolerance, "inbound capacity")
		RequireBigIntsApprox(t, expInboundRate, rl.InboundRateLimiterState.Rate, rlTolerance, "inbound rate")

		// Ensure that the active pool in the TAR on both EVM chains is switched to the new v2.0 pools.
		tar1Addr, err := evmAdapter.GetTokenAdminRegistryAddress(env.DataStore, evm1ChainSel)
		require.NoError(t, err)
		tar1, err := tarbindings.NewTokenAdminRegistry(tar1Addr, evm1Ch.Client)
		require.NoError(t, err)
		cfg1After, err := tar1.GetTokenConfig(&bind.CallOpts{Context: t.Context()}, evm1TokAddr)
		require.NoError(t, err)
		require.Equal(t, newPool1Addr, cfg1After.TokenPool, "evm1 TAR should be switched to evm1_new")
		tar2Addr, err := evmAdapter.GetTokenAdminRegistryAddress(env.DataStore, evm2ChainSel)
		require.NoError(t, err)
		tar2, err := tarbindings.NewTokenAdminRegistry(tar2Addr, evm2Ch.Client)
		require.NoError(t, err)
		cfg2After, err := tar2.GetTokenConfig(&bind.CallOpts{Context: t.Context()}, evm2TokAddr)
		require.NoError(t, err)
		require.Equal(t, newPool2Addr, cfg2After.TokenPool, "evm2 TAR should be switched to evm2_new")

		// Solana is a same-batch peer listed in cfg but it is NOT being replaced (not on V2, so its
		// adapter has no TokenPoolMigrator). Reverse-propagation must therefore still reach it, adding
		// both new EVM pools to its remote list even though it is not migrated.
		for _, tc := range []struct {
			remoteSel uint64
			newPool   common.Address
		}{
			{evm1ChainSel, newPool1Addr},
			{evm2ChainSel, newPool2Addr},
		} {
			pda, _, err := tokens.TokenPoolChainConfigPDA(tc.remoteSel, solMint, solPoolProgID)
			require.NoError(t, err)
			var chainCfg lockrelease_token_pool.ChainConfig
			require.NoError(t, solChain.GetAccountDataBorshInto(t.Context(), pda, &chainCfg))
			found := false
			for _, poolAddr := range chainCfg.Base.Remote.PoolAddresses {
				if bytes.Equal(tc.newPool.Bytes(), poolAddr.Address[len(poolAddr.Address)-len(tc.newPool.Bytes()):]) {
					found = true
					break
				}
			}
			require.True(t, found, "Solana v1 pool should be reverse-propagated to know new pool on chain %d", tc.remoteSel)
		}
	})

	// RemoveRemotePoolsCrossFamily tears down a mixed EVM/Solana pool web with the RemoveRemotePools
	// changeset: first an EVM pool is deactivated (the reverse pass must reach its Solana peer), then
	// the Solana pool is deactivated (a full Solana teardown, including the Solana TokenAdminRegistry
	// unregister). The Solana token's TAR administrator is the deployer, so the pool is registered in
	// the Solana TAR and can later be unregistered without an external signer.
	t.Run("RemoveRemotePoolsCrossFamily", func(t *testing.T) {
		evm1ChainSel := evmChainSel
		evm2ChainSel := newChainSel
		maxSupply := uint64(1e6)
		preMint := uint64(1e5)

		const (
			evm1TokenSymbol = "RRP_EVM1_TOK"
			evm2TokenSymbol = "RRP_EVM2_TOK"
			solTokenSymbol  = "RRP_SOL_TOK"
			evm1PoolQual    = "RRP_EVM1_POOL"
			evm2PoolQual    = "RRP_EVM2_POOL"
		)

		defaultRL := tokensapi.RateLimiterConfigFloatInput{Capacity: 100, Rate: 10, IsEnabled: true}
		remotes := func(sels ...uint64) map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef] {
			out := map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{}
			for _, sel := range sels {
				out[sel] = tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{OutboundRateLimiterConfig: &defaultRL}
			}
			return out
		}

		evmTokenAndPool := func(name, symbol, poolQual string, remoteSels ...uint64) tokensapi.TokenExpansionInputPerChain {
			return tokensapi.TokenExpansionInputPerChain{
				TokenPoolVersion: v1_5_1_scenarios,
				DeployTokenInput: &tokensapi.DeployTokenInput{
					Name: name, Symbol: symbol, Decimals: 18,
					Type: bnmERC20ops.ContractType, Supply: &maxSupply, PreMint: &preMint,
				},
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{TokenPoolQualifier: poolQual, PoolType: cciputils.BurnMintTokenPool.String()},
				TokenTransferConfig:  &tokensapi.TokenTransferConfig{RemoteChains: remotes(remoteSels...)},
			}
		}

		// Deploy a fully connected web: EVM1 and EVM2 v1.5.1 BurnMint pools and a Solana v1.6.0 LockRelease pool.
		out, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			ChainAdapterVersion: v1_6_0_scenarios,
			MCMS:                NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily setup"),
			TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
				evm1ChainSel: evmTokenAndPool("RRP EVM1 Token", evm1TokenSymbol, evm1PoolQual, evm2ChainSel, solChainSel),
				evm2ChainSel: evmTokenAndPool("RRP EVM2 Token", evm2TokenSymbol, evm2PoolQual, evm1ChainSel, solChainSel),
				solChainSel: {
					TokenPoolVersion: v1_6_0_scenarios,
					DeployTokenInput: &tokensapi.DeployTokenInput{
						Name: "RRP SOL Token", Symbol: solTokenSymbol, Decimals: 9,
						Type:                   solanautils.SPLTokens,
						ExternalAdmin:          solChain.DeployerKey.PublicKey().String(),
						DisableFreezeAuthority: true,
						Senders:                []string{solChain.DeployerKey.PublicKey().String()},
						PreMint:                &preMint,
					},
					DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{PoolType: cciputils.LockReleaseTokenPool.String()},
					TokenTransferConfig:  &tokensapi.TokenTransferConfig{RemoteChains: remotes(evm1ChainSel, evm2ChainSel)},
				},
			},
		})
		require.NoError(t, err)
		MergeAddresses(t, env, out.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, out.MCMSTimelockProposals, false)

		// Ensure the EVM tokens exist in the datastore.
		evm1TokenRef := FindFullRef(t, env, evm1ChainSel, datastore.AddressRef{Qualifier: evm1TokenSymbol})
		_ = FindFullRef(t, env, evm2ChainSel, datastore.AddressRef{Qualifier: evm2TokenSymbol})

		// Ensure the EVM pools exist in the datastore.
		evm1PoolAddr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
			ChainSelector: evm1ChainSel, Qualifier: evm1PoolQual, Type: datastore.ContractType(cciputils.BurnMintTokenPool),
		})
		require.NoError(t, err)
		evm2PoolAddr, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{
			ChainSelector: evm2ChainSel, Qualifier: evm2PoolQual, Type: datastore.ContractType(cciputils.BurnMintTokenPool),
		})
		require.NoError(t, err)

		// EVM pools store the Solana pool as its per-mint config PDA, not the (shared) program ID.
		solTokenRef := FindFullRef(t, env, solChainSel, datastore.AddressRef{Qualifier: solTokenSymbol})
		solPoolRef := FindFullRef(t, env, solChainSel, datastore.AddressRef{Type: datastore.ContractType(cciputils.LockReleaseTokenPool), Version: v1_6_0_scenarios})
		solMint := solana.MustPublicKeyFromBase58(solTokenRef.Address)
		solPoolProgID := solana.MustPublicKeyFromBase58(solPoolRef.Address)
		solPoolPDA, err := tokens.TokenPoolConfigAddress(solMint, solPoolProgID)
		require.NoError(t, err)

		// solRemotes returns the EVM pools the Solana pool lists for remoteSel (stored as raw EVM addresses).
		solRemotes := func(remoteSel uint64) []common.Address {
			return BytesToAddressesEVM(ReadRemotePools(t, env, solChainSel, solPoolRef, solTokenRef, remoteSel))
		}
		// evmRemotes returns the raw remote pools the EVM pool on sel lists for remoteSel.
		evmRemotes := func(pool common.Address, sel, remoteSel uint64) [][]byte {
			return ReadRemotePools(t, env, sel, datastore.AddressRef{Address: pool.Hex()}, datastore.AddressRef{}, remoteSel)
		}
		solTAR, ok := tokensapi.GetTokenAdapterRegistry().GetTokenAdminRegistryReader(chainsel.FamilySolana)
		require.True(t, ok, "Solana TAR reader should be registered")
		evmTAR, ok := tokensapi.GetTokenAdapterRegistry().GetTokenAdminRegistryReader(chainsel.FamilyEVM)
		require.True(t, ok, "EVM TAR reader should be registered")

		// Pre-state: the web is fully connected and the Solana pool is registered in the Solana TAR.
		require.Contains(t, solRemotes(evm1ChainSel), evm1PoolAddr, "Solana pool should list the EVM1 pool")
		require.Contains(t, solRemotes(evm2ChainSel), evm2PoolAddr, "Solana pool should list the EVM2 pool")
		require.Contains(t, evmRemotes(evm1PoolAddr, evm1ChainSel, solChainSel), solPoolPDA.Bytes(), "EVM1 pool should list the Solana pool config PDA")
		require.Contains(t, BytesToAddressesEVM(evmRemotes(evm2PoolAddr, evm2ChainSel, evm1ChainSel)), evm1PoolAddr, "EVM2 pool should list the EVM1 pool")
		solActivePool, err := solTAR.GetActivePool(*env, solChainSel, solTokenRef)
		require.NoError(t, err)
		require.Equal(t, solPoolProgID.Bytes(), solActivePool, "the Solana TAR should register the pool (it stores the pool program ID)")

		t.Run("RemoveNeverConfiguredRemoteIsNoOp", func(t *testing.T) {
			// The Solana pool was never configured for this chain (it is outside the web), so its
			// chain config account does not exist and there is nothing to remove.
			unconfiguredChainSel := chainsel.TEST_90000003.Selector
			require.NoError(t, applyRemoveRemotePools(t, env, tokensapi.RemoveRemotePoolsInput{
				MCMS: NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily remove never-configured remote"),
				Pools: []tokensapi.RemoveRemotePoolsPerPool{{
					ChainSelector: solChainSel,
					Pool:          datastore.AddressRef{Address: solPoolPDA.String()},
					RemotePoolsToRemove: []tokensapi.RemotePoolToRemove{{
						Selector: unconfiguredChainSel,
						Remote:   datastore.AddressRef{Address: "0x000000000000000000000000000000000000dEaD"},
					}},
				}},
			}))
			require.Contains(t, solRemotes(evm1ChainSel), evm1PoolAddr, "Solana pool should still list the EVM1 pool")
			require.Contains(t, solRemotes(evm2ChainSel), evm2PoolAddr, "Solana pool should still list the EVM2 pool")
		})

		t.Run("DeactivateEVMPoolWithSolanaPeer", func(t *testing.T) {
			require.NoError(t, applyRemoveRemotePools(t, env, tokensapi.RemoveRemotePoolsInput{
				MCMS: NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily deactivate EVM1 pool"),
				Pools: []tokensapi.RemoveRemotePoolsPerPool{{
					ChainSelector:    evm1ChainSel,
					Pool:             datastore.AddressRef{Address: evm1PoolAddr.Hex()},
					Deactivate:       true,
					WipeChainConfigs: true,
				}},
			}))

			// Forward pass: the EVM1 pool lists nothing on Solana or EVM2.
			require.Empty(t, evmRemotes(evm1PoolAddr, evm1ChainSel, solChainSel), "EVM1 pool should no longer list the Solana pool")
			require.Empty(t, evmRemotes(evm1PoolAddr, evm1ChainSel, evm2ChainSel), "EVM1 pool should no longer list the EVM2 pool")

			// Reverse pass: the EVM1 pool is gone from its Solana and EVM2 peers; the Solana<->EVM2 lane is untouched.
			require.NotContains(t, solRemotes(evm1ChainSel), evm1PoolAddr, "Solana pool should no longer list the EVM1 pool")
			require.NotContains(t, BytesToAddressesEVM(evmRemotes(evm2PoolAddr, evm2ChainSel, evm1ChainSel)), evm1PoolAddr, "EVM2 pool should no longer list the EVM1 pool")
			require.Contains(t, solRemotes(evm2ChainSel), evm2PoolAddr, "Solana pool should still list the EVM2 pool")

			// The EVM1 pool is unregistered from the EVM1 TAR.
			evm1ActivePool, err := evmTAR.GetActivePool(*env, evm1ChainSel, evm1TokenRef)
			require.NoError(t, err)
			require.Empty(t, evm1ActivePool, "EVM1 pool should be unregistered from the EVM1 TAR")

			// wipeChainConfigs: the reverse pass also deletes the Solana peer's chain config for EVM1.
			evm1ChainCfgPDA, _, err := tokens.TokenPoolChainConfigPDA(evm1ChainSel, solMint, solPoolProgID)
			require.NoError(t, err)
			var solEvm1Cfg lockrelease_token_pool.ChainConfig
			require.ErrorIs(t, solChain.GetAccountDataBorshInto(t.Context(), evm1ChainCfgPDA, &solEvm1Cfg), rpc.ErrNotFound, "Solana peer chain config for EVM1 should be deleted")
		})

		t.Run("RemovalsFromTwoEntriesOnOneSolanaPool", func(t *testing.T) {
			// A Solana pool rewrites a remote chain's whole pool list on every removal, and under MCMS
			// every rewrite is built from the state before the proposal executes. Two entries that
			// both remove pools from the Solana pool's EVM2 list (this pool's own entry, and EVM2's
			// reverse pass) must therefore be combined into one rewrite, or one undoes the other.
			owner, err := tokenpoolops.GetAuthorityLockRelease(solChain, solPoolProgID, solMint)
			require.NoError(t, err)
			require.NotEqual(t, solChain.DeployerKey.PublicKey(), owner, "the Solana pool should be owned by the timelock")

			// Make the Solana pool list an extra pool next to the EVM2 pool, one proposal per upsert
			// (each upsert writes the pool list it read, so they must not share a proposal).
			extraPool := common.HexToAddress("0x000000000000000000000000000000000000dEaD")
			evm2TokenRef := FindFullRef(t, env, evm2ChainSel, datastore.AddressRef{Qualifier: evm2TokenSymbol})
			for _, pool := range []common.Address{extraPool, evm2PoolAddr} {
				env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)
				report, err := operations.ExecuteOperation(env.OperationsBundle, tokenpoolops.UpsertRemoteChainConfigLockRelease, solChain, tokenpoolops.RemoteChainConfig{
					TokenPool:          solPoolProgID,
					TokenMint:          solMint,
					TokenProgramID:     solana.TokenProgramID,
					RemoteSelector:     evm2ChainSel,
					RemoteTokenAddress: common.HexToAddress(evm2TokenRef.Address).Bytes(),
					RemotePoolAddress:  pool.Bytes(),
					RemoteDecimals:     18,
				})
				require.NoError(t, err)
				upsertOut, err := changesets.NewOutputBuilder(*env, changesets.GetRegistry()).
					WithBatchOps(report.Output.BatchOps).
					Build(NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily list extra EVM2 pool"))
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, upsertOut.MCMSTimelockProposals, false)
			}
			require.ElementsMatch(t, []common.Address{extraPool, evm2PoolAddr}, solRemotes(evm2ChainSel), "Solana pool should list the extra pool and the EVM2 pool")

			require.NoError(t, applyRemoveRemotePools(t, env, tokensapi.RemoveRemotePoolsInput{
				MCMS: NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily remove from one Solana pool twice"),
				Pools: []tokensapi.RemoveRemotePoolsPerPool{
					{
						ChainSelector:       solChainSel,
						Pool:                datastore.AddressRef{Address: solPoolPDA.String()},
						RemotePoolsToRemove: []tokensapi.RemotePoolToRemove{{Selector: evm2ChainSel, Remote: datastore.AddressRef{Address: extraPool.Hex()}}},
					},
					{
						ChainSelector:       evm2ChainSel,
						Pool:                datastore.AddressRef{Address: evm2PoolAddr.Hex()},
						Bidirectional:       true,
						RemotePoolsToRemove: []tokensapi.RemotePoolToRemove{{Selector: solChainSel, Remote: datastore.AddressRef{Address: solPoolPDA.String()}}},
					},
				},
			}))

			require.Empty(t, solRemotes(evm2ChainSel), "Solana pool should list neither the extra pool nor the EVM2 pool")
			require.NotContains(t, evmRemotes(evm2PoolAddr, evm2ChainSel, solChainSel), solPoolPDA.Bytes(), "EVM2 pool should no longer list the Solana pool")
		})

		t.Run("DeactivateSolanaPool", func(t *testing.T) {
			input := tokensapi.RemoveRemotePoolsInput{
				MCMS: NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily deactivate Solana pool"),
				Pools: []tokensapi.RemoveRemotePoolsPerPool{{
					ChainSelector: solChainSel,
					Pool:          datastore.AddressRef{Address: solPoolPDA.String()},
					Deactivate:    true,
				}},
			}
			require.NoError(t, applyRemoveRemotePools(t, env, input))

			// Forward pass on Solana, and reverse pass into EVM2 (matched by the Solana pool config PDA).
			require.Empty(t, solRemotes(evm2ChainSel), "Solana pool should no longer list the EVM2 pool")
			require.NotContains(t, evmRemotes(evm2PoolAddr, evm2ChainSel, solChainSel), solPoolPDA.Bytes(), "EVM2 pool should no longer list the Solana pool")

			// The Solana pool is unregistered from the Solana TAR (set_pool with a zero lookup table).
			solActivePool, err := solTAR.GetActivePool(*env, solChainSel, solTokenRef)
			require.NoError(t, err)
			require.Empty(t, solActivePool, "Solana pool should be unregistered from the Solana TAR")

			// Re-running is a no-op: every pairing is already absent and the TAR entry is already empty.
			require.NoError(t, applyRemoveRemotePools(t, env, input))
		})

		t.Run("RemoveSeveralRemotePoolsForOneChain", func(t *testing.T) {
			// The Solana pool is owned by the timelock, so the removals below are batched into one
			// proposal and every read sees the state before it executes. A Solana pool rewrites a
			// remote chain's whole pool list on each removal, so several removals for one remote
			// chain must be combined into a single rewrite or the later ones undo the earlier ones.
			owner, err := tokenpoolops.GetAuthorityLockRelease(solChain, solPoolProgID, solMint)
			require.NoError(t, err)
			require.NotEqual(t, solChain.DeployerKey.PublicKey(), owner, "the Solana pool should be owned by the timelock")

			// List two more pools for EVM2 on the Solana pool, one proposal each (each upsert writes
			// the pool list it read, so they must not share a proposal either).
			extraPools := []common.Address{
				common.HexToAddress("0x000000000000000000000000000000000000dEaD"),
				common.HexToAddress("0x000000000000000000000000000000000000bEEF"),
			}
			evm2TokenRef := FindFullRef(t, env, evm2ChainSel, datastore.AddressRef{Qualifier: evm2TokenSymbol})
			for _, pool := range extraPools {
				env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)
				report, err := operations.ExecuteOperation(env.OperationsBundle, tokenpoolops.UpsertRemoteChainConfigLockRelease, solChain, tokenpoolops.RemoteChainConfig{
					TokenPool:          solPoolProgID,
					TokenMint:          solMint,
					TokenProgramID:     solana.TokenProgramID,
					RemoteSelector:     evm2ChainSel,
					RemoteTokenAddress: common.HexToAddress(evm2TokenRef.Address).Bytes(),
					RemotePoolAddress:  pool.Bytes(),
					RemoteDecimals:     18,
				})
				require.NoError(t, err)
				upsertOut, err := changesets.NewOutputBuilder(*env, changesets.GetRegistry()).
					WithBatchOps(report.Output.BatchOps).
					Build(NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily list extra EVM2 pool"))
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, upsertOut.MCMSTimelockProposals, false)
			}
			require.ElementsMatch(t, extraPools, solRemotes(evm2ChainSel), "Solana pool should list both extra EVM2 pools")

			require.NoError(t, applyRemoveRemotePools(t, env, tokensapi.RemoveRemotePoolsInput{
				MCMS: NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily remove several EVM2 pools"),
				Pools: []tokensapi.RemoveRemotePoolsPerPool{{
					ChainSelector: solChainSel,
					Pool:          datastore.AddressRef{Address: solPoolPDA.String()},
					RemotePoolsToRemove: []tokensapi.RemotePoolToRemove{
						{Selector: evm2ChainSel, Remote: datastore.AddressRef{Address: extraPools[0].Hex()}},
						{Selector: evm2ChainSel, Remote: datastore.AddressRef{Address: extraPools[1].Hex()}},
					},
				}},
			}))
			require.Empty(t, solRemotes(evm2ChainSel), "Solana pool should list no EVM2 pool")
		})

		t.Run("DiscoversRemoteChainNotLoadedInEnv", func(t *testing.T) {
			// A Solana pool has no on-chain list of its remote chains, so discovery probes candidate
			// chains. A chain the environment does not load (e.g. a deprecated chain with no RPC) must
			// still be found when it is in the datastore.
			unloadedChainSel := chainsel.TEST_90000003.Selector
			require.NotContains(t, env.BlockChains.ListChainSelectors(), unloadedChainSel, "the remote chain must not be loaded in the environment")
			unloadedDS := datastore.NewMemoryDataStore()
			require.NoError(t, unloadedDS.Addresses().Add(datastore.AddressRef{
				ChainSelector: unloadedChainSel,
				Address:       "0x00000000000000000000000000000000000000A1",
				Type:          datastore.ContractType("Router"),
				Version:       semver.MustParse("1.2.0"),
			}))
			MergeAddresses(t, env, unloadedDS)

			// Configure the Solana pool for the unloaded chain.
			unloadedPool := common.HexToAddress("0x00000000000000000000000000000000000000B2")
			env.OperationsBundle = testsetupV2_0_0.BundleWithFreshReporter(env.OperationsBundle)
			report, err := operations.ExecuteOperation(env.OperationsBundle, tokenpoolops.UpsertRemoteChainConfigLockRelease, solChain, tokenpoolops.RemoteChainConfig{
				TokenPool:          solPoolProgID,
				TokenMint:          solMint,
				TokenProgramID:     solana.TokenProgramID,
				RemoteSelector:     unloadedChainSel,
				RemoteTokenAddress: common.HexToAddress("0x00000000000000000000000000000000000000C3").Bytes(),
				RemotePoolAddress:  unloadedPool.Bytes(),
				RemoteDecimals:     18,
			})
			require.NoError(t, err)
			upsertOut, err := changesets.NewOutputBuilder(*env, changesets.GetRegistry()).
				WithBatchOps(report.Output.BatchOps).
				Build(NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily configure unloaded remote chain"))
			require.NoError(t, err)
			testhelpers.ProcessTimelockProposals(t, *env, upsertOut.MCMSTimelockProposals, false)
			require.Equal(t, []common.Address{unloadedPool}, solRemotes(unloadedChainSel), "Solana pool should list the pool on the unloaded chain")

			require.NoError(t, applyRemoveRemotePools(t, env, tokensapi.RemoveRemotePoolsInput{
				MCMS: NewDefaultInputForMCMS("RemoveRemotePoolsCrossFamily remove unloaded remote chain"),
				Pools: []tokensapi.RemoveRemotePoolsPerPool{{
					ChainSelector: solChainSel,
					Pool:          datastore.AddressRef{Address: solPoolPDA.String()},
					AllRemotes:    true,
				}},
			}))
			require.Empty(t, solRemotes(unloadedChainSel), "Solana pool should list no pool on the unloaded chain")
		})
	})
}

// ---------------------------------------------------------------------------
// Scenario 7: MCMS batches do NOT execute immediately, so the changeset should
// not perform validation assuming on-chain state changes have already occurred
// within the same batch until the batch is executed. This is relevant to token
// expansion flows where multiple changesets in the same batch update the Token
// Admin Registry (TAR) state for a mint - such as a RegisterTokenAdminRegistry
// that sets a non-timelock pending admin followed by ConfigureTokenForTransfer
// that overrides pending to timelock, and then Accepts that finalised timelock
// admin slot *all within the same batch*. If the Configure or Accept changeset
// incorrectly assumes the Register's pending admin change is already on-chain,
// it may read stale state and fail validation (e.g., "pending admin  ...  does
// not match timelock signer ...") even though the intended final state after a
// batch execution is correct. The scenario below is based on an actual mainnet
// request that wrongly failed due to this issue.
// ---------------------------------------------------------------------------
func TestSolanaCrossFamilyTokenExpansion_thirdPartyPendingTAR(t *testing.T) {
	// Helper consts
	const (
		RateLimitAdminEVM = "0x8C245711032b426945D04Df60c28DF04d30c15eB"
		RateLimitAdminSVM = "9o4rGhjgughgQxYXibqQfBwSCtXbJ3GJtzNVFhYCcRYg"
		TestTokenSymbol   = "TEST"
	)

	// Helper vars
	evmChainSel := chainsel.TEST_90000001.Selector
	solChainSel := chainsel.SOLANA_DEVNET.Selector
	realWorldRL := tokensapi.RateLimiterConfigFloatInput{
		IsEnabled: true,
		Capacity:  7_000_000,
		Rate:      1944.0,
	}

	// Setup Solana environment
	programsPath, ds, err := PreloadSolanaEnvironment(t, solChainSel)
	require.NoError(t, err)

	// Setup test env
	env, err := environment.New(
		t.Context(),
		environment.WithSolanaContainerWithConfig(t, []uint64{solChainSel}, programsPath, solanaProgramIDs, solanaContainerConfig),
		environment.WithEVMSimulated(t, []uint64{evmChainSel}),
	)
	require.NoError(t, err)
	env.DataStore = ds.Seal()

	// Ensure the chains exist
	solChain, ok := env.BlockChains.SolanaChains()[solChainSel]
	require.True(t, ok)
	_, ok = env.BlockChains.EVMChains()[evmChainSel]
	require.True(t, ok)

	// Define adapters
	solAdapter := solseqV1_6_0.SolanaAdapter{}
	evmDeployer := evmadapters.EVMDeployer{}
	evmReader := evmadapters.EVMMCMSReader{}

	// Setup deployment registry
	deployRegistry := deployapi.GetRegistry()
	deployRegistry.RegisterDeployer(chainsel.FamilySolana, deployapi.MCMSVersion, &solAdapter)
	deployRegistry.RegisterDeployer(chainsel.FamilyEVM, deployapi.MCMSVersion, &evmDeployer)

	// Setup MCMS registry
	mcmsRegistry := changesets.GetRegistry()
	mcmsRegistry.RegisterMCMSReader(chainsel.FamilySolana, &solAdapter)
	mcmsRegistry.RegisterMCMSReader(chainsel.FamilyEVM, &evmReader)

	// Deploy chain contracts
	deployInput := deployapi.ContractDeploymentConfig{
		Chains: map[uint64]deployapi.ContractDeploymentConfigPerChain{
			solChainSel: NewDefaultDeploymentConfigForSolana(v1_6_0_scenarios),
			evmChainSel: NewDefaultDeploymentConfigForEVM(v1_6_0_scenarios),
		},
		MCMS: mcms.Input{},
	}
	SeedUltraFastCurseMCMS(t, env)
	deployOut, err := deployapi.DeployContracts(deployRegistry).Apply(*env, deployInput)
	require.NoError(t, err)
	MergeAddresses(t, env, deployOut.DataStore)

	// Setup MCMS
	DeployMCMS(t, env, evmChainSel, []string{cciputils.CLLQualifier})
	DeployMCMS(t, env, solChainSel, []string{cciputils.CLLQualifier})
	EVMTransferOwnership(t, env, evmChainSel)
	SolanaTransferOwnership(t, env, solChainSel)

	// Setup an existing token on Solana
	env.OperationsBundle = operations.NewBundle(env.GetContext, env.Logger, operations.NewMemoryReporter())
	expandTE1, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: v1_6_0_scenarios,
		MCMS:                NewDefaultInputForMCMS("deploy Solana token for test"),
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			solChainSel: {
				TokenPoolVersion: v1_6_0_scenarios,
				DeployTokenInput: &tokensapi.DeployTokenInput{
					DisableFreezeAuthority: false,
					Decimals:               9,
					Symbol:                 TestTokenSymbol,
					Type:                   solanautils.SPLTokens,
					Name:                   "",
					Senders: []string{
						solChain.DeployerKey.PublicKey().String(),
					},
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, env, expandTE1.DataStore)
	testhelpers.ProcessTimelockProposals(t, *env, expandTE1.MCMSTimelockProposals, false)

	// Fetch the deployed Solana token from the datastore
	solMintPK, err := datastore_utils.FindAndFormatRef(
		env.DataStore,
		datastore.AddressRef{Qualifier: TestTokenSymbol},
		solChainSel,
		solanautils.ToAddress,
	)
	require.NoError(t, err)

	// Fetch the router address for Solana
	routerAddr, err := solAdapter.GetRouterAddress(env.DataStore, solChainSel)
	require.NoError(t, err)
	routerPK := solana.PublicKeyFromBytes(routerAddr)

	// Get the TAR PDA for the deployed token mint and router
	tarPDA, _, err := state.FindTokenAdminRegistryPDA(solMintPK, routerPK)
	require.NoError(t, err)

	// Helper for fetching and decoding the TAR on chain state
	fetchTAR := func(show bool) ccip_common.TokenAdminRegistry {
		t.Helper()
		var tarState ccip_common.TokenAdminRegistry
		decodeErr := solChain.GetAccountDataBorshInto(t.Context(), tarPDA, &tarState)
		require.NoError(t, decodeErr)
		if show {
			t.Logf(
				"TAR: Version=%d Administrator=%s PendingAdministrator=%s Mint=%s LookupTable=%s SupportsAutoDerivation=%v",
				tarState.Version,
				tarState.Administrator,
				tarState.PendingAdministrator,
				tarState.Mint,
				tarState.LookupTable,
				tarState.SupportsAutoDerivation,
			)
		}
		return tarState
	}

	// Configure mint authority on newly deployed Solana token
	externalMintAuth, err := solana.NewRandomPrivateKey()
	require.NoError(t, err)
	err = solanautils.FundFromDeployerKey(solChain, []solana.PublicKey{externalMintAuth.PublicKey()}, 10)
	require.NoError(t, err)
	setAuthIx, err := tokens.SetTokenMintAuthority(solana.TokenProgramID, externalMintAuth.PublicKey(), solMintPK, solChain.DeployerKey.PublicKey())
	require.NoError(t, err)
	err = solChain.Confirm([]solana.Instruction{setAuthIx})
	require.NoError(t, err)

	// Build an MCMS batch that sets the pending administrator for the token on TAR to a 3rd party (not the timelock signer)
	customer := solana.NewWallet().PublicKey()
	reg1Report, err := operations.ExecuteOperation(
		env.OperationsBundle,
		routerops.RegisterTokenAdminRegistry,
		solChain,
		routerops.TokenAdminRegistryParams{
			ExistingAddresses: env.DataStore.Addresses().Filter(),
			TokenMint:         solMintPK,
			Router:            routerPK,
			Admin:             customer,
		},
		operations.WithForceExecute[routerops.TokenAdminRegistryParams, solchain.Chain](),
	)
	require.NoError(t, err, "register should return batch ops when mint authority != deployer")
	require.NotEmpty(t, reg1Report.Output.BatchOps, "first Register should require MCMS")

	// Set the 3rd party pending admin for the token on TAR via timelock
	mcmsProposalInput := NewDefaultInputForMCMS("propose third party as pending TAR admin")
	require.NoError(t, mcmsProposalInput.Validate())
	reg1ProposalOut, err := changesets.NewOutputBuilder(*env, mcmsRegistry).WithBatchOps(reg1Report.Output.BatchOps).Build(mcmsProposalInput)
	require.NoError(t, err)
	require.Len(t, reg1ProposalOut.MCMSTimelockProposals, 1)
	testhelpers.ProcessTimelockProposals(t, *env, reg1ProposalOut.MCMSTimelockProposals, false)

	// Assert that the pending admin is set to the customer after the MCMS batch executes
	tarState := fetchTAR(true)
	require.Equal(t, customer, tarState.PendingAdministrator)

	// Mimic the real-world token expansion scenario:
	//   On Solana: hook up the existing 3rd party token to the CLL self-service LnR pool
	//   On EVM: deploy a new token and pool
	//   Connect them together
	env.OperationsBundle = operations.NewBundle(env.GetContext, env.Logger, operations.NewMemoryReporter())
	expandTE2, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: v1_6_0_scenarios,
		MCMS:                NewDefaultInputForMCMS("cross-family TE2 deploy pools + transfer config"),
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			solChainSel: {
				TokenPoolVersion:      v1_6_0_scenarios,
				SkipOwnershipTransfer: false,
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: "",
					RateLimitAdmin:     RateLimitAdminSVM,
					TokenRef:           &datastore.AddressRef{Address: solMintPK.String()},
					PoolType:           cciputils.LockReleaseTokenPool.String(),
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					TokenRef:     datastore.AddressRef{}, // inferred
					TokenPoolRef: datastore.AddressRef{}, // inferred
					RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
						evmChainSel: {OutboundRateLimiterConfig: &realWorldRL},
					},
				},
			},
			evmChainSel: {
				SkipOwnershipTransfer: false,
				TokenPoolVersion:      cciputils.Version_1_6_1,
				DeployTokenInput: &tokensapi.DeployTokenInput{
					ExternalAdmin: RateLimitAdminEVM,
					CCIPAdmin:     "",
					Currency:      "",
					Symbol:        TestTokenSymbol,
					Name:          "Test Token",
					Type:          bnmERC20ops.ContractType,
					Decimals:      6,
				},
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: "", // a sensible default will be used
					RateLimitAdmin:     RateLimitAdminEVM,
					PoolType:           cciputils.BurnMintTokenPool.String(),
				},
				TokenTransferConfig: &tokensapi.TokenTransferConfig{
					TokenRef:     datastore.AddressRef{},
					TokenPoolRef: datastore.AddressRef{},
					RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
						solChainSel: {OutboundRateLimiterConfig: &realWorldRL},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, env, expandTE2.DataStore)
	testhelpers.ProcessTimelockProposals(t, *env, expandTE2.MCMSTimelockProposals, false)

	// For Solana, the changeset should have overridden the pending admin in TAR with the timelock
	// signer and then accepted that timelock admin, all within the same batch. We assert that the
	// final TAR state is correct and reflects the intended final state after all changesets in the
	// batch, not stale state partway through the batch execution.
	tarState = fetchTAR(true)

	// Assert final expected Solana TAR state
	timelockSigner, err := solanautils.GetTimelockSignerPDA(
		env.DataStore.Addresses().Filter(), solChainSel, cciputils.CLLQualifier,
	)
	require.NoError(t, err)
	require.Equal(
		t, solMintPK, tarState.Mint,
		"TAR mint must stay bound to the SPL mint deployed in the first token expansion",
	)
	require.Equal(
		t, timelockSigner, tarState.Administrator,
		"the TAR administrator should be the MCMS timelock signer after override + accept in ConfigureTokenForTransfers",
	)
	require.True(
		t, tarState.PendingAdministrator.IsZero(),
		"no pending administrator should remain after TAR accept completes",
	)
	require.NotEqual(
		t, customer, tarState.Administrator,
		"third-party key from the between-pass Register must not be the final TAR administrator",
	)
}
