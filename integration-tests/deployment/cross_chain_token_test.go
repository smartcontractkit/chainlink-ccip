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

// TestCrossChainTokenTokenExpansion exercises the CrossChainToken through token expansion: deploy,
// CCIP admin, pool mint/burn role grant, the pending DEFAULT_ADMIN handover, and revocation of
// BURN_MINT_ADMIN_ROLE.
func TestCrossChainTokenTokenExpansion(t *testing.T) {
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

	// The deployer starts as both DEFAULT_ADMIN and BURN_MINT_ADMIN.
	hasRole, err := token.HasRole(&bind.CallOpts{Context: ctx}, defaultAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.True(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.True(t, hasRole)

	// A DEFAULT_ADMIN transfer to the external admin is pending (not yet accepted).
	pending, err := token.PendingDefaultAdmin(&bind.CallOpts{Context: ctx})
	require.NoError(t, err)
	require.Equal(t, customer, pending.NewAdmin)

	// Deploy a burn/mint pool; it should receive MINTER and BURNER.
	poolRef := DeployBurnMintPoolEVM(t, env, selector, cciputils.Version_1_6_1, token.Address())
	poolAddr := common.HexToAddress(poolRef.Address)

	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, minterRole, poolAddr)
	require.NoError(t, err)
	require.True(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnerRole, poolAddr)
	require.NoError(t, err)
	require.True(t, hasRole)

	// Revoke BURN_MINT_ADMIN from the deployer. The deployer still holds DEFAULT_ADMIN, so this
	// executes directly; DEFAULT_ADMIN is left untouched (it is transferred, not revoked).
	revokeOutput, err := revokeTokenAdminRoleForTest(t, env, selector, token.Address().Hex(), chain.DeployerKey.From.Hex(), customer.Hex())
	require.NoError(t, err)
	testhelpers.ProcessTimelockProposals(t, *env, revokeOutput.MCMSTimelockProposals, false)

	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnMintAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.False(t, hasRole)

	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, defaultAdminRole, chain.DeployerKey.From)
	require.NoError(t, err)
	require.True(t, hasRole)

	// The pool's mint/burn roles are unaffected by the revocation.
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, minterRole, poolAddr)
	require.NoError(t, err)
	require.True(t, hasRole)
	hasRole, err = token.HasRole(&bind.CallOpts{Context: ctx}, burnerRole, poolAddr)
	require.NoError(t, err)
	require.True(t, hasRole)
}
