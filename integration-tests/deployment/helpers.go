package deployment

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"testing"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/aws/smithy-go/ptr"
	"github.com/ethereum/go-ethereum/common"
	"github.com/gagliardetto/solana-go"
	chain_selectors "github.com/smartcontractkit/chain-selectors"
	"github.com/stretchr/testify/require"

	evm_contract "github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf_deployment "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	bnmERC20Bindings "github.com/smartcontractkit/chainlink-evm/gethwrappers/shared/generated/initial/burn_mint_erc20"
	mcms_types "github.com/smartcontractkit/mcms/types"

	bnmERC20Operations "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/burn_mint_erc20"
	evmrouterops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_2_0/operations/router"
	evmofframpops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_0/operations/offramp"
	evmonrampops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_0/operations/onramp"
	fq163ops "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_6_3/operations/fee_quoter"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/create2_factory"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/operations/committee_verifier"
	sequencesV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/sequences"
	testsetupV2_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/testsetup"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/utils"
	fqops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/fee_quoter"
	offrampops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/offramp"
	rmnremoteops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/rmn_remote"
	routerops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/router"
	mcmsapi "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	"github.com/smartcontractkit/chainlink-ccip/deployment/testhelpers"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	common_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	mcmsreaderapi "github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	ccvadapters "github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/adapters"
	v2changesets "github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/changesets"
	"github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/offchain"
)

func timelockMinDelayForSelector(t *testing.T, selector uint64) *big.Int {
	t.Helper()

	family, err := chain_selectors.GetSelectorFamily(selector)
	require.NoError(t, err)

	// The Solana timelock requires scheduled_time > current_time, so a zero delay is invalid.
	if family == chain_selectors.FamilySolana {
		return big.NewInt(1)
	}
	return big.NewInt(0)
}

func DeployMCMS(t *testing.T, e *cldf_deployment.Environment, selector uint64, qualifiers []string) {
	dReg := mcmsapi.GetRegistry()
	version := semver.MustParse("1.6.0")
	cs := mcmsapi.DeployMCMS(dReg, nil)
	fcs := mcmsapi.FinalizeDeployMCMS(dReg, nil)
	for _, qualifier := range qualifiers {
		output, err := cs.Apply(*e, mcmsapi.MCMSDeploymentConfig{
			AdapterVersion: version,
			MCMS:           testhelpers.MCMSInputForQualifier(qualifier),
			Chains: map[uint64]mcmsapi.MCMSDeploymentConfigPerChain{
				selector: {
					Canceller:        testhelpers.SingleGroupMCMS(),
					Bypasser:         testhelpers.SingleGroupMCMS(),
					Proposer:         testhelpers.SingleGroupMCMS(),
					TimelockMinDelay: timelockMinDelayForSelector(t, selector),
					Qualifier:        ptr.String(qualifier),
				},
			},
		})
		require.NoError(t, err)
		require.Greater(t, len(output.Reports), 0)
		if len(output.MCMSTimelockProposals) > 0 {
			testhelpers.ProcessTimelockProposals(t, *e, output.MCMSTimelockProposals, false)
		}
		require.NoError(t, output.DataStore.Merge(e.DataStore))
		e.DataStore = output.DataStore.Seal()
		finalizeOutput, err := fcs.Apply(*e, mcmsapi.MCMSDeploymentConfig{
			AdapterVersion: version,
			Chains: map[uint64]mcmsapi.MCMSDeploymentConfigPerChain{
				selector: {
					Canceller:        testhelpers.SingleGroupMCMS(),
					Bypasser:         testhelpers.SingleGroupMCMS(),
					Proposer:         testhelpers.SingleGroupMCMS(),
					TimelockMinDelay: timelockMinDelayForSelector(t, selector),
					Qualifier:        ptr.String(qualifier),
				},
			},
		})
		require.NoError(t, err)
		require.Greater(t, len(finalizeOutput.Reports), 0)
		require.NoError(t, finalizeOutput.DataStore.Merge(e.DataStore))
		e.DataStore = finalizeOutput.DataStore.Seal()
	}
}

