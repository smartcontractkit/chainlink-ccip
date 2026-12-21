package deployment

import (
	"bytes"
	"fmt"
	"math"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/gagliardetto/solana-go"
	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/burnmint_token_pool"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/ccip_common"
	solcommon "github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/common"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/state"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/fees"
	"github.com/smartcontractkit/chainlink-ccip/deployment/lanes"
	"github.com/smartcontractkit/chainlink-ccip/deployment/testhelpers"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"

	bnmERC20ops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20"
	evmseqV1_6_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_0/sequences"
	tarbindings "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v1_5_0/token_admin_registry"
	bnmpool "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v1_6_1/burn_mint_token_pool"
	solanautils "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/utils"
	solchangesets "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/changesets"
	solseqV1_6_0 "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/sequences"
	deployapi "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	cciputils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	evmchain "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	solchain "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"

	bnmERC20gen "github.com/smartcontractkit/chainlink-evm/gethwrappers/shared/generated/initial/burn_mint_erc20"
	evmutils "github.com/smartcontractkit/chainlink-evm/pkg/utils"
	"github.com/stretchr/testify/require"

	_ "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_0_0/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/adapters"

	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_1/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_1/adapters"
	_ "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/adapters"
)

func TestTokensAndTokenPools(t *testing.T) {
	// Define chains
	evmChainSelA := chainsel.TEST_90000001.Selector
	evmChainSelB := chainsel.TEST_90000002.Selector
	solChainSel := chainsel.SOLANA_DEVNET.Selector

	// For simplicity, both EVM and Solana will use BurnMint token pools in this test
	evmTokenPoolType := cciputils.BurnMintTokenPool

	// Default max supply and pre mint amounts
	defaultMaxSupply := uint64(1e6) // 1 million tokens
	defaultPreMint := uint64(1e5)   // 100k tokens

	// Preload Solana programs
	programsPath, ds, err := PreloadSolanaEnvironment(t, solChainSel)
	require.NoError(t, err)

	// Setup test environment
	env, err := environment.New(
		t.Context(),
		environment.WithSolanaContainerWithConfig(t, []uint64{solChainSel}, programsPath, solanaProgramIDs, solanaContainerConfig),
		environment.WithEVMSimulated(t, []uint64{evmChainSelA, evmChainSelB}),
	)
	require.NoError(t, err)
	env.DataStore = ds.Seal()

	// Get chain info
	evmChainA, ok := env.BlockChains.EVMChains()[evmChainSelA]
	require.True(t, ok)
	evmChainB, ok := env.BlockChains.EVMChains()[evmChainSelB]
	require.True(t, ok)
	solChain, ok := env.BlockChains.SolanaChains()[solChainSel]
	require.True(t, ok)

	// Initialize v1.6.0 adapters
	solAdapter := solseqV1_6_0.SolanaAdapter{}
	evmAdapter := evmseqV1_6_0.EVMAdapter{}

	// Get registries
	deployRegistry := deployapi.GetRegistry()
	lanesRegistry := lanes.GetLaneAdapterRegistry()
	mcmsRegistry := changesets.GetRegistry()

	// Registration happens automatically, so the `Register...`
	// calls below aren't needed, but are left here for clarity
	// tokenRegistry.RegisterTokenAdapter(chainsel.FamilyEVM, v1_6_0, &evmAdapter)
	// tokenRegistry.RegisterTokenAdapter(chainsel.FamilySolana, v1_6_0, &solAdapter)

	// NOTE: on solana, the LnR and BnM token pool programs are deployed once
	// using an empty qualifier "", so we should also set the qualifier to ""
	// here. If we don't, the TokenAdapter will try to look up a non-existent
	// token pool address in the datastore and fail.
	//
	// Define testing data for Solana
	solTestData := []struct {
		TokenPoolQualifier string
		TokenPoolType      string
		Token              *tokensapi.DeployTokenInput
		Deployer           *solana.PrivateKey
		Chain              solchain.Chain
		Deploy             deployapi.ContractDeploymentConfigPerChain
		FeeConfig          tokensapi.PartialTokenTransferFeeConfig
		RateLimitAdmin     string
	}{
		{
			TokenPoolQualifier: "",
			TokenPoolType:      cciputils.BurnMintTokenPool.String(),
			RateLimitAdmin:     solana.NewWallet().PublicKey().String(),
			Deployer:           solChain.DeployerKey,
			Chain:              solChain,
			Deploy:             NewDefaultDeploymentConfigForSolana(cciputils.Version_1_6_0),
			FeeConfig: tokensapi.PartialTokenTransferFeeConfig{
				DefaultFinalityFeeUSDCents: cciputils.NewOptional(uint32(10)),      // this will be mapped to minFeeUSDCents
				CustomFinalityFeeUSDCents:  cciputils.NewOptional(uint32(50)),      // custom finality not applicable on v1.6.x, but specifying it should not cause an error
				DestBytesOverhead:          cciputils.NewOptional(uint32(200_000)), // override default value
				DestGasOverhead:            cciputils.Optional[uint32]{},           // let adapter choose a sensible default
			},
			Token: &tokensapi.DeployTokenInput{
				Decimals:               uint8(9),
				Symbol:                 "SOL_TEST",
				Name:                   "SOLANA Test Token",
				Type:                   solanautils.SPLTokens,
				Supply:                 nil, // unlimited supply
				PreMint:                &defaultPreMint,
				ExternalAdmin:          solana.NewWallet().PublicKey().String(),
				DisableFreezeAuthority: true,
				Senders:                []string{solChain.DeployerKey.PublicKey().String()},
				TokenPrivKey:           "", // if empty, a new key will be generated
				CCIPAdmin:              "", // defaults to ExternalAdmin (timelock when both unset)
			},
		},
		{
			TokenPoolQualifier: "",
			TokenPoolType:      cciputils.LockReleaseTokenPool.String(),
			Deployer:           solChain.DeployerKey,
			Chain:              solChain,
			Deploy:             NewDefaultDeploymentConfigForSolana(cciputils.Version_1_6_0),
			FeeConfig: tokensapi.PartialTokenTransferFeeConfig{
				DefaultFinalityFeeUSDCents: cciputils.NewOptional(uint32(50)),     // this will be mapped to minFeeUSDCents
				CustomFinalityFeeUSDCents:  cciputils.NewOptional(uint32(10)),     // custom finality not applicable on v1.6.x, but specifying it should not cause an error
				DestBytesOverhead:          cciputils.Optional[uint32]{},          // let adapter choose a sensible default
				DestGasOverhead:            cciputils.NewOptional(uint32(50_000)), // override default value
			},
			Token: &tokensapi.DeployTokenInput{
				Decimals:               uint8(9),
				Symbol:                 "SOL_TEST2",
				Name:                   "SOLANA Test Token 2",
				Type:                   solanautils.SPLTokens,
				Supply:                 nil, // unlimited supply
				PreMint:                nil, // no pre-mint
				ExternalAdmin:          solana.NewWallet().PublicKey().String(),
				DisableFreezeAuthority: true,
				Senders:                []string{solChain.DeployerKey.PublicKey().String()},
				TokenPrivKey:           "", // if empty, a new key will be generated
				CCIPAdmin:              "", // defaults to ExternalAdmin (timelock when both unset)
			},
		},
	}

	// NOTE: unlike Solana, EVM token pools can be deployed several times
	// and each token pool is linked to exactly one token. To distinguish
	// between token pools for different tokens, a qualifier is needed.
	//
	// Define testing data for EVM
	evmInitDeciBpsA := cciputils.NewOptional(uint16(50))
	evmInitDeciBpsB := cciputils.NewOptional(uint16(75))
	evmTestData := []struct {
		TokenPoolQualifier string
		Token              *tokensapi.DeployTokenInput
		Deployer           common.Address
		TAR                *tarbindings.TokenAdminRegistry
		Chain              evmchain.Chain
		Deploy             deployapi.ContractDeploymentConfigPerChain
		FeeConfig          tokensapi.PartialTokenTransferFeeConfig
		RateLimitAdmin     string
	}{
		{
			RateLimitAdmin:     evmutils.RandomAddress().Hex(),
			TokenPoolQualifier: "EVM_TEST_POOL_A",
			Deployer:           evmChainA.DeployerKey.From,
			Chain:              evmChainA,
			TAR:                nil, // populated later
			Deploy:             NewDefaultDeploymentConfigForEVM(cciputils.Version_1_6_0),
			FeeConfig: tokensapi.PartialTokenTransferFeeConfig{
				DefaultFinalityFeeUSDCents: cciputils.NewOptional(uint32(10)),      // this will be mapped to minFeeUSDCents
				CustomFinalityFeeUSDCents:  cciputils.NewOptional(uint32(50)),      // custom finality not applicable on v1.6.x, but specifying it should not cause an error
				DestBytesOverhead:          cciputils.NewOptional(uint32(200_000)), // override default value
				DestGasOverhead:            cciputils.Optional[uint32]{},           // let adapter choose a sensible default
			},
			Token: &tokensapi.DeployTokenInput{
				Decimals:               uint8(18),
				Symbol:                 "EVM_TEST_A",
				Name:                   "EVM Test Token A",
				Type:                   bnmERC20ops.ContractType,
				Supply:                 &defaultMaxSupply,
				PreMint:                &defaultPreMint,
				ExternalAdmin:          "",
				DisableFreezeAuthority: false,      // not needed for EVM
				TokenPrivKey:           "",         // not needed for EVM
				Senders:                []string{}, // not needed for test
				CCIPAdmin:              "",         // defaults to ExternalAdmin (timelock when both unset)
			},
		},
		{
			RateLimitAdmin:     "",
			TokenPoolQualifier: "EVM_TEST_POOL_B",
			Deployer:           evmChainB.DeployerKey.From,
			Chain:              evmChainB,
			TAR:                nil, // populated later
			Deploy:             NewDefaultDeploymentConfigForEVM(cciputils.Version_1_6_0),
			FeeConfig: tokensapi.PartialTokenTransferFeeConfig{
				DefaultFinalityFeeUSDCents: cciputils.NewOptional(uint32(50)),     // this will be mapped to minFeeUSDCents
				CustomFinalityFeeUSDCents:  cciputils.NewOptional(uint32(10)),     // custom finality not applicable on v1.6.x, but specifying it should not cause an error
				DestBytesOverhead:          cciputils.Optional[uint32]{},          // let adapter choose a sensible default
				DestGasOverhead:            cciputils.NewOptional(uint32(50_000)), // override default value
			},
			Token: &tokensapi.DeployTokenInput{
				Decimals:               uint8(18),
				Symbol:                 "EVM_TEST_B",
				Name:                   "EVM Test Token B",
				Type:                   bnmERC20ops.ContractType,
				Supply:                 nil, // unlimited supply
				PreMint:                nil, // no pre-mint
				ExternalAdmin:          "",
				DisableFreezeAuthority: false,      // not needed for EVM
				TokenPrivKey:           "",         // not needed for EVM
				Senders:                []string{}, // not needed for test
				CCIPAdmin:              "",         // defaults to ExternalAdmin (timelock when both unset)
			},
		},
	}

	// Construct deployment input
	deployInput := map[uint64]deployapi.ContractDeploymentConfigPerChain{solChainSel: solTestData[0].Deploy}
	for _, data := range evmTestData {
		deployInput[data.Chain.Selector] = data.Deploy
	}

	// Deploy TAR + other contracts
	SeedUltraFastCurseMCMS(t, env)
	output, err := deployapi.DeployContracts(deployRegistry).Apply(*env, deployapi.ContractDeploymentConfig{Chains: deployInput, MCMS: mcms.Input{}})
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)

	// Deploy MCMS on all chains
	DeployMCMS(t, env, solChainSel, []string{cciputils.CLLQualifier})
	for _, data := range evmTestData {
		DeployMCMS(t, env, data.Chain.Selector, []string{cciputils.CLLQualifier})
	}

	// Connect all chains
	connectOut, err := lanes.ConnectChains(lanesRegistry, mcmsRegistry, nil).Apply(*env, lanes.ConnectChainsConfig{
		Lanes: []lanes.LaneConfig{
			{
				Version: cciputils.Version_1_6_0,
				ChainA:  lanes.ChainDefinition{Selector: evmChainSelA},
				ChainB:  lanes.ChainDefinition{Selector: evmChainSelB},
			},
			{
				Version: cciputils.Version_1_6_0,
				ChainA:  lanes.ChainDefinition{Selector: solChainSel},
				ChainB:  lanes.ChainDefinition{Selector: evmChainSelA},
			},
			{
				Version: cciputils.Version_1_6_0,
				ChainA:  lanes.ChainDefinition{Selector: solChainSel},
				ChainB:  lanes.ChainDefinition{Selector: evmChainSelB},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, env, connectOut.DataStore)

	// NOTE: calling TransferOwnership immediately after DeployMCMS for each chain
	// leads to an issue where TransferOwnership cannot find any MCMS contracts in
	// the datastore (possibly because of a non-zero timelock delay?). This causes
	// the ownership transfer step to fail with a "failed to find timelock address
	// for chain" error. It seems that deploying MCMS on all chains first resolves
	// the issue from occurring, which is why it is written this way.

	// Transfer ownership to timelocks on all chains
	SolanaTransferOwnership(t, env, solChainSel)
	for _, data := range evmTestData {
		EVMTransferOwnership(t, env, data.Chain.Selector)
	}

	// Verify that TAR was deployed on EVM chains (and update EVM test data with TAR instances)
	for i, data := range evmTestData {
		tarAddress, err := evmAdapter.GetTokenAdminRegistryAddress(env.DataStore, data.Chain.Selector)
		require.NoError(t, err)
		tarContract, err := tarbindings.NewTokenAdminRegistry(tarAddress, data.Chain.Client)
		require.NoError(t, err)
		tarOwner, err := tarContract.Owner(&bind.CallOpts{Context: t.Context()})
		require.NoError(t, err)
		require.Equal(t, 0, data.Deployer.Cmp(tarOwner), fmt.Sprintf("expected TAR owner %q to be deployer %q", tarOwner.Hex(), data.Deployer.Hex()))
		evmTestData[i].TAR = tarContract
	}

	t.Run("Token Expansion EVM and Solana", func(t *testing.T) {
		// Verify that token and token pool do NOT exist in the datastore yet
		for _, data := range evmTestData {
			_, err = evmAdapter.FindOneTokenAddress(env.DataStore, data.Chain.Selector, &datastore.AddressRef{Qualifier: data.Token.Symbol})
			require.Error(t, err)
			_, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: data.Chain.Selector, Qualifier: data.TokenPoolQualifier, Type: datastore.ContractType(evmTokenPoolType)})
			require.Error(t, err)
		}

		solbnm, sollnr := solTestData[0], solTestData[1]

		input := make(map[uint64]tokensapi.TokenExpansionInputPerChain)
		// Define token expansion input
		input[solbnm.Chain.Selector] = tokensapi.TokenExpansionInputPerChain{
			TokenPoolVersion: cciputils.Version_1_6_0,
			DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
				TokenPoolQualifier: solbnm.TokenPoolQualifier,
				PoolType:           solbnm.TokenPoolType,
				RateLimitAdmin:     solbnm.RateLimitAdmin,
			},
			DeployTokenInput: solbnm.Token,
		}

		// Add EVM chains to the input
		for _, data := range evmTestData {
			input[data.Chain.Selector] = tokensapi.TokenExpansionInputPerChain{
				TokenPoolVersion: cciputils.Version_1_6_1,
				DeployTokenInput: data.Token,
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenPoolQualifier: data.TokenPoolQualifier,
					RateLimitAdmin:     data.RateLimitAdmin,
					PoolType:           evmTokenPoolType.String(),
				},
			}
		}

		// Run token expansion for bnm
		output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			TokenExpansionInputPerChain: input,
			ChainAdapterVersion:         cciputils.Version_1_6_0,
			MCMS:                        NewDefaultInputForMCMS("Token Expansion"),
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

		// Run token expansion for lnr
		input = make(map[uint64]tokensapi.TokenExpansionInputPerChain)
		// Define token expansion input
		input[sollnr.Chain.Selector] = tokensapi.TokenExpansionInputPerChain{
			TokenPoolVersion: cciputils.Version_1_6_0,
			DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
				TokenPoolQualifier: sollnr.TokenPoolQualifier,
				PoolType:           sollnr.TokenPoolType,
				RateLimitAdmin:     sollnr.RateLimitAdmin,
			},
			DeployTokenInput: sollnr.Token,
		}
		output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
			TokenExpansionInputPerChain: input,
			ChainAdapterVersion:         cciputils.Version_1_6_0,
			MCMS:                        NewDefaultInputForMCMS("Token Expansion"),
		})
		require.NoError(t, err)
		MergeAddresses(t, env, output.DataStore)
		testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)
	})

	t.Run("EVM Token Adapter", func(t *testing.T) {
		t.Run("Validate TokenExpansion", func(t *testing.T) {
			for _, data := range evmTestData {
				// Verify that we can find the timelock address in the datastore
				evmReaderMCMS, ok := mcmsRegistry.GetMCMSReader(chainsel.FamilyEVM)
				require.True(t, ok)
				timelockRef, err := evmReaderMCMS.GetTimelockRef(*env, data.Chain.Selector, mcms.Input{Qualifier: cciputils.CLLQualifier})
				require.NoError(t, err)

				// Get max supply and pre-mint
				maxSupply := big.NewInt(0)
				if data.Token.Supply != nil {
					maxSupply = tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(*data.Token.Supply), data.Token.Decimals)
				}
				preMint := big.NewInt(0)
				if data.Token.PreMint != nil {
					preMint = tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(*data.Token.PreMint), data.Token.Decimals)
				}

				// Query EVM token info from the chain
				tokAddress, err := evmAdapter.FindOneTokenAddress(env.DataStore, data.Chain.Selector, &datastore.AddressRef{Qualifier: data.Token.Symbol})
				require.NoError(t, err)
				tokn, err := bnmERC20gen.NewBurnMintERC20(tokAddress, data.Chain.Client)
				require.NoError(t, err)
				balance, err := tokn.BalanceOf(&bind.CallOpts{Context: t.Context()}, data.Deployer)
				require.NoError(t, err)
				supply, err := tokn.MaxSupply(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				deci, err := tokn.Decimals(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				symb, err := tokn.Symbol(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				ccipAdmin, err := tokn.GetCCIPAdmin(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				name, err := tokn.Name(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)

				// Verify on-chain token info matches what we provided to the changeset
				require.Equal(t, timelockRef.Address, ccipAdmin.String(), fmt.Sprintf("expected CCIP admin %q to be timelock %q", ccipAdmin.Hex(), timelockRef.Address))
				require.Equal(t, data.Token.Decimals, deci)
				require.Equal(t, data.Token.Symbol, symb)
				require.Equal(t, data.Token.Name, name)

				// Verify that timelock got the default role
				defaultAdminRole, err := tokn.DEFAULTADMINROLE(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)

				// Timelock should have DEFAULT_ADMIN_ROLE (this is a security feature of the changeset)
				timelockHasDefaultAdminRole, err := tokn.HasRole(&bind.CallOpts{Context: t.Context()}, defaultAdminRole, common.HexToAddress(timelockRef.Address))
				require.NoError(t, err)
				require.True(t, timelockHasDefaultAdminRole, fmt.Sprintf("expected timelock %q to have default admin role on token", timelockRef.Address))

				// Deployer EOA shouldn't have DEFAULT_ADMIN_ROLE since timelock is a more secure choice
				deployerHasDefaultAdminRole, err := tokn.HasRole(&bind.CallOpts{Context: t.Context()}, defaultAdminRole, data.Deployer)
				require.NoError(t, err)
				require.False(t, deployerHasDefaultAdminRole, fmt.Sprintf("expected deployer %q to no longer have default admin role on token", data.Deployer.Hex()))

				// Verify max supply and pre-mint
				require.Equal(t, 0, maxSupply.Cmp(supply), fmt.Sprintf("expected max supply %q to match actual max supply %q", maxSupply.String(), supply.String()))
				require.Equal(t, 0, preMint.Cmp(balance), fmt.Sprintf("expected pre-mint %q to match actual pre-mint %q", preMint.String(), balance.String()))

				// Query EVM token pool info from chain
				tpAddress, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: data.Chain.Selector, Qualifier: data.TokenPoolQualifier, Type: datastore.ContractType(evmTokenPoolType)})
				require.NoError(t, err)
				tp, err := bnmpool.NewBurnMintTokenPool(tpAddress, data.Chain.Client)
				require.NoError(t, err)
				rla, err := tp.GetRateLimitAdmin(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				dec, err := tp.GetTokenDecimals(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				tok, err := tp.GetToken(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				tpo, err := tp.Owner(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				if data.RateLimitAdmin != "" {
					require.Equal(t, 0, common.HexToAddress(data.RateLimitAdmin).Cmp(rla), fmt.Sprintf("expected rate limit admin %q to match", data.RateLimitAdmin))
				} else {
					require.Equal(t, 0, (common.Address{}).Cmp(rla), fmt.Sprintf("expected rate limit admin to be zero address, got %q", rla.Hex()))
				}

				// Verify on-chain token pool info is consistent
				require.Equal(t, 0, data.Deployer.Cmp(tpo), fmt.Sprintf("expected EVM deployer to be the owner of the deployed token pool (deployer = %q, token pool owner = %q", data.Deployer.Hex(), tpo.Hex()))
				require.Equal(t, data.Token.Decimals, dec)
				require.Equal(t, tokAddress, tok)

				// Verify that DeriveTokenAddress works as expected via token adapter registry
				evmTokenAdapter, adapterOk := tokensapi.GetTokenAdapterRegistry().GetTokenAdapter(chainsel.FamilyEVM, cciputils.Version_1_6_1)
				require.True(t, adapterOk, "v1.6.1 EVM token adapter should be registered")
				derived, err := evmTokenAdapter.DeriveTokenAddress(*env, data.Chain.Selector, datastore.AddressRef{
					ChainSelector: data.Chain.Selector,
					Qualifier:     data.TokenPoolQualifier,
					Type:          datastore.ContractType(evmTokenPoolType),
					Version:       cciputils.Version_1_6_1,
				})
				require.NoError(t, err)
				require.Equal(t, 0, common.HexToAddress(derived).Cmp(tokAddress))
			}
		})

		t.Run("Validate ManualRegistration", func(t *testing.T) {
			for _, data := range evmTestData {
				// Verify that the token and token pool exist in datastore
				tokAddress, err := evmAdapter.FindOneTokenAddress(env.DataStore, data.Chain.Selector, &datastore.AddressRef{Qualifier: data.Token.Symbol})
				require.NoError(t, err)

				// Verify that nothing is set for the token in TAR yet since the token expansion changeset
				// should not have configured the token for transfers
				// (i.e. it should have deployed the token and token pool, but not set the pool on the token or proposed an admin)
				tokConfig, err := data.TAR.GetTokenConfig(&bind.CallOpts{Context: t.Context()}, tokAddress)
				require.NoError(t, err)
				require.Equal(t, 0, tokConfig.PendingAdministrator.Cmp(common.Address{}), fmt.Sprintf("expected pending admin %q to be zero address", tokConfig.PendingAdministrator.Hex()))
				require.Equal(t, 0, tokConfig.Administrator.Cmp(common.Address{}), fmt.Sprintf("expected current admin %q to be zero address", tokConfig.Administrator.Hex()))
				require.Equal(t, 0, tokConfig.TokenPool.Cmp(common.Address{}), fmt.Sprintf("expected token pool %q to be zero address", tokConfig.TokenPool.Hex()))

				// At this point, the `TokenExpansion` changeset will have already configured an admin
				// for the token, so the EVM manual registration changeset should detect this and call
				// `TransferAdminRole` instead of `ProposeAdministrator`.  Once this changeset is run,
				// the pending admin should be updated to a non-zero address on-chain.
				output, err = tokensapi.
					ManualRegistration().
					Apply(*env, tokensapi.ManualRegistrationInput{
						ChainAdapterVersion: cciputils.Version_1_6_0,
						MCMS:                NewDefaultInputForMCMS("Manual Registration EVM"),
						Registrations: []tokensapi.RegisterTokenConfig{
							// NOTE: if the input contains registrations for the same chain selector + token
							// then the last entry will win, so in this case, the deployer will end up being
							// the proposed owner.
							{
								// We should be able to directly use a token ref
								ChainSelector: data.Chain.Selector,
								ProposedOwner: evmutils.RandomAddress().Hex(),
								SVMExtraArgs:  nil,
								TokenRef: datastore.AddressRef{
									Qualifier: data.Token.Symbol,
								},
							},
							{
								// We should also be able to derive the token from a token pool ref
								ChainSelector: data.Chain.Selector,
								ProposedOwner: data.Deployer.Hex(),
								SVMExtraArgs:  nil,
								TokenPoolRef: datastore.AddressRef{
									Qualifier: data.TokenPoolQualifier,
									Type:      datastore.ContractType(evmTokenPoolType),
								},
							},
						},
					})
				require.NoError(t, err)
				MergeAddresses(t, env, output.DataStore)
				testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

				// Verify that a new admin was proposed for the specified token,
				// and that the token pool is still not set since the token has not been configured for transfers yet
				tokConfig, err = data.TAR.GetTokenConfig(&bind.CallOpts{Context: t.Context()}, tokAddress)
				require.NoError(t, err)
				require.Equal(t, 0, tokConfig.PendingAdministrator.Cmp(data.Deployer), fmt.Sprintf("expected pending admin %q to be deployer %q", tokConfig.PendingAdministrator.Hex(), data.Deployer.Hex()))
				require.Equal(t, 0, tokConfig.Administrator.Cmp(common.Address{}), fmt.Sprintf("expected current admin %q to be zero address", tokConfig.Administrator.Hex()))
				require.Equal(t, 0, tokConfig.TokenPool.Cmp(common.Address{}), fmt.Sprintf("expected token pool %q to be zero address", tokConfig.TokenPool.Hex()))
			}
		})

		t.Run("Validate ConfigureTokenForTransfers", func(t *testing.T) {
			require.Len(t, evmTestData, 2, "expected exactly two EVM test data entries for this test")
			evmA, evmB := evmTestData[0], evmTestData[1]
			defaultRL := tokensapi.RateLimiterConfigFloatInput{
				Capacity:  100,
				Rate:      10,
				IsEnabled: true,
			}

			// Query the latest on-chain state for chain A
			poolAddressA, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: evmA.Chain.Selector, Qualifier: evmA.TokenPoolQualifier, Type: datastore.ContractType(evmTokenPoolType)})
			require.NoError(t, err)
			poolA, err := bnmpool.NewBurnMintTokenPool(poolAddressA, evmA.Chain.Client)
			require.NoError(t, err)
			tokA, err := poolA.GetToken(&bind.CallOpts{Context: t.Context()})
			require.NoError(t, err)
			poolB, err := evmAdapter.FindLatestAddressRef(env.DataStore, datastore.AddressRef{ChainSelector: evmB.Chain.Selector, Qualifier: evmB.TokenPoolQualifier, Type: datastore.ContractType(evmTokenPoolType)})
			require.NoError(t, err)
			tokB, err := evmAdapter.FindOneTokenAddress(env.DataStore, evmB.Chain.Selector, &datastore.AddressRef{Qualifier: evmB.Token.Symbol})
			require.NoError(t, err)
			outboundRateLimitAB, err := poolA.GetCurrentOutboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
			require.NoError(t, err)
			inboundRateLimitAB, err := poolA.GetCurrentInboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
			require.NoError(t, err)
			supportedChainsOnA, err := poolA.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
			require.NoError(t, err)
			remotePoolsAB, err := poolA.GetRemotePools(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
			require.NoError(t, err)
			remoteTokenAB, err := poolA.GetRemoteToken(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
			require.NoError(t, err)

			// Verify that the token pool on chain A has nothing configured yet for chain B
			require.False(t, outboundRateLimitAB.IsEnabled)
			require.False(t, inboundRateLimitAB.IsEnabled)
			require.Empty(t, supportedChainsOnA)
			require.Empty(t, remotePoolsAB)
			require.Empty(t, remoteTokenAB)

			// To test partial updates, seed an initial deci bps
			out, err := fees.SetTokenTransferFee().Apply(*env, fees.SetTokenTransferFeeInput{
				Version: nil, // inferred
				MCMS:    NewDefaultInputForMCMS("Set Token Transfer Fee"),
				Args: []fees.TokenTransferFeeForSrc{
					{
						Selector: evmChainSelA,
						Settings: []fees.TokenTransferFeeForDst{
							{
								Selector: evmChainSelB,
								Settings: []fees.TokenTransferFee{
									{Address: tokA.Hex(), FeeArgs: fees.UnresolvedTokenTransferFeeArgs{DeciBps: evmInitDeciBpsA}},
								},
							},
						},
					},
					{
						Selector: evmChainSelB,
						Settings: []fees.TokenTransferFeeForDst{
							{
								Selector: evmChainSelA,
								Settings: []fees.TokenTransferFee{
									{Address: tokB.Hex(), FeeArgs: fees.UnresolvedTokenTransferFeeArgs{DeciBps: evmInitDeciBpsB}},
								},
							},
						},
					},
				},
			})
			require.NoError(t, err)
			testhelpers.ProcessTimelockProposals(t, *env, out.MCMSTimelockProposals, false)

			// Resolve fee adapters by on-chain fee contract version (not on-ramp version)
			feeAdapterA, fqA, err := fees.ResolveFeeAdapter(env.OperationsBundle, env.BlockChains, env.DataStore, evmA.Chain.Selector, evmB.Chain.Selector)
			require.NoError(t, err)

			feeAdapterB, fqB, err := fees.ResolveFeeAdapter(env.OperationsBundle, env.BlockChains, env.DataStore, evmB.Chain.Selector, evmA.Chain.Selector)
			require.NoError(t, err)

			// Make sure EVM chain A was set
			feeA, err := feeAdapterA.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqA, evmA.Chain.Selector, evmB.Chain.Selector, tokA.Hex())
			require.NoError(t, err)
			expectedFeeA := fees.GetDefaultChainAgnosticTokenTransferFeeConfig(evmA.Chain.Selector, evmB.Chain.Selector)
			expectedFeeA.DeciBps = evmInitDeciBpsA.Value
			require.Equal(t, expectedFeeA.DestBytesOverhead, feeA.DestBytesOverhead)
			require.Equal(t, expectedFeeA.DestGasOverhead, feeA.DestGasOverhead)
			require.Equal(t, expectedFeeA.MinFeeUSDCents, feeA.MinFeeUSDCents)
			require.Equal(t, expectedFeeA.MaxFeeUSDCents, feeA.MaxFeeUSDCents)
			require.Equal(t, expectedFeeA.IsEnabled, feeA.IsEnabled)
			require.Equal(t, expectedFeeA.DeciBps, feeA.DeciBps)

			// Make sure EVM chain B fee config was set
			feeB, err := feeAdapterB.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqB, evmB.Chain.Selector, evmA.Chain.Selector, tokB.Hex())
			require.NoError(t, err)
			expectedFeeB := fees.GetDefaultChainAgnosticTokenTransferFeeConfig(evmB.Chain.Selector, evmA.Chain.Selector)
			expectedFeeB.DeciBps = evmInitDeciBpsB.Value
			require.Equal(t, expectedFeeB.DestBytesOverhead, feeB.DestBytesOverhead)
			require.Equal(t, expectedFeeB.DestGasOverhead, feeB.DestGasOverhead)
			require.Equal(t, expectedFeeB.MinFeeUSDCents, feeB.MinFeeUSDCents)
			require.Equal(t, expectedFeeB.MaxFeeUSDCents, feeB.MaxFeeUSDCents)
			require.Equal(t, expectedFeeB.IsEnabled, feeB.IsEnabled)
			require.Equal(t, expectedFeeB.DeciBps, feeB.DeciBps)

			// For the first iteration, there are no remote chains configured on token pool A so
			// ApplyChainUpdates should be called directly. On the second iteration the "update"
			// path will be taken instead of the "add" path, since chain B will already be fully
			// configured on chain A. Thus, running this twice in a row tests the idempotency of
			// the changeset.
			for range 2 {
				// Run token expansion
				output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
					TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
						evmA.Chain.Selector: {
							SkipOwnershipTransfer: true, // https://smartcontract-it.atlassian.net/browse/NONEVM-2902
							TokenPoolVersion:      cciputils.Version_1_6_0,
							TokenTransferConfig: &tokensapi.TokenTransferConfig{
								ChainSelector: evmA.Chain.Selector,
								TokenPoolRef: datastore.AddressRef{
									Address: poolAddressA.Hex(), // Testing a different code path
								},
								RegistryRef: datastore.AddressRef{}, // inferred
								RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
									evmB.Chain.Selector: {
										OutboundRateLimiterConfig: &defaultRL,
										TokenTransferFeeConfig:    &evmA.FeeConfig,
										OutboundCCVs:              []datastore.AddressRef{},
										InboundCCVs:               []datastore.AddressRef{},
										RemoteToken: &datastore.AddressRef{
											ChainSelector: evmB.Chain.Selector,
											Qualifier:     evmB.Token.Symbol,
											Type:          datastore.ContractType(evmB.Token.Type),
										},
										RemotePool: &datastore.AddressRef{
											ChainSelector: evmB.Chain.Selector,
											Qualifier:     evmB.TokenPoolQualifier,
											Type:          datastore.ContractType(evmTokenPoolType),
											Version:       cciputils.Version_1_6_1,
										},
									},
								},
							},
						},
						evmB.Chain.Selector: {
							SkipOwnershipTransfer: true, // https://smartcontract-it.atlassian.net/browse/NONEVM-2902
							TokenPoolVersion:      cciputils.Version_1_6_0,
							TokenTransferConfig: &tokensapi.TokenTransferConfig{
								ChainSelector: evmB.Chain.Selector,
								TokenPoolRef: datastore.AddressRef{
									ChainSelector: evmB.Chain.Selector,
									Qualifier:     evmB.TokenPoolQualifier,
									Type:          datastore.ContractType(evmTokenPoolType),
									Version:       cciputils.Version_1_6_1,
								},
								RegistryRef: datastore.AddressRef{}, // inferred
								RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
									evmA.Chain.Selector: {
										OutboundRateLimiterConfig: &defaultRL,
										TokenTransferFeeConfig:    &evmB.FeeConfig,
										OutboundCCVs:              []datastore.AddressRef{},
										InboundCCVs:               []datastore.AddressRef{},
										RemoteToken: &datastore.AddressRef{
											Address: tokA.Hex(), // Testing a different code path
										},
										RemotePool: &datastore.AddressRef{
											Address: poolAddressA.Hex(), // Testing a different code path
										},
									},
								},
							},
						},
					},
					ChainAdapterVersion: cciputils.Version_1_6_0,
					MCMS:                NewDefaultInputForMCMS("Deploy token to test"),
				})
				require.NoError(t, err)
				MergeAddresses(t, env, output.DataStore)
				testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

				// Query the latest on-chain state for chain A
				outboundRateLimitAB, err = poolA.GetCurrentOutboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
				require.NoError(t, err)
				inboundRateLimitAB, err = poolA.GetCurrentInboundRateLimiterState(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
				require.NoError(t, err)
				supportedChainsOnA, err = poolA.GetSupportedChains(&bind.CallOpts{Context: t.Context()})
				require.NoError(t, err)
				remotePoolsAB, err = poolA.GetRemotePools(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
				require.NoError(t, err)
				remoteTokenAB, err = poolA.GetRemoteToken(&bind.CallOpts{Context: t.Context()}, evmB.Chain.Selector)
				require.NoError(t, err)

				// Verify that chain B is now supported on chain A
				require.ElementsMatch(t, []uint64{evmB.Chain.Selector}, supportedChainsOnA)

				// scale rate limits by decimals (i.e. convert from float input to big.Int with 18 decimals)
				obCapacity := tokensapi.ScaleFloatToBigInt(defaultRL.Capacity, 18, 0)
				obRate := tokensapi.ScaleFloatToBigInt(defaultRL.Rate, 18, 0)
				inbCapacity := tokensapi.ScaleFloatToBigInt(defaultRL.Capacity, 18, .10)
				inbRate := tokensapi.ScaleFloatToBigInt(defaultRL.Rate, 18, .10)
				// Verify that the rate limits were set correctly
				require.Equal(t, obCapacity, outboundRateLimitAB.Capacity)
				require.Equal(t, obRate, outboundRateLimitAB.Rate)
				require.True(t, outboundRateLimitAB.IsEnabled)
				require.Equal(t, inbCapacity, inboundRateLimitAB.Capacity)
				require.Equal(t, inbRate, inboundRateLimitAB.Rate)
				require.True(t, inboundRateLimitAB.IsEnabled)

				// Verify that the remote token pool was set correctly
				require.Len(t, remotePoolsAB, 1)
				require.True(t, bytes.Equal(remotePoolsAB[0], common.LeftPadBytes(poolB.Bytes(), 32)))

				// Verify that the remote token was set correctly
				require.True(t, bytes.Equal(remoteTokenAB, common.LeftPadBytes(tokB.Bytes(), 32)))

				// Verify that the fee config on chain A for transfers to chain B matches what we set in the input, merged with any defaults from the adapter
				feeA, err = feeAdapterA.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqA, evmA.Chain.Selector, evmB.Chain.Selector, tokA.Hex())
				require.NoError(t, err)
				feeDefaultsA := tokensapi.GetDefaultChainAgnosticTokenTransferFeeConfig(evmA.Chain.Selector, evmB.Chain.Selector)
				evmA.FeeConfig.DefaultFinalityTransferFeeBps = evmInitDeciBpsA // seed value should still be present
				expectedFeeA := evmA.FeeConfig.MergeWith(feeDefaultsA)
				require.Equal(t, expectedFeeA.DefaultFinalityTransferFeeBps, feeA.DeciBps)
				require.Equal(t, expectedFeeA.DefaultFinalityFeeUSDCents, feeA.MinFeeUSDCents)
				require.Equal(t, expectedFeeA.DestBytesOverhead, feeA.DestBytesOverhead)
				require.Equal(t, expectedFeeA.DestGasOverhead, feeA.DestGasOverhead)
				require.Equal(t, expectedFeeA.IsEnabled, feeA.IsEnabled)
				require.Equal(t, uint32(math.MaxUint32), feeA.MaxFeeUSDCents)

				// Verify that the fee config on chain B for transfers to chain A matches what we set in the input, merged with any defaults from the adapter
				feeB, err = feeAdapterB.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqB, evmB.Chain.Selector, evmA.Chain.Selector, tokB.Hex())
				require.NoError(t, err)
				feeDefaultsB := tokensapi.GetDefaultChainAgnosticTokenTransferFeeConfig(evmB.Chain.Selector, evmA.Chain.Selector)
				evmB.FeeConfig.DefaultFinalityTransferFeeBps = evmInitDeciBpsB // seed value should still be present
				expectedFeeB := evmB.FeeConfig.MergeWith(feeDefaultsB)
				require.Equal(t, expectedFeeB.DefaultFinalityTransferFeeBps, feeB.DeciBps)
				require.Equal(t, expectedFeeB.DefaultFinalityFeeUSDCents, feeB.MinFeeUSDCents)
				require.Equal(t, expectedFeeB.DestBytesOverhead, feeB.DestBytesOverhead)
				require.Equal(t, expectedFeeB.DestGasOverhead, feeB.DestGasOverhead)
				require.Equal(t, expectedFeeB.IsEnabled, feeB.IsEnabled)
				require.Equal(t, uint32(math.MaxUint32), feeB.MaxFeeUSDCents)

				// Now reset
				out, err := fees.SetTokenTransferFee().Apply(*env, fees.SetTokenTransferFeeInput{
					Version: nil, // inferred
					MCMS:    NewDefaultInputForMCMS("Set Token Transfer Fee"),
					Args: []fees.TokenTransferFeeForSrc{
						{
							Selector: evmChainSelA,
							Settings: []fees.TokenTransferFeeForDst{
								{
									Selector: evmChainSelB,
									Settings: []fees.TokenTransferFee{
										{Address: tokA.Hex(), FeeArgs: fees.UnresolvedTokenTransferFeeArgs{IsEnabled: cciputils.NewOptional(false)}},
									},
								},
							},
						},
						{
							Selector: evmChainSelB,
							Settings: []fees.TokenTransferFeeForDst{
								{
									Selector: evmChainSelA,
									Settings: []fees.TokenTransferFee{
										{Address: tokB.Hex(), FeeArgs: fees.UnresolvedTokenTransferFeeArgs{IsEnabled: cciputils.NewOptional(false)}},
									},
								},
							},
						},
					},
				})
				require.NoError(t, err)
				testhelpers.ProcessTimelockProposals(t, *env, out.MCMSTimelockProposals, false)

				// Verify configs were reset
				feeA, err = feeAdapterA.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqA, evmA.Chain.Selector, evmB.Chain.Selector, tokA.Hex())
				require.NoError(t, err)
				require.False(t, feeA.IsEnabled, "fee should be disabled after reset")
				feeB, err = feeAdapterB.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqB, evmB.Chain.Selector, evmA.Chain.Selector, tokB.Hex())
				require.NoError(t, err)
				require.False(t, feeB.IsEnabled, "fee should be disabled after reset")
			}
		})
	})

	t.Run("Solana Token Adapter", func(t *testing.T) {
		t.Run("Validate TokenExpansion ", func(t *testing.T) {
			for _, data := range solTestData {
				preMint := big.NewInt(0)
				if data.Token.PreMint != nil {
					preMint = tokensapi.ScaleTokenAmount(new(big.Int).SetUint64(*data.Token.PreMint), data.Token.Decimals)
				}

				tokenProgramID, err := solanautils.GetTokenProgramID(deployment.ContractType(data.Token.Type))
				require.NoError(t, err)

				tokenRef, err := datastore_utils.FindAndFormatRef(
					env.DataStore,
					datastore.AddressRef{Qualifier: data.Token.Symbol},
					data.Chain.Selector,
					datastore_utils.FullRef,
				)
				require.NoError(t, err)

				tokenAddr, err := solana.PublicKeyFromBase58(tokenRef.Address)
				require.NoError(t, err)

				deployerATA, _, err := tokens.FindAssociatedTokenAddress(tokenProgramID, tokenAddr, data.Deployer.PublicKey())
				require.NoError(t, err)

				_, balance, err := tokens.TokenBalance(t.Context(), data.Chain.Client, deployerATA, solchain.SolDefaultCommitment)
				require.NoError(t, err)
				require.Equal(t, 0, preMint.Cmp(big.NewInt(int64(balance))), fmt.Sprintf("expected pre-mint %q to match actual balance %d", preMint.String(), balance))

				tokenPoolRef, err := datastore_utils.FindAndFormatRef(
					env.DataStore,
					datastore.AddressRef{
						ChainSelector: data.Chain.Selector,
						Qualifier:     data.TokenPoolQualifier,
						Type:          datastore.ContractType(data.TokenPoolType),
						Version:       cciputils.Version_1_6_0,
					},
					data.Chain.Selector,
					datastore_utils.FullRef,
				)
				require.NoError(t, err)

				tokenPoolProgramID := solana.MustPublicKeyFromBase58(tokenPoolRef.Address)
				tokenPoolStatePDA, err := tokens.TokenPoolConfigAddress(tokenAddr, tokenPoolProgramID)
				require.NoError(t, err)

				// NOTE: BnM & LnR pools have the same pool state format so
				// we can use either type for decoding the pool state here.
				var poolState burnmint_token_pool.State
				require.NoError(t, data.Chain.GetAccountDataBorshInto(t.Context(), tokenPoolStatePDA, &poolState))

				// Verify that the rate limit admin was set correctly on-chain
				if data.RateLimitAdmin != "" {
					expectedRLA, err := solana.PublicKeyFromBase58(data.RateLimitAdmin)
					require.NoError(t, err)
					require.Equal(t, expectedRLA, poolState.Config.RateLimitAdmin, "token pool rate limit admin should match DeployTokenPoolInput.RateLimitAdmin")
				}

				// Verify that DeriveTokenAddress can derive the token address if it is given the pool PDA instead of the pool program ID
				svmTokenAdapter, adapterOk := tokensapi.GetTokenAdapterRegistry().GetTokenAdapter(chainsel.FamilySolana, cciputils.Version_1_6_0)
				require.True(t, adapterOk, "v1.6.0 Solana token adapter should be registered")
				derived, err := svmTokenAdapter.DeriveTokenAddress(
					*env,
					data.Chain.Selector,
					datastore.AddressRef{Address: tokenPoolStatePDA.String()},
				)
				require.NoError(t, err)
				require.Equal(t, tokenAddr.String(), derived, fmt.Sprintf("expected derived token address %q to match actual token address %q", derived, tokenAddr.String()))
			}
		})

		t.Run("Validate ManualRegistration", func(t *testing.T) {
			solbnm, _ := solTestData[0], solTestData[1]
			// Create Token Mint for testing manual registration
			chain := env.BlockChains.SolanaChains()[solbnm.Chain.Selector]
			externalAdmin := solana.MustPublicKeyFromBase58(solbnm.Token.ExternalAdmin)
			tokenPrivKey := solana.MustPrivateKeyFromBase58("42uJJqZk4gFz6Q6ghMiaYrFdDapXhbufQdTCGJDMeyv2wN6wNBbXkBBPibF7xQQZemzRaDH66ouJmjfvWhPJKtQC")
			tokenSymbol := "MANUAL_TEST_TOKEN"
			deployTokenInput := tokensapi.DeployTokenInput{
				Decimals:          solbnm.Token.Decimals,
				Symbol:            tokenSymbol,
				Name:              solbnm.Token.Name,
				Type:              solanautils.SPLTokens,
				Supply:            nil, // unlimited supply
				TokenPrivKey:      tokenPrivKey.String(),
				ChainSelector:     solbnm.Chain.Selector,
				ExistingDataStore: env.DataStore,
			}

			// Run token expansion
			output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
				TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
					solbnm.Chain.Selector: {
						TokenPoolVersion: cciputils.Version_1_6_0,
						DeployTokenInput: &deployTokenInput,
					},
				},
				ChainAdapterVersion: cciputils.Version_1_6_0,
				MCMS:                NewDefaultInputForMCMS("Deploy token to test"),
			})
			require.NoError(t, err)
			MergeAddresses(t, env, output.DataStore)
			testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

			// Verify that the token exists in datastore
			tokenAddr, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solbnm.Chain.Selector,
				Qualifier:     tokenSymbol,
			}, solbnm.Chain.Selector, datastore_utils.FullRef)
			require.NoError(t, err)
			require.Equal(t, tokenPrivKey.PublicKey(), solana.MustPublicKeyFromBase58(tokenAddr.Address))
			_, err = solanautils.GetTokenProgramID(deployment.ContractType(tokenAddr.Type))
			require.NoError(t, err)
			tokenPool, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solbnm.Chain.Selector,
				Type:          datastore.ContractType(cciputils.BurnMintTokenPool),
				Version:       cciputils.Version_1_6_0,
			}, solbnm.Chain.Selector, datastore_utils.FullRef)
			require.NoError(t, err)
			tokenPoolProgramId := solana.MustPublicKeyFromBase58(tokenPool.Address)

			// Verify that no **pending** admin exists for the token at the moment. Also,
			// The PDA for TokenAdminRegistry is not initialized
			tokenMint := solana.MustPublicKeyFromBase58(tokenAddr.Address)
			routerAdd, err := solAdapter.GetRouterAddress(env.DataStore, solbnm.Chain.Selector)
			require.NoError(t, err)
			routerProgramId := solana.PublicKeyFromBytes(routerAdd)
			tokenAdminRegistryPDA, _, _ := state.FindTokenAdminRegistryPDA(tokenMint, routerProgramId)

			var tokenAdminRegistryAccount ccip_common.TokenAdminRegistry
			tokenAdminRegistryErr := chain.GetAccountDataBorshInto(t.Context(), tokenAdminRegistryPDA, &tokenAdminRegistryAccount)
			require.Error(t, tokenAdminRegistryErr)

			// Verify that the PDA token pool has not been initialized
			tokenPoolStatePDA, _ := tokens.TokenPoolConfigAddress(tokenMint, tokenPoolProgramId)
			var tokenPoolStateAccount burnmint_token_pool.State
			tokenPoolStateErr := chain.GetAccountDataBorshInto(t.Context(), tokenPoolStatePDA, &tokenPoolStateAccount)
			require.Error(t, tokenPoolStateErr)

			// Run the changeset
			output, err = tokensapi.
				ManualRegistration().
				Apply(*env, tokensapi.ManualRegistrationInput{
					ChainAdapterVersion: cciputils.Version_1_6_0,
					MCMS:                NewDefaultInputForMCMS("Manual Registration Solana"),
					Registrations: []tokensapi.RegisterTokenConfig{
						{
							ChainSelector: solbnm.Chain.Selector,
							ProposedOwner: solbnm.Token.ExternalAdmin,
							TokenPoolRef: datastore.AddressRef{
								Qualifier: solbnm.TokenPoolQualifier,
								Type:      datastore.ContractType(solbnm.TokenPoolType),
							},
							TokenRef: datastore.AddressRef{
								Qualifier: tokenSymbol,
							},
						},
					},
				})
			require.NoError(t, err)
			MergeAddresses(t, env, output.DataStore)
			testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

			// Verify that a new admin was proposed for the specified token
			var tokenAdminRegistryAccountAfter ccip_common.TokenAdminRegistry
			tarErr := chain.GetAccountDataBorshInto(t.Context(), tokenAdminRegistryPDA, &tokenAdminRegistryAccountAfter)
			require.NoError(t, tarErr)
			require.Equal(t, solana.PublicKey{}, tokenAdminRegistryAccountAfter.Administrator)
			require.Equal(t, externalAdmin, tokenAdminRegistryAccountAfter.PendingAdministrator)

			var tokenPoolStateAccountAfter burnmint_token_pool.State
			stateErr := chain.GetAccountDataBorshInto(t.Context(), tokenPoolStatePDA, &tokenPoolStateAccountAfter)
			require.NoError(t, stateErr)
			require.Equal(t, chain.DeployerKey.PublicKey(), tokenPoolStateAccountAfter.Config.Owner)
			require.Equal(t, externalAdmin, tokenPoolStateAccountAfter.Config.ProposedOwner)
			require.Equal(t, tokenMint, tokenPoolStateAccountAfter.Config.Mint)
			require.Equal(t, chain.DeployerKey.PublicKey(), tokenPoolStateAccountAfter.Config.RateLimitAdmin)

			// Run the changeset with a new admin, overriding the previous pending admin
			newExternalAdmin, _ := solana.NewRandomPrivateKey()
			output, err = tokensapi.
				ManualRegistration().
				Apply(*env, tokensapi.ManualRegistrationInput{
					ChainAdapterVersion: cciputils.Version_1_6_0,
					MCMS:                NewDefaultInputForMCMS("Manual Registration Solana"),
					Registrations: []tokensapi.RegisterTokenConfig{
						{
							ChainSelector: solbnm.Chain.Selector,
							ProposedOwner: newExternalAdmin.PublicKey().String(),
							TokenPoolRef: datastore.AddressRef{
								ChainSelector: solbnm.Chain.Selector,
								Address:       tokenPool.Address,
							},
							TokenRef: datastore.AddressRef{
								ChainSelector: solbnm.Chain.Selector,
								Address:       tokenAddr.Address,
							},
						},
					},
				})
			require.NoError(t, err)
			MergeAddresses(t, env, output.DataStore)
			testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

			// Verify that a new admin was proposed for the specified token
			tarErr = chain.GetAccountDataBorshInto(t.Context(), tokenAdminRegistryPDA, &tokenAdminRegistryAccountAfter)
			require.NoError(t, tarErr)
			require.Equal(t, solana.PublicKey{}, tokenAdminRegistryAccountAfter.Administrator)
			require.Equal(t, newExternalAdmin.PublicKey(), tokenAdminRegistryAccountAfter.PendingAdministrator)

			stateErr = chain.GetAccountDataBorshInto(t.Context(), tokenPoolStatePDA, &tokenPoolStateAccountAfter)
			require.NoError(t, stateErr)
			require.Equal(t, chain.DeployerKey.PublicKey(), tokenPoolStateAccountAfter.Config.Owner)
			require.Equal(t, newExternalAdmin.PublicKey(), tokenPoolStateAccountAfter.Config.ProposedOwner)
			require.Equal(t, tokenMint, tokenPoolStateAccountAfter.Config.Mint)
			require.Equal(t, chain.DeployerKey.PublicKey(), tokenPoolStateAccountAfter.Config.RateLimitAdmin)
		})

		t.Run("Validate ConfigureTokenForTransfers", func(t *testing.T) {
			// Reset the operation cache
			env.OperationsBundle = operations.NewBundle(t.Context, env.OperationsBundle.Logger, operations.NewMemoryReporter())

			evmA, evmB := evmTestData[0], evmTestData[1]
			solbnm, _ := solTestData[0], solTestData[1]
			defaultRL := tokensapi.RateLimiterConfigFloatInput{
				Capacity:  1000,
				Rate:      100,
				IsEnabled: true,
			}
			chain := env.BlockChains.SolanaChains()[solbnm.Chain.Selector]

			// Verify that the token exists in datastore
			tokenAddr, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solbnm.Chain.Selector,
				Qualifier:     solbnm.Token.Symbol,
			}, solbnm.Chain.Selector, datastore_utils.FullRef)
			require.NoError(t, err)
			_, err = solanautils.GetTokenProgramID(deployment.ContractType(tokenAddr.Type))
			require.NoError(t, err)
			tokenPool, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solbnm.Chain.Selector,
				Type:          datastore.ContractType(cciputils.BurnMintTokenPool),
				Version:       cciputils.Version_1_6_0,
			}, solbnm.Chain.Selector, datastore_utils.FullRef)
			require.NoError(t, err)
			tokenPoolProgramId := solana.MustPublicKeyFromBase58(tokenPool.Address)

			// Verify that no **pending** admin exists for the token at the moment. Also,
			// The PDA for TokenAdminRegistry is not initialized
			tokenMint := solana.MustPublicKeyFromBase58(tokenAddr.Address)
			routerAdd, err := solAdapter.GetRouterAddress(env.DataStore, solbnm.Chain.Selector)
			require.NoError(t, err)
			routerProgramId := solana.PublicKeyFromBytes(routerAdd)
			tokenAdminRegistryPDA, _, _ := state.FindTokenAdminRegistryPDA(tokenMint, routerProgramId)

			var tokenAdminRegistryAccount ccip_common.TokenAdminRegistry
			tokenAdminRegistryErr := chain.GetAccountDataBorshInto(t.Context(), tokenAdminRegistryPDA, &tokenAdminRegistryAccount)
			require.Error(t, tokenAdminRegistryErr)

			// Verify that the PDA token pool has been initialized
			tokenPoolStatePDA, _ := tokens.TokenPoolConfigAddress(tokenMint, tokenPoolProgramId)
			var tokenPoolStateAccount burnmint_token_pool.State
			tokenPoolStateErr := chain.GetAccountDataBorshInto(t.Context(), tokenPoolStatePDA, &tokenPoolStateAccount)
			require.NoError(t, tokenPoolStateErr)

			// Run token expansion
			output, err = tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
				TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
					solbnm.Chain.Selector: {
						TokenPoolVersion: cciputils.Version_1_6_0,
						TokenTransferConfig: &tokensapi.TokenTransferConfig{
							ChainSelector: solbnm.Chain.Selector,
							TokenPoolRef: datastore.AddressRef{
								ChainSelector: solbnm.Chain.Selector,
								Address:       tokenPool.Address,
								Version:       cciputils.Version_1_6_0,
							},
							TokenRef: datastore.AddressRef{
								ChainSelector: solbnm.Chain.Selector,
								Address:       tokenAddr.Address,
							},
							RegistryRef: datastore.AddressRef{}, // inferred
							RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
								evmA.Chain.Selector: {
									TokenTransferFeeConfig:    &solbnm.FeeConfig,
									OutboundRateLimiterConfig: &defaultRL,
									OutboundCCVs:              []datastore.AddressRef{},
									InboundCCVs:               []datastore.AddressRef{},
									RemoteToken: &datastore.AddressRef{
										ChainSelector: evmA.Chain.Selector,
										Qualifier:     evmA.Token.Symbol,
										Type:          datastore.ContractType(evmA.Token.Type),
									},
									RemotePool: &datastore.AddressRef{
										ChainSelector: evmA.Chain.Selector,
										Qualifier:     evmA.TokenPoolQualifier,
										Type:          datastore.ContractType(evmTokenPoolType),
										Version:       cciputils.Version_1_6_1,
									},
								},
								evmB.Chain.Selector: {
									TokenTransferFeeConfig:    &solbnm.FeeConfig,
									OutboundRateLimiterConfig: &defaultRL,
									OutboundCCVs:              []datastore.AddressRef{},
									InboundCCVs:               []datastore.AddressRef{},
									RemoteToken: &datastore.AddressRef{
										ChainSelector: evmB.Chain.Selector,
										Qualifier:     evmB.Token.Symbol,
										Type:          datastore.ContractType(evmB.Token.Type),
									},
									RemotePool: &datastore.AddressRef{
										ChainSelector: evmB.Chain.Selector,
										Qualifier:     evmB.TokenPoolQualifier,
										Type:          datastore.ContractType(evmTokenPoolType),
										Version:       cciputils.Version_1_6_1,
									},
								},
							},
						},
					},
					evmA.Chain.Selector: {
						SkipOwnershipTransfer: true, // https://smartcontract-it.atlassian.net/browse/NONEVM-2902
						TokenPoolVersion:      cciputils.Version_1_6_0,
						TokenTransferConfig: &tokensapi.TokenTransferConfig{
							ChainSelector: evmA.Chain.Selector,
							TokenPoolRef: datastore.AddressRef{
								ChainSelector: evmA.Chain.Selector,
								Qualifier:     evmA.TokenPoolQualifier,
								Type:          datastore.ContractType(evmTokenPoolType),
								Version:       cciputils.Version_1_6_1,
							},
							RegistryRef: datastore.AddressRef{}, // inferred
							RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
								solbnm.Chain.Selector: {
									TokenTransferFeeConfig:    &evmA.FeeConfig,
									OutboundRateLimiterConfig: &defaultRL,
									OutboundCCVs:              []datastore.AddressRef{},
									InboundCCVs:               []datastore.AddressRef{},
									RemoteToken: &datastore.AddressRef{
										ChainSelector: solbnm.Chain.Selector,
										Qualifier:     solbnm.Token.Symbol,
										Type:          datastore.ContractType(solbnm.Token.Type),
									},
									RemotePool: &datastore.AddressRef{
										ChainSelector: solbnm.Chain.Selector,
										Qualifier:     solbnm.TokenPoolQualifier,
										Type:          datastore.ContractType(solbnm.TokenPoolType),
										Version:       cciputils.Version_1_6_0,
									},
								},
								evmB.Chain.Selector: {
									TokenTransferFeeConfig:    &evmA.FeeConfig,
									OutboundRateLimiterConfig: &defaultRL,
									OutboundCCVs:              []datastore.AddressRef{},
									InboundCCVs:               []datastore.AddressRef{},
									RemotePool: &datastore.AddressRef{
										Qualifier: evmB.TokenPoolQualifier,
									},
								},
							},
						},
					},
					evmB.Chain.Selector: {
						SkipOwnershipTransfer: true, // https://smartcontract-it.atlassian.net/browse/NONEVM-2902
						TokenPoolVersion:      cciputils.Version_1_6_0,
						TokenTransferConfig: &tokensapi.TokenTransferConfig{
							ChainSelector: evmB.Chain.Selector,
							TokenPoolRef: datastore.AddressRef{
								ChainSelector: evmB.Chain.Selector,
								Qualifier:     evmB.TokenPoolQualifier,
								Type:          datastore.ContractType(evmTokenPoolType),
								Version:       cciputils.Version_1_6_1,
							},
							RegistryRef: datastore.AddressRef{}, // inferred
							RemoteChains: map[uint64]tokensapi.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
								solbnm.Chain.Selector: {
									TokenTransferFeeConfig:    &evmB.FeeConfig,
									OutboundRateLimiterConfig: &defaultRL,
									OutboundCCVs:              []datastore.AddressRef{},
									InboundCCVs:               []datastore.AddressRef{},
									RemoteToken: &datastore.AddressRef{
										ChainSelector: solbnm.Chain.Selector,
										Qualifier:     solbnm.Token.Symbol,
										Type:          datastore.ContractType(solbnm.Token.Type),
									},
									RemotePool: &datastore.AddressRef{
										ChainSelector: solbnm.Chain.Selector,
										Qualifier:     solbnm.TokenPoolQualifier,
										Type:          datastore.ContractType(solbnm.TokenPoolType),
										Version:       cciputils.Version_1_6_0,
									},
								},
								evmA.Chain.Selector: {
									OutboundRateLimiterConfig: &defaultRL,
									TokenTransferFeeConfig:    &evmB.FeeConfig,
									OutboundCCVs:              []datastore.AddressRef{},
									InboundCCVs:               []datastore.AddressRef{},
									RemotePool: &datastore.AddressRef{
										Qualifier: evmA.TokenPoolQualifier,
									},
								},
							},
						},
					},
				},
				ChainAdapterVersion: cciputils.Version_1_6_0,
				MCMS:                NewDefaultInputForMCMS("Deploy token to test"),
			})
			require.NoError(t, err)
			MergeAddresses(t, env, output.DataStore)
			testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

			timelockSigner, err := solanautils.GetTimelockSignerPDA(
				env.DataStore.Addresses().Filter(),
				chain.Selector,
				cciputils.CLLQualifier,
			)
			require.NoError(t, err)
			// After token expansion, the token's mint authority should be the pool-signer PDA
			poolProgramID := solana.MustPublicKeyFromBase58(tokenPool.Address)
			poolSigner, err := tokens.TokenPoolSignerAddress(tokenMint, poolProgramID)
			require.NoError(t, err)
			require.Equal(t, poolSigner, solanautils.GetTokenMintAuthority(chain, tokenMint),
				"precondition: after manual registration the mint authority is the pool signer PDA")

			// Verify that a new admin was proposed for the specified token
			var tokenAdminRegistryAccountAfter ccip_common.TokenAdminRegistry
			tarErr := chain.GetAccountDataBorshInto(t.Context(), tokenAdminRegistryPDA, &tokenAdminRegistryAccountAfter)
			require.NoError(t, tarErr)
			require.Equal(t, timelockSigner, tokenAdminRegistryAccountAfter.Administrator)

			// token pool should be configured with the timelock as the owner, and the proposed owner should be cleared since the token expansion changeset should transfer ownership of the pool to the timelock
			var tokenPoolStateAccountAfter burnmint_token_pool.State
			stateErr := chain.GetAccountDataBorshInto(t.Context(), tokenPoolStatePDA, &tokenPoolStateAccountAfter)
			require.NoError(t, stateErr)
			require.Equal(t, timelockSigner, tokenPoolStateAccountAfter.Config.Owner)
			require.Equal(t, tokenMint, tokenPoolStateAccountAfter.Config.Mint)
			expectedRLA := timelockSigner
			if solbnm.RateLimitAdmin != "" {
				pk, pkErr := solana.PublicKeyFromBase58(solbnm.RateLimitAdmin)
				require.NoError(t, pkErr)
				expectedRLA = pk
			}
			require.Equal(t, expectedRLA, tokenPoolStateAccountAfter.Config.RateLimitAdmin)

			// Define token transfer fee configs to check, along with their corresponding token info and chain selectors
			cfgs := []struct {
				fee tokensapi.PartialTokenTransferFeeConfig
				tok *tokensapi.DeployTokenInput
				sel uint64
			}{
				{sel: solbnm.Chain.Selector, fee: solbnm.FeeConfig, tok: solbnm.Token},
				{sel: evmA.Chain.Selector, fee: evmA.FeeConfig, tok: evmA.Token},
				{sel: evmB.Chain.Selector, fee: evmB.FeeConfig, tok: evmB.Token},
			}

			// Check all fee configs
			for _, src := range cfgs {
				for _, dst := range cfgs {
					if src.sel == dst.sel {
						continue
					}

					// Get the fee token on the source chain
					filters := datastore_utils.AddressRefToFilters(datastore.AddressRef{ChainSelector: src.sel, Qualifier: src.tok.Symbol})
					results := env.DataStore.Addresses().Filter(filters...)
					require.Len(t, results, 1, fmt.Sprintf("token address for symbol %q on chain selector %d should be found in datastore", src.tok.Symbol, src.sel))
					token := results[0].Address

					feeAdapter, fqSrc, err := fees.ResolveFeeAdapter(env.OperationsBundle, env.BlockChains, env.DataStore, src.sel, dst.sel)
					require.NoError(t, err)

					// Verify token transfer fee config is correct
					expectedFee := src.fee.MergeWith(tokensapi.GetDefaultChainAgnosticTokenTransferFeeConfig(src.sel, dst.sel))
					actualFee, err := feeAdapter.GetOnchainTokenTransferFeeConfig(env.OperationsBundle, env.BlockChains, fqSrc, src.sel, dst.sel, token)
					require.NoError(t, err)
					require.Equal(t, expectedFee.DefaultFinalityTransferFeeBps, actualFee.DeciBps)
					require.Equal(t, expectedFee.DefaultFinalityFeeUSDCents, actualFee.MinFeeUSDCents)
					require.Equal(t, expectedFee.DestBytesOverhead, actualFee.DestBytesOverhead)
					require.Equal(t, expectedFee.DestGasOverhead, actualFee.DestGasOverhead)
					require.Equal(t, expectedFee.IsEnabled, actualFee.IsEnabled)
					require.Equal(t, uint32(math.MaxUint32), actualFee.MaxFeeUSDCents)
				}
			}
		})

		t.Run("Validate ManualRegistrationMultisigExtendsLookupTable", func(t *testing.T) {
			env.OperationsBundle = operations.NewBundle(t.Context, env.OperationsBundle.Logger, operations.NewMemoryReporter())

			solbnm := solTestData[0]
			externalAdmin := solana.MustPublicKeyFromBase58(solbnm.Token.ExternalAdmin)
			chain := env.BlockChains.SolanaChains()[solbnm.Chain.Selector]

			tokenAddr, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solbnm.Chain.Selector,
				Qualifier:     solbnm.Token.Symbol,
			}, solbnm.Chain.Selector, datastore_utils.FullRef)
			require.NoError(t, err)

			tokenPool, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solbnm.Chain.Selector,
				Type:          datastore.ContractType(cciputils.BurnMintTokenPool),
				Version:       cciputils.Version_1_6_0,
			}, solbnm.Chain.Selector, datastore_utils.FullRef)
			require.NoError(t, err)

			routerAdd, err := solAdapter.GetRouterAddress(env.DataStore, solbnm.Chain.Selector)
			require.NoError(t, err)
			routerProgramId := solana.PublicKeyFromBytes(routerAdd)

			tokenMint := solana.MustPublicKeyFromBase58(tokenAddr.Address)
			tokenAdminRegistryPDA, _, _ := state.FindTokenAdminRegistryPDA(tokenMint, routerProgramId)
			var tar ccip_common.TokenAdminRegistry
			require.NoError(t, chain.GetAccountDataBorshInto(t.Context(), tokenAdminRegistryPDA, &tar))
			require.False(t, tar.LookupTable.IsZero(), "precondition: token pool lookup table must exist from ConfigureTokenForTransfers")

			lutBefore, err := solcommon.GetAddressLookupTable(t.Context(), chain.Client, tar.LookupTable)
			require.NoError(t, err)
			lutLenBefore := len(lutBefore)

			output, err := tokensapi.ManualRegistration().Apply(*env, tokensapi.ManualRegistrationInput{
				ChainAdapterVersion: cciputils.Version_1_6_0,
				MCMS:                NewDefaultInputForMCMS("Manual registration multisig LUT extension"),
				Registrations: []tokensapi.RegisterTokenConfig{
					{
						ChainSelector: solbnm.Chain.Selector,
						ProposedOwner: solbnm.Token.ExternalAdmin,
						TokenPoolRef: datastore.AddressRef{
							Address: tokenPool.Address,
							Type:    datastore.ContractType(solbnm.TokenPoolType),
						},
						TokenRef: datastore.AddressRef{
							Address: tokenAddr.Address,
						},
						SVMExtraArgs: &tokensapi.SVMExtraArgs{
							SkipTokenPoolInit:     true,
							TransferMintAuthority: true,
							CustomerMintAuthorities: []solana.PublicKey{
								externalAdmin,
							},
						},
					},
				},
			})
			require.NoError(t, err)
			MergeAddresses(t, env, output.DataStore)
			testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

			// SPL token multisig should have been created
			multisigRef, err := datastore_utils.FindAndFormatRef(env.DataStore, datastore.AddressRef{
				ChainSelector: solbnm.Chain.Selector,
				Version:       cciputils.Version_1_6_0,
				Qualifier:     solbnm.Token.Symbol,
				Type:          "TokenMultisig",
			}, solbnm.Chain.Selector, datastore_utils.FullRef)
			require.NoError(t, err)

			// ALT should have been extended
			lutAfter, err := solcommon.GetAddressLookupTable(t.Context(), chain.Client, tar.LookupTable)
			require.NoError(t, err)
			multisigPubkey := solana.MustPublicKeyFromBase58(multisigRef.Address)
			require.Contains(t, lutAfter, multisigPubkey, "multisig must be present in token pool lookup table entries")
			require.GreaterOrEqual(t, len(lutAfter), lutLenBefore+1, "token pool lookup table should include the new multisig entry")

			// Token mint authority is now the token multisig
			require.Equal(t, multisigPubkey, solanautils.GetTokenMintAuthority(chain, tokenMint),
				"after the changeset the token multisig is the mint authority")

			// Re-running the standalone remediation changeset with the multisig as the
			// (already current) target must be an idempotent no-op: no transfer instruction
			// is built, so no MCMS proposal is produced.
			noopOut, err := solchangesets.TransferMintAuthoritiesChangeset().Apply(*env,
				solchangesets.TransferMintAuthoritiesChangesetInput{
					ChainSelector: solbnm.Chain.Selector,
					MCMS:          NewDefaultInputForMCMS("re-run mint authority transfer (idempotent no-op)"),
					Updates: []solchangesets.TokenMintAuthorityUpdate{{
						TokenPoolRef:     datastore.AddressRef{Address: tokenPool.Address, Type: datastore.ContractType(solbnm.TokenPoolType)},
						TokenMint:        tokenMint,
						NewMintAuthority: multisigPubkey,
					}},
				})
			require.NoError(t, err)
			require.Empty(t, noopOut.MCMSTimelockProposals,
				"re-running with the current authority as target should not schedule an MCMS proposal")
			require.Equal(t, multisigPubkey, solanautils.GetTokenMintAuthority(chain, tokenMint),
				"mint authority must be unchanged after the idempotent re-run")

			// Transfers are only valid from the pool signer PDA, so once the authority has
			// moved off the pool signer a follow-up transfer to a different authority must
			// fail fast instead of scheduling an instruction that reverts at execution.
			rejectOut, err := solchangesets.TransferMintAuthoritiesChangeset().Apply(*env,
				solchangesets.TransferMintAuthoritiesChangesetInput{
					ChainSelector: solbnm.Chain.Selector,
					MCMS:          NewDefaultInputForMCMS("re-run mint authority transfer (rejected)"),
					Updates: []solchangesets.TokenMintAuthorityUpdate{{
						TokenPoolRef:     datastore.AddressRef{Address: tokenPool.Address, Type: datastore.ContractType(solbnm.TokenPoolType)},
						TokenMint:        tokenMint,
						NewMintAuthority: solana.NewWallet().PublicKey(),
					}},
				})
			require.Error(t, err, "transfer away from a non-pool-signer authority must be rejected")
			require.Contains(t, err.Error(), "neither the pool signer")
			require.Empty(t, rejectOut.MCMSTimelockProposals)
		})
	})
}

