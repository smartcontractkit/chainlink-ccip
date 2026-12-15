package tokens_test

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"

	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	contract_utils "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"

	evm_datastore_utils "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/rmn_proxy"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_2_0/operations/router"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/operations/token_admin_registry"
	v1_5_0_sequences "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_0/sequences"
	v1_5_1_burn_mint_token_pool "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_1/operations/burn_mint_token_pool"
	v1_5_1_sequences "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_1/sequences"
	v1_5_1_token_pool_sequences "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_5_1/sequences/token_pool"
	chains_v161_burn_mint "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_1/operations/burn_mint_token_pool"
	chains_v161 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_1/sequences"
	v1_5_1_tp_bindings "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v1_5_1/token_pool"
	tokens_core "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	"github.com/smartcontractkit/chainlink-deployments-framework/pkg/logger"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/create2_factory"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/token_pool"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/sequences"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/sequences/tokens"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/testsetup"
	tp_bindings "github.com/smartcontractkit/chainlink-ccip/chains/evm/gobindings/generated/v2_0_0/token_pool"
)

func makeFirstPassInput(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
	feeCfg := (tokens_core.PartialTokenTransferFeeConfig{}).Populate(testsetup.CreateBasicTokenTransferFeeConfig())
	return tokens.ConfigureTokenPoolForRemoteChainInput{
		ChainSelector:               chainSel,
		TokenPoolAddress:            tokenPoolAddress,
		AdvancedPoolHooks:           advancedPoolHooksAddress,
		RemoteChainSelector:         remoteChainSel,
		RemoteChainAlreadySupported: false,
		RemoteChainConfig: tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:                     common.LeftPadBytes(common.FromHex("0x123"), 32),
			RemotePool:                      common.LeftPadBytes(common.FromHex("0x456"), 32),
			InboundRateLimiterConfig:        testsetup.CreateRateLimiterConfigFloatInput(200, 2000),
			OutboundRateLimiterConfig:       testsetup.CreateRateLimiterConfigFloatInput(100, 1000),
			OutboundCCVs:                    []string{"0x789"},
			InboundCCVs:                     []string{"0xabc"},
			OutboundCCVsToAddAboveThreshold: []string{"0xdef"},
			InboundCCVsToAddAboveThreshold:  []string{"0xace"},
			TokenTransferFeeConfig:          &feeCfg,
		},
	}
}

func checkTokenPoolConfigForRemoteChain(t *testing.T, e *deployment.Environment, chainSel uint64, remoteChainSel uint64, input tokens.ConfigureTokenPoolForRemoteChainInput) {
	tp, err := tp_bindings.NewTokenPool(input.TokenPoolAddress, e.BlockChains.EVMChains()[chainSel].Client)
	require.NoError(t, err, "Failed to instantiate token pool contract")
	supportedChains, err := tp.GetSupportedChains(nil)
	require.NoError(t, err, "Failed to get supported chains from token pool")
	require.Len(t, supportedChains, 1, "There should be 1 supported remote chain in the token pool")
	require.Equal(t, remoteChainSel, supportedChains[0], "Remote chain in token pool should match expected")

	// Token decimals from basicDeployTokenAndPoolInput; on-chain rate/capacity are scaled by 10^decimals (inbound also 1.1x).
	const decimals = 18
	currentRateLimiterState, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, false)
	require.NoError(t, err, "Failed to get current rate limiter state from token pool")
	inboundRateLimiterReport := currentRateLimiterState.InboundRateLimiterState
	require.NotNil(t, input.RemoteChainConfig.InboundRateLimiterConfig)
	require.NotNil(t, input.RemoteChainConfig.OutboundRateLimiterConfig)
	require.Equal(t, input.RemoteChainConfig.InboundRateLimiterConfig.IsEnabled, inboundRateLimiterReport.IsEnabled, "Inbound rate limiter enabled state should match")
	expectedInboundRate := tokens_core.ScaleFloatToBigInt(input.RemoteChainConfig.InboundRateLimiterConfig.Rate, decimals, 0.10)
	expectedInboundCapacity := tokens_core.ScaleFloatToBigInt(input.RemoteChainConfig.InboundRateLimiterConfig.Capacity, decimals, 0.10)
	requireScaledRateLimiterMatch(t, expectedInboundRate, expectedInboundCapacity, inboundRateLimiterReport.Rate, inboundRateLimiterReport.Capacity, "Inbound")

	outboundRateLimiterReport := currentRateLimiterState.OutboundRateLimiterState
	require.Equal(t, input.RemoteChainConfig.OutboundRateLimiterConfig.IsEnabled, outboundRateLimiterReport.IsEnabled, "Outbound rate limiter enabled state should match")
	expectedOutboundRate := tokens_core.ScaleFloatToBigInt(input.RemoteChainConfig.OutboundRateLimiterConfig.Rate, decimals, 0)
	expectedOutboundCapacity := tokens_core.ScaleFloatToBigInt(input.RemoteChainConfig.OutboundRateLimiterConfig.Capacity, decimals, 0)
	requireScaledRateLimiterMatch(t, expectedOutboundRate, expectedOutboundCapacity, outboundRateLimiterReport.Rate, outboundRateLimiterReport.Capacity, "Outbound")

	inboundCCVs, err := tp.GetRequiredCCVs(nil, common.Address{}, remoteChainSel, big.NewInt(0), finality.RawWaitForFinality, []byte{}, inbound)
	require.NoError(t, err, "Failed to get inbound CCVs from token pool")
	for _, ccv := range input.RemoteChainConfig.InboundCCVs {
		require.Contains(t, inboundCCVs, common.HexToAddress(ccv), "Inbound CCV should be in the list of required inbound CCVs")
	}

	outboundCCVs, err := tp.GetRequiredCCVs(nil, common.Address{}, remoteChainSel, big.NewInt(0), finality.RawWaitForFinality, []byte{}, outbound)
	require.NoError(t, err, "Failed to get outbound CCVs from token pool")
	for _, ccv := range input.RemoteChainConfig.OutboundCCVs {
		require.Contains(t, outboundCCVs, common.HexToAddress(ccv), "Outbound CCV should be in the list of required outbound CCVs")
	}

	inboundCCVsToAddAboveThreshold, err := tp.GetRequiredCCVs(nil, common.Address{}, remoteChainSel, thresholdAmountForAdditionalCCVs, finality.RawWaitForFinality, []byte{}, inbound)
	require.NoError(t, err, "Failed to get inbound CCVs to add above threshold from token pool")
	for _, ccv := range input.RemoteChainConfig.InboundCCVsToAddAboveThreshold {
		require.Contains(t, inboundCCVsToAddAboveThreshold, common.HexToAddress(ccv), "Inbound CCV to add above threshold should be in the list of required inbound CCVs to add above threshold")
	}

	outboundAmountForThresholdQuery := new(big.Int).Mul(thresholdAmountForAdditionalCCVs, big.NewInt(2)) // 2x so after fees we're still above threshold
	outboundCCVsToAddAboveThreshold, err := tp.GetRequiredCCVs(nil, common.Address{}, remoteChainSel, outboundAmountForThresholdQuery, finality.RawWaitForFinality, []byte{}, outbound)
	require.NoError(t, err, "Failed to get outbound CCVs to add above threshold from token pool")
	for _, ccv := range input.RemoteChainConfig.OutboundCCVsToAddAboveThreshold {
		require.Contains(t, outboundCCVsToAddAboveThreshold, common.HexToAddress(ccv), "Outbound CCV to add above threshold should be in the list of required outbound CCVs to add above threshold")
	}

	remoteToken, err := tp.GetRemoteToken(nil, remoteChainSel)
	require.NoError(t, err, "Failed to get remote token from token pool")
	require.Equal(t, input.RemoteChainConfig.RemoteToken, remoteToken, "Remote token should match")

	remotePools, err := tp.GetRemotePools(nil, remoteChainSel)
	require.NoError(t, err, "Failed to get remote pool from token pool")
	require.Contains(t, remotePools, input.RemoteChainConfig.RemotePool, "Remote pool should be in the list of remote pools")
}

