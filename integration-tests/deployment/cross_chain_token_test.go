package deployment

import (
	"fmt"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	chainsel "github.com/smartcontractkit/chain-selectors"

	crosschaintokenops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/cross_chain_token"
	crosschaintoken "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/latest/cross_chain_token"
	deployapi "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	"github.com/smartcontractkit/chainlink-ccip/deployment/testhelpers"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	cciputils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf_deployment "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/onchain"
	"github.com/stretchr/testify/require"

	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_1/adapters"
)

// DeployCrossChainTokenEVM deploys a CrossChainToken through the token-expansion changeset and
// returns the bound contract.
func DeployCrossChainTokenEVM(t *testing.T, env *cldf_deployment.Environment, selector uint64, admin string) *crosschaintoken.CrossChainToken {
	t.Helper()

	chain, ok := env.BlockChains.EVMChains()[selector]
	require.True(t, ok)

	symbol := "CCT-" + NewRandHex(t, 32)
	output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: cciputils.Version_1_0_0,
		MCMS:                NewDefaultInputForMCMS(fmt.Sprintf("Deploy %s", symbol)),
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			selector: {
				DeployTokenInput: &tokensapi.DeployTokenInput{
					ExternalAdmin: admin,
					CCIPAdmin:     admin,
					Decimals:      uint8(18),
					Supply:        nil, // unlimited supply
					Symbol:        symbol,
					Name:          symbol + " Token",
					Type:          crosschaintokenops.ContractType,
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)
	testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

	dsFilter := datastore.AddressRef{ChainSelector: selector, Qualifier: symbol, Type: datastore.ContractType(crosschaintokenops.ContractType)}
	ref, err := datastore_utils.FindAndFormatRef(env.DataStore, dsFilter, selector, datastore_utils.FullRef)
	require.NoError(t, err)
	require.True(t, common.IsHexAddress(ref.Address))

	token, err := crosschaintoken.NewCrossChainToken(common.HexToAddress(ref.Address), chain.Client)
	require.NoError(t, err)

	return token
}

// TestCrossChainTokenTokenExpansion exercises the external-admin path: the CLL timelock holds
// BURN_MINT_ADMIN from deploy, the deployer's DEFAULT_ADMIN is handed to the external admin, and
// the pool's mint/burn roles are granted via MCMS by the timelock.
func TestCrossChainTokenTokenExpansion(t *testing.T) {
	t.Parallel()
	selector := chainsel.TEST_90000001.Selector
	env, err := environment.New(t.Context(),
		environment.WithEVMSimulatedWithConfig(t,
			[]uint64{selector},
			onchain.EVMSimLoaderConfig{NumAdditionalAccounts: 1},
		),
	)
	require.NoError(t, err)

	chain, ok := env.BlockChains.EVMChains()[selector]
	require.True(t, ok)
	require.NotEmpty(t, chain.Users)
	customer := chain.Users[0].From

	SeedUltraFastCurseMCMS(t, env)
	output, err := deployapi.DeployContracts(deployapi.GetRegistry()).Apply(*env,
		deployapi.ContractDeploymentConfig{
			MCMS: mcms.Input{},
			Chains: map[uint64]deployapi.ContractDeploymentConfigPerChain{
				selector: NewDefaultDeploymentConfigForEVM(cciputils.Version_1_6_0),
			},
		},
	)
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)
	DeployMCMS(t, env, selector, []string{cciputils.CLLQualifier})

	mcmsReader, ok := changesets.GetRegistry().GetMCMSReader(chainsel.FamilyEVM)
	require.True(t, ok)
	timelockRef, err := mcmsReader.GetTimelockRef(*env, selector, mcms.Input{Qualifier: cciputils.CLLQualifier})
	require.NoError(t, err)
	timelockAddress := common.HexToAddress(timelockRef.Address)

	ctx := t.Context()
	token := DeployCrossChainTokenEVM(t, env, selector, customer.Hex())

	defaultAdminRole, err := token.DEFAULTADMINROLE(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	burnMintAdminRole, err := token.BURNMINTADMINROLE(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	minterRole, err := token.MINTERROLE(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	burnerRole, err := token.BURNERROLE(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)

	// The CCIP admin is set to the configured external admin.
	ccipAdmin, err := token.GetCCIPAdmin(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	require.Equal(t, customer, ccipAdmin)

	// The timelock holds BURN_MINT_ADMIN from deploy; the deployer does not.
	hasRole, err := token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, timelockAddress)
	require.NoError(t, err)
	require.True(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.False(t, hasRole)

	// A DEFAULT_ADMIN transfer to the external admin is pending; the deployer still holds it.
	pending, err := token.PendingDefaultAdmin(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	require.Equal(t, customer, pending.NewAdmin)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, defaultAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.True(t, hasRole)

	// Deploy a burn/mint pool; it should receive MINTER and BURNER (granted via MCMS by the
	// timelock, which holds BURN_MINT_ADMIN).
	poolRef := DeployBurnMintPoolEVM(t, env, selector, cciputils.Version_1_6_1, token.Address())
	poolAddr := common.HexToAddress(poolRef.Address)

	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, minterRole, poolAddr)
	require.NoError(t, err)
	require.True(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnerRole, poolAddr)
	require.NoError(t, err)
	require.True(t, hasRole)
}

// TestCrossChainTokenTokenExpansionTimelockAdmin covers the default path where no external admin
// is configured: the CLL timelock holds BURN_MINT_ADMIN from deploy and accepts DEFAULT_ADMIN, so
// it ends up with uniform custody and the deployer holds nothing.
func TestCrossChainTokenTokenExpansionTimelockAdmin(t *testing.T) {
	t.Parallel()
	selector := chainsel.TEST_90000001.Selector
	env, err := environment.New(t.Context(),
		environment.WithEVMSimulatedWithConfig(t,
			[]uint64{selector},
			onchain.EVMSimLoaderConfig{NumAdditionalAccounts: 1},
		),
	)
	require.NoError(t, err)

	chain, ok := env.BlockChains.EVMChains()[selector]
	require.True(t, ok)

	SeedUltraFastCurseMCMS(t, env)
	output, err := deployapi.DeployContracts(deployapi.GetRegistry()).Apply(*env,
		deployapi.ContractDeploymentConfig{
			MCMS: mcms.Input{},
			Chains: map[uint64]deployapi.ContractDeploymentConfigPerChain{
				selector: NewDefaultDeploymentConfigForEVM(cciputils.Version_1_6_0),
			},
		},
	)
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)
	DeployMCMS(t, env, selector, []string{cciputils.CLLQualifier})

	mcmsReader, ok := changesets.GetRegistry().GetMCMSReader(chainsel.FamilyEVM)
	require.True(t, ok)
	timelockRef, err := mcmsReader.GetTimelockRef(*env, selector, mcms.Input{Qualifier: cciputils.CLLQualifier})
	require.NoError(t, err)
	timelockAddress := common.HexToAddress(timelockRef.Address)

	ctx := t.Context()
	// No external admin: TokenExpansion defaults to the timelock, which accepts DEFAULT_ADMIN.
	token := DeployCrossChainTokenEVM(t, env, selector, "")

	defaultAdminRole, err := token.DEFAULTADMINROLE(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	burnMintAdminRole, err := token.BURNMINTADMINROLE(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)

	// The timelock ends up with both roles; the deployer holds neither.
	hasRole, err := token.HasRole(&bind.CallOpts{Context: ctx}, defaultAdminRole, timelockAddress)
	require.NoError(t, err)
	require.True(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, timelockAddress)
	require.NoError(t, err)
	require.True(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, defaultAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.False(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.False(t, hasRole)

	// Revoking strips the timelock's burn/mint admin role; it keeps DEFAULT_ADMIN.
	revokeOutput, err := revokeTokenAdminRoleForTest(t, env, selector, token.Address().Hex(), "", "")
	require.NoError(t, err)
	require.Len(t, revokeOutput.MCMSTimelockProposals, 1)
	testhelpers.ProcessTimelockProposals(t, *env, revokeOutput.MCMSTimelockProposals, false)

	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, timelockAddress)
	require.NoError(t, err)
	require.False(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, defaultAdminRole, timelockAddress)
	require.NoError(t, err)
	require.True(t, hasRole)

	// Re-running the revoke is a no-op.
	revokeOutput, err = revokeTokenAdminRoleForTest(t, env, selector, token.Address().Hex(), "", "")
	require.NoError(t, err)
	require.Empty(t, revokeOutput.MCMSTimelockProposals)
}

// TestCrossChainTokenRevokeHandsOverDefaultAdmin verifies that revoke_token_admin_role, for a token
// that separates the burn/mint admin role from DEFAULT_ADMIN_ROLE, begins a DEFAULT_ADMIN transfer
// to the fallback as well as revoking the burn/mint admin role, and is idempotent.
func TestCrossChainTokenRevokeHandsOverDefaultAdmin(t *testing.T) {
	t.Parallel()
	selector := chainsel.TEST_90000001.Selector
	env, err := environment.New(t.Context(),
		environment.WithEVMSimulatedWithConfig(t,
			[]uint64{selector},
			onchain.EVMSimLoaderConfig{NumAdditionalAccounts: 1},
		),
	)
	require.NoError(t, err)

	chain, ok := env.BlockChains.EVMChains()[selector]
	require.True(t, ok)
	require.NotEmpty(t, chain.Users)
	newOwner := chain.Users[0].From

	SeedUltraFastCurseMCMS(t, env)
	output, err := deployapi.DeployContracts(deployapi.GetRegistry()).Apply(*env,
		deployapi.ContractDeploymentConfig{
			MCMS: mcms.Input{},
			Chains: map[uint64]deployapi.ContractDeploymentConfigPerChain{
				selector: NewDefaultDeploymentConfigForEVM(cciputils.Version_1_6_0),
			},
		},
	)
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)
	DeployMCMS(t, env, selector, []string{cciputils.CLLQualifier})

	mcmsReader, ok := changesets.GetRegistry().GetMCMSReader(chainsel.FamilyEVM)
	require.True(t, ok)
	timelockRef, err := mcmsReader.GetTimelockRef(*env, selector, mcms.Input{Qualifier: cciputils.CLLQualifier})
	require.NoError(t, err)
	timelockAddress := common.HexToAddress(timelockRef.Address)

	ctx := t.Context()
	token := DeployCrossChainTokenEVM(t, env, selector, "")

	burnMintAdminRole, err := token.BURNMINTADMINROLE(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)

	// Revoke with a fallback (the new owner): the timelock's burn/mint admin role is revoked and a
	// DEFAULT_ADMIN transfer to the new owner is begun.
	revokeOutput, err := revokeTokenAdminRoleForTest(t, env, selector, token.Address().Hex(), "", newOwner.Hex())
	require.NoError(t, err)
	require.Len(t, revokeOutput.MCMSTimelockProposals, 1)
	testhelpers.ProcessTimelockProposals(t, *env, revokeOutput.MCMSTimelockProposals, false)

	hasRole, err := token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, timelockAddress)
	require.NoError(t, err)
	require.False(t, hasRole)
	pending, err := token.PendingDefaultAdmin(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	require.Equal(t, newOwner, pending.NewAdmin)

	// Re-running is a no-op: the burn/mint admin role is already revoked (nobody holds it), so
	// the sequence returns early before the fallback logic.
	revokeOutput, err = revokeTokenAdminRoleForTest(t, env, selector, token.Address().Hex(), "", newOwner.Hex())
	require.NoError(t, err)
	require.Empty(t, revokeOutput.MCMSTimelockProposals)
}

// TestCrossChainTokenRevokeDoesNotClobberPendingTransfer verifies that revoke_token_admin_role does
// not overwrite an in-flight DEFAULT_ADMIN transfer to a different address: on the customer path a
// pending transfer to the customer must survive a revoke that passes a different fallback.
func TestCrossChainTokenRevokeDoesNotClobberPendingTransfer(t *testing.T) {
	t.Parallel()
	selector := chainsel.TEST_90000001.Selector
	env, err := environment.New(t.Context(),
		environment.WithEVMSimulatedWithConfig(t,
			[]uint64{selector},
			onchain.EVMSimLoaderConfig{NumAdditionalAccounts: 2},
		),
	)
	require.NoError(t, err)

	chain, ok := env.BlockChains.EVMChains()[selector]
	require.True(t, ok)
	require.Len(t, chain.Users, 2)
	customer := chain.Users[0].From
	otherFallback := chain.Users[1].From

	SeedUltraFastCurseMCMS(t, env)
	output, err := deployapi.DeployContracts(deployapi.GetRegistry()).Apply(*env,
		deployapi.ContractDeploymentConfig{
			MCMS: mcms.Input{},
			Chains: map[uint64]deployapi.ContractDeploymentConfigPerChain{
				selector: NewDefaultDeploymentConfigForEVM(cciputils.Version_1_6_0),
			},
		},
	)
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)
	DeployMCMS(t, env, selector, []string{cciputils.CLLQualifier})

	ctx := t.Context()
	token := DeployCrossChainTokenEVM(t, env, selector, customer.Hex())

	// The deploy left a pending DEFAULT_ADMIN transfer to the customer.
	pending, err := token.PendingDefaultAdmin(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	require.Equal(t, customer, pending.NewAdmin)

	// Revoking with a different fallback must not overwrite that pending transfer.
	revokeOutput, err := revokeTokenAdminRoleForTest(t, env, selector, token.Address().Hex(), "", otherFallback.Hex())
	require.NoError(t, err)
	testhelpers.ProcessTimelockProposals(t, *env, revokeOutput.MCMSTimelockProposals, false)

	pending, err = token.PendingDefaultAdmin(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	require.Equal(t, customer, pending.NewAdmin)
}