func TestTryNormalizeAddressRef(t *testing.T) {
	// The Solana subtests need a registered Solana address normalizer; this test does not call
	// PreloadSolanaEnvironment, so register the legacy resolvers directly.
	registerLegacySolanaResolvers()

	evmChainSel := chainsel.TEST_90000001.Selector
	solChainSel := chainsel.SOLANA_DEVNET.Selector

	t.Run("empty_address_returns_clone", func(t *testing.T) {
		ref := datastore.AddressRef{ChainSelector: evmChainSel}
		got, err := deployapi.TryNormalizeAddressRef(evmChainSel, ref)
		require.NoError(t, err)
		require.Empty(t, got.Address)
	})

	t.Run("invalid_selector_returns_error", func(t *testing.T) {
		ref := datastore.AddressRef{
			Address:       "0xe939c02e92e9e66d1f0d8e4f099e7d3d269a8a11",
			ChainSelector: 0,
		}
		_, err := deployapi.TryNormalizeAddressRef(0, ref)
		require.Error(t, err)
	})

	t.Run("lowercase_hex_to_EIP55_via_family_normalizer", func(t *testing.T) {
		lower := "0xe939c02e92e9e66d1f0d8e4f099e7d3d269a8a11"
		ref := datastore.AddressRef{
			Address:       lower,
			ChainSelector: evmChainSel,
		}
		got, err := deployapi.TryNormalizeAddressRef(evmChainSel, ref)
		require.NoError(t, err)
		want := common.HexToAddress(lower).Hex()
		require.Equal(t, want, got.Address)
		require.NotEqual(t, lower, got.Address, "EIP-55 should not match all-lowercase input")
	})

	t.Run("solana_invalid_base58_address_returns_error", func(t *testing.T) {
		ref := datastore.AddressRef{
			Address:       "not-valid-base58!!!",
			ChainSelector: solChainSel,
		}
		_, err := deployapi.TryNormalizeAddressRef(solChainSel, ref)
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to normalize address")
	})

	t.Run("solana_system_program_pubkey_via_family_normalizer", func(t *testing.T) {
		canon := solana.SystemProgramID.String()
		ref := datastore.AddressRef{
			Address:       canon,
			ChainSelector: solChainSel,
		}
		got, err := deployapi.TryNormalizeAddressRef(solChainSel, ref)
		require.NoError(t, err)
		require.Equal(t, canon, got.Address)
	})
}