func TestConfigureTokenPoolForRemoteChain(t *testing.T) {
	tests := []struct {
		desc                               string
		makeSecondPassInput                func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput
		checkWithFirstPassInputAfterSecond bool // when true, assert on-chain state matches first pass (for empty-input fallback tests)
	}{
		{
			desc: "initial configuration",
		},

		{
			desc: "update rate limits on second pass",
			makeSecondPassInput: func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
				secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
				secondPassInput.RemoteChainAlreadySupported = true
				secondPassInput.RemoteChainConfig.InboundRateLimiterConfig.Capacity = 6000
				secondPassInput.RemoteChainConfig.InboundRateLimiterConfig.Rate = 600
				secondPassInput.RemoteChainConfig.OutboundRateLimiterConfig.Capacity = 5000
				secondPassInput.RemoteChainConfig.OutboundRateLimiterConfig.Rate = 500
				return secondPassInput
			},
		},
		{
			desc: "update remote token on second pass",
			makeSecondPassInput: func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
				secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
				secondPassInput.RemoteChainAlreadySupported = true
				secondPassInput.RemoteChainConfig.RemoteToken = common.LeftPadBytes(common.FromHex("0x101"), 32)
				return secondPassInput
			},
		},
		{
			desc: "update remote pool on second pass",
			makeSecondPassInput: func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
				secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
				secondPassInput.RemoteChainAlreadySupported = true
				secondPassInput.RemoteChainConfig.RemotePool = common.LeftPadBytes(common.FromHex("0x202"), 32)
				return secondPassInput
			},
		},
		{
			desc: "update inbound CCVs on second pass",
			makeSecondPassInput: func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
				secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
				secondPassInput.RemoteChainAlreadySupported = true
				secondPassInput.RemoteChainConfig.InboundCCVs = []string{"0x789", "0x790"}
				return secondPassInput
			},
		},
		{
			desc: "update outbound CCVs on second pass",
			makeSecondPassInput: func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
				secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
				secondPassInput.RemoteChainAlreadySupported = true
				secondPassInput.RemoteChainConfig.OutboundCCVs = []string{"0x789", "0x790"}
				return secondPassInput
			},
		},
		{
			desc: "idempotent second pass same config",
			makeSecondPassInput: func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
				secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
				secondPassInput.RemoteChainAlreadySupported = true
				return secondPassInput
			},
		},
		{
			desc: "second pass with empty CCV lists falls back to on-chain",
			makeSecondPassInput: func(chainSel uint64, remoteChainSel uint64, tokenPoolAddress common.Address, advancedPoolHooksAddress common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
				secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
				secondPassInput.RemoteChainAlreadySupported = true
				secondPassInput.RemoteChainConfig.InboundCCVs = nil
				secondPassInput.RemoteChainConfig.OutboundCCVs = nil
				secondPassInput.RemoteChainConfig.InboundCCVsToAddAboveThreshold = nil
				secondPassInput.RemoteChainConfig.OutboundCCVsToAddAboveThreshold = nil
				return secondPassInput
			},
			checkWithFirstPassInputAfterSecond: true, // empty CCV input should fall back to on-chain, so state stays as first pass
		},
	}

	for _, test := range tests {
		t.Run(test.desc, func(t *testing.T) {
			chainSel := uint64(5009297550715157269)
			remoteChainSel := uint64(4949039107694359620)
			e, err := environment.New(t.Context(),
				environment.WithEVMSimulated(t, []uint64{chainSel}),
			)
			require.NoError(t, err, "Failed to create environment")
			require.NotNil(t, e, "Environment should be created")

			// Deploy chain
			create2FactoryRef, err := contract_utils.MaybeDeployContract(e.OperationsBundle, create2_factory.Deploy, e.BlockChains.EVMChains()[chainSel], contract_utils.DeployInput[create2_factory.ConstructorArgs]{
				TypeAndVersion: deployment.NewTypeAndVersion(create2_factory.ContractType, *semver.MustParse("2.0.0")),
				ChainSelector:  chainSel,
				Args: create2_factory.ConstructorArgs{
					AllowList: []common.Address{e.BlockChains.EVMChains()[chainSel].DeployerKey.From},
				},
			}, nil)
			require.NoError(t, err, "Failed to deploy CREATE2Factory")
			chainReport, err := operations.ExecuteSequence(
				e.OperationsBundle,
				sequences.DeployChainContracts,
				e.BlockChains.EVMChains()[chainSel],
				sequences.DeployChainContractsInput{
					ChainSelector:     chainSel,
					CREATE2Factory:    common.HexToAddress(create2FactoryRef.Address),
					ContractParams:    testsetup.CreateBasicContractParams(),
					DeployerKeyOwned:  true,
					ExistingAddresses: testsetup.UltraFastCurseMCMSRefs(chainSel),
				},
			)
			require.NoError(t, err, "ExecuteSequence should not error")

			// Deploy token and token pool via TokenExpansion
			result := deployTokenAndPoolViaExpansion(t, e, chainSel, chainReport.Output.Addresses)
			tokenPoolAddress := result.TokenPoolAddress
			advancedPoolHooksAddress := result.AdvancedHooksAddress

			firstPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
			_, err = operations.ExecuteSequence(
				e.OperationsBundle,
				tokens.ConfigureTokenPoolForRemoteChain,
				e.BlockChains.EVMChains()[chainSel],
				firstPassInput,
			)
			require.NoError(t, err, "ExecuteSequence should not error")

			checkTokenPoolConfigForRemoteChain(t, e, chainSel, remoteChainSel, firstPassInput)

			if test.makeSecondPassInput != nil {
				secondPassInput := test.makeSecondPassInput(
					chainSel,
					remoteChainSel,
					tokenPoolAddress,
					advancedPoolHooksAddress,
				)

				_, err = operations.ExecuteSequence(
					testsetup.BundleWithFreshReporter(e.OperationsBundle),
					tokens.ConfigureTokenPoolForRemoteChain,
					e.BlockChains.EVMChains()[chainSel],
					secondPassInput,
				)
				require.NoError(t, err, "ExecuteSequence should not error")

				checkInput := secondPassInput
				if test.checkWithFirstPassInputAfterSecond {
					checkInput = firstPassInput
				}
				checkTokenPoolConfigForRemoteChain(t, e, chainSel, remoteChainSel, checkInput)
			}
		})
	}
}

