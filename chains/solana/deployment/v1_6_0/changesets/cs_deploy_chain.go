package changesets

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/gagliardetto/solana-go"
	chainsel "github.com/smartcontractkit/chain-selectors"
	solstate "github.com/smartcontractkit/cld-changesets/legacy/pkg/family/solana"
	pdasol "github.com/smartcontractkit/cld-changesets/pkg/family/solana"
	"github.com/smartcontractkit/mcms"
	mcmsTypes "github.com/smartcontractkit/mcms/types"

	cldfproposalutils "github.com/smartcontractkit/chainlink-deployments-framework/engine/cld/mcms/proposalutils"

	cldf_solana "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana"

	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"

	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/shared"
	solanastateview "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/shared/stateview/solana"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/solutils"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/utils"
	common_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"

	solBinary "github.com/gagliardetto/binary"
	solRpc "github.com/gagliardetto/solana-go/rpc"

	solOffRamp "github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/ccip_offramp"
	solRouter "github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/ccip_router"
	solFeeQuoter "github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/fee_quoter"
	solRmnRemote "github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/rmn_remote"
	solCommonUtil "github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/common"
	solState "github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/state"
)

func getTypeToProgramDeployName() map[cldf.ContractType]string {
	return map[cldf.ContractType]string{
		shared.Router:                     solutils.ProgCCIPRouter,
		shared.OffRamp:                    solutils.ProgCCIPOfframp,
		shared.FeeQuoter:                  solutils.ProgFeeQuoter,
		shared.BurnMintTokenPool:          solutils.ProgBurnMintTokenPool,
		shared.LockReleaseTokenPool:       solutils.ProgLockReleaseTokenPool,
		shared.RMNRemote:                  solutils.ProgRMNRemote,
		utils.AccessControllerProgramType: solutils.ProgAccessController,
		utils.McmProgramType:              solutils.ProgMCM,
		utils.TimelockProgramType:         solutils.ProgTimelock,
		shared.Receiver:                   solutils.ProgTestCCIPReceiver,
		shared.CCTPTokenPool:              solutils.ProgCCTPTokenPool,
	}
}

type DeployChainContractsConfig struct {
	HomeChainSelector      uint64 // eth mainnet/testnet
	ChainSelector          uint64
	ContractParamsPerChain ChainContractParams
	// include the version of the contracts you want to upgrade here
	// the cs will use this config to determine what contracts to upgrade
	UpgradeConfig UpgradeConfig
	// this will be used to build the solana programs
	BuildConfig *BuildSolanaConfig
	// identifier for which token pool to deploy (i.e. partner identifier). defaults to CLL
	BurnMintTokenPoolMetadata    []string
	LockReleaseTokenPoolMetadata []string
	// Deprecated: must be nil. Each environment has a single MCMS, deployed outside this
	// changeset; additional MCMS bundles are told apart by datastore qualifiers.
	MCMSWithTimelockConfig *cldfproposalutils.MCMSWithTimelockConfig
}

type ChainContractParams struct {
	FeeQuoterParams FeeQuoterParams
	OffRampParams   OffRampParams
}

type FeeQuoterParams struct {
	DefaultMaxFeeJuelsPerMsg solBinary.Uint128
	// use this to setup billing tokens during initial deploy
	BillingConfig []solFeeQuoter.BillingTokenConfig
}

type OffRampParams struct {
	EnableExecutionAfter int64
}

type UpgradeConfig struct {
	NewFeeQuoterVersion            *semver.Version
	NewRouterVersion               *semver.Version
	NewRMNRemoteVersion            *semver.Version
	NewBurnMintTokenPoolVersion    *semver.Version
	NewLockReleaseTokenPoolVersion *semver.Version
	NewCCTPTokenPoolVersion        *semver.Version
	NewAccessControllerVersion     *semver.Version
	NewMCMVersion                  *semver.Version
	NewTimelockVersion             *semver.Version
	// Offramp is redeployed with the existing deployer key while the other programs are upgraded in place
	NewOffRampVersion *semver.Version
	// UpgradeAuthority must be set
	UpgradeAuthority solana.PublicKey
	// MCMS config must be set for upgrades and offramp redeploys (to configure the fee quoter after redeploy)
	MCMS *cldfproposalutils.TimelockConfig
}

func (cfg UpgradeConfig) Validate(e cldf.Environment, chainSelector uint64) error {
	versions := []struct {
		name    string
		version *semver.Version
	}{
		{name: "NewFeeQuoterVersion", version: cfg.NewFeeQuoterVersion},
		{name: "NewRouterVersion", version: cfg.NewRouterVersion},
		{name: "NewRMNRemoteVersion", version: cfg.NewRMNRemoteVersion},
		{name: "NewBurnMintTokenPoolVersion", version: cfg.NewBurnMintTokenPoolVersion},
		{name: "NewLockReleaseTokenPoolVersion", version: cfg.NewLockReleaseTokenPoolVersion},
		{name: "NewCCTPTokenPoolVersion", version: cfg.NewCCTPTokenPoolVersion},
		{name: "NewAccessControllerVersion", version: cfg.NewAccessControllerVersion},
		{name: "NewMCMVersion", version: cfg.NewMCMVersion},
		{name: "NewTimelockVersion", version: cfg.NewTimelockVersion},
		{name: "NewOffRampVersion", version: cfg.NewOffRampVersion},
	}
	for _, v := range versions {
		if err := utils.ValidateDeployableContractSemver(v.version); err != nil {
			return fmt.Errorf("invalid %s: %w", v.name, err)
		}
	}
	if cfg.NewFeeQuoterVersion == nil && cfg.NewRouterVersion == nil && cfg.NewOffRampVersion == nil {
		return nil
	}
	if cfg.UpgradeAuthority.IsZero() {
		return errors.New("upgrade authority must be set for fee quoter and router upgrades")
	}
	if cfg.MCMS != nil {
		return solanastateview.ValidateSolanaTimelockConfig(e, chainSelector, cfg.MCMS)
	}
	return nil
}

func (c DeployChainContractsConfig) Validate(e cldf.Environment, existingState solanastateview.CCIPOnChainState) error {
	if err := cldf.IsValidChainSelector(c.HomeChainSelector); err != nil {
		return fmt.Errorf("invalid home chain selector: %d - %w", c.HomeChainSelector, err)
	}
	if err := cldf.IsValidChainSelector(c.ChainSelector); err != nil {
		return fmt.Errorf("invalid chain selector: %d - %w", c.ChainSelector, err)
	}
	family, _ := chainsel.GetSelectorFamily(c.ChainSelector)
	if family != chainsel.FamilySolana {
		return fmt.Errorf("chain %d is not a solana chain", c.ChainSelector)
	}
	if err := c.UpgradeConfig.Validate(e, c.ChainSelector); err != nil {
		return fmt.Errorf("invalid UpgradeConfig: %w", err)
	}
	if c.BuildConfig != nil {
		if err := c.BuildConfig.Validate(); err != nil {
			return fmt.Errorf("invalid BuildConfig: %w", err)
		}
	}
	if _, exists := existingState.SupportedChains()[c.ChainSelector]; !exists {
		return fmt.Errorf("chain %d not supported", c.ChainSelector)
	}
	chainState := existingState.SolChains[c.ChainSelector]

	// CLD:
	// the below check expects the user to pass in a mcms config when calling the changeset for the first time via CLD

	// In memory tests:
	// programs and state are pre-loaded, so we pass nil mcms config as router will be present in state
	// take a look at test_helpers.go/DeployChainContractsToSolChainCS
	// initialisation of the mcms contracts then happens via testhelpers.TransferOwnershipSolanaV0_1_1
	if c.MCMSWithTimelockConfig != nil {
		return errors.New("MCMSWithTimelockConfig is no longer supported: MCMS is deployed once per environment, outside this changeset")
	}
	if chainState.Router.IsZero() {
		if _, err := solanastateview.LoadMCMSWithTimelockFromDataStore(&e, e.BlockChains.SolanaChains()[c.ChainSelector], shared.DefaultMCMSQualifier); err != nil {
			return fmt.Errorf("router is not deployed. This looks like an initial deploy, which needs the environment's MCMS in the datastore for chain %d: %w", c.ChainSelector, err)
		}
	}
	return nil
}

