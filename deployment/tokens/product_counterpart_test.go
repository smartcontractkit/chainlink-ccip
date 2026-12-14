package tokens

import (
	"testing"

	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/stretchr/testify/require"
)

// stubCounterpartAdapter satisfies TokenAdapter via embedding; deriveTokenCounterpart
// calls no other method on the fallback path.
type stubCounterpartAdapter struct {
	TokenAdapter
}

type stubCounterpartDeriver struct {
	stubCounterpartAdapter
}

func (stubCounterpartDeriver) DeriveTokenCounterpart(_ cldf.Environment, _ uint64, _, token []byte) ([]byte, error) {
	return append([]byte("dest:"), token...), nil
}

// TestDeriveTokenCounterpart pins the remote-token slot's encoding seam: the
// destination-side form wins when the adapter implements TokenCounterpartDeriver;
// every other adapter keeps the native token bytes.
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