func SolanaTransferOwnership(t *testing.T, e *cldf_deployment.Environment, selector uint64) {
	chain := e.BlockChains.SolanaChains()[selector]
	timelockSigner, err := utils.GetTimelockSignerPDA(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		common_utils.CLLQualifier,
	)
	require.NoError(t, err)
	mcmSigner, err := utils.GetMCMSignerPDA(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		common_utils.ProposerManyChainMultisig,
		common_utils.CLLQualifier,
	)
	require.NoError(t, err)
	err = utils.FundSolanaAccounts(
		t.Context(),
		[]solana.PublicKey{chain.DeployerKey.PublicKey()},
		100,
		chain.Client,
	)
	require.NoError(t, err)
	err = utils.FundFromDeployerKey(
		chain,
		[]solana.PublicKey{timelockSigner, mcmSigner},
		10,
	)
	require.NoError(t, err)
	mcmsInput := mcmsapi.TransferOwnershipInput{
		ChainInputs: []mcmsapi.TransferOwnershipPerChainInput{
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(routerops.ContractType),
						Version: routerops.Version,
					},
				},
				CurrentOwner:  chain.DeployerKey.PublicKey().String(),
				ProposedOwner: timelockSigner.String(),
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(offrampops.ContractType),
						Version: offrampops.Version,
					},
				},
				CurrentOwner:  chain.DeployerKey.PublicKey().String(),
				ProposedOwner: timelockSigner.String(),
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(fqops.ContractType),
						Version: fqops.Version,
					},
				},
				CurrentOwner:  chain.DeployerKey.PublicKey().String(),
				ProposedOwner: timelockSigner.String(),
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(rmnremoteops.ContractType),
						Version: rmnremoteops.Version,
					},
				},
				CurrentOwner:  chain.DeployerKey.PublicKey().String(),
				ProposedOwner: timelockSigner.String(),
			},
		},
		AdapterVersion: semver.MustParse("1.6.0"),
		MCMS: mcms.Input{
			OverridePreviousRoot: false,
			ValidUntil:           3759765795,
			TimelockAction:       mcms_types.TimelockActionSchedule,
			Qualifier:            common_utils.CLLQualifier,
			Description:          "Transfer ownership test",
		},
	}

	transferOutput, err := mcmsapi.TransferOwnershipChangeset(mcmsapi.GetTransferOwnershipRegistry(), mcmsreaderapi.GetRegistry()).Apply(*e, mcmsInput)
	require.NoError(t, err)
	require.Greater(t, len(transferOutput.Reports), 0)
	require.Equal(t, 1, len(transferOutput.MCMSTimelockProposals))

	testhelpers.ProcessTimelockProposals(t, *e, transferOutput.MCMSTimelockProposals, false)
	// router verify
	program := datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		routerops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, timelockSigner, routerops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
	// offramp verify
	program = datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		offrampops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, timelockSigner, offrampops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
	// fee quoter verify
	program = datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		fqops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, timelockSigner, fqops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
	// rmn remote verify
	program = datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		rmnremoteops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, timelockSigner, rmnremoteops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
}