// validateHomeChainRefs checks that the home chain's CCIP contracts are in the datastore.
//
// It replaces chainlink's v1_6.ValidateHomeChainState, which read the same contracts on the
// EVM home chain; the Solana deployment module does not depend on EVM bindings.
func validateHomeChainRefs(e cldf.Environment, homeChainSel uint64) error {
	if e.DataStore == nil {
		return errors.New("datastore not available to validate the home chain")
	}
	for _, contractType := range []datastore.ContractType{"CapabilitiesRegistry", "CCIPHome", "RMNHome"} {
		var found bool
		for _, ref := range e.DataStore.Addresses().Filter(
			datastore.AddressRefByChainSelector(homeChainSel),
			datastore.AddressRefByType(contractType),
		) {
			if ref.Address != "" && !ref.Labels.Contains(shared.SupersededLabel) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s not found in the datastore for home chain %d", contractType, homeChainSel)
		}
	}
	return nil
}

func DeployChainContractsChangeset(e cldf.Environment, c DeployChainContractsConfig) (cldf.ChangesetOutput, error) {
	existingState, err := solanastateview.LoadOnchainStateSolana(e)
	if err != nil {
		return cldf.ChangesetOutput{}, fmt.Errorf("failed to load existing onchain state: %w", err)
	}
	if err := c.Validate(e, existingState); err != nil {
		return cldf.ChangesetOutput{}, fmt.Errorf("invalid DeployChainContractsConfig: %w", err)
	}
	newAddresses := cldf.NewMemoryAddressBook()
	ds := datastore.NewMemoryDataStore()
	err = validateHomeChainRefs(e, c.HomeChainSelector)
	if err != nil {
		return cldf.ChangesetOutput{}, err
	}

	chainSel := c.ChainSelector
	chain := e.BlockChains.SolanaChains()[chainSel]
	if existingState.SolChains[chainSel].LinkToken.IsZero() {
		return cldf.ChangesetOutput{}, fmt.Errorf("fee tokens not found for chain %d", chainSel)
	}

	// prepare artifacts
	// artifacts will already exist if running locally as chain spin up fetches them
	// on CI they wont be present and we want to fetch them here
	if c.BuildConfig != nil {
		e.Logger.Debugw("Building solana artifacts", "BuildConfig", c.BuildConfig)
		err = BuildSolana(e, *c.BuildConfig)
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to build solana: %w", err)
		}
	} else {
		e.Logger.Debugw("Skipping solana build as no build config provided")
	}

	batches, err := deployChainContractsSolana(e, chain, newAddresses, ds, c)
	if err != nil {
		e.Logger.Errorw("Failed to deploy CCIP contracts", "err", err, "newAddresses", newAddresses)
		return cldf.ChangesetOutput{}, err
	}

	if len(batches) > 0 {
		proposal, err := BuildProposalsForBatchesWithConfig(
			e,
			chain.Selector,
			"proposal to upgrade CCIP contracts",
			c.UpgradeConfig.MCMS,
			batches,
		)
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to build proposal: %w", err)
		}

		return cldf.ChangesetOutput{
			MCMSTimelockProposals: []mcms.TimelockProposal{*proposal},
			AddressBook:           newAddresses,
			DataStore:             ds,
		}, nil
	}

	return cldf.ChangesetOutput{
		AddressBook: newAddresses,
		DataStore:   ds,
	}, nil
}

// DeployAndMaybeSaveToAddressBook deploys a program to the Solana chain and saves it to the address book
// if it is not an upgrade. It returns the program ID of the deployed program.
func DeployAndMaybeSaveToAddressBook(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ab cldf.AddressBook,
	ds datastore.MutableDataStore,
	contractType cldf.ContractType,
	version semver.Version,
	isUpgrade bool,
	metadata string,
) (solana.PublicKey, error) {
	programName := getTypeToProgramDeployName()[contractType]
	programID, err := chain.DeployProgram(e.Logger, cldf_solana.ProgramInfo{
		Name: programName,
	}, isUpgrade, false)
	if err != nil {
		return solana.PublicKey{}, fmt.Errorf("failed to deploy program: %w", err)
	}
	address := solana.MustPublicKeyFromBase58(programID)

	e.Logger.Infow("Deployed program", "Program", contractType, "addr", programID, "chain", chain.String(), "isUpgrade", isUpgrade)

	if !isUpgrade {
		tv := cldf.NewTypeAndVersion(contractType, version)
		if metadata != "" {
			tv.AddLabel(metadata)
		}
		err = shared.RecordAddress(ab, ds, chain.Selector, programID, tv, metadata)
		if err != nil {
			return solana.PublicKey{}, fmt.Errorf("failed to save address: %w", err)
		}
	}
	return address, nil
}

// upgradeProgramIfConfigured generates the upgrade transactions for a program whose new version is
// set in the upgrade config and appends them as a batch. It is a no-op when newVersion is nil.
func upgradeProgramIfConfigured(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ab cldf.AddressBook,
	config DeployChainContractsConfig,
	batches []mcmsTypes.BatchOperation,
	newVersion *semver.Version,
	programID solana.PublicKey,
	contractType cldf.ContractType,
	ds datastore.MutableDataStore,
) ([]mcmsTypes.BatchOperation, error) {
	if newVersion == nil {
		return batches, nil
	}
	e.Logger.Infow("Generating instruction for upgrading contract", "chain", chain.String(), "contractType", contractType)
	newTxns, err := generateUpgradeTxns(e, chain, ab, ds, config, newVersion, programID, contractType)
	if err != nil {
		return batches, fmt.Errorf("failed to generate upgrade txns: %w", err)
	}
	return appendBatchOperation(batches, chain.Selector, newTxns), nil
}

// resolveProgram resolves a core program's address for this run and reports whether it was freshly
// deployed. It deploys the program when it does not exist yet (justDeployed=true), upgrades it in
// place when a new version is configured, or reuses the existing address otherwise. Only a freshly
// deployed program needs initializing, so callers gate initialization on justDeployed rather than
// re-reading the program's on-chain config account.
func resolveProgram(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ab cldf.AddressBook,
	ds datastore.MutableDataStore,
	config DeployChainContractsConfig,
	batches []mcmsTypes.BatchOperation,
	contractType cldf.ContractType,
	existingAddress solana.PublicKey,
	newVersion *semver.Version,
) (address solana.PublicKey, justDeployed bool, outBatches []mcmsTypes.BatchOperation, err error) {
	switch {
	case existingAddress.IsZero():
		address, err = DeployAndMaybeSaveToAddressBook(e, chain, ab, ds, contractType, *common_utils.Version_1_0_0, false, "")
		if err != nil {
			return solana.PublicKey{}, false, batches, fmt.Errorf("failed to deploy %s: %w", contractType, err)
		}
		return address, true, batches, nil
	case newVersion != nil:
		batches, err = upgradeProgramIfConfigured(e, chain, ab, config, batches, newVersion, existingAddress, contractType, ds)
		if err != nil {
			return existingAddress, false, batches, err
		}
		return existingAddress, false, batches, nil
	default:
		e.Logger.Infow("Using existing program", "contractType", contractType, "addr", existingAddress.String())
		return existingAddress, false, batches, nil
	}
}

// shouldInitialize reports whether a program needs initializing: either it was freshly deployed in
// this run, or its config account does not yet exist (recovering from a prior run that deployed the
// program but failed before initializing it). Existence is checked with GetAccountInfo rather than
// borsh-decoding, so a config account written by a different program version is recognised as
// "already initialized" instead of triggering a re-init that fails with "account already in use".
func shouldInitialize(e cldf.Environment, chain cldf_solana.Chain, justDeployed bool, configPDA solana.PublicKey) (bool, error) {
	if justDeployed {
		return true, nil
	}
	exists, err := accountExists(e, chain, configPDA)
	if err != nil {
		return false, fmt.Errorf("failed to check config account %s: %w", configPDA, err)
	}
	return !exists, nil
}

