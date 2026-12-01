package fees

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations"

	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
)

type stubFeeAdapter struct {
	FeeAdapter
	defaults   TokenTransferFeeArgs
	onchain    TokenTransferFeeArgs
	networkFee uint16
}

func (s stubFeeAdapter) GetDefaultTokenTransferFeeConfig(_, _ uint64) TokenTransferFeeArgs {
	return s.defaults
}

func (s stubFeeAdapter) GetOnchainTokenTransferFeeConfig(operations.Bundle, cldf_chain.BlockChains, datastore.AddressRef, uint64, uint64, string) (TokenTransferFeeArgs, error) {
	return s.onchain, nil
}

func (s stubFeeAdapter) GetOnchainOnRampDestChainConfig(operations.Bundle, cldf_chain.BlockChains, datastore.AddressRef, uint64, uint64) (OnRampDestChainConfig, error) {
	return OnRampDestChainConfig{TokenNetworkFeeUSDCents: s.networkFee}, nil
}

func TestInferTokenTransferFeeArgsNetworkFeeZeroesDefault(t *testing.T) {
	const src, dst = uint64(1), uint64(2)
	defaults := TokenTransferFeeArgs{DestBytesOverhead: 32, DestGasOverhead: 90_000, MinFeeUSDCents: 25, MaxFeeUSDCents: 100, IsEnabled: true}
	disabledOnchain := defaults
	disabledOnchain.IsEnabled = false
	partial := TokenTransferFee{Address: "mint", FeeArgs: UnresolvedTokenTransferFeeArgs{IsEnabled: utils.NewOptional(true)}}

	for _, tc := range []struct {
		name       string
		networkFee uint16
		wantMin    uint32
	}{
		{"lane charges a network fee", 25, 0},
		{"lane without a network fee", 0, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := cldf.Environment{
				OperationsBundle: operations.NewBundle(t.Context, logger.Test(t), operations.NewMemoryReporter()),
				Logger:           logger.Test(t),
			}
			got, apply, err := inferTokenTransferFeeArgs(
				e,
				stubFeeAdapter{defaults: defaults, networkFee: tc.networkFee},
				datastore.AddressRef{},
				stubFeeAdapter{onchain: disabledOnchain},
				datastore.AddressRef{},
				src, dst, partial,
			)
			require.NoError(t, err)
			require.True(t, apply)
			require.Equal(t, tc.wantMin, got.MinFeeUSDCents)
		})
	}
}