func SolanaTransferMCMSContracts(t *testing.T, e *cldf_deployment.Environment, selector uint64, qualifier string, testTransferBack bool) {
	chain := e.BlockChains.SolanaChains()[selector]
	timelockSigner, err := utils.GetTimelockSignerPDA(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		qualifier,
	)
	require.NoError(t, err)
	mcmSigner, err := utils.GetMCMSignerPDA(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		common_utils.ProposerManyChainMultisig,
		qualifier,
	)
	require.NoError(t, err)
	err = utils.FundSolanaAccounts(
		t.Context(),
		[]solana.PublicKey{chain.DeployerKey.PublicKey()},
		100,
		chain.Client,
	)
	require.NoError(t, err)
	err = utils.FundFromDeployerKey(
		chain,
		[]solana.PublicKey{timelockSigner, mcmSigner},
		10,
	)
	require.NoError(t, err)
	mcmsRefs := utils.GetAllMCMS(
		chain,
		qualifier,
		e.DataStore.Addresses().Filter(),
	)
	mcmsInput := mcmsapi.TransferOwnershipInput{
		ChainInputs: []mcmsapi.TransferOwnershipPerChainInput{
			{
				ChainSelector: chain.Selector,
				ContractRef:   mcmsRefs,
				CurrentOwner:  chain.DeployerKey.PublicKey().String(),
				ProposedOwner: timelockSigner.String(),
			},
		},
		AdapterVersion: semver.MustParse("1.6.0"),
		MCMS: mcms.Input{
			OverridePreviousRoot: false,
			ValidUntil:           3759765795,
			TimelockAction:       mcms_types.TimelockActionSchedule,
			Qualifier:            qualifier,
			Description:          "Transfer ownership test",
		},
	}

	transferOutput, err := mcmsapi.TransferOwnershipChangeset(mcmsapi.GetTransferOwnershipRegistry(), mcmsreaderapi.GetRegistry()).Apply(*e, mcmsInput)
	require.NoError(t, err)
	require.Greater(t, len(transferOutput.Reports), 0)
	require.Equal(t, 1, len(transferOutput.MCMSTimelockProposals))

	testhelpers.ProcessTimelockProposals(t, *e, transferOutput.MCMSTimelockProposals, false)
	if testTransferBack {
		mcmsRefs = mcmsRefs[len(mcmsRefs)-4:] // get only mcms refs
		// transfer back to mcmSigner
		mcmsInputBack := mcmsapi.TransferOwnershipInput{
			ChainInputs: []mcmsapi.TransferOwnershipPerChainInput{
				{
					ChainSelector: chain.Selector,
					ContractRef:   mcmsRefs,
					CurrentOwner:  timelockSigner.String(),
					ProposedOwner: chain.DeployerKey.PublicKey().String(),
				},
			},
			AdapterVersion: semver.MustParse("1.6.0"),
			MCMS: mcms.Input{
				OverridePreviousRoot: false,
				ValidUntil:           3759765795,
				TimelockAction:       mcms_types.TimelockActionSchedule,
				Qualifier:            qualifier,
				Description:          "Transfer ownership back test",
			},
		}
		transferBackOutput, err := mcmsapi.TransferOwnershipChangeset(mcmsapi.GetTransferOwnershipRegistry(), mcmsreaderapi.GetRegistry()).Apply(*e, mcmsInputBack)
		require.NoError(t, err)
		require.Greater(t, len(transferBackOutput.Reports), 0)
		require.Equal(t, 1, len(transferBackOutput.MCMSTimelockProposals))

		testhelpers.ProcessTimelockProposals(t, *e, transferBackOutput.MCMSTimelockProposals, false)

		acceptBackOutput, err := mcmsapi.AcceptOwnershipChangeset(mcmsapi.GetTransferOwnershipRegistry(), mcmsreaderapi.GetRegistry()).Apply(*e, mcmsInputBack)
		require.NoError(t, err)
		require.Greater(t, len(acceptBackOutput.Reports), 0)
		require.Equal(t, 0, len(acceptBackOutput.MCMSTimelockProposals))
	}
}

