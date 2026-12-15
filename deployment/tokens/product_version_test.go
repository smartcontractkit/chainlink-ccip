package tokens

import (
	"fmt"
	"testing"

	"github.com/Masterminds/semver/v3"
	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/stretchr/testify/require"
)

type productVersionTestRefResolver struct{ TokenRefResolver }

func TestRegisterTokenRefResolverPanicsOnDuplicate(t *testing.T) {
	reg := newTokenAdapterRegistry()
	resolver1 := &productVersionTestRefResolver{}
	resolver2 := &productVersionTestRefResolver{}
	reg.RegisterTokenRefResolver(chainsel.FamilySolana, resolver1)
	reg.RegisterTokenRefResolver(chainsel.FamilyEVM, resolver2)

	require.PanicsWithError(t, fmt.Sprintf("token ref resolver for chain family %q already registered: existing %T, attempted %T", chainsel.FamilySolana, resolver1, resolver2), func() {
		reg.RegisterTokenRefResolver(chainsel.FamilySolana, resolver2)
	})

	got, ok := reg.GetTokenRefResolver(chainsel.FamilySolana)
	require.True(t, ok)
	require.Same(t, resolver1, got, "the first resolver is preserved")
}

func TestGetTokenAdapterFallsBackWithinAMajorLine(t *testing.T) {
	reg := newTokenAdapterRegistry()
	reg.RegisterTokenAdapter(chainsel.FamilySolana, semver.MustParse("1.6.0"), nil)
	reg.RegisterTokenAdapter(chainsel.FamilySolana, semver.MustParse("2.0.0"), nil)

	for version, want := range map[string]bool{
		"1.6.0": true,
		"2.0.0": true,
		"2.0.1": true,
		"1.6.1": false,
		"3.0.0": false,
	} {
		_, ok := reg.GetTokenAdapter(chainsel.FamilySolana, semver.MustParse(version))
		require.Equal(t, want, ok, version)
	}
	_, ok := reg.GetTokenAdapter(chainsel.FamilyEVM, semver.MustParse("2.0.1"))
	require.False(t, ok, "the fallback never crosses chain families")
}