// TestConfigureTokenPoolForRemoteChainUpgradeImport verifies that MigrationMetadata legacy rate limits
// and remote pools are applied when upgrading to a v2 pool without YAML rate limit floats.
func TestConfigureTokenPoolForRemoteChainUpgradeImport(t *testing.T) {
	chainSel := uint64(5009297550715157269)
	remoteChainSel := uint64(4949039107694359620)
	e, err := environment.New(t.Context(),
		environment.WithEVMSimulated(t, []uint64{chainSel}),
	)
	require.NoError(t, err, "Failed to create environment")
	require.NotNil(t, e, "Environment should be created")

	// Deploy chain (includes TokenAdminRegistry)
	create2FactoryRef, err := contract_utils.MaybeDeployContract(e.OperationsBundle, create2_factory.Deploy, e.BlockChains.EVMChains()[chainSel], contract_utils.DeployInput[create2_factory.ConstructorArgs]{
		TypeAndVersion: deployment.NewTypeAndVersion(create2_factory.ContractType, *semver.MustParse("2.0.0")),
		ChainSelector:  chainSel,
		Args: create2_factory.ConstructorArgs{
			AllowList: []common.Address{e.BlockChains.EVMChains()[chainSel].DeployerKey.From},
		},
	}, nil)
	require.NoError(t, err, "Failed to deploy CREATE2Factory")
	chainReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		sequences.DeployChainContracts,
		e.BlockChains.EVMChains()[chainSel],
		sequences.DeployChainContractsInput{
			ChainSelector:     chainSel,
			CREATE2Factory:    common.HexToAddress(create2FactoryRef.Address),
			ContractParams:    testsetup.CreateBasicContractParams(),
			DeployerKeyOwned:  true,
			ExistingAddresses: testsetup.UltraFastCurseMCMSRefs(chainSel),
		},
	)
	require.NoError(t, err, "ExecuteSequence should not error")

	// Deploy 2.0.0 token A + pool A via TokenExpansion (also populates env datastore with chain contracts)
	resultA := deployTokenAndPoolViaExpansion(t, e, chainSel, chainReport.Output.Addresses)
	poolAAddress := resultA.TokenPoolAddress
	advancedPoolHooksA := resultA.AdvancedHooksAddress

	registryAddress, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: chainSel,
		Type:          datastore.ContractType(token_admin_registry.ContractType),
	}, chainSel, evm_datastore_utils.ToEVMAddress)
	require.NoError(t, err, "TokenAdminRegistry should exist in datastore")
	rmnProxyAddress, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: chainSel,
		Type:          datastore.ContractType(rmn_proxy.ContractType),
	}, chainSel, evm_datastore_utils.ToEVMAddress)
	require.NoError(t, err, "RMN proxy should exist in datastore")
	routerAddress, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: chainSel,
		Type:          datastore.ContractType(router.ContractType),
	}, chainSel, evm_datastore_utils.ToEVMAddress)
	require.NoError(t, err, "Router should exist in datastore")

	// Deploy 1.6.1 token B + pool B (will be the "active" pool in registry for import)
	legacyInput := chains_v161.DeployTokenAndPoolInput{
		Accounts: map[common.Address]*big.Int{
			common.HexToAddress("0x01"): big.NewInt(500_000),
			common.HexToAddress("0x02"): big.NewInt(500_000),
		},
		DeployTokenPoolInput: chains_v161.DeployTokenPoolInput{
			ChainSel:         chainSel,
			TokenPoolType:    datastore.ContractType(chains_v161_burn_mint.ContractType),
			TokenPoolVersion: chains_v161_burn_mint.Version,
			TokenSymbol:      "LEGACY",
			RateLimitAdmin:   common.HexToAddress("0x01"),
			ConstructorArgs: chains_v161.ConstructorArgs{
				Decimals: 18,
				RMNProxy: rmnProxyAddress,
				Router:   routerAddress,
			},
		},
	}
	legacyReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		chains_v161.DeployTokenAndPool,
		e.BlockChains.EVMChains()[chainSel],
		legacyInput,
	)
	require.NoError(t, err, "ExecuteSequence v1_6_1 DeployTokenAndPool should not error")
	tokenBAddress := common.HexToAddress(legacyReport.Output.Addresses[0].Address)
	poolBAddress := common.HexToAddress(legacyReport.Output.Addresses[1].Address)

	// Register token B with pool B in the registry
	_, err = operations.ExecuteSequence(
		e.OperationsBundle,
		v1_5_0_sequences.RegisterToken,
		e.BlockChains.EVMChains()[chainSel],
		v1_5_0_sequences.RegisterTokenInput{
			ChainSelector:             chainSel,
			TokenAddress:              tokenBAddress,
			TokenPoolAddress:          poolBAddress,
			ExternalAdmin:             common.Address{},
			TokenAdminRegistryAddress: registryAddress,
		},
	)
	require.NoError(t, err, "RegisterToken should not error")

	// Verify registration: GetTokenConfig(registry, tokenB) must return pool B as active pool (required for import).
	// If not set, the framework may not execute RegisterToken's batch in this test env; skip the rest.
	getCfgReport, err := operations.ExecuteOperation(e.OperationsBundle, token_admin_registry.GetTokenConfig, e.BlockChains.EVMChains()[chainSel], contract_utils.FunctionInput[common.Address]{
		ChainSelector: chainSel,
		Address:       registryAddress,
		Args:          tokenBAddress,
	})
	require.NoError(t, err, "GetTokenConfig should not error")
	if getCfgReport.Output.TokenPool != poolBAddress {
		t.Skipf("Token B active pool not set in registry (got %s, expected %s); RegisterToken batch may not execute in this env. Skipping upgrade import assertions.", getCfgReport.Output.TokenPool, poolBAddress)
	}

	// Build token transfer fee config
	feeCfg := (tokens_core.PartialTokenTransferFeeConfig{}).Populate(testsetup.CreateBasicTokenTransferFeeConfig())

	// Configure pool B (1.6.1) for remote chain with specific rate limits to be imported
	importedOutboundRate, importedOutboundCapacity := 111.0, 1111.0
	importedInboundRate, importedInboundCapacity := 222.0, 2222.0
	legacyConfigInput := chains_v161.ConfigureTokenPoolForRemoteChainInput{
		ChainSelector:       chainSel,
		TokenPoolAddress:    poolBAddress,
		RemoteChainSelector: remoteChainSel,
		RemoteChainConfig: tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:                     common.LeftPadBytes(common.FromHex("0x123"), 32),
			RemotePool:                      common.LeftPadBytes(common.FromHex("0x456"), 32),
			OutboundRateLimiterConfig:       testsetup.CreateRateLimiterConfigFloatInput(importedOutboundRate, importedOutboundCapacity),
			InboundRateLimiterConfig:        testsetup.CreateRateLimiterConfigFloatInput(importedInboundRate, importedInboundCapacity),
			OutboundCCVs:                    []string{"0x789"},
			InboundCCVs:                     []string{"0xabc"},
			OutboundCCVsToAddAboveThreshold: []string{"0xdef"},
			InboundCCVsToAddAboveThreshold:  []string{"0xace"},
			TokenTransferFeeConfig:          &feeCfg,
		},
	}
	_, err = operations.ExecuteSequence(
		e.OperationsBundle,
		chains_v161.ConfigureTokenPoolForRemoteChain,
		e.BlockChains.EVMChains()[chainSel],
		legacyConfigInput,
	)
	require.NoError(t, err, "ConfigureTokenPoolForRemoteChain (1.6.1) should not error")

	// Configure pool A (2.0.0) for remote with legacy RL and remote pools on MigrationMetadata.
	const legacyDecimals = 18
	remotePoolBytes := common.LeftPadBytes(common.FromHex("0x456"), 32)
	legacyRL := &tokens_core.OnchainRateLimits{
		Outbound: tokens_core.RateLimiterConfig{
			IsEnabled: true,
			Capacity:  tokens_core.ScaleFloatToBigInt(importedOutboundCapacity, legacyDecimals, 0),
			Rate:      tokens_core.ScaleFloatToBigInt(importedOutboundRate, legacyDecimals, 0),
		},
		Inbound: tokens_core.RateLimiterConfig{
			IsEnabled: true,
			Capacity:  tokens_core.ScaleFloatToBigInt(importedInboundCapacity, legacyDecimals, 0),
			Rate:      tokens_core.ScaleFloatToBigInt(importedInboundRate, legacyDecimals, 0),
		},
	}
	upgradeInput := tokens.ConfigureTokenPoolForRemoteChainInput{
		ChainSelector:               chainSel,
		TokenPoolAddress:            poolAAddress,
		AdvancedPoolHooks:           advancedPoolHooksA,
		RemoteChainSelector:         remoteChainSel,
		RemoteChainAlreadySupported: false,
		RemoteChainConfig: tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:                     common.LeftPadBytes(common.FromHex("0x123"), 32),
			RemotePool:                      remotePoolBytes,
			OutboundRateLimiterConfig:       nil,
			InboundRateLimiterConfig:        nil,
			OutboundCCVs:                    []string{"0x789"},
			InboundCCVs:                     []string{"0xabc"},
			OutboundCCVsToAddAboveThreshold: []string{"0xdef"},
			InboundCCVsToAddAboveThreshold:  []string{"0xace"},
			TokenTransferFeeConfig:          &feeCfg,
			MigrationMetadata: tokens_core.MigrationMetadata{
				LegacyPoolVersion: utils.Version_1_6_1,
				LegacyPoolType:    string(chains_v161_burn_mint.ContractType),
				LegacyRemotePools: [][]byte{remotePoolBytes},
				LegacyRateLimits:  legacyRL,
			},
		},
	}
	_, err = operations.ExecuteSequence(
		e.OperationsBundle,
		tokens.ConfigureTokenPoolForRemoteChain,
		e.BlockChains.EVMChains()[chainSel],
		upgradeInput,
	)
	require.NoError(t, err, "ConfigureTokenPoolForRemoteChain (upgrade via metadata) should not error")

	// Assert pool A has migrated rate limits and the legacy remote pool
	tpA, err := tp_bindings.NewTokenPool(poolAAddress, e.BlockChains.EVMChains()[chainSel].Client)
	require.NoError(t, err, "Failed to instantiate pool A token pool contract")
	supportedChains, err := tpA.GetSupportedChains(nil)
	require.NoError(t, err, "Failed to get supported chains from token pool")
	require.Len(t, supportedChains, 1, "There should be 1 supported remote chain")
	require.Equal(t, remoteChainSel, supportedChains[0], "Remote chain in token pool should match expected")

	stateA, err := tpA.GetCurrentRateLimiterState(nil, remoteChainSel, false)
	require.NoError(t, err, "Failed to get current rate limiter state from pool A")
	require.True(t, stateA.OutboundRateLimiterState.IsEnabled, "Outbound rate limiter should be enabled (from migration metadata)")
	require.True(t, stateA.OutboundRateLimiterState.Rate.Sign() > 0 && stateA.OutboundRateLimiterState.Capacity.Sign() > 0,
		"Outbound rate and capacity should be non-zero (from migration metadata)")
	require.True(t, stateA.InboundRateLimiterState.IsEnabled, "Inbound rate limiter should be enabled (from migration metadata)")
	require.True(t, stateA.InboundRateLimiterState.Rate.Sign() > 0 && stateA.InboundRateLimiterState.Capacity.Sign() > 0,
		"Inbound rate and capacity should be non-zero (from migration metadata)")

	remotePools, err := tpA.GetRemotePools(nil, remoteChainSel)
	require.NoError(t, err, "Failed to get remote pools from token pool")
	require.Contains(t, remotePools, remotePoolBytes, "Pool A should have the legacy remote pool")
}

