package deploy

import (
	"fmt"

	"github.com/Masterminds/semver/v3"
	chain_selectors "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
)

type TransferOwnershipInput struct {
	ChainInputs    []TransferOwnershipPerChainInput
	AdapterVersion *semver.Version
	MCMS           mcms.Input
}

type TransferOwnershipPerChainInput struct {
	ChainSelector uint64
	ContractRef   []datastore.AddressRef
	CurrentOwner  string
	ProposedOwner string
	// TimelockAddress is the timelock that executes the ownership change. It is resolved
	// per call from the MCMS reader so adapters do not need to keep mutable per-chain state.
	TimelockAddress string
}

func resolveTimelockAddress(
	e cldf.Environment,
	mcmsRegistry *changesets.MCMSReaderRegistry,
	chainSelector uint64,
	mcmsInput mcms.Input,
) (string, error) {
	family, err := chain_selectors.GetSelectorFamily(chainSelector)
	if err != nil {
		return "", fmt.Errorf("failed to get chain family for selector %d: %w", chainSelector, err)
	}
	mcmsReader, ok := mcmsRegistry.GetMCMSReader(family)
	if !ok {
		return "", fmt.Errorf("no MCMS reader registered for chain family '%s'", family)
	}
	timelockRef, err := mcmsReader.GetTimelockRef(e, chainSelector, mcmsInput)
	if err != nil {
		return "", fmt.Errorf("failed to get timelock ref for chain %d: %w", chainSelector, err)
	}
	return timelockRef.Address, nil
}

func AcceptOwnershipChangeset(cr *TransferOwnershipAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) cldf.ChangeSetV2[TransferOwnershipInput] {
	return cldf.CreateChangeSet(acceptOwnershipApply(cr, mcmsRegistry), acceptOwnershipVerify(cr, mcmsRegistry))
}

func acceptOwnershipApply(cr *TransferOwnershipAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) func(cldf.Environment, TransferOwnershipInput) (cldf.ChangesetOutput, error) {
	return func(e cldf.Environment, input TransferOwnershipInput) (cldf.ChangesetOutput, error) {
		batchOps := make([]mcms_types.BatchOperation, 0)
		reports := make([]cldf_ops.Report[any, any], 0)
		for _, perChainInputs := range input.ChainInputs {
			adapter, err := cr.GetAdapterByChainSelector(perChainInputs.ChainSelector, input.AdapterVersion)
			if err != nil {
				return cldf.ChangesetOutput{}, err
			}
			err = adapter.InitializeTimelockAddress(e, input.MCMS)
			if err != nil {
				return cldf.ChangesetOutput{}, err
			}
			perChainInputs.TimelockAddress, err = resolveTimelockAddress(e, mcmsRegistry, perChainInputs.ChainSelector, input.MCMS)
			if err != nil {
				return cldf.ChangesetOutput{}, err
			}
			for i, contractRef := range perChainInputs.ContractRef {
				addrRef, err := TryNormalizeAddressRef(perChainInputs.ChainSelector, contractRef)
				if err != nil {
					return cldf.ChangesetOutput{}, fmt.Errorf("failed to normalize contract ref %s for chain %d: %w", datastore_utils.SprintRef(contractRef), perChainInputs.ChainSelector, err)
				}
				addrRef, err = resolveContractRef(e, perChainInputs.ChainSelector, addrRef)
				if err != nil {
					return cldf.ChangesetOutput{}, err
				}
				perChainInputs.ContractRef[i] = addrRef
			}
			report, err := cldf_ops.ExecuteSequence(e.OperationsBundle, adapter.SequenceAcceptOwnership(), e.BlockChains, perChainInputs)
			if err != nil {
				return cldf.ChangesetOutput{}, err
			}
			batchOps = append(batchOps, report.Output.BatchOps...)
			reports = append(reports, report.ExecutionReports...)
		}
		return changesets.NewOutputBuilder(e, mcmsRegistry).
			WithReports(reports).
			WithBatchOps(batchOps).
			Build(input.MCMS)
	}
}

