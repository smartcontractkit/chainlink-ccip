package adapters

import (
	"fmt"

	"github.com/smartcontractkit/chainlink-ccip/deployment/fees"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

var _ fees.FeeResolver = (*SolanaFeeResolver)(nil)

// SolanaFeeResolver resolves the Solana fee Router for the legacy tooling.
// Consumers that need it must register it explicitly with RegisterFeeResolver.
// Do not register it alongside the v2 Solana fee resolver.
type SolanaFeeResolver struct{}

func (a *SolanaFeeResolver) GetOnRampRef(_ cldf_ops.Bundle, chains cldf_chain.BlockChains, ds datastore.DataStore, src uint64, dst uint64) (datastore.AddressRef, error) {
	if _, ok := chains.SolanaChains()[src]; !ok {
		return datastore.AddressRef{}, fmt.Errorf("solana chain not found for selector %d", src)
	}

	routerRef, err := resolveRouterRef(ds, src)
	if err != nil {
		return datastore.AddressRef{}, fmt.Errorf("failed to get Router address ref for src %d and dst %d: %w", src, dst, err)
	}

	return routerRef, nil
}