func EVMTransferOwnership(t *testing.T, e *cldf_deployment.Environment, selector uint64) {
	chain := e.BlockChains.EVMChains()[selector]
	timelockAddrs := make(map[uint64]string)
	for _, addrRef := range e.DataStore.Addresses().Filter() {
		// Qualifier-scoped on purpose: the datastore also holds the UltraFastCurse RBACTimelock, and
		// an unqualified match would let it win this loop and become the proposed owner.
		if addrRef.Type == datastore.ContractType(common_utils.RBACTimelock) &&
			addrRef.Qualifier == common_utils.CLLQualifier {
			timelockAddrs[addrRef.ChainSelector] = addrRef.Address
		}
	}

	// Add the timelock as an authorized caller (price updater) on the FeeQuoter.
	// This must happen while the deployer is still the owner (before ownership transfer).
	// The FeeQuoter's updatePrices requires msg.sender to be in the authorizedCallers set.
	if timelockAddr, ok := timelockAddrs[selector]; ok {
		for _, addrRef := range e.DataStore.Addresses().Filter(
			datastore.AddressRefByChainSelector(selector),
			datastore.AddressRefByType(datastore.ContractType(fq163ops.ContractType)),
		) {
			fq, err := fq163ops.NewFeeQuoterContract(common.HexToAddress(addrRef.Address), chain.Client)
			require.NoError(t, err, "failed to create FeeQuoter contract instance")
			tx, err := fq.ApplyAuthorizedCallerUpdates(chain.DeployerKey, fq163ops.AuthorizedCallerArgs{
				AddedCallers: []common.Address{common.HexToAddress(timelockAddr)},
			})
			require.NoError(t, err, "failed to add timelock as FeeQuoter price updater")
			_, err = chain.Confirm(tx)
			require.NoError(t, err, "failed to confirm FeeQuoter authorized caller update")
			t.Logf("Added timelock %s as authorized caller on FeeQuoter %s", timelockAddr, addrRef.Address)
		}
	}

	mcmsInput := mcmsapi.TransferOwnershipInput{
		ChainInputs: []mcmsapi.TransferOwnershipPerChainInput{
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(fq163ops.ContractType),
						Version: fq163ops.Version,
					},
				},
				ProposedOwner: timelockAddrs[chain.Selector],
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(evmrouterops.ContractType),
						Version: evmrouterops.Version,
					},
				},
				ProposedOwner: timelockAddrs[chain.Selector],
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(evmofframpops.ContractType),
						Version: evmofframpops.Version,
					},
				},
				ProposedOwner: timelockAddrs[chain.Selector],
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(evmonrampops.ContractType),
						Version: evmonrampops.Version,
					},
				},
				ProposedOwner: timelockAddrs[chain.Selector],
			},
		},
		AdapterVersion: semver.MustParse("1.6.0"),
		MCMS: mcms.Input{
			OverridePreviousRoot: false,
			ValidUntil:           3759765795,
			TimelockAction:       mcms_types.TimelockActionSchedule,
			Qualifier:            common_utils.CLLQualifier,
			Description:          "Transfer ownership test",
		},
	}
	transferOutput, err := mcmsapi.TransferOwnershipChangeset(mcmsapi.GetTransferOwnershipRegistry(), mcmsreaderapi.GetRegistry()).Apply(*e, mcmsInput)
	require.NoError(t, err)
	require.Greater(t, len(transferOutput.Reports), 0)
	require.Equal(t, 1, len(transferOutput.MCMSTimelockProposals))
	testhelpers.ProcessTimelockProposals(t, *e, transferOutput.MCMSTimelockProposals, false)
}

func MergeAddresses(t *testing.T, env *cldf_deployment.Environment, ds datastore.MutableDataStore) {
	t.Helper()

	if ds != nil {
		require.NoError(t, ds.Merge(env.DataStore))
		env.DataStore = ds.Seal()
	}
}

func NewDefaultDeploymentConfigForSolana(version *semver.Version) mcmsapi.ContractDeploymentConfigPerChain {
	return mcmsapi.ContractDeploymentConfigPerChain{
		Version:                      version,
		MaxFeeJuelsPerMsg:            big.NewInt(0).Mul(big.NewInt(200), big.NewInt(1e18)),
		TokenPriceStalenessThreshold: uint32(24 * 60 * 60),
		NativeTokenPremiumMultiplier: 1e18, // 1.0 ETH
		LinkPremiumMultiplier:        9e17, // 0.9 ETH
		TokenPrivKey:                 solana.NewWallet().PrivateKey.String(),
		TokenDecimals:                9,
	}
}

func NewDefaultDeploymentConfigForEVM(version *semver.Version) mcmsapi.ContractDeploymentConfigPerChain {
	return mcmsapi.ContractDeploymentConfigPerChain{
		Version:                                 version,
		MaxFeeJuelsPerMsg:                       big.NewInt(0).Mul(big.NewInt(200), big.NewInt(1e18)),
		TokenPriceStalenessThreshold:            uint32(24 * 60 * 60),
		NativeTokenPremiumMultiplier:            1e18, // 1.0 ETH
		LinkPremiumMultiplier:                   9e17, // 0.9 ETH
		PermissionLessExecutionThresholdSeconds: uint32((20 * time.Minute).Seconds()),
		GasForCallExactCheck:                    uint16(5000),
		TokenDecimals:                           18,
	}
}

