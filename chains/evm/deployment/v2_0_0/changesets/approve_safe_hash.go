package changesets

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	chain_selectors "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm/operations/contract"
	cldf_deployment "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/safe"
	common_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	cs_changesets "github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
)

// SafeHashApproval is one Safe transaction hash for the timelock to approve.
type SafeHashApproval struct {
	ChainSelector uint64         `json:"chainSelector" yaml:"chainSelector"`
	SafeAddress   common.Address `json:"safeAddress"   yaml:"safeAddress"`
	SafeTxHash    common.Hash    `json:"safeTxHash"    yaml:"safeTxHash"`
}

type ApproveSafeHashCfg struct {
	Input []SafeHashApproval `json:"input" yaml:"input"`
}

// ApproveSafeHash makes the MCMS timelock call approveHash on Safes that list the timelock as an owner.
// The timelock then counts as one signer for each Safe transaction. Another Safe owner collects the other
// signatures and executes the Safe transaction.
//
// The changeset rejects a Safe that does not list the timelock as an owner, because approveHash would revert.
// It skips a hash that the timelock already approved, so a rerun proposes only what is missing.
// An approval cannot be revoked after the timelock executes it.
//
// The changeset rejects the cancel action. A cancel targets the operation ID, which the timelock derives
// from the batch calls and the salt. A rerun can build a different batch, because it skips hashes that
// were approved in the meantime. A rerun also gets a different salt unless ValidUntil matches the
// scheduled proposal exactly. Either case leaves the scheduled approval pending. To cancel, transform
// the scheduled proposal file with "mcms proposal cancel", which copies its calls and pins its salt.
var ApproveSafeHash = func(
	mcmsRegistry *cs_changesets.MCMSReaderRegistry,
) cldf_deployment.ChangeSetV2[cs_changesets.WithMCMS[ApproveSafeHashCfg]] {
	return cldf_deployment.CreateChangeSet(
		applyApproveSafeHash(mcmsRegistry),
		verifyApproveSafeHash,
	)
}

func verifyApproveSafeHash(
	e cldf_deployment.Environment,
	input cs_changesets.WithMCMS[ApproveSafeHashCfg],
) error {
	if input.MCMS.TimelockAction == mcms_types.TimelockActionCancel {
		return errors.New("cancel is not supported: transform the scheduled proposal with \"mcms proposal cancel\"")
	}
	if len(input.Cfg.Input) == 0 {
		return errors.New("at least one entry is required in input")
	}

	evmChains := e.BlockChains.EVMChains()
	seen := common_utils.NewSet[SafeHashApproval]()
	for _, approval := range input.Cfg.Input {
		if _, ok := evmChains[approval.ChainSelector]; !ok {
			return fmt.Errorf("chain selector %d not found in environment EVM chains", approval.ChainSelector)
		}
		if approval.SafeAddress == (common.Address{}) {
			return fmt.Errorf("zero Safe address for chain %d", approval.ChainSelector)
		}
		if approval.SafeTxHash == (common.Hash{}) {
			return fmt.Errorf("zero Safe transaction hash for Safe %s on chain %d", approval.SafeAddress, approval.ChainSelector)
		}
		if seen.Add(approval) {
			return fmt.Errorf("duplicate entry for hash %s on Safe %s on chain %d",
				approval.SafeTxHash, approval.SafeAddress, approval.ChainSelector)
		}
	}

	return nil
}