func acceptOwnershipVerify(cr *TransferOwnershipAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) func(cldf.Environment, TransferOwnershipInput) error {
	return func(e cldf.Environment, input TransferOwnershipInput) error {
		return nil
	}
}

func TransferOwnershipChangeset(cr *TransferOwnershipAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) cldf.ChangeSetV2[TransferOwnershipInput] {
	return cldf.CreateChangeSet(transferOwnershipApply(cr, mcmsRegistry), transferOwnershipVerify(cr, mcmsRegistry))
}

func transferOwnershipApply(cr *TransferOwnershipAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) func(cldf.Environment, TransferOwnershipInput) (cldf.ChangesetOutput, error) {
	return func(e cldf.Environment, input TransferOwnershipInput) (cldf.ChangesetOutput, error) {
		batchOps := make([]mcms_types.BatchOperation, 0)
		reports := make([]cldf_ops.Report[any, any], 0)
		for _, perChainInputs := range input.ChainInputs {
			adapter, err := cr.GetAdapterByChainSelector(perChainInputs.ChainSelector, input.AdapterVersion)
			if err != nil {
				return cldf.ChangesetOutput{}, err
			}
			for i, contractRef := range perChainInputs.ContractRef {
				addrRef, err := TryNormalizeAddressRef(perChainInputs.ChainSelector, contractRef)
				if err != nil {
					return cldf.ChangesetOutput{}, fmt.Errorf("failed to normalize contract ref %s for chain %d: %w", datastore_utils.SprintRef(contractRef), perChainInputs.ChainSelector, err)
				}
				addrRef, err = resolveContractRef(e, perChainInputs.ChainSelector, addrRef)
				if err != nil {
					return cldf.ChangesetOutput{}, err
				}
				perChainInputs.ContractRef[i] = addrRef
			}
			if requiresMCMSProposal(input.MCMS) {
				perChainInputs.TimelockAddress, err = resolveTimelockAddress(e, mcmsRegistry, perChainInputs.ChainSelector, input.MCMS)
				if err != nil {
					return cldf.ChangesetOutput{}, err
				}
			}
			chainBatchOps, chainReports, err := transferAndAcceptOwnership(e, adapter, perChainInputs, input.MCMS)
			if err != nil {
				return cldf.ChangesetOutput{}, err
			}
			batchOps = append(batchOps, chainBatchOps...)
			reports = append(reports, chainReports...)
		}

		// If MCMS fields are not populated, there will be no mcms proposal. Just return the reports
		if err := validateMCMSForProposal(input.MCMS, batchOps); err != nil {
			output := cldf.ChangesetOutput{}
			output.Reports = reports
			return output, nil
		}

		return changesets.NewOutputBuilder(e, mcmsRegistry).
			WithReports(reports).
			WithBatchOps(batchOps).
			Build(input.MCMS)
	}
}

func transferOwnershipVerify(cr *TransferOwnershipAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) func(cldf.Environment, TransferOwnershipInput) error {
	return func(e cldf.Environment, input TransferOwnershipInput) error {
		return nil
	}
}

func TransferToTimelock(chainSel uint64, e cldf.Environment, mcmsInput mcms.Input, addressRefs []datastore.AddressRef, mcmsRegistry *changesets.MCMSReaderRegistry, transferOwnershipReg *TransferOwnershipAdapterRegistry) ([]mcms_types.BatchOperation, []cldf_ops.Report[any, any], error) {
	family, err := chain_selectors.GetSelectorFamily(chainSel)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get chain family for selector %d: %w", chainSel, err)
	}
	mcmsReader, ok := mcmsRegistry.GetMCMSReader(family)
	if !ok {
		return nil, nil, fmt.Errorf("no MCMS reader registered for chain family '%s'", family)
	}
	timelockRef, err := mcmsReader.GetTimelockRef(e, chainSel, mcmsInput)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get timelock ref for chain %d: %w", chainSel, err)
	}

	adapter, err := transferOwnershipReg.GetAdapterByChainSelector(chainSel, MCMSVersion)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get transfer ownership adapter for chain %d: %w", chainSel, err)
	}

	ownershipInput := TransferOwnershipPerChainInput{
		ChainSelector:   chainSel,
		ContractRef:     addressRefs,
		ProposedOwner:   timelockRef.Address,
		TimelockAddress: timelockRef.Address,
	}
	return transferAndAcceptOwnership(e, adapter, ownershipInput, mcmsInput)
}