func deployChainContractsSolana(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ab cldf.AddressBook,
	ds datastore.MutableDataStore,
	config DeployChainContractsConfig,
) ([]mcmsTypes.BatchOperation, error) {
	// we may need to gather instructions and submit them as part of MCMS
	batches := make([]mcmsTypes.BatchOperation, 0)
	s, err := solanastateview.LoadOnchainStateSolana(e)
	if err != nil {
		e.Logger.Errorw("Failed to load existing onchain state", "err", err)
		return batches, err
	}
	chainState, chainExists := s.SolChains[chain.Selector]
	if !chainExists {
		return batches, fmt.Errorf("chain %s not found in existing state, deploy the link token first", chain.String())
	}
	if chainState.LinkToken.IsZero() {
		return batches, fmt.Errorf("failed to get link token address for chain %s", chain.String())
	}

	params := config.ContractParamsPerChain

	// FEE QUOTER DEPLOY
	feeQuoterAddress, fqJustDeployed, batches, err := resolveProgram(
		e, chain, ab, ds, config, batches, shared.FeeQuoter, chainState.FeeQuoter, config.UpgradeConfig.NewFeeQuoterVersion,
	)
	if err != nil {
		return batches, err
	}
	runSafely(func() {
		solFeeQuoter.SetProgramID(feeQuoterAddress)
	})

	// ROUTER DEPLOY
	ccipRouterProgram, routerJustDeployed, batches, err := resolveProgram(
		e, chain, ab, ds, config, batches, shared.Router, chainState.Router, config.UpgradeConfig.NewRouterVersion,
	)
	if err != nil {
		return batches, err
	}
	runSafely(func() {
		solRouter.SetProgramID(ccipRouterProgram)
	})

	// OFFRAMP DEPLOY
	// Offramp is the one core program that may be redeployed (rather than upgraded in place) during
	// an upgrade run, so it can be freshly deployed even when chainState.OffRamp is non-zero. We
	// track that in offRampJustDeployed so the initialize pass below knows whether it needs setup.
	var offRampAddress solana.PublicKey
	offRampJustDeployed := false
	switch {
	case chainState.OffRamp.IsZero():
		// deploy offramp
		offRampAddress, err = DeployAndMaybeSaveToAddressBook(e, chain, ab, ds, shared.OffRamp, *common_utils.Version_1_0_0, false, "")
		if err != nil {
			return batches, fmt.Errorf("failed to deploy program: %w", err)
		}
		offRampJustDeployed = true
	case config.UpgradeConfig.NewOffRampVersion != nil:
		offRampAddress, err = findOffRampAtVersion(e, chain.Selector, config.UpgradeConfig.NewOffRampVersion)
		if err != nil {
			return batches, err
		}
		if offRampAddress.IsZero() {
			// deploy offramp, not upgraded in place so upgrade is false
			offRampAddress, err = DeployAndMaybeSaveToAddressBook(e, chain, ab, ds, shared.OffRamp, *config.UpgradeConfig.NewOffRampVersion, false, "")
			if err != nil {
				return batches, fmt.Errorf("failed to deploy program: %w", err)
			}
			offRampJustDeployed = true
			offRampBillingSignerPDA, _, _ := solState.FindOfframpBillingSignerPDA(offRampAddress)
			fqAllowedPriceUpdaterOfframpPDA, _, _ := solState.FindFqAllowedPriceUpdaterPDA(offRampBillingSignerPDA, feeQuoterAddress)
			feeQuoterConfigPDA, _, _ := solState.FindFqConfigPDA(feeQuoterAddress)

			priceUpdaterix, err := solFeeQuoter.NewAddPriceUpdaterInstruction(
				offRampBillingSignerPDA,
				fqAllowedPriceUpdaterOfframpPDA,
				feeQuoterConfigPDA,
				config.UpgradeConfig.UpgradeAuthority,
				solana.SystemProgramID,
			).ValidateAndBuild()
			if err != nil {
				return batches, fmt.Errorf("failed to build instruction: %w", err)
			}
			if config.UpgradeConfig.MCMS != nil {
				priceUpdaterTx, err := BuildMCMSTxn(priceUpdaterix, feeQuoterAddress.String(), shared.FeeQuoter)
				if err != nil {
					return batches, fmt.Errorf("failed to create price updater transaction: %w", err)
				}
				batches = appendBatchOperation(batches, chain.Selector, []mcmsTypes.Transaction{*priceUpdaterTx})
			} else {
				if err := chain.Confirm([]solana.Instruction{priceUpdaterix}); err != nil {
					return batches, fmt.Errorf("failed to confirm initializeFeeQuoter: %w", err)
				}
			}
		} else {
			newTxns, err := generateUpgradeTxns(e, chain, ab, ds, config, config.UpgradeConfig.NewOffRampVersion, chainState.OffRamp, shared.OffRamp)
			if err != nil {
				return batches, fmt.Errorf("failed to generate upgrade txns: %w", err)
			}
			batches = appendBatchOperation(batches, chain.Selector, newTxns)
		}
	default:
		e.Logger.Infow("Using existing offramp", "addr", chainState.OffRamp.String())
		offRampAddress = chainState.OffRamp
	}
	runSafely(func() {
		solOffRamp.SetProgramID(offRampAddress)
	})

	// RMN REMOTE DEPLOY
	rmnRemoteAddress, rmnJustDeployed, batches, err := resolveProgram(
		e, chain, ab, ds, config, batches, shared.RMNRemote, chainState.RMNRemote, config.UpgradeConfig.NewRMNRemoteVersion,
	)
	if err != nil {
		return batches, err
	}
	runSafely(func() {
		solRmnRemote.SetProgramID(rmnRemoteAddress)
	})

	// INITIALIZE
	// A program is initialized when it was freshly deployed in this run, or when its config account
	// does not yet exist (recovering from a prior run that deployed the program but failed before
	// initializing it). shouldInitialize checks account existence without borsh-decoding, so a
	// program left untouched by this run — e.g. RMN remote during a fee-quoter-only upgrade — is
	// recognised as already initialized instead of triggering a re-init, even when its on-chain
	// config was written by a different program version whose layout the pinned gobindings can't
	// decode. The config PDAs derived here are reused when building the lookup table below.
	feeQuoterConfigPDA, _, _ := solState.FindFqConfigPDA(feeQuoterAddress)
	initFeeQuoter, err := shouldInitialize(e, chain, fqJustDeployed, feeQuoterConfigPDA)
	if err != nil {
		return batches, err
	}
	if initFeeQuoter {
		if err := initializeFeeQuoter(e, chain, ccipRouterProgram, chainState.LinkToken, feeQuoterAddress, offRampAddress, params.FeeQuoterParams); err != nil {
			return batches, err
		}
	} else {
		e.Logger.Infow("Fee quoter already initialized, skipping initialization", "chain", chain.String())
	}

	routerConfigPDA, _, _ := solState.FindConfigPDA(ccipRouterProgram)
	initRouter, err := shouldInitialize(e, chain, routerJustDeployed, routerConfigPDA)
	if err != nil {
		return batches, err
	}
	if initRouter {
		if err := initializeRouter(e, chain, ccipRouterProgram, chainState.LinkToken, feeQuoterAddress, rmnRemoteAddress); err != nil {
			return batches, err
		}
	} else {
		e.Logger.Infow("Router already initialized, skipping initialization", "chain", chain.String())
	}

	offRampConfigPDA, _, _ := solState.FindOfframpConfigPDA(offRampAddress)
	initOffRamp, err := shouldInitialize(e, chain, offRampJustDeployed, offRampConfigPDA)
	if err != nil {
		return batches, err
	}
	if initOffRamp {
		table, err := solCommonUtil.SetupLookupTable(
			e.GetContext(),
			chain.Client,
			*chain.DeployerKey,
			[]solana.PublicKey{
				// system
				solana.SystemProgramID,
				solana.ComputeBudget,
				solana.SysVarInstructionsPubkey,
				// token
				solana.Token2022ProgramID,
				solana.TokenProgramID,
				solana.SPLAssociatedTokenAccountProgramID,
			},
		)
		if err != nil {
			return batches, fmt.Errorf("failed to create address lookup table: %w", err)
		}
		if err := initializeOffRamp(e, chain, ccipRouterProgram, feeQuoterAddress, rmnRemoteAddress, offRampAddress, table, params.OffRampParams); err != nil {
			return batches, err
		}
	} else {
		e.Logger.Infow("Offramp already initialized, skipping initialization", "chain", chain.String())
	}

	rmnRemoteConfigPDA, _, _ := solState.FindRMNRemoteConfigPDA(rmnRemoteAddress)
	initRMNRemote, err := shouldInitialize(e, chain, rmnJustDeployed, rmnRemoteConfigPDA)
	if err != nil {
		return batches, err
	}
	if initRMNRemote {
		if err := initializeRMNRemote(e, chain, rmnRemoteAddress, ccipRouterProgram); err != nil {
			return batches, err
		}
	} else {
		e.Logger.Infow("RMN remote already initialized, skipping initialization", "chain", chain.String())
	}

	// TOKEN POOLS DEPLOY
	var burnMintTokenPools []solana.PublicKey
	if len(config.BurnMintTokenPoolMetadata) == 0 {
		config.BurnMintTokenPoolMetadata = []string{shared.CLLMetadata}
	}
	for _, metadata := range config.BurnMintTokenPoolMetadata {
		var (
			burnMintTokenPool      solana.PublicKey
			tokenPoolTxns          []mcmsTypes.Transaction
			deployedOrUpgradedPool bool
		)
		switch {
		case chainState.BurnMintTokenPools[metadata].IsZero():
			e.Logger.Infow("Deploying new burn mint token pool", "metadata", metadata)
			burnMintTokenPool, err = DeployAndMaybeSaveToAddressBook(e, chain, ab, ds, shared.BurnMintTokenPool, *common_utils.Version_1_0_0, false, metadata)
			if err != nil {
				return batches, fmt.Errorf("failed to deploy program: %w", err)
			}
			deployedOrUpgradedPool = true
			// Solana pool programs are keyed by pool-set metadata (not token), so that is their
			// datastore qualifier.
		case config.UpgradeConfig.NewBurnMintTokenPoolVersion != nil:
			e.Logger.Infow("Upgrading existing burn mint token pool", "addr", chainState.BurnMintTokenPools[metadata].String())
			burnMintTokenPool = chainState.BurnMintTokenPools[metadata]
			deployedOrUpgradedPool = true
			if metadata != shared.CLLMetadata {
				newBuildConfig := BuildSolanaConfig{
					SolanaContractVersion: config.BuildConfig.SolanaContractVersion,
					DestinationDir:        config.BuildConfig.DestinationDir,
					LocalBuild: LocalBuildConfig{
						BuildLocally: true,
						UpgradeKeys: map[cldf.ContractType]string{
							shared.BurnMintTokenPool: burnMintTokenPool.String(),
						},
					},
				}
				// we have to build on the fly per token pool so the keys are properly set, so we can't use the build call above
				err = BuildSolana(e, newBuildConfig)
				if err != nil {
					return batches, fmt.Errorf("failed to build solana: %w", err)
				}
			}
			tokenPoolTxns, err = generateUpgradeTxns(e, chain, ab, ds, config, config.UpgradeConfig.NewBurnMintTokenPoolVersion, burnMintTokenPool, shared.BurnMintTokenPool)
			if err != nil {
				return batches, fmt.Errorf("failed to generate upgrade txns: %w", err)
			}
		default:
			e.Logger.Infow("Using existing burn mint token pool", "addr", chainState.BurnMintTokenPools[metadata].String())
			burnMintTokenPool = chainState.BurnMintTokenPools[metadata]
		}
		if deployedOrUpgradedPool {
			// Initialize the global config when it is missing: fresh deployments and pools upgraded
			// from versions predating the global config (<0.1.1). Existing global configs are a no-op.
			if err := ensureTokenPoolGlobalConfig(
				e,
				chain,
				burnMintTokenPool,
				shared.BurnMintTokenPool,
				ccipRouterProgram,
				rmnRemoteAddress,
				&tokenPoolTxns,
			); err != nil {
				return batches, fmt.Errorf("failed to initialize burn mint token pool global config: %w", err)
			}
		}
		burnMintTokenPools = append(burnMintTokenPools, burnMintTokenPool)
		batches = appendBatchOperation(batches, chain.Selector, tokenPoolTxns)
	}

	var lockReleaseTokenPools []solana.PublicKey
	if len(config.LockReleaseTokenPoolMetadata) == 0 {
		config.LockReleaseTokenPoolMetadata = []string{shared.CLLMetadata}
	}
	for _, metadata := range config.LockReleaseTokenPoolMetadata {
		var (
			lockReleaseTokenPool   solana.PublicKey
			tokenPoolTxns          []mcmsTypes.Transaction
			deployedOrUpgradedPool bool
		)
		switch {
		case chainState.LockReleaseTokenPools[metadata].IsZero():
			e.Logger.Infow("Deploying new lock release token pool", "metadata", metadata)
			lockReleaseTokenPool, err = DeployAndMaybeSaveToAddressBook(e, chain, ab, ds, shared.LockReleaseTokenPool, *common_utils.Version_1_0_0, false, metadata)
			if err != nil {
				return batches, fmt.Errorf("failed to deploy program: %w", err)
			}
			deployedOrUpgradedPool = true
			// Solana pool programs are keyed by pool-set metadata (not token), so that is their
			// datastore qualifier.
		case config.UpgradeConfig.NewLockReleaseTokenPoolVersion != nil:
			e.Logger.Infow("Upgrading existing lock release token pool", "addr", chainState.LockReleaseTokenPools[metadata].String())
			lockReleaseTokenPool = chainState.LockReleaseTokenPools[metadata]
			deployedOrUpgradedPool = true
			if metadata != shared.CLLMetadata {
				newBuildConfig := BuildSolanaConfig{
					SolanaContractVersion: config.BuildConfig.SolanaContractVersion,
					DestinationDir:        config.BuildConfig.DestinationDir,
					LocalBuild: LocalBuildConfig{
						BuildLocally: true,
						UpgradeKeys: map[cldf.ContractType]string{
							shared.LockReleaseTokenPool: lockReleaseTokenPool.String(),
						},
					},
				}
				// we have to build on the fly per token pool so the keys are properly set, so we can't use the build call above
				err = BuildSolana(e, newBuildConfig)
				if err != nil {
					return batches, fmt.Errorf("failed to build solana: %w", err)
				}
			}
			tokenPoolTxns, err = generateUpgradeTxns(e, chain, ab, ds, config, config.UpgradeConfig.NewLockReleaseTokenPoolVersion, lockReleaseTokenPool, shared.LockReleaseTokenPool)
			if err != nil {
				return batches, fmt.Errorf("failed to generate upgrade txns: %w", err)
			}
		default:
			e.Logger.Infow("Using existing lock release token pool", "addr", chainState.LockReleaseTokenPools[metadata].String())
			lockReleaseTokenPool = chainState.LockReleaseTokenPools[metadata]
		}
		if deployedOrUpgradedPool {
			// Initialize the global config when it is missing: fresh deployments and pools upgraded
			// from versions predating the global config (<0.1.1). Existing global configs are a no-op.
			if err := ensureTokenPoolGlobalConfig(
				e,
				chain,
				lockReleaseTokenPool,
				shared.LockReleaseTokenPool,
				ccipRouterProgram,
				rmnRemoteAddress,
				&tokenPoolTxns,
			); err != nil {
				return batches, fmt.Errorf("failed to initialize lock release token pool global config: %w", err)
			}
		}
		lockReleaseTokenPools = append(lockReleaseTokenPools, lockReleaseTokenPool)
		batches = appendBatchOperation(batches, chain.Selector, tokenPoolTxns)
	}

	var cctpTokenPool solana.PublicKey
	var cctpTokenPoolTxns []mcmsTypes.Transaction
	metadata := shared.CLLMetadata
	switch {
	case chainState.CCTPTokenPool.IsZero():
		cctpTokenPool, err = DeployAndMaybeSaveToAddressBook(e, chain, ab, ds, shared.CCTPTokenPool, *common_utils.Version_1_0_0, false, metadata)
		if err != nil {
			return batches, fmt.Errorf("failed to deploy program: %w", err)
		}
	case config.UpgradeConfig.NewCCTPTokenPoolVersion != nil:
		cctpTokenPool = chainState.CCTPTokenPool
		cctpTokenPoolTxns, err = generateUpgradeTxns(e, chain, ab, ds, config, config.UpgradeConfig.NewCCTPTokenPoolVersion, cctpTokenPool, shared.CCTPTokenPool)
		if err != nil {
			return batches, fmt.Errorf("failed to generate upgrade txns: %w", err)
		}
	default:
		e.Logger.Infow("Using existing CCTP token pool", "addr", chainState.CCTPTokenPool.String())
		cctpTokenPool = chainState.CCTPTokenPool
	}
	if err := ensureTokenPoolGlobalConfig(
		e,
		chain,
		cctpTokenPool,
		shared.CCTPTokenPool,
		ccipRouterProgram,
		rmnRemoteAddress,
		&cctpTokenPoolTxns,
	); err != nil {
		return batches, fmt.Errorf("failed to initialize CCTP token pool global config: %w", err)
	}
	batches = appendBatchOperation(batches, chain.Selector, cctpTokenPoolTxns)

	// MCMS Upgrade
	// MCMS itself is deployed once per environment, outside this changeset; it is only upgraded here.
	mcmState, err := loadMCMSStateIfDeployed(e, chain.Selector)
	if err != nil {
		return batches, fmt.Errorf("failed to load MCMS with timelock chain state: %w", err)
	}
	batches, err = upgradeProgramIfConfigured(e, chain, ab, config, batches, config.UpgradeConfig.NewMCMVersion, mcmState.McmProgram, utils.McmProgramType, ds)
	if err != nil {
		return batches, err
	}
	batches, err = upgradeProgramIfConfigured(e, chain, ab, config, batches, config.UpgradeConfig.NewAccessControllerVersion, mcmState.AccessControllerProgram, utils.AccessControllerProgramType, ds)
	if err != nil {
		return batches, err
	}
	batches, err = upgradeProgramIfConfigured(e, chain, ab, config, batches, config.UpgradeConfig.NewTimelockVersion, mcmState.TimelockProgram, utils.TimelockProgramType, ds)
	if err != nil {
		return batches, err
	}

	// BILLING
	for _, billingConfig := range params.FeeQuoterParams.BillingConfig {
		if _, err := AddBillingToken(
			e, chain, chainState, billingConfig, nil, false, feeQuoterAddress, ccipRouterProgram,
		); err != nil {
			return batches, err
		}
	}

	// LOOKUP TABLE
	// off ramp (offRampConfigPDA, feeQuoterConfigPDA, routerConfigPDA and rmnRemoteConfigPDA are
	// derived in the INITIALIZE blocks above and reused here)
	offRampReferenceAddressesPDA, _, _ := solState.FindOfframpReferenceAddressesPDA(offRampAddress)
	offRampBillingSignerPDA, _, _ := solState.FindOfframpBillingSignerPDA(offRampAddress)
	// fee quoter
	linkFqBillingConfigPDA, _, _ := solState.FindFqBillingTokenConfigPDA(chainState.LinkToken, feeQuoterAddress)
	wsolFqBillingConfigPDA, _, _ := solState.FindFqBillingTokenConfigPDA(chainState.WSOL, feeQuoterAddress)
	// router
	feeBillingSignerPDA, _, _ := solState.FindFeeBillingSignerPDA(ccipRouterProgram)
	// rmn remote
	rmnRemoteCursePDA, _, _ := solState.FindRMNRemoteCursesPDA(rmnRemoteAddress)
	lookupTableKeys := []solana.PublicKey{
		// offramp
		offRampAddress,
		offRampConfigPDA,
		offRampReferenceAddressesPDA,
		offRampBillingSignerPDA,
		// fee quoter
		feeQuoterConfigPDA,
		feeQuoterAddress,
		linkFqBillingConfigPDA,
		wsolFqBillingConfigPDA,
		// router
		ccipRouterProgram,
		routerConfigPDA,
		feeBillingSignerPDA,
		// rmn remote
		rmnRemoteAddress,
		rmnRemoteConfigPDA,
		rmnRemoteCursePDA,
		// cctp token pool
		cctpTokenPool,
	}
	lookupTableKeys = append(lookupTableKeys, burnMintTokenPools...)
	lookupTableKeys = append(lookupTableKeys, lockReleaseTokenPools...)

	if err := extendLookupTable(e, chain, offRampAddress, lookupTableKeys); err != nil {
		return batches, fmt.Errorf("failed to extend lookup table: %w", err)
	}

	return batches, nil
}