func applyApproveSafeHash(
	mcmsRegistry *cs_changesets.MCMSReaderRegistry,
) func(
	cldf_deployment.Environment,
	cs_changesets.WithMCMS[ApproveSafeHashCfg],
) (cldf_deployment.ChangesetOutput, error) {
	return func(
		e cldf_deployment.Environment,
		input cs_changesets.WithMCMS[ApproveSafeHashCfg],
	) (cldf_deployment.ChangesetOutput, error) {
		mcmsReader, ok := mcmsRegistry.GetMCMSReader(chain_selectors.FamilyEVM)
		if !ok {
			return cldf_deployment.ChangesetOutput{}, errors.New("no MCMS reader registered for the EVM family")
		}

		evmChains := e.BlockChains.EVMChains()
		// Chains keep the order in which they first appear in the input, so the proposal is reproducible for a given config.
		chainOrder := make([]uint64, 0, len(input.Cfg.Input))
		writesByChain := make(map[uint64][]contract.WriteOutput)
		reports := make([]cldf_ops.Report[any, any], 0, len(input.Cfg.Input))
		approvalLines := make([]string, 0, len(input.Cfg.Input))

		for _, approval := range input.Cfg.Input {
			sel := approval.ChainSelector
			chain, ok := evmChains[sel]
			if !ok {
				return cldf_deployment.ChangesetOutput{}, fmt.Errorf("chain selector %d not found in environment EVM chains", sel)
			}

			timelockRef, err := mcmsReader.GetTimelockRef(e, sel, input.MCMS)
			if err != nil {
				return cldf_deployment.ChangesetOutput{}, fmt.Errorf("failed to get timelock for chain %d: %w", sel, err)
			}
			if datastore_utils.IsAddressRefEmpty(timelockRef) {
				return cldf_deployment.ChangesetOutput{}, fmt.Errorf("no timelock found for chain %d", sel)
			}
			timelock := common.HexToAddress(timelockRef.Address)

			approved, err := isSafeHashApproved(e.OperationsBundle, chain, approval, timelock)
			if err != nil {
				return cldf_deployment.ChangesetOutput{}, err
			}
			if approved {
				e.Logger.Infof("No-op: timelock %s already approved hash %s on Safe %s on chain %d, skipping",
					timelock, approval.SafeTxHash, approval.SafeAddress, sel)

				continue
			}

			report, err := cldf_ops.ExecuteOperation(e.OperationsBundle, safe.ApproveHash, chain,
				contract.FunctionInput[common.Hash]{
					ChainSelector: sel,
					Address:       approval.SafeAddress,
					Args:          approval.SafeTxHash,
				})
			if err != nil {
				return cldf_deployment.ChangesetOutput{}, fmt.Errorf(
					"failed to prepare approveHash for hash %s on Safe %s on chain %d: %w",
					approval.SafeTxHash, approval.SafeAddress, sel, err)
			}

			if _, seen := writesByChain[sel]; !seen {
				chainOrder = append(chainOrder, sel)
			}
			writesByChain[sel] = append(writesByChain[sel], report.Output)
			reports = append(reports, report.ToGenericReport())
			approvalLines = append(approvalLines,
				fmt.Sprintf("Chain %d: Safe %s approveHash(%s)", sel, approval.SafeAddress, approval.SafeTxHash))
		}

		// MCMS executes a batch operation atomically, so all approvals on one chain land together.
		batchOps := make([]mcms_types.BatchOperation, 0, len(chainOrder))
		for _, sel := range chainOrder {
			batch, err := contract.NewBatchOperationFromWrites(writesByChain[sel])
			if err != nil {
				return cldf_deployment.ChangesetOutput{}, fmt.Errorf("failed to create batch from writes on chain %d: %w", sel, err)
			}
			batchOps = append(batchOps, batch)
		}

		// The proposal analyzer finds an ABI only for addresses in the datastore, and Safes are not in it.
		// The description lists each approval, so signers can check the calldata without a decoder.
		descriptionLines := approvalLines
		if input.MCMS.Description != "" {
			descriptionLines = append([]string{input.MCMS.Description}, approvalLines...)
		}
		mcmsInput := input.MCMS
		mcmsInput.Description = strings.Join(descriptionLines, "\n")

		return cs_changesets.NewOutputBuilder(e, mcmsRegistry).
			WithReports(reports).
			WithBatchOps(batchOps).
			Build(mcmsInput)
	}
}

// isSafeHashApproved returns true when the timelock already approved the hash.
// It returns an error when approveHash from the timelock would revert.
func isSafeHashApproved(
	b cldf_ops.Bundle,
	chain evm.Chain,
	approval SafeHashApproval,
	timelock common.Address,
) (bool, error) {
	// WithForceExecute so a rerun reads current chain state, not a cached report.
	ownersReport, err := cldf_ops.ExecuteOperation(b, safe.GetOwners, chain,
		contract.FunctionInput[struct{}]{
			ChainSelector: chain.Selector,
			Address:       approval.SafeAddress,
		},
		cldf_ops.WithForceExecute[contract.FunctionInput[struct{}], evm.Chain](),
	)
	if err != nil {
		return false, fmt.Errorf("failed to read owners of Safe %s on chain %d: %w",
			approval.SafeAddress, chain.Selector, err)
	}
	if !slices.Contains(ownersReport.Output, timelock) {
		return false, fmt.Errorf("timelock %s is not an owner of Safe %s on chain %d, so approveHash would revert",
			timelock, approval.SafeAddress, chain.Selector)
	}

	approvedReport, err := cldf_ops.ExecuteOperation(b, safe.ApprovedHashes, chain,
		contract.FunctionInput[safe.ApprovedHashesArgs]{
			ChainSelector: chain.Selector,
			Address:       approval.SafeAddress,
			Args:          safe.ApprovedHashesArgs{Owner: timelock, Hash: approval.SafeTxHash},
		},
		cldf_ops.WithForceExecute[contract.FunctionInput[safe.ApprovedHashesArgs], evm.Chain](),
	)
	if err != nil {
		return false, fmt.Errorf("failed to read approval of hash %s on Safe %s on chain %d: %w",
			approval.SafeTxHash, approval.SafeAddress, chain.Selector, err)
	}

	return approvedReport.Output.Sign() != 0, nil
}
