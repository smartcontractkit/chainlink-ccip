package fees

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

type testFeeResolver struct{ FeeResolver }

type duplicateTestFeeResolver struct{ FeeResolver }

func TestRegisterFeeResolver(t *testing.T) {
	resolver1 := &testFeeResolver{}
	resolver2 := &duplicateTestFeeResolver{}
	registry := newFeeAdapterRegistry()
	registry.RegisterFeeResolver("solana", resolver1)
	registry.RegisterFeeResolver("evm", resolver2)

	require.PanicsWithError(t, fmt.Sprintf("fee resolver for chain family %q already registered: existing %T, attempted %T", "solana", resolver1, resolver2), func() {
		registry.RegisterFeeResolver("solana", resolver2)
	})

	got, ok := registry.GetFeeResolver("solana")
	require.True(t, ok)
	require.Same(t, resolver1, got)

	got, ok = registry.GetFeeResolver("evm")
	require.True(t, ok)
	require.Same(t, resolver2, got)
}