// INITIALIZE FUNCTIONS
func initializeRouter(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ccipRouterProgram solana.PublicKey,
	linkTokenAddress solana.PublicKey,
	feeQuoterAddress solana.PublicKey,
	rmnRemoteAddress solana.PublicKey,
) error {
	e.Logger.Debugw("Initializing router", "chain", chain.String(), "ccipRouterProgram", ccipRouterProgram.String())
	programData, err := getSolProgramData(e, chain, ccipRouterProgram)
	if err != nil {
		return fmt.Errorf("failed to get solana router program data: %w", err)
	}
	// addressing errcheck in the next PR
	routerConfigPDA, _, _ := solState.FindConfigPDA(ccipRouterProgram)

	instruction, err := solRouter.NewInitializeInstruction(
		chain.Selector, // chain selector
		// this is where the fee aggregator address would go (but have written a separate changeset to set that)
		solana.PublicKey{},
		feeQuoterAddress,
		linkTokenAddress, // link token mint
		rmnRemoteAddress,
		routerConfigPDA,
		chain.DeployerKey.PublicKey(),
		solana.SystemProgramID,
		ccipRouterProgram,
		programData.Address,
	).ValidateAndBuild()
	if err != nil {
		return fmt.Errorf("failed to build instruction: %w", err)
	}
	if err := chain.Confirm([]solana.Instruction{instruction}); err != nil {
		return fmt.Errorf("failed to confirm initializeRouter: %w", err)
	}
	e.Logger.Infow("Initialized router", "chain", chain.String())
	return nil
}