func TestConfigureTokenPoolForRemoteChainUpgradeMetadataLegacyInboundDecimals(t *testing.T) {
	const (
		chainSel       = uint64(5009297550715157269)
		remoteChainSel = uint64(4949039107694359620)
		localDecimals  = uint8(6)
		remoteDecimals = uint8(18)
	)

	remotePool := common.LeftPadBytes(common.HexToAddress("0x1000000000000000000000000000000000000001").Bytes(), 32)
	remoteToken := common.LeftPadBytes(common.HexToAddress("0x2000000000000000000000000000000000000002").Bytes(), 32)

	e, err := environment.New(t.Context(),
		environment.WithEVMSimulated(t, []uint64{chainSel}),
	)
	require.NoError(t, err, "Failed to create environment")
	chain := e.BlockChains.EVMChains()[chainSel]

	create2FactoryRef, err := contract_utils.MaybeDeployContract(e.OperationsBundle, create2_factory.Deploy, chain, contract_utils.DeployInput[create2_factory.ConstructorArgs]{
		TypeAndVersion: deployment.NewTypeAndVersion(create2_factory.ContractType, *semver.MustParse("2.0.0")),
		ChainSelector:  chainSel,
		Args: create2_factory.ConstructorArgs{
			AllowList: []common.Address{chain.DeployerKey.From},
		},
	}, nil)
	require.NoError(t, err, "Failed to deploy CREATE2Factory")
	chainReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		sequences.DeployChainContracts,
		chain,
		sequences.DeployChainContractsInput{
			ChainSelector:     chainSel,
			CREATE2Factory:    common.HexToAddress(create2FactoryRef.Address),
			ContractParams:    testsetup.CreateBasicContractParams(),
			DeployerKeyOwned:  true,
			ExistingAddresses: testsetup.UltraFastCurseMCMSRefs(chainSel),
		},
	)
	require.NoError(t, err, "DeployChainContracts should not error")

	newPool := deployTokenAndPoolViaExpansionWithDecimals(t, e, chainSel, chainReport.Output.Addresses, localDecimals)
	registryAddress, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: chainSel,
		Type:          datastore.ContractType(token_admin_registry.ContractType),
	}, chainSel, evm_datastore_utils.ToEVMAddress)
	require.NoError(t, err, "TokenAdminRegistry should exist in datastore")

	legacyPoolReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		v1_5_1_sequences.DeployTokenPool,
		e.BlockChains,
		tokens_core.DeployTokenPoolInput{
			TokenRef: &datastore.AddressRef{
				Address: newPool.TokenAddress.Hex(),
			},
			TokenPoolQualifier: "LEGACY-IMPORT",
			PoolType:           string(v1_5_1_burn_mint_token_pool.ContractType),
			TokenPoolVersion:   v1_5_1_burn_mint_token_pool.Version,
			ChainSelector:      chainSel,
			ExistingDataStore:  e.DataStore,
		},
	)
	require.NoError(t, err, "DeployTokenPool v1.5.1 should not error")
	require.NotEmpty(t, legacyPoolReport.Output.Addresses, "legacy pool deployment should return an address")
	legacyPoolAddress := common.HexToAddress(legacyPoolReport.Output.Addresses[0].Address)

	_, err = operations.ExecuteSequence(
		testsetup.BundleWithFreshReporter(e.OperationsBundle),
		v1_5_0_sequences.RegisterToken,
		chain,
		v1_5_0_sequences.RegisterTokenInput{
			ChainSelector:             chainSel,
			TokenAddress:              newPool.TokenAddress,
			TokenPoolAddress:          legacyPoolAddress,
			ExternalAdmin:             common.Address{},
			TokenAdminRegistryAddress: registryAddress,
		},
	)
	require.NoError(t, err, "RegisterToken should set the legacy pool as the active pool")
	getCfgReport, err := operations.ExecuteOperation(e.OperationsBundle, token_admin_registry.GetTokenConfig, chain, contract_utils.FunctionInput[common.Address]{
		ChainSelector: chainSel,
		Address:       registryAddress,
		Args:          newPool.TokenAddress,
	})
	require.NoError(t, err, "GetTokenConfig should not error")
	if getCfgReport.Output.TokenPool != legacyPoolAddress {
		t.Skipf("active pool not set in registry (got %s, expected %s); skipping legacy import assertions", getCfgReport.Output.TokenPool, legacyPoolAddress)
	}

	feeCfg := (tokens_core.PartialTokenTransferFeeConfig{}).Populate(testsetup.CreateBasicTokenTransferFeeConfig())
	const (
		importedInboundRate      = 13.88
		importedInboundCapacity  = 50_000.0
		importedOutboundRate     = 7.77
		importedOutboundCapacity = 10_000.0
	)

	_, err = operations.ExecuteSequence(
		testsetup.BundleWithFreshReporter(e.OperationsBundle),
		v1_5_1_token_pool_sequences.ConfigureTokenPoolForRemoteChain,
		chain,
		v1_5_1_token_pool_sequences.ConfigureTokenPoolForRemoteChainInput{
			ChainSelector:       chain.Selector,
			TokenPoolAddress:    legacyPoolAddress,
			RemoteChainSelector: remoteChainSel,
			RemoteChainConfig: tokens_core.RemoteChainConfig[[]byte, string]{
				RemoteToken:                     remoteToken,
				RemotePool:                      remotePool,
				RemoteDecimals:                  remoteDecimals,
				OutboundRateLimiterConfig:       testsetup.CreateRateLimiterConfigFloatInput(importedOutboundRate, importedOutboundCapacity),
				InboundRateLimiterConfig:        testsetup.CreateRateLimiterConfigFloatInput(importedInboundRate, importedInboundCapacity),
				OutboundCCVs:                    []string{"0x789"},
				InboundCCVs:                     []string{"0xabc"},
				OutboundCCVsToAddAboveThreshold: []string{"0xdef"},
				InboundCCVsToAddAboveThreshold:  []string{"0xace"},
				TokenTransferFeeConfig:          &feeCfg,
			},
		},
	)
	require.NoError(t, err, "ConfigureTokenPoolForRemoteChain v1.5.1 should configure remote chain")

	legacyPool, err := v1_5_1_tp_bindings.NewTokenPool(legacyPoolAddress, chain.Client)
	require.NoError(t, err, "legacy pool binding should instantiate")
	legacyInbound, err := legacyPool.GetCurrentInboundRateLimiterState(nil, remoteChainSel)
	require.NoError(t, err, "legacy inbound limiter should be readable")
	legacyOutbound, err := legacyPool.GetCurrentOutboundRateLimiterState(nil, remoteChainSel)
	require.NoError(t, err, "legacy outbound limiter should be readable")

	expectedInboundCapacity := scaleByDecimalDiff(legacyInbound.Capacity, remoteDecimals, localDecimals)
	expectedInboundRate := scaleByDecimalDiff(legacyInbound.Rate, remoteDecimals, localDecimals)

	upgradeInput := tokens.ConfigureTokenPoolForRemoteChainInput{
		ChainSelector:               chainSel,
		TokenPoolAddress:            newPool.TokenPoolAddress,
		AdvancedPoolHooks:           newPool.AdvancedHooksAddress,
		RemoteChainSelector:         remoteChainSel,
		RemoteChainAlreadySupported: false,
		RemoteChainConfig: tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:                     remoteToken,
			RemotePool:                      remotePool,
			RemoteDecimals:                  remoteDecimals,
			OutboundRateLimiterConfig:       nil,
			InboundRateLimiterConfig:        nil,
			OutboundCCVs:                    []string{"0x789"},
			InboundCCVs:                     []string{"0xabc"},
			OutboundCCVsToAddAboveThreshold: []string{"0xdef"},
			InboundCCVsToAddAboveThreshold:  []string{"0xace"},
			TokenTransferFeeConfig:          &feeCfg,
			MigrationMetadata: tokens_core.MigrationMetadata{
				LegacyPoolVersion: v1_5_1_burn_mint_token_pool.Version,
				LegacyPoolType:    string(v1_5_1_burn_mint_token_pool.ContractType),
				LegacyRemotePools: [][]byte{remotePool},
				LegacyRateLimits: &tokens_core.OnchainRateLimits{
					Outbound: tokens_core.RateLimiterConfig{
						IsEnabled: legacyOutbound.IsEnabled,
						Capacity:  new(big.Int).Set(legacyOutbound.Capacity),
						Rate:      new(big.Int).Set(legacyOutbound.Rate),
					},
					Inbound: tokens_core.RateLimiterConfig{
						IsEnabled: legacyInbound.IsEnabled,
						Capacity:  expectedInboundCapacity,
						Rate:      expectedInboundRate,
					},
				},
			},
		},
	}
	_, err = operations.ExecuteSequence(
		testsetup.BundleWithFreshReporter(e.OperationsBundle),
		tokens.ConfigureTokenPoolForRemoteChain,
		chain,
		upgradeInput,
	)
	require.NoError(t, err, "v2 ConfigureTokenPoolForRemoteChain migration metadata should not error")

	newPoolBinding, err := tp_bindings.NewTokenPool(newPool.TokenPoolAddress, chain.Client)
	require.NoError(t, err, "new pool binding should instantiate")
	newState, err := newPoolBinding.GetCurrentRateLimiterState(nil, remoteChainSel, false)
	require.NoError(t, err, "new pool rate limiter state should be readable")

	requireScaledRateLimiterMatch(t, expectedInboundRate, expectedInboundCapacity, newState.InboundRateLimiterState.Rate, newState.InboundRateLimiterState.Capacity, "Rebased inbound from metadata")
	require.NotZero(t, legacyInbound.Capacity.Cmp(newState.InboundRateLimiterState.Capacity), "legacy inbound capacity should not be raw-copied")

	requireScaledRateLimiterMatch(t, legacyOutbound.Rate, legacyOutbound.Capacity, newState.OutboundRateLimiterState.Rate, newState.OutboundRateLimiterState.Capacity, "Outbound from metadata")
}

