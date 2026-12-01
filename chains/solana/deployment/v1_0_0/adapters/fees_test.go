package adapters

import (
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/gagliardetto/solana-go"
	"github.com/stretchr/testify/require"

	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	cldf_solana "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/operations/optest"
)

func TestSolanaFeeResolverGetOnRampRef(t *testing.T) {
	const src, dst = uint64(1), uint64(2)
	chains := cldf_chain.NewBlockChains(map[uint64]cldf_chain.BlockChain{
		src: cldf_solana.Chain{Selector: src},
	})

	programID := solana.NewWallet().PublicKey().String()
	otherID := solana.NewWallet().PublicKey().String()
	routerRef := func(selector uint64, address, version string) datastore.AddressRef {
		return datastore.AddressRef{ChainSelector: selector, Type: "Router", Version: semver.MustParse(version), Address: address}
	}
	otherChain := routerRef(dst, otherID, "2.1.0")
	latest := routerRef(src, programID, "2.1.0")
	legacy := routerRef(src, programID, "1.6.0")
	v2 := routerRef(src, programID, "2.0.0")

	otherType := latest
	otherType.Type = "FeeQuoter"
	otherType.Address = otherID

	for _, tc := range []struct {
		name string
		refs []datastore.AddressRef
		want datastore.AddressRef
		err  string
	}{
		{name: "legacy only", refs: []datastore.AddressRef{legacy}, want: legacy},
		{name: "v2 only", refs: []datastore.AddressRef{latest}, want: latest},
		{name: "same program aliases", refs: []datastore.AddressRef{v2, otherChain, legacy, latest, otherType}, want: latest},
		{name: "different programs across versions", refs: []datastore.AddressRef{legacy, routerRef(src, otherID, "2.1.0")}, err: "ambiguous Router refs"},
		{name: "no matching router", refs: []datastore.AddressRef{otherChain, otherType}, err: "no Router ref"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ds := datastore.NewMemoryDataStore()
			for _, ref := range tc.refs {
				require.NoError(t, ds.Addresses().Add(ref))
			}
			got, err := (&SolanaFeeResolver{}).GetOnRampRef(optest.NewBundle(t), chains, ds.Seal(), src, dst)
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
