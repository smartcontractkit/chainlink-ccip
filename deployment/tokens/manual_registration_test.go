package tokens_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/stretchr/testify/require"

	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

// manualRegistrationTestTARReader is a TokenAdminRegistryReader whose registry ref (or error) is
// fixed per test, so each scenario can use its own chain family.
type manualRegistrationTestTARReader struct {
	ref datastore.AddressRef
	err error
}

func (r manualRegistrationTestTARReader) GetActivePool(deployment.Environment, uint64, datastore.AddressRef, ...datastore.AddressRef) ([]byte, error) {
	return nil, nil
}

func (r manualRegistrationTestTARReader) GetTokenAdminRegistryRef(deployment.Environment, uint64) (datastore.AddressRef, error) {
	return r.ref, r.err
}

// manualRegistrationTestAdapter records the tag it was registered under when its sequence runs, so a
// test can assert which version's adapter the changeset selected.
type manualRegistrationTestAdapter struct {
	productTest_MockTokenAdapter
	tag string
	ran *string
}

func (a *manualRegistrationTestAdapter) ManualRegistration() *cldf_ops.Sequence[tokens.ManualRegistrationSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"manualRegistrationTestAdapter:"+a.tag,
		semver.MustParse("1.0.0"),
		"records that it was selected",
		func(cldf_ops.Bundle, cldf_chain.BlockChains, tokens.ManualRegistrationSequenceInput) (sequences.OnChainOutput, error) {
			*a.ran = a.tag
			return sequences.OnChainOutput{}, nil
		},
	)
}

// An explicit chainAdapterVersion wins; otherwise the adapter is selected by the TokenAdminRegistry
// version (major.minor), never by the token pool ref version. Each scenario uses a distinct chain
// family because the registry is global and first-registration-wins.
func TestManualRegistrationAdapterVersion(t *testing.T) {
	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(func() context.Context { return context.Background() }, lggr, cldf_ops.NewMemoryReporter())
	chains := cldf_chain.NewBlockChains(map[uint64]cldf_chain.BlockChain{})

	registry := tokens.GetTokenAdapterRegistry()
	// The registry is global, so drop the fakes afterwards to keep later tests and re-runs clean.
	t.Cleanup(func() {
		registry.ResetTokenAdaptersForTest()
		registry.ResetTokenAdminRegistryRegistriesForTest()
	})
	newEnv := func() deployment.Environment {
		return deployment.Environment{
			OperationsBundle: bundle,
			Logger:           lggr,
			DataStore:        datastore.NewMemoryDataStore().Seal(),
			BlockChains:      chains,
		}
	}
	register := func(family, tag string, version string) *string {
		ran := new(string)
		registry.RegisterTokenAdapter(family, semver.MustParse(version), &manualRegistrationTestAdapter{tag: tag, ran: ran})
		return ran
	}
	apply := func(e deployment.Environment, selector uint64, adapterVersion *semver.Version) error {
		_, err := tokens.ManualRegistration().Apply(e, tokens.ManualRegistrationInput{
			ChainAdapterVersion: adapterVersion,
			Registrations: []tokens.RegisterTokenConfig{{
				ChainSelector: selector,
				ProposedOwner: "owner",
				TokenRef:      datastore.AddressRef{Address: "token"},
				TokenPoolRef:  datastore.AddressRef{Address: "pool"},
			}},
		})
		return err
	}

	t.Run("chainAdapterVersion wins over the registry version", func(t *testing.T) {
		const family = chainsel.FamilySui // sui-localnet selector
		registry.RegisterTokenAdminRegistryReader(family, manualRegistrationTestTARReader{
			ref: datastore.AddressRef{Version: semver.MustParse("1.5.3")},
		})
		ran := register(family, "2.0.0", "2.0.0")

		require.NoError(t, apply(newEnv(), chainsel.SUI_LOCALNET.Selector, semver.MustParse("2.0.0")))
		require.Equal(t, "2.0.0", *ran, "an explicit chainAdapterVersion is used even when a registry is deployed")
	})

	t.Run("registry version is used when chainAdapterVersion is unset, and the patch is stripped", func(t *testing.T) {
		const family = chainsel.FamilyAptos
		registry.RegisterTokenAdminRegistryReader(family, manualRegistrationTestTARReader{
			ref: datastore.AddressRef{Version: semver.MustParse("1.5.3")},
		})
		ran := register(family, "1.5.0", "1.5.0")

		require.NoError(t, apply(newEnv(), chainsel.APTOS_LOCALNET.Selector, nil))
		require.Equal(t, "1.5.0", *ran)
	})

	t.Run("an unregistered chainAdapterVersion is a hard failure", func(t *testing.T) {
		const family = chainsel.FamilyTron
		registry.RegisterTokenAdminRegistryReader(family, manualRegistrationTestTARReader{
			ref: datastore.AddressRef{Version: semver.MustParse("1.5.0")},
		})
		register(family, "1.5.0", "1.5.0")

		err := apply(newEnv(), chainsel.TRON_DEVNET.Selector, semver.MustParse("4.0.0"))
		require.ErrorContains(t, err, "no TokenPoolAdapter registered", "an explicit version that has no adapter does not fall back to the registry")
	})

	t.Run("an unregistered chainAdapterVersion with no reader is a hard failure", func(t *testing.T) {
		err := apply(newEnv(), chainsel.STELLAR_LOCALNET.Selector, semver.MustParse("4.0.0"))
		require.ErrorContains(t, err, "no TokenPoolAdapter registered")
	})

	t.Run("reader error is a hard failure", func(t *testing.T) {
		const family = chainsel.FamilyTon
		registry.RegisterTokenAdminRegistryReader(family, manualRegistrationTestTARReader{err: errors.New("no registry deployed")})

		err := apply(newEnv(), chainsel.TON_LOCALNET.Selector, nil)
		require.ErrorContains(t, err, "failed to resolve the TokenAdminRegistry ref")
	})

	t.Run("registry ref without a version is a hard failure", func(t *testing.T) {
		const family = chainsel.FamilyCanton
		registry.RegisterTokenAdminRegistryReader(family, manualRegistrationTestTARReader{ref: datastore.AddressRef{Address: "router"}})

		err := apply(newEnv(), chainsel.CANTON_LOCALNET.Selector, nil)
		require.ErrorContains(t, err, "has no version")
	})

	t.Run("no reader uses chainAdapterVersion", func(t *testing.T) {
		const family = chainsel.FamilyStellar
		ran := register(family, "1.6.0", "1.6.0")

		require.NoError(t, apply(newEnv(), chainsel.STELLAR_LOCALNET.Selector, semver.MustParse("1.6.0")))
		require.Equal(t, "1.6.0", *ran)
	})

	t.Run("no reader and no chainAdapterVersion is a hard failure", func(t *testing.T) {
		err := apply(newEnv(), chainsel.STELLAR_LOCALNET.Selector, nil)
		require.ErrorContains(t, err, "no TokenAdminRegistry reader registered")
	})
}