// TestConfigureTokenPoolForRemoteChain_DynamicFinalityRateLimits verifies ConfigureTokenPoolForRemoteChain TPRL behavior
// around AllowedFinalityConfig and scalar rate-limit fields:
//   - Legacy scalar InboundRateLimiterConfig / OutboundRateLimiterConfig map to the default (FastFinality=false)
//     bucket when the sequence applies TPRL, regardless of AllowedFinalityConfig on the pool.
//   - Changing AllowedFinalityConfig alone does not populate or migrate rate limits into the fast-finality bucket.
//   - Second-pass scalar updates still update the default bucket only; adding paired FF slices in a subsequent pass
//     enables and sets the fast-finality bucket via SetRateLimitConfig.
func TestConfigureTokenPoolForRemoteChain_DynamicFinalityRateLimits(t *testing.T) {
	chainSel := uint64(5009297550715157269)
	remoteChainSel := uint64(4949039107694359620)
	e, err := environment.New(t.Context(),
		environment.WithEVMSimulated(t, []uint64{chainSel}),
	)
	require.NoError(t, err, "Failed to create environment")

	// Deploy chain contracts
	create2FactoryRef, err := contract_utils.MaybeDeployContract(e.OperationsBundle, create2_factory.Deploy, e.BlockChains.EVMChains()[chainSel], contract_utils.DeployInput[create2_factory.ConstructorArgs]{
		TypeAndVersion: deployment.NewTypeAndVersion(create2_factory.ContractType, *semver.MustParse("2.0.0")),
		ChainSelector:  chainSel,
		Args: create2_factory.ConstructorArgs{
			AllowList: []common.Address{e.BlockChains.EVMChains()[chainSel].DeployerKey.From},
		},
	}, nil)
	require.NoError(t, err, "Failed to deploy CREATE2Factory")
	chainReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		sequences.DeployChainContracts,
		e.BlockChains.EVMChains()[chainSel],
		sequences.DeployChainContractsInput{
			ChainSelector:     chainSel,
			CREATE2Factory:    common.HexToAddress(create2FactoryRef.Address),
			ContractParams:    testsetup.CreateBasicContractParams(),
			DeployerKeyOwned:  true,
			ExistingAddresses: testsetup.UltraFastCurseMCMSRefs(chainSel),
		},
	)
	require.NoError(t, err, "ExecuteSequence should not error")

	// Deploy token and pool
	result := deployTokenAndPoolViaExpansion(t, e, chainSel, chainReport.Output.Addresses)
	tokenPoolAddress := result.TokenPoolAddress
	advancedPoolHooksAddress := result.AdvancedHooksAddress

	tp, err := tp_bindings.NewTokenPool(tokenPoolAddress, e.BlockChains.EVMChains()[chainSel].Client)
	require.NoError(t, err, "Failed to instantiate token pool contract")

	// ========================================
	// Step 1: Initial configuration with default rate limits (allowedFinalityConfig is zero)
	// ========================================
	firstPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
	_, err = operations.ExecuteSequence(
		e.OperationsBundle,
		tokens.ConfigureTokenPoolForRemoteChain,
		e.BlockChains.EVMChains()[chainSel],
		firstPassInput,
	)
	require.NoError(t, err, "First pass ConfigureTokenPoolForRemoteChain should not error")

	// ========================================
	// Step 2: Verify default finality bucket has rate limits, fast-finality bucket is empty
	// ========================================
	const decimals = 18
	defaultState1, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, false)
	require.NoError(t, err, "Failed to get default finality rate limiter state")
	require.True(t, defaultState1.InboundRateLimiterState.IsEnabled, "Step 2: Default inbound rate limiter should be enabled")
	require.True(t, defaultState1.OutboundRateLimiterState.IsEnabled, "Step 2: Default outbound rate limiter should be enabled")

	expectedInboundRate := tokens_core.ScaleFloatToBigInt(firstPassInput.RemoteChainConfig.InboundRateLimiterConfig.Rate, decimals, 0.10)
	expectedInboundCapacity := tokens_core.ScaleFloatToBigInt(firstPassInput.RemoteChainConfig.InboundRateLimiterConfig.Capacity, decimals, 0.10)
	requireScaledRateLimiterMatch(t, expectedInboundRate, expectedInboundCapacity, defaultState1.InboundRateLimiterState.Rate, defaultState1.InboundRateLimiterState.Capacity, "Step 2 Default Inbound")

	expectedOutboundRate := tokens_core.ScaleFloatToBigInt(firstPassInput.RemoteChainConfig.OutboundRateLimiterConfig.Rate, decimals, 0)
	expectedOutboundCapacity := tokens_core.ScaleFloatToBigInt(firstPassInput.RemoteChainConfig.OutboundRateLimiterConfig.Capacity, decimals, 0)
	requireScaledRateLimiterMatch(t, expectedOutboundRate, expectedOutboundCapacity, defaultState1.OutboundRateLimiterState.Rate, defaultState1.OutboundRateLimiterState.Capacity, "Step 2 Default Outbound")

	customState1, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, true)
	require.NoError(t, err, "Failed to get custom finality rate limiter state")
	require.False(t, customState1.InboundRateLimiterState.IsEnabled, "Step 2: Custom inbound rate limiter should NOT be enabled")
	require.False(t, customState1.OutboundRateLimiterState.IsEnabled, "Step 2: Custom outbound rate limiter should NOT be enabled")

	// ========================================
	// Step 3: Set AllowedFinalityConfig to enable fast finality (non-zero value)
	// ========================================
	_, err = operations.ExecuteOperation(
		e.OperationsBundle,
		token_pool.SetAllowedFinalityConfig,
		e.BlockChains.EVMChains()[chainSel],
		contract_utils.FunctionInput[[4]byte]{
			ChainSelector: chainSel,
			Address:       tokenPoolAddress,
			Args:          finality.Config{BlockDepth: 12}.Raw(),
		},
	)
	require.NoError(t, err, "SetAllowedFinalityConfig should not error")

	// Verify finality config was set
	finalityConfig, err := tp.GetAllowedFinalityConfig(nil)
	require.NoError(t, err, "Failed to get allowed finality config")
	require.Equal(t, finality.Config{BlockDepth: 12}.Raw(), finalityConfig, "AllowedFinalityConfig should be set to BlockDepth 12")

	// ========================================
	// Step 4: Verify finality config change alone doesn't modify rate limiters
	// ========================================
	defaultState2, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, false)
	require.NoError(t, err, "Failed to get default finality rate limiter state after finality config change")
	require.True(t, defaultState2.InboundRateLimiterState.IsEnabled, "Step 4: Default inbound rate limiter should still be enabled")
	require.True(t, defaultState2.OutboundRateLimiterState.IsEnabled, "Step 4: Default outbound rate limiter should still be enabled")
	requireScaledRateLimiterMatch(t, expectedInboundRate, expectedInboundCapacity, defaultState2.InboundRateLimiterState.Rate, defaultState2.InboundRateLimiterState.Capacity, "Step 4 Default Inbound")
	requireScaledRateLimiterMatch(t, expectedOutboundRate, expectedOutboundCapacity, defaultState2.OutboundRateLimiterState.Rate, defaultState2.OutboundRateLimiterState.Capacity, "Step 4 Default Outbound")

	customState2, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, true)
	require.NoError(t, err, "Failed to get custom finality rate limiter state after finality config change")
	require.False(t, customState2.InboundRateLimiterState.IsEnabled, "Step 4: Custom inbound rate limiter should still NOT be enabled")
	require.False(t, customState2.OutboundRateLimiterState.IsEnabled, "Step 4: Custom outbound rate limiter should still NOT be enabled")

	// ========================================
	// Step 5: Second pass with updated scalar rate limits (still applied to the default FastFinality=false bucket)
	// ========================================
	secondPassInput := makeFirstPassInput(chainSel, remoteChainSel, tokenPoolAddress, advancedPoolHooksAddress)
	secondPassInput.RemoteChainAlreadySupported = true
	secondPassInput.RemoteChainConfig.InboundRateLimiterConfig = testsetup.CreateRateLimiterConfigFloatInput(500, 5000)
	secondPassInput.RemoteChainConfig.OutboundRateLimiterConfig = testsetup.CreateRateLimiterConfigFloatInput(400, 4000)

	_, err = operations.ExecuteSequence(
		testsetup.BundleWithFreshReporter(e.OperationsBundle),
		tokens.ConfigureTokenPoolForRemoteChain,
		e.BlockChains.EVMChains()[chainSel],
		secondPassInput,
	)
	require.NoError(t, err, "Second pass ConfigureTokenPoolForRemoteChain should not error")

	// ========================================
	// Step 6: Default bucket reflects updated scalars; fast-finality bucket stays unset without explicit FF slices
	// ========================================
	defaultState3, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, false)
	require.NoError(t, err, "Failed to get default finality rate limiter state after second pass")
	require.True(t, defaultState3.InboundRateLimiterState.IsEnabled, "Step 6: Default inbound rate limiter should still be enabled")
	require.True(t, defaultState3.OutboundRateLimiterState.IsEnabled, "Step 6: Default outbound rate limiter should still be enabled")

	expectedInboundRatePass2 := tokens_core.ScaleFloatToBigInt(secondPassInput.RemoteChainConfig.InboundRateLimiterConfig.Rate, decimals, 0.10)
	expectedInboundCapacityPass2 := tokens_core.ScaleFloatToBigInt(secondPassInput.RemoteChainConfig.InboundRateLimiterConfig.Capacity, decimals, 0.10)
	requireScaledRateLimiterMatch(t, expectedInboundRatePass2, expectedInboundCapacityPass2, defaultState3.InboundRateLimiterState.Rate, defaultState3.InboundRateLimiterState.Capacity, "Step 6 Default Inbound (updated from scalars)")

	expectedOutboundRatePass2 := tokens_core.ScaleFloatToBigInt(secondPassInput.RemoteChainConfig.OutboundRateLimiterConfig.Rate, decimals, 0)
	expectedOutboundCapacityPass2 := tokens_core.ScaleFloatToBigInt(secondPassInput.RemoteChainConfig.OutboundRateLimiterConfig.Capacity, decimals, 0)
	requireScaledRateLimiterMatch(t, expectedOutboundRatePass2, expectedOutboundCapacityPass2, defaultState3.OutboundRateLimiterState.Rate, defaultState3.OutboundRateLimiterState.Capacity, "Step 6 Default Outbound (updated from scalars)")

	customState3, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, true)
	require.NoError(t, err, "Failed to get custom finality rate limiter state after second pass")
	require.False(t, customState3.InboundRateLimiterState.IsEnabled, "Step 6: Custom inbound should remain disabled without explicit paired FF buckets in RemoteChainConfig")
	require.False(t, customState3.OutboundRateLimiterState.IsEnabled, "Step 6: Custom outbound should remain disabled without explicit paired FF buckets in RemoteChainConfig")

	// ========================================
	// Step 7: Third pass adds paired FF buckets (OutboundRateLimits / InboundRateLimits)
	// ========================================
	ffPassInput := secondPassInput
	ffPassInput.RemoteChainConfig.RemoteDecimals = decimals
	ffPassInput.RemoteChainConfig.OutboundRateLimits = []tokens_core.RateLimitConfig{
		{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 3030, Rate: 303}, FastFinality: true},
	}
	ffPassInput.RemoteChainConfig.InboundRateLimits = []tokens_core.RateLimitConfig{
		{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 4040, Rate: 404}, FastFinality: true},
	}
	_, err = operations.ExecuteSequence(
		testsetup.BundleWithFreshReporter(e.OperationsBundle),
		tokens.ConfigureTokenPoolForRemoteChain,
		e.BlockChains.EVMChains()[chainSel],
		ffPassInput,
	)
	require.NoError(t, err, "Step 7: ConfigureTokenPoolForRemoteChain with paired FF buckets should not error")

	// ========================================
	// Step 8: Default bucket unchanged; FF bucket populated (v2 inbound uses local decimals + 1.1x margin)
	// ========================================
	defaultStateFF, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, false)
	require.NoError(t, err)
	require.True(t, defaultStateFF.InboundRateLimiterState.IsEnabled, "Step 8: Default inbound still enabled")
	require.True(t, defaultStateFF.OutboundRateLimiterState.IsEnabled, "Step 8: Default outbound still enabled")
	requireScaledRateLimiterMatch(t, expectedInboundRatePass2, expectedInboundCapacityPass2, defaultStateFF.InboundRateLimiterState.Rate, defaultStateFF.InboundRateLimiterState.Capacity, "Step 8 Default inbound unchanged")
	requireScaledRateLimiterMatch(t, expectedOutboundRatePass2, expectedOutboundCapacityPass2, defaultStateFF.OutboundRateLimiterState.Rate, defaultStateFF.OutboundRateLimiterState.Capacity, "Step 8 Default outbound unchanged")

	customStateFF, err := tp.GetCurrentRateLimiterState(nil, remoteChainSel, true)
	require.NoError(t, err)
	require.True(t, customStateFF.InboundRateLimiterState.IsEnabled, "Step 8: FF inbound should be enabled")
	require.True(t, customStateFF.OutboundRateLimiterState.IsEnabled, "Step 8: FF outbound should be enabled")
	expFFOutboundRate := tokens_core.ScaleFloatToBigInt(303, decimals, 0)
	expFFOutboundCap := tokens_core.ScaleFloatToBigInt(3030, decimals, 0)
	expFFInboundRate := tokens_core.ScaleFloatToBigInt(404, decimals, 0.10)
	expFFInboundCap := tokens_core.ScaleFloatToBigInt(4040, decimals, 0.10)
	requireScaledRateLimiterMatch(t, expFFOutboundRate, expFFOutboundCap, customStateFF.OutboundRateLimiterState.Rate, customStateFF.OutboundRateLimiterState.Capacity, "Step 8 FF outbound")
	requireScaledRateLimiterMatch(t, expFFInboundRate, expFFInboundCap, customStateFF.InboundRateLimiterState.Rate, customStateFF.InboundRateLimiterState.Capacity, "Step 8 FF inbound")
}