// resolveContractRef attempts to enrich ref with full metadata from the datastore.
// *) 0 matches: error if ref.Address is "", otherwise warn and return the input ref as-is (Address is sufficient for the ownership sequence; Type is used only for logging)
// *) >1 matches: always a hard error regardless of whether Address is set, since ambiguous results indicate a datastore inconsistency that should not be silently bypassed
// *) =1 match: returns the enriched ref
func resolveContractRef(e cldf.Environment, chainSelector uint64, ref datastore.AddressRef) (datastore.AddressRef, error) {
	ref.ChainSelector = chainSelector
	matches := e.DataStore.Addresses().Filter(datastore_utils.AddressRefToFilters(ref)...)
	switch len(matches) {
	case 0:
		if ref.Address != "" {
			e.Logger.Warnf("contract ref %s not found in datastore for chain %d - using provided ref instead", datastore_utils.SprintRef(ref), chainSelector)
			return ref, nil
		}
		return datastore.AddressRef{}, fmt.Errorf("contract ref %s not found in datastore for chain %d", datastore_utils.SprintRef(ref), chainSelector)
	case 1:
		return matches[0], nil
	default:
		return datastore.AddressRef{}, fmt.Errorf("ambiguous contract ref %s for chain %d: found %d matches in datastore, expected exactly 1", datastore_utils.SprintRef(ref), chainSelector, len(matches))
	}
}

// transferAndAcceptOwnership executes the transfer ownership sequence via MCMS and,
// if needed, the accept ownership sequence for the given contracts on a single chain.
func transferAndAcceptOwnership(
	e cldf.Environment,
	adapter TransferOwnershipAdapter,
	input TransferOwnershipPerChainInput,
	mcmsInput mcms.Input,
) ([]mcms_types.BatchOperation, []cldf_ops.Report[any, any], error) {
	batchOps := make([]mcms_types.BatchOperation, 0)
	reports := make([]cldf_ops.Report[any, any], 0)

	if requiresMCMSProposal(mcmsInput) {
		if err := adapter.InitializeTimelockAddress(e, mcmsInput); err != nil {
			return nil, nil, fmt.Errorf("failed to initialize timelock address for chain %d: %w", input.ChainSelector, err)
		}
	}

	transferReport, err := cldf_ops.ExecuteSequence(e.OperationsBundle, adapter.SequenceTransferOwnershipViaMCMS(), e.BlockChains, input)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to transfer ownership on chain %d: %w", input.ChainSelector, err)
	}
	batchOps = append(batchOps, transferReport.Output.BatchOps...)
	reports = append(reports, transferReport.ExecutionReports...)

	needAccept, err := adapter.ShouldAcceptOwnershipWithTransferOwnership(e, input)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to check accept ownership on chain %d: %w", input.ChainSelector, err)
	}
	if needAccept {
		acceptReport, err := cldf_ops.ExecuteSequence(e.OperationsBundle, adapter.SequenceAcceptOwnership(), e.BlockChains, input)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to accept ownership on chain %d: %w", input.ChainSelector, err)
		}
		batchOps = append(batchOps, acceptReport.Output.BatchOps...)
		reports = append(reports, acceptReport.ExecutionReports...)
	}
	return batchOps, reports, nil
}

// requiresMCMSProposal reports whether the input includes MCMS proposal configuration.
// Direct EOA-to-EOA ownership transfers omit MCMS fields and execute on-chain immediately.
func requiresMCMSProposal(input mcms.Input) bool {
	return input.TimelockAction != ""
}

func validateMCMSForProposal(input mcms.Input, batchOps []mcms_types.BatchOperation) error {
	if len(batchOps) == 0 {
		return nil
	}
	return input.Validate()
}