func initializeFeeQuoter(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ccipRouterProgram solana.PublicKey,
	linkTokenAddress solana.PublicKey,
	feeQuoterAddress solana.PublicKey,
	offRampAddress solana.PublicKey,
	params FeeQuoterParams,
) error {
	e.Logger.Debugw("Initializing fee quoter", "chain", chain.String(), "feeQuoterAddress", feeQuoterAddress.String())
	programData, err := getSolProgramData(e, chain, feeQuoterAddress)
	if err != nil {
		return fmt.Errorf("failed to get solana router program data: %w", err)
	}
	feeQuoterConfigPDA, _, _ := solState.FindFqConfigPDA(feeQuoterAddress)

	instruction, err := solFeeQuoter.NewInitializeInstruction(
		params.DefaultMaxFeeJuelsPerMsg,
		ccipRouterProgram,
		feeQuoterConfigPDA,
		linkTokenAddress,
		chain.DeployerKey.PublicKey(),
		solana.SystemProgramID,
		feeQuoterAddress,
		programData.Address,
	).ValidateAndBuild()
	if err != nil {
		return fmt.Errorf("failed to build instruction: %w", err)
	}

	offRampBillingSignerPDA, _, _ := solState.FindOfframpBillingSignerPDA(offRampAddress)
	fqAllowedPriceUpdaterOfframpPDA, _, _ := solState.FindFqAllowedPriceUpdaterPDA(offRampBillingSignerPDA, feeQuoterAddress)

	priceUpdaterix, err := solFeeQuoter.NewAddPriceUpdaterInstruction(
		offRampBillingSignerPDA,
		fqAllowedPriceUpdaterOfframpPDA,
		feeQuoterConfigPDA,
		chain.DeployerKey.PublicKey(),
		solana.SystemProgramID,
	).ValidateAndBuild()
	if err != nil {
		return fmt.Errorf("failed to build instruction: %w", err)
	}
	if err := chain.Confirm([]solana.Instruction{instruction, priceUpdaterix}); err != nil {
		return fmt.Errorf("failed to confirm initializeFeeQuoter: %w", err)
	}
	e.Logger.Infow("Initialized fee quoter", "chain", chain.String())
	return nil
}