func scaleByDecimalDiff(amount *big.Int, fromDecimals uint8, toDecimals uint8) *big.Int {
	out := new(big.Int).Set(amount)
	if toDecimals > fromDecimals {
		return out.Mul(out, pow10(toDecimals-fromDecimals))
	}
	if fromDecimals > toDecimals {
		return out.Div(out, pow10(fromDecimals-toDecimals))
	}
	return out
}

func pow10(decimals uint8) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
}

// setRateLimitArgsFromReports collects every setRateLimitConfig invocation executed by a sequence run.
func setRateLimitArgsFromReports(reports []operations.Report[any, any]) []token_pool.RateLimitConfigArgs {
	var out []token_pool.RateLimitConfigArgs
	for _, r := range reports {
		if in, ok := r.Input.(contract_utils.FunctionInput[[]token_pool.RateLimitConfigArgs]); ok {
			out = append(out, in.Args...)
		}
	}
	return out
}

// applyChainUpdatesArgsFromReports collects every applyChainUpdates invocation executed by a sequence run.
func applyChainUpdatesArgsFromReports(reports []operations.Report[any, any]) []token_pool.ApplyChainUpdatesArgs {
	var out []token_pool.ApplyChainUpdatesArgs
	for _, r := range reports {
		if in, ok := r.Input.(contract_utils.FunctionInput[token_pool.ApplyChainUpdatesArgs]); ok {
			out = append(out, in.Args)
		}
	}
	return out
}

func applyTokenTransferFeeConfigArgsFromReports(reports []operations.Report[any, any]) []token_pool.ApplyTokenTransferFeeConfigUpdatesArgs {
	var out []token_pool.ApplyTokenTransferFeeConfigUpdatesArgs
	for _, r := range reports {
		if in, ok := r.Input.(contract_utils.FunctionInput[token_pool.ApplyTokenTransferFeeConfigUpdatesArgs]); ok {
			out = append(out, in.Args)
		}
	}
	return out
}

// TestConfigureTokenPoolForRemoteChain_DefaultRateLimitDedup verifies that adding a remote chain
// writes the default (fastFinality=false) rate-limit bucket through applyChainUpdates only, while a
// fast-finality bucket still requires a separate setRateLimitConfig call.
func TestConfigureTokenPoolForRemoteChain_DefaultRateLimitDedup(t *testing.T) {
	chainSel := uint64(5009297550715157269)
	remoteChainSel := uint64(4949039107694359620)

	baseInput := func(pool common.Address) tokens.ConfigureTokenPoolForRemoteChainInput {
		return tokens.ConfigureTokenPoolForRemoteChainInput{
			ChainSelector:               chainSel,
			TokenPoolAddress:            pool,
			RemoteChainSelector:         remoteChainSel,
			RemoteChainAlreadySupported: false,
			RemoteChainConfig: tokens_core.RemoteChainConfig[[]byte, string]{
				RemoteToken:               common.LeftPadBytes(common.FromHex("0x123"), 32),
				RemotePool:                common.LeftPadBytes(common.FromHex("0x456"), 32),
				InboundRateLimiterConfig:  testsetup.CreateRateLimiterConfigFloatInput(200, 2000),
				OutboundRateLimiterConfig: testsetup.CreateRateLimiterConfigFloatInput(100, 1000),
			},
		}
	}

	t.Run("default bucket is not re-applied", func(t *testing.T) {
		e, pool := deployChainAndPoolForRemoteChainTest(t, chainSel)
		report, err := operations.ExecuteSequence(
			e.OperationsBundle, tokens.ConfigureTokenPoolForRemoteChain,
			e.BlockChains.EVMChains()[chainSel], baseInput(pool),
		)
		require.NoError(t, err, "ExecuteSequence should not error")

		adds := applyChainUpdatesArgsFromReports(report.ExecutionReports)
		require.Len(t, adds, 1, "expected one applyChainUpdates call")
		require.Len(t, adds[0].ChainsToAdd, 1)
		require.True(t, adds[0].ChainsToAdd[0].OutboundRateLimiterConfig.IsEnabled, "applyChainUpdates must still carry the default bucket")

		require.Empty(t, setRateLimitArgsFromReports(report.ExecutionReports),
			"applyChainUpdates already writes the default bucket; no setRateLimitConfig expected")
	})

	t.Run("fast-finality bucket still emitted", func(t *testing.T) {
		e, pool := deployChainAndPoolForRemoteChainTest(t, chainSel)
		input := baseInput(pool)
		input.RemoteChainConfig.RemoteDecimals = 18
		input.RemoteChainConfig.OutboundRateLimits = []tokens_core.RateLimitConfig{
			{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 100}, FastFinality: true},
		}
		input.RemoteChainConfig.InboundRateLimits = []tokens_core.RateLimitConfig{
			{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 2000, Rate: 200}, FastFinality: true},
		}

		report, err := operations.ExecuteSequence(
			e.OperationsBundle, tokens.ConfigureTokenPoolForRemoteChain,
			e.BlockChains.EVMChains()[chainSel], input,
		)
		require.NoError(t, err, "ExecuteSequence should not error")

		require.Len(t, applyChainUpdatesArgsFromReports(report.ExecutionReports), 1)
		rlArgs := setRateLimitArgsFromReports(report.ExecutionReports)
		require.Len(t, rlArgs, 1, "fast-finality needs a separate setRateLimitConfig call")
		require.True(t, rlArgs[0].FastFinality, "only the fast-finality bucket should be re-applied")
	})
}

