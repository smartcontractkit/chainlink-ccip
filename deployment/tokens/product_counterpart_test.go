package tokens

import (
	"testing"

	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/stretchr/testify/require"
)

// stubCounterpartAdapter is the minimum surface deriveTokenCounterpart touches:
// the encoding method, over a nil TokenAdapter (no other method is called on
// this path).
type stubCounterpartAdapter struct {
	TokenAdapter
}

func (stubCounterpartAdapter) AddressRefToBytes(ref datastore.AddressRef) ([]byte, error) {
	return []byte(ref.Address), nil
}

type stubCounterpartDeriver struct {
	stubCounterpartAdapter
}

func (stubCounterpartDeriver) DeriveTokenCounterpart(_ cldf.Environment, _ uint64, _, token []byte) ([]byte, error) {
	return append([]byte("dest:"), token...), nil
}

// TestDeriveTokenCounterpart pins the remote-token slot's encoding seam: the
// destination-side form wins when the adapter implements TokenCounterpartDeriver;
// every other adapter (and the remote POOL slot, which always uses
// AddressRefToBytes) keeps the native token bytes.
func TestDeriveTokenCounterpart(t *testing.T) {
	nativeToken := []byte("0xdeadbeef")
	nativePool := []byte("0xpool")

	got, err := deriveTokenCounterpart(cldf.Environment{}, 1, stubCounterpartAdapter{}, nativePool, nativeToken)
	require.NoError(t, err)
	require.Equal(t, nativeToken, got, "no deriver: must fall back to the native token bytes")

	got, err = deriveTokenCounterpart(cldf.Environment{}, 1, stubCounterpartDeriver{}, nativePool, nativeToken)
	require.NoError(t, err)
	require.Equal(t, []byte("dest:0xdeadbeef"), got, "deriver: the destination-side form must win")
}
