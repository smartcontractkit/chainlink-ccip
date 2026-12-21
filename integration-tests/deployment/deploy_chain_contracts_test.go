package deployment

import (
	"context"
	"math/big"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/gagliardetto/solana-go"
	chain_selectors "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	mcms_types "github.com/smartcontractkit/mcms/types"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/utils"
	soladaptersV1_0_0 "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_0_0/adapters"
	fqops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/fee_quoter"
	offrampops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/offramp"
	rmnremoteops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/rmn_remote"
	routerops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/router"
	solsequences "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/sequences"
	mcmsapi "github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	feesapi "github.com/smartcontractkit/chainlink-ccip/deployment/fees"
	"github.com/smartcontractkit/chainlink-ccip/deployment/testhelpers"
	tokensapi "github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	common_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	mcmsreaderapi "github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
)

var (
	solanaResolverOnce sync.Once
	solanaProgramsOnce sync.Once
	solanaProgramsDir  string
	solanaProgramsErr  error
)

// registerLegacySolanaResolvers registers the legacy (v1.6) Solana family-keyed resolvers for the
// integration-test binary. They are no longer registered by their package inits; the v2
// implementations in chainlink-ccip-solana are canonical. Each registerer panics on a duplicate, so
// this is idempotent per process. Tests that need a resolver without calling PreloadSolanaEnvironment
// (e.g. TestTryNormalizeAddressRef) must call this directly.
func registerLegacySolanaResolvers() {
	solanaResolverOnce.Do(func() {
		tokensapi.GetTokenAdapterRegistry().RegisterTokenRefResolver(chain_selectors.FamilySolana, &solsequences.SolanaAdapter{})
		feesapi.GetRegistry().RegisterFeeResolver(chain_selectors.FamilySolana, &soladaptersV1_0_0.SolanaFeeResolver{})
		mcmsapi.GetAddressNormalizerRegistry().RegisterAddressNormalizer(chain_selectors.FamilySolana, &soladaptersV1_0_0.SolanaAddressNormalizer{})
	})
}