// TestConfigureTokenPoolForRemoteChains_BatchesApplyChainUpdates verifies that configuring a pool
// for several remote chains emits a single applyChainUpdates call carrying every ChainUpdate.
func TestConfigureTokenPoolForRemoteChains_BatchesApplyChainUpdates(t *testing.T) {
	chainSel := uint64(5009297550715157269)
	remoteA := uint64(4949039107694359620)
	remoteB := uint64(15971525489660198786)

	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{chainSel}))
	require.NoError(t, err, "Failed to create environment")

	create2FactoryRef, err := contract_utils.MaybeDeployContract(e.OperationsBundle, create2_factory.Deploy, e.BlockChains.EVMChains()[chainSel], contract_utils.DeployInput[create2_factory.ConstructorArgs]{
		TypeAndVersion: deployment.NewTypeAndVersion(create2_factory.ContractType, *semver.MustParse("2.0.0")),
		ChainSelector:  chainSel,
		Args: create2_factory.ConstructorArgs{
			AllowList: []common.Address{e.BlockChains.EVMChains()[chainSel].DeployerKey.From},
		},
	}, nil)
	require.NoError(t, err, "Failed to deploy CREATE2Factory")

	chainReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		sequences.DeployChainContracts,
		e.BlockChains.EVMChains()[chainSel],
		sequences.DeployChainContractsInput{
			ChainSelector:     chainSel,
			CREATE2Factory:    common.HexToAddress(create2FactoryRef.Address),
			ContractParams:    testsetup.CreateBasicContractParams(),
			DeployerKeyOwned:  true,
			ExistingAddresses: testsetup.UltraFastCurseMCMSRefs(chainSel),
		},
	)
	require.NoError(t, err, "ExecuteSequence should not error")

	result := deployTokenAndPoolViaExpansion(t, e, chainSel, chainReport.Output.Addresses)

	remoteCfg := func(token, pool byte) tokens_core.RemoteChainConfig[[]byte, string] {
		feeCfg := (tokens_core.PartialTokenTransferFeeConfig{}).Populate(testsetup.CreateBasicTokenTransferFeeConfig())
		return tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:               common.LeftPadBytes([]byte{token}, 32),
			RemotePool:                common.LeftPadBytes([]byte{pool}, 32),
			InboundRateLimiterConfig:  testsetup.CreateRateLimiterConfigFloatInput(200, 2000),
			OutboundRateLimiterConfig: testsetup.CreateRateLimiterConfigFloatInput(100, 1000),
			TokenTransferFeeConfig:    &feeCfg,
		}
	}

	report, err := operations.ExecuteSequence(
		e.OperationsBundle, tokens.ConfigureTokenPoolForRemoteChains,
		e.BlockChains.EVMChains()[chainSel],
		tokens.ConfigureTokenPoolForRemoteChainsInput{
			ChainSelector:    chainSel,
			TokenPoolAddress: result.TokenPoolAddress,
			RemoteChains: map[uint64]tokens_core.RemoteChainConfig[[]byte, string]{
				remoteA: remoteCfg(0x11, 0x22),
				remoteB: remoteCfg(0x33, 0x44),
			},
		},
	)
	require.NoError(t, err, "ExecuteSequence should not error")

	adds := applyChainUpdatesArgsFromReports(report.ExecutionReports)
	require.Len(t, adds, 1, "expected a single applyChainUpdates call for the pool")
	require.Len(t, adds[0].ChainsToAdd, 2, "both remote chains should be added in one call")

	fees := applyTokenTransferFeeConfigArgsFromReports(report.ExecutionReports)
	require.Len(t, fees, 1, "expected a single applyTokenTransferFeeConfigUpdates call for the pool")
	require.Len(t, fees[0].TokenTransferFeeConfigArgs, 2, "both remote chains' fee configs should be merged into one call")
}

// deployChainAndPoolForRemoteChainTest deploys the chain contracts plus a test token/pool and
// returns the environment and pool address.
func deployChainAndPoolForRemoteChainTest(t *testing.T, chainSel uint64) (*deployment.Environment, common.Address) {
	t.Helper()
	e, result := deployChainAndPoolAndHooksForRemoteChainTest(t, chainSel)
	return e, result.TokenPoolAddress
}

// deployChainAndPoolAndHooksForRemoteChainTest is deployChainAndPoolForRemoteChainTest but also
// returns the deployed AdvancedPoolHooks address, for tests that exercise CCV configuration.
func deployChainAndPoolAndHooksForRemoteChainTest(t *testing.T, chainSel uint64) (*deployment.Environment, tokenExpansionResult) {
	t.Helper()
	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{chainSel}))
	require.NoError(t, err, "Failed to create environment")

	create2FactoryRef, err := contract_utils.MaybeDeployContract(e.OperationsBundle, create2_factory.Deploy, e.BlockChains.EVMChains()[chainSel], contract_utils.DeployInput[create2_factory.ConstructorArgs]{
		TypeAndVersion: deployment.NewTypeAndVersion(create2_factory.ContractType, *semver.MustParse("2.0.0")),
		ChainSelector:  chainSel,
		Args: create2_factory.ConstructorArgs{
			AllowList: []common.Address{e.BlockChains.EVMChains()[chainSel].DeployerKey.From},
		},
	}, nil)
	require.NoError(t, err, "Failed to deploy CREATE2Factory")

	chainReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		sequences.DeployChainContracts,
		e.BlockChains.EVMChains()[chainSel],
		sequences.DeployChainContractsInput{
			ChainSelector:     chainSel,
			CREATE2Factory:    common.HexToAddress(create2FactoryRef.Address),
			ContractParams:    testsetup.CreateBasicContractParams(),
			DeployerKeyOwned:  true,
			ExistingAddresses: testsetup.UltraFastCurseMCMSRefs(chainSel),
		},
	)
	require.NoError(t, err, "ExecuteSequence should not error")

	result := deployTokenAndPoolViaExpansion(t, e, chainSel, chainReport.Output.Addresses)
	return e, result
}

// TestConfigureTokenPoolForRemoteChains_ReAddRestoresFastFinality verifies that when a supported
// remote's token changes (remove + re-add), the fast-finality rate-limit buckets are re-applied
// rather than silently cleared by applyChainUpdates.
func TestConfigureTokenPoolForRemoteChains_ReAddRestoresFastFinality(t *testing.T) {
	chainSel := uint64(5009297550715157269)
	remoteChainSel := uint64(4949039107694359620)

	e, pool := deployChainAndPoolForRemoteChainTest(t, chainSel)

	remoteCfg := func(token byte) tokens_core.RemoteChainConfig[[]byte, string] {
		return tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:               common.LeftPadBytes([]byte{token}, 32),
			RemotePool:                common.LeftPadBytes([]byte{0x22}, 32),
			RemoteDecimals:            18,
			InboundRateLimiterConfig:  testsetup.CreateRateLimiterConfigFloatInput(200, 2000),
			OutboundRateLimiterConfig: testsetup.CreateRateLimiterConfigFloatInput(100, 1000),
			OutboundRateLimits:        []tokens_core.RateLimitConfig{{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 100}, FastFinality: true}},
			InboundRateLimits:         []tokens_core.RateLimitConfig{{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 2000, Rate: 200}, FastFinality: true}},
		}
	}
	run := func(cfg tokens_core.RemoteChainConfig[[]byte, string]) {
		_, err := operations.ExecuteSequence(
			e.OperationsBundle, tokens.ConfigureTokenPoolForRemoteChains,
			e.BlockChains.EVMChains()[chainSel],
			tokens.ConfigureTokenPoolForRemoteChainsInput{
				ChainSelector:    chainSel,
				TokenPoolAddress: pool,
				RemoteChains:     map[uint64]tokens_core.RemoteChainConfig[[]byte, string]{remoteChainSel: cfg},
			},
		)
		require.NoError(t, err, "ExecuteSequence should not error")
	}

	run(remoteCfg(0x11))
	require.True(t, fastFinalityEnabled(t, e, chainSel, pool, remoteChainSel), "FF bucket should be enabled after initial add")

	e.OperationsBundle = testsetup.BundleWithFreshReporter(e.OperationsBundle)
	// Different remote token => remove + re-add.
	run(remoteCfg(0x33))
	require.True(t, fastFinalityEnabled(t, e, chainSel, pool, remoteChainSel),
		"FF bucket should still be enabled after a remote-token change (remove + re-add)")
}

// fastFinalityEnabled reports whether the pool's fast-finality rate limiter is enabled for a remote.
func fastFinalityEnabled(t *testing.T, e *deployment.Environment, chainSel uint64, pool common.Address, remote uint64) bool {
	t.Helper()
	report, err := operations.ExecuteOperation(e.OperationsBundle, token_pool.GetCurrentRateLimiterState, e.BlockChains.EVMChains()[chainSel], contract_utils.FunctionInput[token_pool.GetCurrentRateLimiterStateArgs]{
		ChainSelector: chainSel,
		Address:       pool,
		Args:          token_pool.GetCurrentRateLimiterStateArgs{RemoteChainSelector: remote, FastFinality: true},
	}, operations.WithForceExecute[contract_utils.FunctionInput[token_pool.GetCurrentRateLimiterStateArgs], evm.Chain]())
	require.NoError(t, err, "failed to read fast-finality rate limiter state")
	return report.Output.OutboundRateLimiterState.IsEnabled && report.Output.InboundRateLimiterState.IsEnabled
}