func initializeOffRamp(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ccipRouterProgram solana.PublicKey,
	feeQuoterAddress solana.PublicKey,
	rmnRemoteAddress solana.PublicKey,
	offRampAddress solana.PublicKey,
	addressLookupTable solana.PublicKey,
	params OffRampParams,
) error {
	e.Logger.Debugw("Initializing offRamp", "chain", chain.String(), "offRampAddress", offRampAddress.String())
	programData, err := getSolProgramData(e, chain, offRampAddress)
	if err != nil {
		return fmt.Errorf("failed to get solana router program data: %w", err)
	}
	offRampConfigPDA, _, _ := solState.FindOfframpConfigPDA(offRampAddress)
	offRampReferenceAddressesPDA, _, _ := solState.FindOfframpReferenceAddressesPDA(offRampAddress)
	offRampStatePDA, _, _ := solState.FindOfframpStatePDA(offRampAddress)

	initIx, err := solOffRamp.NewInitializeInstruction(
		offRampReferenceAddressesPDA,
		ccipRouterProgram,
		feeQuoterAddress,
		rmnRemoteAddress,
		addressLookupTable,
		offRampStatePDA,
		chain.DeployerKey.PublicKey(),
		solana.SystemProgramID,
		offRampAddress,
		programData.Address,
	).ValidateAndBuild()
	if err != nil {
		return fmt.Errorf("failed to build instruction: %w", err)
	}

	initConfigIx, err := solOffRamp.NewInitializeConfigInstruction(
		chain.Selector,
		params.EnableExecutionAfter,
		offRampConfigPDA,
		chain.DeployerKey.PublicKey(),
		solana.SystemProgramID,
		offRampAddress,
		programData.Address,
	).ValidateAndBuild()
	if err != nil {
		return fmt.Errorf("failed to build instruction: %w", err)
	}
	if err := chain.Confirm([]solana.Instruction{initIx, initConfigIx}); err != nil {
		return fmt.Errorf("failed to confirm initializeOffRamp: %w", err)
	}
	e.Logger.Infow("Initialized offRamp", "chain", chain.String())
	return nil
}

func initializeRMNRemote(
	e cldf.Environment,
	chain cldf_solana.Chain,
	rmnRemoteProgram solana.PublicKey,
	routerProgram solana.PublicKey,
) error {
	e.Logger.Debugw("Initializing rmn remote", "chain", chain.String(), "rmnRemoteProgram", rmnRemoteProgram.String())
	programData, err := getSolProgramData(e, chain, rmnRemoteProgram)
	if err != nil {
		return fmt.Errorf("failed to get solana router program data: %w", err)
	}
	rmnRemoteConfigPDA, _, _ := solState.FindRMNRemoteConfigPDA(rmnRemoteProgram)
	rmnRemoteCursesPDA, _, _ := solState.FindRMNRemoteCursesPDA(rmnRemoteProgram)
	instruction, err := solRmnRemote.NewInitializeInstruction(
		rmnRemoteConfigPDA,
		rmnRemoteCursesPDA,
		chain.DeployerKey.PublicKey(),
		solana.SystemProgramID,
		rmnRemoteProgram,
		programData.Address,
	).ValidateAndBuild()
	if err != nil {
		return fmt.Errorf("failed to build instruction: %w", err)
	}
	if err := chain.Confirm([]solana.Instruction{instruction}); err != nil {
		return fmt.Errorf("failed to confirm initializeRMNRemote: %w", err)
	}
	routerSignerPDA, _, err := solState.FindFeeBillingSignerPDA(routerProgram)
	if err != nil {
		return fmt.Errorf("failed to find Router Signer PDA: %w", err)
	}
	signersIx, err := solRmnRemote.NewSetEventAuthoritiesInstruction([]solana.PublicKey{routerSignerPDA}, rmnRemoteConfigPDA, chain.DeployerKey.PublicKey(), solana.SystemProgramID).ValidateAndBuild()
	if err != nil {
		return fmt.Errorf("failed to generate instruction for set event authorities: %w", err)
	}
	if err := chain.Confirm([]solana.Instruction{signersIx}); err != nil {
		return fmt.Errorf("failed to confirm setEventAuthorities: %w", err)
	}
	e.Logger.Infow("Initialized rmn remote", "chain", chain.String())
	return nil
}

// UPGRADE FUNCTIONS
func generateUpgradeTxns(
	e cldf.Environment,
	chain cldf_solana.Chain,
	ab cldf.AddressBook,
	ds datastore.MutableDataStore,
	config DeployChainContractsConfig,
	newVersion *semver.Version,
	programID solana.PublicKey,
	contractType cldf.ContractType,
) ([]mcmsTypes.Transaction, error) {
	e.Logger.Infow("Generating instruction for upgrading contract", "contractType", contractType)
	txns := make([]mcmsTypes.Transaction, 0)
	bufferProgram, err := DeployAndMaybeSaveToAddressBook(e, chain, ab, ds, contractType, *newVersion, true, "")
	if err != nil {
		return txns, fmt.Errorf("failed to deploy program: %w", err)
	}
	ixn := SetUpgradeAuthority(&e, bufferProgram, chain.DeployerKey.PublicKey(), config.UpgradeConfig.UpgradeAuthority, true)
	if err := chain.Confirm([]solana.Instruction{ixn}); err != nil {
		return txns, fmt.Errorf("failed to confirm setUpgradeAuthority: %w", err)
	}
	upgradeIxn, err := generateUpgradeIxn(
		&e,
		programID,
		bufferProgram,
		chain.DeployerKey.PublicKey(),
		config.UpgradeConfig.UpgradeAuthority,
	)
	if err != nil {
		return txns, fmt.Errorf("failed to generate upgrade instruction: %w", err)
	}
	closeIxn, err := generateCloseBufferIxn(
		&e,
		bufferProgram,
		chain.DeployerKey.PublicKey(),
		config.UpgradeConfig.UpgradeAuthority,
	)
	if err != nil {
		return txns, fmt.Errorf("failed to generate close buffer instruction: %w", err)
	}
	mcmState, err := loadMCMSStateIfDeployed(e, chain.Selector)
	if err != nil {
		return txns, fmt.Errorf("failed to load MCMS with timelock chain state: %w", err)
	}
	timelockSignerPDA := pdasol.GetTimelockSignerPDA(mcmState.TimelockProgram, mcmState.TimelockSeed)

	bufferSize, err := GetSolProgramSize(&e, chain, bufferProgram)
	if err != nil {
		return nil, fmt.Errorf("failed to get buffer size: %w", err)
	}
	// Extend transaction is permissionless, so it is always executed by deployer key
	// It is a solana limitation that PDAs (MCMs in this case) can not manage memory
	extendIxn, err := generateExtendIxn(
		&e,
		chain,
		programID,
		chain.DeployerKey.PublicKey(),
		bufferSize,
	)
	if err != nil {
		return txns, fmt.Errorf("failed to generate extend buffer instruction: %w", err)
	}
	if extendIxn != nil {
		if err := chain.Confirm([]solana.Instruction{extendIxn}); err != nil {
			return txns, fmt.Errorf("failed to confirm instructions: %w", err)
		}
		if err := waitPastDeploySlot(e.GetContext(), chain.Client, programID); err != nil {
			return txns, err
		}
	}

	// if we're not upgrading via timelock, execute the raw ixns
	if config.UpgradeConfig.UpgradeAuthority != timelockSignerPDA {
		ixns := []solana.Instruction{upgradeIxn, closeIxn}
		if err := chain.Confirm(ixns); err != nil {
			return txns, fmt.Errorf("failed to confirm instructions: %w", err)
		}
		return []mcmsTypes.Transaction{}, nil
	}
	upgradeTx, err := BuildMCMSTxn(upgradeIxn, solana.BPFLoaderUpgradeableProgramID.String(), contractType)
	if err != nil {
		return txns, fmt.Errorf("failed to create upgrade transaction: %w", err)
	}
	closeTx, err := BuildMCMSTxn(closeIxn, solana.BPFLoaderUpgradeableProgramID.String(), contractType)
	if err != nil {
		return txns, fmt.Errorf("failed to create close transaction: %w", err)
	}
	txns = append(txns, *upgradeTx, *closeTx)
	return txns, nil
}