// LaneCommitteeQualifier is the committee verifier qualifier deployed by
// testsetupV2_0_0.CreateBasicContractParams, which the 2.0 lane helpers below configure.
const LaneCommitteeQualifier = "alpha"

// NewLaneTopologyForV2 builds a single-NOP topology covering every given chain under
// LaneCommitteeQualifier, signing with signer. It is the minimum
// ConfigureChainsForLanesFromTopology needs to derive a signature quorum; supplying the
// signer address inline keeps the changeset from reaching for Job Distributor.
func NewLaneTopologyForV2(signer string, chainSelectors ...uint64) *offchain.EnvironmentTopology {
	chainConfigs := make(map[string]offchain.ChainCommitteeConfig, len(chainSelectors))
	for _, sel := range chainSelectors {
		chainConfigs[strconv.FormatUint(sel, 10)] = offchain.ChainCommitteeConfig{
			NOPAliases: []string{"nop-1"},
			Threshold:  1,
		}
	}
	return &offchain.EnvironmentTopology{
		NOPTopology: &offchain.NOPTopology{
			NOPs: []offchain.NOPConfig{
				{Alias: "nop-1", SignerAddressByFamily: map[string]string{chain_selectors.FamilyEVM: signer}},
			},
			Committees: map[string]offchain.CommitteeConfig{
				LaneCommitteeQualifier: {
					Qualifier:    LaneCommitteeQualifier,
					ChainConfigs: chainConfigs,
				},
			},
		},
	}
}

// NewLaneOverridesForV2 pins the lane's CCVs to the committee verifier deployed under
// LaneCommitteeQualifier. Without it the changeset auto-resolves CCVs under the "default"
// qualifier, which CreateBasicContractParams does not deploy.
//
// It also supplies a USDPerUnitGas: ConfigureChainForLanes refuses to configure a lane whose
// FeeQuoter has no gas price for the destination, so a lane built without one would fail the
// gas-price preflight.
func NewLaneOverridesForV2(chainSelector uint64) *v2changesets.ChainOverrides {
	verifier := []datastore.AddressRef{
		{
			ChainSelector: chainSelector,
			Type:          datastore.ContractType(committee_verifier.ContractType),
			Version:       committee_verifier.Version,
			Qualifier:     LaneCommitteeQualifier,
		},
	}
	return &v2changesets.ChainOverrides{
		RemoteChainCfg: v2changesets.PartialRemoteChainConfig{
			DefaultInboundCCVs:  verifier,
			DefaultOutboundCCVs: verifier,
			FeeQuoterDestChainConfig: ccvadapters.FeeQuoterDestChainConfigOverrides{
				USDPerUnitGas: big.NewInt(1e18),
			},
		},
	}
}

func NewDefaultInputForMCMS(desc string, overrides ...func(*mcms.Input)) mcms.Input {
	in := mcms.Input{
		OverridePreviousRoot: false,
		ValidUntil:           math.MaxUint32,
		TimelockAction:       mcms_types.TimelockActionSchedule,
		Qualifier:            common_utils.CLLQualifier,
		Description:          desc,
	}
	for _, override := range overrides {
		override(&in)
	}
	return in
}

func DeployChainContractsV2_0_0(t *testing.T, e *cldf_deployment.Environment, cumulativeDS *datastore.MemoryDataStore, chainSel uint64) {
	t.Helper()

	create2FactoryRef, err := evm_contract.MaybeDeployContract(
		e.OperationsBundle, create2_factory.Deploy, e.BlockChains.EVMChains()[chainSel],
		evm_contract.DeployInput[create2_factory.ConstructorArgs]{
			TypeAndVersion: cldf_deployment.NewTypeAndVersion(create2_factory.ContractType, *create2_factory.Version),
			ChainSelector:  chainSel,
			Args: create2_factory.ConstructorArgs{
				AllowList: []common.Address{e.BlockChains.EVMChains()[chainSel].DeployerKey.From},
			},
		},
		nil,
	)
	require.NoError(t, err)

	chainReport, err := operations.ExecuteSequence(
		e.OperationsBundle,
		sequencesV2_0_0.DeployChainContracts,
		e.BlockChains.EVMChains()[chainSel],
		sequencesV2_0_0.DeployChainContractsInput{
			ChainSelector:  chainSel,
			CREATE2Factory: common.HexToAddress(create2FactoryRef.Address),
			ContractParams: testsetupV2_0_0.CreateBasicContractParams(),
			// The RMN is always deployed with the Ultra Fast Curse MCMS timelock as its curse admin,
			// so the sequence requires that ref to be resolvable.
			ExistingAddresses: testsetupV2_0_0.UltraFastCurseMCMSRefs(chainSel),
			DeployerKeyOwned:  true,
		},
	)
	require.NoError(t, err)

	for _, addr := range chainReport.Output.Addresses {
		require.NoError(t, cumulativeDS.Addresses().Add(addr))
	}
}