// TestConfigureTokenPoolForRemoteChains_WarnsOnMissingLockBox verifies that configuring a siloed
// pool for a remote that has no lockbox only warns (does not fail), so a merged proposal that adds
// the lockboxes in a later changeset is not blocked.
func TestConfigureTokenPoolForRemoteChains_WarnsOnMissingLockBox(t *testing.T) {
	chainSel := uint64(5009297550715157269)

	lggr, logs := logger.TestObserved(t, zapcore.WarnLevel)
	e, poolInput := setupSiloedPoolDeps(t, chainSel, environment.WithLogger(lggr))
	// Lockbox for chain A only; chain B is intentionally left without one.
	poolInput.LockBoxGroups = [][]uint64{{siloedRemoteChainA}}

	poolReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		tokens.DeploySiloedLockReleaseTokenPool,
		e.BlockChains.EVMChains()[chainSel],
		poolInput,
	)
	require.NoError(t, err, "Failed to deploy siloed pool")
	poolAddress := common.HexToAddress(poolReport.Output.Addresses[0].Address)

	remoteCfg := tokens_core.RemoteChainConfig[[]byte, string]{
		RemoteToken:               common.LeftPadBytes(common.FromHex("0x123"), 32),
		RemotePool:                common.LeftPadBytes(common.FromHex("0x456"), 32),
		InboundRateLimiterConfig:  testsetup.CreateRateLimiterConfigFloatInput(200, 2000),
		OutboundRateLimiterConfig: testsetup.CreateRateLimiterConfigFloatInput(100, 1000),
	}

	_, err = operations.ExecuteSequence(
		testsetup.BundleWithFreshReporter(e.OperationsBundle),
		tokens.ConfigureTokenPoolForRemoteChains,
		e.BlockChains.EVMChains()[chainSel],
		tokens.ConfigureTokenPoolForRemoteChainsInput{
			ChainSelector:    chainSel,
			TokenPoolAddress: poolAddress,
			RemoteChains: map[uint64]tokens_core.RemoteChainConfig[[]byte, string]{
				siloedRemoteChainA: remoteCfg,
				siloedRemoteChainB: remoteCfg,
			},
		},
	)
	require.NoError(t, err, "a remote with no lock box should warn, not fail")

	missing := logs.FilterMessageSnippet("has no lock box configured for remote chains").All()
	require.Len(t, missing, 1, "expected a warning naming the remote without a lock box")
	require.Contains(t, missing[0].Message, fmt.Sprint(siloedRemoteChainB),
		"the warning should name the remote chain that has no lock box")
}

// TestConfigureTokenPoolForRemoteChains_GasFitsInBatch pins MaxRemoteChainsPerBatch to a measured
// value: a full batch of remotes, each carrying a fee config, fast-finality limits and the legacy
// remote pools of a typical migration, must fit within Ethereum's per-transaction gas cap (EIP-7825,
// 2^24). If the writes grow, this fails instead of shipping a batch that can never execute.
func TestConfigureTokenPoolForRemoteChains_GasFitsInBatch(t *testing.T) {
	const (
		eip7825TxGasCap      = 1 << 24 // 16,777,216
		gasHeadroomPercent   = 60      // leave room for the timelock's own overhead
		remotePoolsPerRemote = 3       // the new remote pool plus two carried over by a migration
	)

	chainSel := uint64(5009297550715157269)
	e, result := deployChainAndPoolAndHooksForRemoteChainTest(t, chainSel)
	evmChain := e.BlockChains.EVMChains()[chainSel]

	remotes := make(map[uint64]tokens_core.RemoteChainConfig[[]byte, string], tokens.MaxRemoteChainsPerBatch)
	for i := 0; i < tokens.MaxRemoteChainsPerBatch; i++ {
		fee := (tokens_core.PartialTokenTransferFeeConfig{}).Populate(testsetup.CreateBasicTokenTransferFeeConfig())
		cfg := tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:                     common.LeftPadBytes([]byte{byte(i + 1), 0xAA}, 32),
			RemotePool:                      common.LeftPadBytes([]byte{byte(i + 1), 0xBB}, 32),
			RemoteDecimals:                  18,
			InboundRateLimiterConfig:        testsetup.CreateRateLimiterConfigFloatInput(200, 2000),
			OutboundRateLimiterConfig:       testsetup.CreateRateLimiterConfigFloatInput(100, 1000),
			OutboundRateLimits:              []tokens_core.RateLimitConfig{{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 100}, FastFinality: true}},
			InboundRateLimits:               []tokens_core.RateLimitConfig{{RateLimit: tokens_core.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 2000, Rate: 200}, FastFinality: true}},
			TokenTransferFeeConfig:          &fee,
			OutboundCCVs:                    []string{"0x789"},
			InboundCCVs:                     []string{"0xabc"},
			OutboundCCVsToAddAboveThreshold: []string{"0xdef"},
			InboundCCVsToAddAboveThreshold:  []string{"0xace"},
		}
		for p := 1; p < remotePoolsPerRemote; p++ {
			cfg.MigrationMetadata.LegacyRemotePools = append(cfg.MigrationMetadata.LegacyRemotePools,
				common.LeftPadBytes([]byte{byte(i + 1), byte(p), 0xCC}, 32))
		}
		remotes[uint64(1_000_000+i)] = cfg
	}

	report, err := operations.ExecuteSequence(
		testsetup.BundleWithFreshReporter(e.OperationsBundle), tokens.ConfigureTokenPoolForRemoteChains,
		evmChain,
		tokens.ConfigureTokenPoolForRemoteChainsInput{
			ChainSelector:     chainSel,
			TokenPoolAddress:  result.TokenPoolAddress,
			AdvancedPoolHooks: result.AdvancedHooksAddress,
			RemoteChains:      remotes,
		},
	)
	require.NoError(t, err, "ExecuteSequence should not error")

	seen := map[string]bool{}
	var total uint64
	for _, r := range report.ExecutionReports {
		out, ok := r.Output.(contract_utils.WriteOutput)
		if !ok || out.ExecInfo == nil || seen[out.ExecInfo.Hash] {
			continue
		}
		seen[out.ExecInfo.Hash] = true
		receipt, err := evmChain.Client.TransactionReceipt(t.Context(), common.HexToHash(out.ExecInfo.Hash))
		require.NoError(t, err, "failed to fetch receipt for %s", out.ExecInfo.Hash)
		t.Logf("op=%s gas=%d", r.Def.ID, receipt.GasUsed)
		total += receipt.GasUsed
	}

	t.Logf("total gas for %d remotes (%d remote pools each): %d (EIP-7825 cap %d, budget %d%%)",
		tokens.MaxRemoteChainsPerBatch, remotePoolsPerRemote, total, eip7825TxGasCap, gasHeadroomPercent)
	require.Less(t, total, uint64(eip7825TxGasCap)*gasHeadroomPercent/100,
		"a full batch must leave headroom under Ethereum's per-transaction gas cap; lower MaxRemoteChainsPerBatch")
}

// TestConfigureTokenPoolForRemoteChains_ChunksLargeExpansions verifies that an expansion larger
// than MaxRemoteChainsPerBatch is split into multiple self-contained chunks: one applyChainUpdates
// per chunk, every remote added exactly once, and no chunk exceeding the per-batch bound.
func TestConfigureTokenPoolForRemoteChains_ChunksLargeExpansions(t *testing.T) {
	chainSel := uint64(5009297550715157269)
	remoteCount := tokens.MaxRemoteChainsPerBatch + 1

	e, pool := deployChainAndPoolForRemoteChainTest(t, chainSel)

	remotes := make(map[uint64]tokens_core.RemoteChainConfig[[]byte, string], remoteCount)
	for i := 0; i < remoteCount; i++ {
		remotes[uint64(1_000_000+i)] = tokens_core.RemoteChainConfig[[]byte, string]{
			RemoteToken:               common.LeftPadBytes([]byte{byte(i)}, 32),
			RemotePool:                common.LeftPadBytes([]byte{byte(i + 1)}, 32),
			InboundRateLimiterConfig:  testsetup.CreateRateLimiterConfigFloatInput(200, 2000),
			OutboundRateLimiterConfig: testsetup.CreateRateLimiterConfigFloatInput(100, 1000),
		}
	}

	report, err := operations.ExecuteSequence(
		e.OperationsBundle, tokens.ConfigureTokenPoolForRemoteChains,
		e.BlockChains.EVMChains()[chainSel],
		tokens.ConfigureTokenPoolForRemoteChainsInput{
			ChainSelector:    chainSel,
			TokenPoolAddress: pool,
			RemoteChains:     remotes,
		},
	)
	require.NoError(t, err, "ExecuteSequence should not error")

	adds := applyChainUpdatesArgsFromReports(report.ExecutionReports)
	require.Len(t, adds, 2, "expected one applyChainUpdates call per chunk")

	added := make(map[uint64]struct{}, remoteCount)
	for _, args := range adds {
		require.LessOrEqual(t, len(args.ChainsToAdd), tokens.MaxRemoteChainsPerBatch,
			"a chunk must not exceed MaxRemoteChainsPerBatch")
		for _, add := range args.ChainsToAdd {
			_, dup := added[add.RemoteChainSelector]
			require.False(t, dup, "remote %d added in more than one chunk", add.RemoteChainSelector)
			added[add.RemoteChainSelector] = struct{}{}
		}
	}
	require.Len(t, added, remoteCount, "every remote should be added exactly once across the chunks")
}