func TestDeployChainContracts_Apply(t *testing.T) {
	t.Parallel()
	programsPath, ds, err := PreloadSolanaEnvironment(t, chain_selectors.SOLANA_MAINNET.Selector)
	require.NoError(t, err, "Failed to set up Solana environment")
	require.NotNil(t, ds, "Datastore should be created")

	e, err := environment.New(t.Context(),
		environment.WithSolanaContainer(t, []uint64{chain_selectors.SOLANA_MAINNET.Selector}, programsPath, solanaProgramIDs),
	)
	require.NoError(t, err, "Failed to create test environment")
	require.NotNil(t, e, "Environment should be created")

	e.DataStore = ds.Seal() // Add preloaded contracts to env datastore
	mint, _ := solana.NewRandomPrivateKey()

	dReg := mcmsapi.GetRegistry()
	version := semver.MustParse("1.6.0")
	SeedUltraFastCurseMCMS(t, e)
	_, err = mcmsapi.DeployContracts(dReg).Apply(*e, mcmsapi.ContractDeploymentConfig{
		MCMS: mcms.Input{},
		Chains: map[uint64]mcmsapi.ContractDeploymentConfigPerChain{
			chain_selectors.SOLANA_MAINNET.Selector: {
				Version: version,
				// LINK TOKEN CONFIG
				// token private key used to deploy the LINK token. Solana: base58 encoded private key
				TokenPrivKey: mint.String(),
				// token decimals used to deploy the LINK token
				TokenDecimals: 9,
				// FEE QUOTER CONFIG
				MaxFeeJuelsPerMsg: big.NewInt(0).Mul(big.NewInt(200), big.NewInt(1e18)),
				// OFFRAMP CONFIG
				PermissionLessExecutionThresholdSeconds: uint32((20 * time.Minute).Seconds()),
			},
		},
	})
	require.NoError(t, err, "Failed to apply DeployChainContracts changeset")

	DeployMCMS(t, e, chain_selectors.SOLANA_MAINNET.Selector, []string{common_utils.CLLQualifier, common_utils.RMNTimelockQualifier})
	SolanaTransferMCMSContracts(t, e, chain_selectors.SOLANA_MAINNET.Selector, common_utils.CLLQualifier, true)
	SolanaTransferOwnership(t, e, chain_selectors.SOLANA_MAINNET.Selector)
	// Transfer from one qualifier to another
	fromQualifier := common_utils.CLLQualifier
	toQualifier := common_utils.RMNTimelockQualifier
	chain := e.BlockChains.SolanaChains()[chain_selectors.SOLANA_MAINNET.Selector]
	fromTimelockSigner, err := utils.GetTimelockSignerPDA(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		fromQualifier)
	require.NoError(t, err)
	toTimelockSigner, err := utils.GetTimelockSignerPDA(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		toQualifier)
	require.NoError(t, err)
	toMcmSigner, err := utils.GetMCMSignerPDA(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		common_utils.ProposerManyChainMultisig,
		toQualifier,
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
		[]solana.PublicKey{toTimelockSigner, toMcmSigner},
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
				CurrentOwner:  fromTimelockSigner.String(),
				ProposedOwner: toTimelockSigner.String(),
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(offrampops.ContractType),
						Version: offrampops.Version,
					},
				},
				CurrentOwner:  fromTimelockSigner.String(),
				ProposedOwner: toTimelockSigner.String(),
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(fqops.ContractType),
						Version: fqops.Version,
					},
				},
				CurrentOwner:  fromTimelockSigner.String(),
				ProposedOwner: toTimelockSigner.String(),
			},
			{
				ChainSelector: chain.Selector,
				ContractRef: []datastore.AddressRef{
					{
						Type:    datastore.ContractType(rmnremoteops.ContractType),
						Version: rmnremoteops.Version,
					},
				},
				CurrentOwner:  fromTimelockSigner.String(),
				ProposedOwner: toTimelockSigner.String(),
			},
		},
		AdapterVersion: semver.MustParse("1.6.0"),
		MCMS: mcms.Input{
			OverridePreviousRoot: false,
			ValidUntil:           3759765795,
			TimelockAction:       mcms_types.TimelockActionSchedule,
			Qualifier:            fromQualifier,
			Description:          "Transfer ownership test",
		},
	}

	transferOutput, err := mcmsapi.TransferOwnershipChangeset(mcmsapi.GetTransferOwnershipRegistry(), mcmsreaderapi.GetRegistry()).Apply(*e, mcmsInput)
	require.NoError(t, err)
	require.Greater(t, len(transferOutput.Reports), 0)
	require.Equal(t, 1, len(transferOutput.MCMSTimelockProposals))
	testhelpers.ProcessTimelockProposals(t, *e, transferOutput.MCMSTimelockProposals, false)

	mcmsInput.MCMS.Qualifier = toQualifier

	acceptOutput, err := mcmsapi.AcceptOwnershipChangeset(mcmsapi.GetTransferOwnershipRegistry(), mcmsreaderapi.GetRegistry()).Apply(*e, mcmsInput)
	require.NoError(t, err)
	require.Greater(t, len(acceptOutput.Reports), 0)
	require.Equal(t, 1, len(acceptOutput.MCMSTimelockProposals))

	testhelpers.ProcessTimelockProposals(t, *e, acceptOutput.MCMSTimelockProposals, false)
	// router verify
	program := datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		routerops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, toTimelockSigner, routerops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
	// offramp verify
	program = datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		offrampops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, toTimelockSigner, offrampops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
	// fee quoter verify
	program = datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		fqops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, toTimelockSigner, fqops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
	// rmn remote verify
	program = datastore_utils.GetAddressRef(
		e.DataStore.Addresses().Filter(),
		chain.Selector,
		rmnremoteops.ContractType,
		common_utils.Version_1_6_0,
		"",
	)
	require.Equal(t, toTimelockSigner, rmnremoteops.GetAuthority(chain, solana.MustPublicKeyFromBase58(program.Address)))
}

var solanaProgramIDs = map[string]string{
	"ccip_router":               "Ccip842gzYHhvdDkSyi2YVCoAWPbYJoApMFzSxQroE9C",
	"test_token_pool":           "JuCcZ4smxAYv9QHJ36jshA7pA3FuQ3vQeWLUeAtZduJ",
	"burnmint_token_pool":       "41FGToCmdaWa1dgZLKFAjvmx6e6AjVTX7SVRibvsMGVB",
	"lockrelease_token_pool":    "8eqh8wppT9c5rw4ERqNCffvU6cNFJWff9WmkcYtmGiqC",
	"fee_quoter":                "FeeQPGkKDeRV1MgoYfMH6L8o3KeuYjwUZrgn4LRKfjHi",
	"test_ccip_receiver":        "EvhgrPhTDt4LcSPS2kfJgH6T6XWZ6wT3X9ncDGLT1vui",
	"ccip_offramp":              "offqSMQWgQud6WJz694LRzkeN5kMYpCHTpXQr3Rkcjm",
	"mcm":                       "5vNJx78mz7KVMjhuipyr9jKBKcMrKYGdjGkgE4LUmjKk",
	"timelock":                  "DoajfR5tK24xVw51fWcawUZWhAXD8yrBJVacc13neVQA",
	"access_controller":         "6KsN58MTnRQ8FfPaXHiFPPFGDRioikj9CdPvPxZJdCjb",
	"external_program_cpi_stub": "2zZwzyptLqwFJFEFxjPvrdhiGpH9pJ3MfrrmZX6NTKxm",
	"rmn_remote":                "RmnXLft1mSEwDgMKu2okYuHkiazxntFFcZFrrcXxYg7",
	"cctp_token_pool":           "CCiTPESGEevd7TBU8EGBKrcxuRq7jx3YtW6tPidnscaZ",
}

