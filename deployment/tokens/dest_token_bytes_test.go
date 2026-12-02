package tokens

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
)

// stubDestTokenAdapter is the minimum surface remoteDestTokenBytes touches:
// the two encoding methods, over a nil TokenAdapter (no other method is
// called on this path).
type stubDestTokenAdapter struct {
	TokenAdapter
}

func (stubDestTokenAdapter) AddressRefToBytes(ref datastore.AddressRef) ([]byte, error) {
	return []byte(ref.Address), nil
}

type stubProviderAdapter struct {
	stubDestTokenAdapter
}

func (stubProviderAdapter) DestTokenRefToBytes(ref datastore.AddressRef) ([]byte, error) {
	return append([]byte("dest:"), ref.Address...), nil
}

// TestRemoteDestTokenBytes pins the remote-token slot's encoding seam: the
// destination-side form wins when the remote adapter implements
// DestTokenBytesProvider; every other adapter (and the remote POOL slot,
// which always uses AddressRefToBytes) is unchanged.
func TestRemoteDestTokenBytes(t *testing.T) {
	ref := datastore.AddressRef{Address: "0xdeadbeef"}

	got, err := remoteDestTokenBytes(stubDestTokenAdapter{}, ref)
	require.NoError(t, err)
	require.Equal(t, []byte(ref.Address), got, "no provider: must fall back to AddressRefToBytes")

	got, err = remoteDestTokenBytes(stubProviderAdapter{}, ref)
	require.NoError(t, err)
	require.Equal(t, []byte("dest:"+ref.Address), got, "provider: the destination-side form must win")
}