func RequireBigIntsEqual(t *testing.T, want, got *big.Int, msg string) {
	t.Helper()
	require.NotNil(t, got, msg)
	require.Zero(t, want.Cmp(got), "%s: want %s got %s", msg, want.String(), got.String())
}

// RequireBigIntsApprox asserts |want-got| <= tolerance. Used for rate-limit values where GenerateTPRLConfigs'
// float64 x1.1 premium introduces sub-token rounding noise that differs across pool-version code paths.
func RequireBigIntsApprox(t *testing.T, want, got *big.Int, tolerance int64, msg string) {
	t.Helper()
	require.NotNil(t, got, msg)
	diff := new(big.Int).Abs(new(big.Int).Sub(want, got))
	require.LessOrEqualf(t, diff.Cmp(big.NewInt(tolerance)), 0, "%s: want ~%s got %s (diff %s > tolerance %d)", msg, want, got, diff, tolerance)
}

func NewRandHex(t *testing.T, nBytes int) string {
	t.Helper()
	data := make([]byte, nBytes)
	_, err := rand.Read(data)
	require.NoError(t, err)
	return hex.EncodeToString(data)
}

func DeployBurnMintPoolEVM(t *testing.T, env *cldf_deployment.Environment, selector uint64, version *semver.Version, token common.Address) datastore.AddressRef {
	t.Helper()

	poolQualifier := "Pool-" + NewRandHex(t, 32)
	poolType := common_utils.BurnMintTokenPool.String()

	output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: version,
		MCMS:                NewDefaultInputForMCMS(fmt.Sprintf("Deploy %s", poolQualifier)),
		TokenExpansionInputPerChain: map[uint64]tokensapi.TokenExpansionInputPerChain{
			selector: {
				TokenPoolVersion: version,
				DeployTokenPoolInput: &tokensapi.DeployTokenPoolInput{
					TokenRef:           &datastore.AddressRef{Address: token.Hex()},
					TokenPoolQualifier: poolQualifier,
					PoolType:           poolType,
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)
	testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

	dsFilter := datastore.AddressRef{ChainSelector: selector, Qualifier: poolQualifier, Type: datastore.ContractType(poolType)}
	ref, err := datastore_utils.FindAndFormatRef(env.DataStore, dsFilter, selector, datastore_utils.FullRef)
	require.NoError(t, err)

	return ref
}

func DeployBurnMintTokenEVM(t *testing.T, env *cldf_deployment.Environment, selector uint64, admin string) *bnmERC20Bindings.BurnMintERC20 {
	t.Helper()

	chain, ok := env.BlockChains.EVMChains()[selector]
	require.True(t, ok)

	symbol := "Token-" + NewRandHex(t, 32)
	output, err := tokensapi.TokenExpansion().Apply(*env, tokensapi.TokenExpansionInput{
		ChainAdapterVersion: common_utils.Version_1_0_0,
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
					Type:          bnmERC20Operations.ContractType,
				},
			},
		},
	})
	require.NoError(t, err)
	MergeAddresses(t, env, output.DataStore)
	testhelpers.ProcessTimelockProposals(t, *env, output.MCMSTimelockProposals, false)

	dsFilter := datastore.AddressRef{ChainSelector: selector, Qualifier: symbol, Type: datastore.ContractType(bnmERC20Operations.ContractType)}
	ref, err := datastore_utils.FindAndFormatRef(env.DataStore, dsFilter, selector, datastore_utils.FullRef)
	require.NoError(t, err)

	require.True(t, common.IsHexAddress(ref.Address))
	token, err := bnmERC20Bindings.NewBurnMintERC20(common.HexToAddress(ref.Address), chain.Client)
	require.NoError(t, err)

	return token
}

