package sequences

import (
	"bytes"
	"fmt"
	"maps"
	"slices"

	"github.com/Masterminds/semver/v3"
	"github.com/gagliardetto/solana-go"
	fqops "github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/v1_6_0/operations/fee_quoter"
	"github.com/smartcontractkit/chainlink-ccip/chains/solana/gobindings/v1_6_4/fee_quoter"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

type FeeQuoterSetTokenTransferFeeConfigSequenceInput struct {
	RemoteChainConfigs map[uint64]map[solana.PublicKey]fee_quoter.TokenTransferFeeConfig
	FeeQuoter          solana.PublicKey
	Selector           uint64
}

func (a *SolanaAdapter) SetTokenTransferFee() *cldf_ops.Sequence[FeeQuoterSetTokenTransferFeeConfigSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return SetTokenTransferFeeConfig
}

var SetTokenTransferFeeConfig = cldf_ops.NewSequence(
	"fee-quoter:set-token-transfer-fee-config",
	semver.MustParse("1.6.0"),
	"Sets token transfer fee configs on the FeeQuoter 1.6.0 contract",
	func(b operations.Bundle, chains cldf_chain.BlockChains, input FeeQuoterSetTokenTransferFeeConfigSequenceInput) (sequences.OnChainOutput, error) {
		var result sequences.OnChainOutput
		chain, ok := chains.SolanaChains()[input.Selector]
		if !ok {
			return sequences.OnChainOutput{}, fmt.Errorf("solana chain with selector %d not found", input.Selector)
		}
		for _, dst := range slices.Sorted(maps.Keys(input.RemoteChainConfigs)) {
			dstCfg := input.RemoteChainConfigs[dst]
			for _, tok := range slices.SortedFunc(maps.Keys(dstCfg), func(a, b solana.PublicKey) int {
				return bytes.Compare(a[:], b[:])
			}) {
				feeCfg := dstCfg[tok]
				out, err := operations.ExecuteOperation(b,
					fqops.SetTokenTransferFeeConfig,
					chain,
					fqops.SetTokenTransferFeeConfigInput{
						SrcSelector: input.Selector,
						DstSelector: dst,
						FeeQuoter:   input.FeeQuoter,
						Config:      feeCfg,
						Token:       tok,
					},
				)
				if err != nil {
					return sequences.OnChainOutput{}, fmt.Errorf("failed to set token transfer fee config for token %s and destination %d: %w", tok, dst, err)
				}
				result.Addresses = append(result.Addresses, out.Output.Addresses...)
				result.BatchOps = append(result.BatchOps, out.Output.BatchOps...)
			}
		}
		return result, nil
	},
)