// waitPastDeploySlot blocks until the finalized slot is past the slot a program was last deployed
// or extended in. The loader rejects an Upgrade sent in that same slot ("Program was
// deployed in this block already").
func waitPastDeploySlot(ctx context.Context, client *solRpc.Client, programID solana.PublicKey) error {
	// deploySlot reads at confirmed: a finalized read would not yet see the extend.
	lastDeploySlot, err := deploySlot(ctx, client, programID)
	if err != nil {
		return err
	}
	for {
		slot, err := client.GetSlot(ctx, solRpc.CommitmentFinalized)
		if err != nil {
			return fmt.Errorf("get current slot: %w", err)
		}
		if slot > lastDeploySlot {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(slotPollInterval):
		}
	}
}

const slotPollInterval = 200 * time.Millisecond

// deploySlot returns the slot a program was last deployed, upgraded or extended in.
func deploySlot(ctx context.Context, client *solRpc.Client, programID solana.PublicKey) (uint64, error) {
	programDataAccount, _, _ := solana.FindProgramAddress([][]byte{programID.Bytes()}, solana.BPFLoaderUpgradeableProgramID)
	acct, err := client.GetAccountInfoWithOpts(ctx, programDataAccount,
		&solRpc.GetAccountInfoOpts{Commitment: solRpc.CommitmentConfirmed})
	if err != nil {
		return 0, fmt.Errorf("read program data account: %w", err)
	}
	if acct == nil || acct.Value == nil {
		return 0, fmt.Errorf("program data account does not exist: %s", programDataAccount)
	}
	raw := acct.Value.Data.GetBinary()
	if len(raw) < 12 {
		return 0, fmt.Errorf("program data account too short: %d bytes", len(raw))
	}
	// layout: u32 enum tag, u64 slot, Option<Pubkey> authority
	return binary.LittleEndian.Uint64(raw[4:12]), nil
}

func generateUpgradeIxn(
	e *cldf.Environment,
	programID solana.PublicKey,
	bufferAddress solana.PublicKey,
	spillAddress solana.PublicKey,
	upgradeAuthority solana.PublicKey,
) (solana.Instruction, error) {
	// Derive the program data address
	programDataAccount, _, _ := solana.FindProgramAddress([][]byte{programID.Bytes()}, solana.BPFLoaderUpgradeableProgramID)

	// Accounts involved in the transaction
	keys := solana.AccountMetaSlice{
		solana.NewAccountMeta(programDataAccount, true, false), // Program account (writable)
		solana.NewAccountMeta(programID, true, false),
		solana.NewAccountMeta(bufferAddress, true, false),             // Buffer account (writable)
		solana.NewAccountMeta(spillAddress, true, false),              // Spill account (writable)
		solana.NewAccountMeta(solana.SysVarRentPubkey, false, false),  // System program
		solana.NewAccountMeta(solana.SysVarClockPubkey, false, false), // System program
		solana.NewAccountMeta(upgradeAuthority, false, true),          // Current upgrade authority (signer)
	}

	instruction := solana.NewInstruction(
		solana.BPFLoaderUpgradeableProgramID,
		keys,
		// https://github.com/solana-playground/solana-playground/blob/2998d4cf381aa319d26477c5d4e6d15059670a75/vscode/src/commands/deploy/bpf-upgradeable/bpf-upgradeable.ts#L66
		[]byte{3, 0, 0, 0}, // 4-byte Upgrade instruction identifier
	)

	return instruction, nil
}

// minExtendProgramBytes is the smallest extension the upgradeable loader accepts. A
// smaller one fails with "ExtendProgram requires a minimum of 10240 additional bytes".
const minExtendProgramBytes = 10_240

// extendHeadroomBytes is extra room added to every extension, on top of what the new
// program needs.
const extendHeadroomBytes = 4096

// programDataHeaderBytes is the header of a program data account. An Upgrade needs the
// program data account to be larger than the buffer account by this much; with equal
// sizes it fails.
const programDataHeaderBytes = 45

func generateExtendIxn(
	e *cldf.Environment,
	chain cldf_solana.Chain,
	programID solana.PublicKey,
	payer solana.PublicKey,
	newProgramSize int,
) (*solana.GenericInstruction, error) {
	// Derive the program data address
	programDataAccount, _, _ := solana.FindProgramAddress([][]byte{programID.Bytes()}, solana.BPFLoaderUpgradeableProgramID)

	programDataSize, err := GetSolProgramSize(e, chain, programDataAccount)
	if err != nil {
		return nil, fmt.Errorf("failed to get program size: %w", err)
	}
	e.Logger.Debugw("Program data size", "programDataSize", programDataSize)

	// newProgramSize is the size of the buffer account
	requiredSize := newProgramSize + programDataHeaderBytes
	e.Logger.Debugw("Required program data size", "requiredSize", requiredSize)
	if requiredSize <= programDataSize {
		e.Logger.Debugf("Program data account of %d bytes already fits the %d bytes required", programDataSize, requiredSize)
		return nil, nil
	}
	// Extend by what the new program needs plus some headroom, and by no less than the
	// loader accepts.
	extraBytes := max(requiredSize-programDataSize, minExtendProgramBytes-extendHeadroomBytes) + extendHeadroomBytes
	if extraBytes > math.MaxUint32 {
		return nil, fmt.Errorf("extra bytes %d exceeds maximum value %d", extraBytes, uint32(math.MaxUint32))
	}
	// https://github.com/solana-labs/solana/blob/7700cb3128c1f19820de67b81aa45d18f73d2ac0/sdk/program/src/loader_upgradeable_instruction.rs#L146
	data := binary.LittleEndian.AppendUint32([]byte{}, 6)             // 4-byte Extend instruction identifier
	data = binary.LittleEndian.AppendUint32(data, uint32(extraBytes)) //nolint:gosec // G115: guarded above

	keys := solana.AccountMetaSlice{
		solana.NewAccountMeta(programDataAccount, true, false),      // Program data account (writable)
		solana.NewAccountMeta(programID, true, false),               // Program account (writable)
		solana.NewAccountMeta(solana.SystemProgramID, false, false), // System program
		solana.NewAccountMeta(payer, true, true),                    // Payer for rent
	}

	ixn := solana.NewInstruction(
		solana.BPFLoaderUpgradeableProgramID,
		keys,
		data,
	)

	return ixn, nil
}