var solanaContracts = map[string]datastore.ContractType{
	"ccip_router":            datastore.ContractType(routerops.ContractType),
	"fee_quoter":             datastore.ContractType(fqops.ContractType),
	"ccip_offramp":           datastore.ContractType(offrampops.ContractType),
	"rmn_remote":             datastore.ContractType(rmnremoteops.ContractType),
	"mcm":                    datastore.ContractType(utils.McmProgramType),
	"timelock":               datastore.ContractType(utils.TimelockProgramType),
	"access_controller":      datastore.ContractType(utils.AccessControllerProgramType),
	"burnmint_token_pool":    datastore.ContractType(common_utils.BurnMintTokenPool),
	"lockrelease_token_pool": datastore.ContractType(common_utils.LockReleaseTokenPool),
	"test_ccip_receiver":     datastore.ContractType("TestReceiver"),
}

func cachedSolanaProgramsDir() (string, error) {
	solanaProgramsOnce.Do(func() {
		dir, err := os.MkdirTemp("", "solana-ccip-programs-*")
		if err != nil {
			solanaProgramsErr = err
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err = utils.DownloadSolanaCCIPProgramArtifacts(ctx, dir, utils.VersionToShortCommitSHA[utils.VersionSolanaV1_6_0]); err != nil {
			_ = os.RemoveAll(dir)
			solanaProgramsErr = err
			return
		}
		solanaProgramsDir = dir
	})
	return solanaProgramsDir, solanaProgramsErr
}

func PreloadSolanaEnvironment(t *testing.T, chainSelector uint64) (string, *datastore.MemoryDataStore, error) {
	// NOTE: each chain usually has only one token admin registry, so there should only be one
	// way to resolve that contract and hence one TokenAdminRegistryManager registration per chain
	// family regardless of version. Registering multiple implementations is strongly discouraged
	// because then the implementation that will be used depends on the order that Go decides to
	// run the init() functions for each import, so there could be ambiguity as to which implementation
	// is actually used. Previously, Solana had one TokenAdminRegistryManager which was registered in
	// chains/solana/deployment/v1_0_0/adapters/init.go, but now the Solana v2 tooling re-registers a
	// TokenAdminRegistryManager in the chainlink-ccip-solana repo causing a conflict whenever these
	// two repos are imported into the same project. To fix this, we've made the chainlink-ccip-solana
	// repo's TokenAdminRegistryManager implementation the canonical one, and removed the side-effect
	// registration from this repo. Given that we can't import chainlink-ccip-solana into this repo
	// (circular dependency), we need to explicitly register the Solana v1 TokenAdminRegistryManager
	// implementation where applicable to prevent existing tests from breaking. This is a deliberate
	// choice to ensure that the v2 tooling is used for Solana deployments, and it should be the only
	// implementation registered for the Solana chain family.
	tokensapi.GetTokenAdapterRegistry().RegisterTokenAdminRegistryManager(chain_selectors.FamilySolana, &soladaptersV1_0_0.SolanaAdminRegistryManager{})

	registerLegacySolanaResolvers()

	programsPath, err := cachedSolanaProgramsDir()
	if err != nil {
		return "", nil, err
	}
	ds := datastore.NewMemoryDataStore()
	err = populateDatastore(ds.AddressRefStore, solanaContracts, semver.MustParse("1.6.0"), "", chainSelector)
	if err != nil {
		return "", nil, err
	}
	return programsPath, ds, nil
}

// Populates datastore with the predeployed program addresses
// pass map [programName]:ContractType of contracts to populate datastore with
func populateDatastore(ds *datastore.MemoryAddressRefStore, contracts map[string]datastore.ContractType, version *semver.Version, qualifier string, chainSel uint64) error {
	for programName, programID := range solanaProgramIDs {
		ct, ok := contracts[programName]
		if !ok {
			continue
		}

		err := ds.Add(datastore.AddressRef{
			Address:       programID,
			ChainSelector: chainSel,
			Qualifier:     qualifier,
			Type:          ct,
			Version:       version,
		})
		if err != nil {
			return err
		}
	}

	return nil
}
