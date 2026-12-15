package deploy

import (
	"fmt"
	"testing"

	chain_selectors "github.com/smartcontractkit/chain-selectors"
	"github.com/stretchr/testify/require"
)

type productTestAddressNormalizer struct{ AddressNormalizer }

func TestRegisterAddressNormalizerPanicsOnDuplicate(t *testing.T) {
	reg := newAddressNormalizerRegistry()
	n1 := &productTestAddressNormalizer{}
	n2 := &productTestAddressNormalizer{}
	reg.RegisterAddressNormalizer(chain_selectors.FamilySolana, n1)
	reg.RegisterAddressNormalizer(chain_selectors.FamilyEVM, n2)

	require.PanicsWithError(t, fmt.Sprintf("address normalizer for chain family %q already registered: existing %T, attempted %T", chain_selectors.FamilySolana, n1, n2), func() {
		reg.RegisterAddressNormalizer(chain_selectors.FamilySolana, n2)
	})

	got, ok := reg.GetAddressNormalizer(chain_selectors.FamilySolana)
	require.True(t, ok)
	require.Same(t, n1, got, "the first normalizer is preserved")
}