// CurrentBlockEVM returns the latest block number on the given EVM chain. The simulated backend
// mines exactly one block per transaction, so an unchanged block number across an Apply
// proves no transaction was sent.
func CurrentBlockEVM(t *testing.T, e *cldf_deployment.Environment, sel uint64) uint64 {
	t.Helper()
	chain, ok := e.BlockChains.EVMChains()[sel]
	require.True(t, ok, "chain selector %d not found in environment", sel)
	header, err := chain.Client.HeaderByNumber(t.Context(), nil)
	require.NoError(t, err)
	return header.Number.Uint64()
}

// SeedUltraFastCurseMCMS registers an Ultra Fast Curse RBACTimelock ref for every EVM chain in the
// environment.
//
// Chain-contract deploys use that timelock as the RMN's curse admin and fail without it. These test
// flows deploy contracts before any MCMS exists, so the ref is seeded rather than deployed: the
// address is only ever passed as a constructor argument, never called.
func SeedUltraFastCurseMCMS(t *testing.T, e *cldf_deployment.Environment) {
	t.Helper()
	selectors := make([]uint64, 0)
	for sel := range e.BlockChains.EVMChains() {
		selectors = append(selectors, sel)
	}
	ds, err := testsetupV2_0_0.WithUltraFastCurseMCMS(e.DataStore, selectors...)
	require.NoError(t, err, "failed to seed UltraFastCurse MCMS timelock refs")
	e.DataStore = ds
}

// ReadRemotePools returns the remote pools (raw on-chain bytes) that the pool at poolRef on chain sel
// lists for remoteSel. It reads through the pool's registered TokenPoolMigrator adapter, so it works
// for any chain family and pool version. tokenRef identifies the pool's token for families whose pool
// address does not (e.g. Solana, where a pool program is shared across mints); pass an empty ref when
// the adapter can derive the token from the pool (e.g. EVM).
func ReadRemotePools(t *testing.T, e *cldf_deployment.Environment, sel uint64, poolRef, tokenRef datastore.AddressRef, remoteSel uint64) [][]byte {
	t.Helper()
	adapter, _, fullPoolRef, fullTokenRef, err := tokensapi.ResolveAdapterAndRefs(*e, tokensapi.GetTokenAdapterRegistry(), sel, poolRef, tokenRef)
	require.NoError(t, err)
	migrator, ok := adapter.(tokensapi.TokenPoolMigrator)
	require.True(t, ok, "adapter for pool %s on chain %d does not implement TokenPoolMigrator", datastore_utils.SprintRef(poolRef), sel)
	poolBytes, err := adapter.AddressRefToBytes(fullPoolRef)
	require.NoError(t, err)
	tokenBytes, err := adapter.AddressRefToBytes(fullTokenRef)
	require.NoError(t, err)
	remotes, err := migrator.GetRemotePools(*e, sel, poolBytes, tokenBytes, remoteSel)
	require.NoError(t, err)
	return remotes
}

// BytesToAddressesEVM converts raw on-chain address bytes (e.g. from ReadRemotePools) to EVM
// addresses. Values that are left-padded to 32 bytes are handled: the right-most 20 bytes are used.
func BytesToAddressesEVM(raw [][]byte) []common.Address {
	out := make([]common.Address, 0, len(raw))
	for _, r := range raw {
		out = append(out, common.BytesToAddress(r))
	}
	return out
}

// FindFullRef returns the single datastore ref on chain sel matching filter (its chain selector is set
// to sel), failing the test if there is not exactly one match.
func FindFullRef(t *testing.T, e *cldf_deployment.Environment, sel uint64, filter datastore.AddressRef) datastore.AddressRef {
	t.Helper()
	filter.ChainSelector = sel
	ref, err := datastore_utils.FindAndFormatRef(e.DataStore, filter, sel, datastore_utils.FullRef)
	require.NoError(t, err)
	return ref
}