func generateCloseBufferIxn(
	e *cldf.Environment,
	programAddress solana.PublicKey,
	recipient solana.PublicKey,
	upgradeAuthority solana.PublicKey,
) (solana.Instruction, error) {
	keys := solana.AccountMetaSlice{
		solana.Meta(programAddress).WRITE(),
		solana.Meta(recipient).WRITE(),
		solana.Meta(upgradeAuthority).SIGNER(),
	}

	instruction := solana.NewInstruction(
		solana.BPFLoaderUpgradeableProgramID,
		keys,
		// https://github.com/solana-playground/solana-playground/blob/2998d4cf381aa319d26477c5d4e6d15059670a75/vscode/src/commands/deploy/bpf-upgradeable/bpf-upgradeable.ts#L78
		[]byte{5, 0, 0, 0}, // 4-byte Close instruction identifier
	)

	return instruction, nil
}

func generateCloseProgramIxn(
	e *cldf.Environment,
	programAddress solana.PublicKey,
	recipient solana.PublicKey,
	upgradeAuthority solana.PublicKey,
) (solana.Instruction, error) {
	// Derive the program data address
	programDataAccount, _, _ := solana.FindProgramAddress([][]byte{programAddress.Bytes()}, solana.BPFLoaderUpgradeableProgramID)

	keys := solana.AccountMetaSlice{
		solana.Meta(programDataAccount).WRITE(),
		solana.Meta(recipient).WRITE(),
		solana.Meta(upgradeAuthority).SIGNER(),
		solana.Meta(programAddress).WRITE(),
	}

	instruction := solana.NewInstruction(
		solana.BPFLoaderUpgradeableProgramID,
		keys,
		// https://github.com/solana-playground/solana-playground/blob/2998d4cf381aa319d26477c5d4e6d15059670a75/vscode/src/commands/deploy/bpf-upgradeable/bpf-upgradeable.ts#L78
		[]byte{5, 0, 0, 0}, // 4-byte Close instruction identifier
	)

	return instruction, nil
}

// HELPER FUNCTIONS
func GetSolProgramSize(e *cldf.Environment, chain cldf_solana.Chain, programID solana.PublicKey) (int, error) {
	accountInfo, err := chain.Client.GetAccountInfoWithOpts(e.GetContext(), programID, &solRpc.GetAccountInfoOpts{
		Commitment: cldf_solana.SolDefaultCommitment,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to get account info: %w", err)
	}
	if accountInfo == nil {
		return 0, fmt.Errorf("program account not found: %w", err)
	}
	programBytes := len(accountInfo.Value.Data.GetBinary())
	return programBytes, nil
}

func getSolProgramData(e cldf.Environment, chain cldf_solana.Chain, programID solana.PublicKey) (struct {
	DataType uint32
	Address  solana.PublicKey
}, error,
) {
	var programData struct {
		DataType uint32
		Address  solana.PublicKey
	}
	data, err := chain.Client.GetAccountInfoWithOpts(e.GetContext(), programID, &solRpc.GetAccountInfoOpts{
		Commitment: solRpc.CommitmentConfirmed,
	})
	if err != nil {
		return programData, fmt.Errorf("failed to deploy program: %w", err)
	}

	err = solBinary.UnmarshalBorsh(&programData, data.Bytes())
	if err != nil {
		return programData, fmt.Errorf("failed to unmarshal program data: %w", err)
	}
	return programData, nil
}

type CloseBuffersConfig struct {
	ChainSelector uint64
	Buffers       []string
	Programs      []string
	MCMS          *cldfproposalutils.TimelockConfig
}

func CloseBuffersChangeset(e cldf.Environment, cfg CloseBuffersConfig) (cldf.ChangesetOutput, error) {
	e.Logger.Infow("Closing existing buffers", "chainSelector", cfg.ChainSelector, "buffers", cfg.Buffers, "programs", cfg.Programs)
	txns := make([]mcmsTypes.Transaction, 0)
	authority := e.BlockChains.SolanaChains()[cfg.ChainSelector].DeployerKey.PublicKey()
	if cfg.MCMS != nil {
		timelockSignerPDA, err := FetchTimelockSigner(e, cfg.ChainSelector)
		if err != nil {
			return cldf.ChangesetOutput{}, err
		}
		authority = timelockSignerPDA
	}
	allIxns := make([]solana.Instruction, 0)
	for _, buffer := range cfg.Buffers {
		closeIxn, err := generateCloseBufferIxn(
			&e,
			solana.MustPublicKeyFromBase58(buffer),
			e.BlockChains.SolanaChains()[cfg.ChainSelector].DeployerKey.PublicKey(), // always redeem to the deployer key
			authority,
		)
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to generate close buffer instruction: %w", err)
		}
		allIxns = append(allIxns, closeIxn)
	}
	for _, program := range cfg.Programs {
		closeIxn, err := generateCloseProgramIxn(
			&e,
			solana.MustPublicKeyFromBase58(program),
			e.BlockChains.SolanaChains()[cfg.ChainSelector].DeployerKey.PublicKey(), // always redeem to the deployer key
			authority,
		)
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to generate close program instruction: %w", err)
		}
		allIxns = append(allIxns, closeIxn)
	}
	for _, closeIxn := range allIxns {
		if cfg.MCMS == nil {
			if err := e.BlockChains.SolanaChains()[cfg.ChainSelector].Confirm([]solana.Instruction{closeIxn}); err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("failed to confirm instructions: %w", err)
			}
		} else {
			closeTx, err := BuildMCMSTxn(closeIxn, solana.BPFLoaderUpgradeableProgramID.String(), shared.BPFUpgradeable)
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("failed to create close transaction: %w", err)
			}
			txns = append(txns, *closeTx)
		}
	}
	if len(txns) > 0 {
		proposal, err := BuildProposalsForTxnsWithConfig(
			e, cfg.ChainSelector, "proposal to close existing programs", cfg.MCMS, txns,
		)
		if err != nil {
			return cldf.ChangesetOutput{}, fmt.Errorf("failed to build proposal: %w", err)
		}
		return cldf.ChangesetOutput{
			MCMSTimelockProposals: []mcms.TimelockProposal{*proposal},
		}, nil
	}
	return cldf.ChangesetOutput{}, nil
}

// loadMCMSStateIfDeployed loads the chain's default MCMS bundle from the datastore. A chain
// without MCMS yields an empty state, as the address-book loader this replaces did.
func loadMCMSStateIfDeployed(e cldf.Environment, chainSelector uint64) (*solstate.MCMSWithTimelockState, error) {
	if e.DataStore == nil {
		return nil, errors.New("datastore not available to load MCMS state")
	}
	refs, err := e.DataStore.Addresses().Fetch()
	if err != nil {
		return nil, fmt.Errorf("failed to fetch address refs: %w", err)
	}
	bundle, err := shared.MCMSBundleRefs(refs, chainSelector, shared.DefaultMCMSQualifier)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve mcms bundle: %w", err)
	}
	return solstate.MaybeLoadMCMSWithTimelockChainStateV2(bundle)
}

// findOffRampAtVersion returns the offramp recorded in the datastore at exactly version, or the
// zero key if there is none. A redeployed offramp is recorded at its new version.
func findOffRampAtVersion(e cldf.Environment, chainSelector uint64, version *semver.Version) (solana.PublicKey, error) {
	if e.DataStore == nil {
		return solana.PublicKey{}, errors.New("datastore not available to look up the offramp")
	}
	for _, ref := range e.DataStore.Addresses().Filter(
		datastore.AddressRefByChainSelector(chainSelector),
		datastore.AddressRefByType(datastore.ContractType(shared.OffRamp)),
		datastore.AddressRefByVersion(version),
	) {
		if ref.Labels.Contains(shared.SupersededLabel) {
			continue
		}
		address, err := solana.PublicKeyFromBase58(ref.Address)
		if err != nil {
			return solana.PublicKey{}, fmt.Errorf("invalid offramp address %q: %w", ref.Address, err)
		}
		return address, nil
	}
	return solana.PublicKey{}, nil
}
