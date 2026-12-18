package tokens

import (
	"errors"
	"fmt"

	"github.com/Masterminds/semver/v3"
	chain_selectors "github.com/smartcontractkit/chain-selectors"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

type RevokeTokenAdminRoleInput struct {
	ChainAdapterVersion *semver.Version              `yaml:"chainAdapterVersion" json:"chainAdapterVersion"`
	Revocations         []RevokeTokenAdminRoleConfig `yaml:"revocations" json:"revocations"`
	MCMS                mcms.Input                   `yaml:"mcms,omitempty" json:"mcms"`
}

type RevokeTokenAdminRoleConfig struct {
	// ChainSelector identifies the chain that the token exists on
	ChainSelector uint64 `yaml:"chainSelector" json:"chainSelector"`

	// TokenRef is a reference to the token in the datastore. It is
	// expected that the token supports role-based access control.
	TokenRef datastore.AddressRef `yaml:"tokenRef" json:"tokenRef"`

	// AdminAddress is the address that currently has the admin role
	// on the token and from which the role will be revoked. If this
	// is *empty*, the chain adapter resolves the target: for tokens
	// with a *distinct* burn/mint admin role we check if either the
	// timelock/deployer holds it; otherwise the configured timelock
	// falling back to the deployer when none is configured - if the
	// resolved account does not have the admin role, this changeset
	// becomes a no-op. For most token types some configured actions
	// (e.g. granting the admin role to a FallbackAddress) may still
	// be performed; for tokens with a distinct burn/mint admin role
	// the sequence returns before the fallback code so nothing else
	// runs.
	AdminAddress string `yaml:"adminAddress,omitempty" json:"adminAddress,omitempty"`

	// FallbackAddress is a defensive input that prevents the token
	// from being put into a state where it has no remaining admins
	// after the revocation. If the FallbackAddress doesn't have an
	// admin role on the token, then the changeset will grant it to
	// the account BEFORE it revokes access from AdminAddress. This
	// field is optional - if it is unspecified, then the changeset
	// will only perform the revocation. If the value of this field
	// is the same as AdminAddress then only the revocation will be
	// performed. It's strongly recommended to use this field as it
	// can help avoid scenarios where the token contract is left in
	// a state with no admins.
	//
	// For tokens that have a *distinct* burn/mint admin role - the
	// `FallbackAddress` will initiate a pending DEFAULT_ADMIN_ROLE
	// transfer; accepting it removes the current owner. This is an
	// ownership handover and not the additive safety net described
	// above. The transfer is *not* started if the fallback already
	// holds DEFAULT_ADMIN_ROLE *or* if another transfer is already
	// pending (it is never overwritten; use GrantTokenAdminRole to
	// retarget it).
	FallbackAddress string `yaml:"fallbackAddress,omitempty" json:"fallbackAddress,omitempty"`
}

type RevokeTokenAdminRoleSequenceInput struct {
	ChainSelector   uint64
	TokenRef        datastore.AddressRef
	AdminAddress    string
	FallbackAddress string
	TimelockAddress string
}

func RevokeTokenAdminRole() cldf.ChangeSetV2[RevokeTokenAdminRoleInput] {
	return cldf.CreateChangeSet(
		revokeTokenAdminRoleApply(GetTokenAdapterRegistry(), changesets.GetRegistry()),
		revokeTokenAdminRoleVerify(GetTokenAdapterRegistry()),
	)
}

func revokeTokenAdminRoleVerify(tokenRegistry *TokenAdapterRegistry) func(cldf.Environment, RevokeTokenAdminRoleInput) error {
	return func(e cldf.Environment, cfg RevokeTokenAdminRoleInput) error {
		if len(cfg.Revocations) == 0 {
			return errors.New("at least one token admin role revocation is required")
		}

		version := cfg.ChainAdapterVersion
		if version == nil {
			return errors.New("chain adapter version is required")
		}

		for i, revocation := range cfg.Revocations {
			selector := revocation.ChainSelector
			if revocation.TokenRef.ChainSelector != 0 && revocation.TokenRef.ChainSelector != revocation.ChainSelector {
				return fmt.Errorf("revocation[%d]: chain selector mismatch in TokenRef: expected %d, got %d", i, revocation.ChainSelector, revocation.TokenRef.ChainSelector)
			}
			if datastore_utils.IsAddressRefEmpty(revocation.TokenRef) {
				return fmt.Errorf("revocation[%d]: token ref is required", i)
			}
			if !e.BlockChains.Exists(selector) {
				return fmt.Errorf("revocation[%d]: chain selector %d not found in environment", i, selector)
			}

			family, err := chain_selectors.GetSelectorFamily(selector)
			if err != nil {
				return fmt.Errorf("revocation[%d]: invalid chain selector %d: %w", i, selector, err)
			}
			adapter, exists := tokenRegistry.GetTokenAdapter(family, version)
			if !exists {
				return fmt.Errorf("revocation[%d]: no token adapter registered for chain family '%s' and version '%v'", i, family, version)
			}
			if _, ok := adapter.(TokenAdminRoleAdapter); !ok {
				return fmt.Errorf("revocation[%d]: token adapter for chain family '%s' and version '%v' does not support token admin role revocation", i, family, version)
			}
		}

		return nil
	}
}

func revokeTokenAdminRoleApply(tokenRegistry *TokenAdapterRegistry, mcmsRegistry *changesets.MCMSReaderRegistry) func(cldf.Environment, RevokeTokenAdminRoleInput) (cldf.ChangesetOutput, error) {
	return func(e cldf.Environment, cfg RevokeTokenAdminRoleInput) (cldf.ChangesetOutput, error) {
		batchOps := make([]mcms_types.BatchOperation, 0)
		reports := make([]cldf_ops.Report[any, any], 0)

		version := cfg.ChainAdapterVersion
		if version == nil {
			return cldf.ChangesetOutput{}, errors.New("chain adapter version is required")
		}

		for i, revocation := range cfg.Revocations {
			selector := revocation.ChainSelector

			family, err := chain_selectors.GetSelectorFamily(selector)
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("revocation[%d]: invalid chain selector %d: %w", i, selector, err)
			}
			tokenAdapter, ok := tokenRegistry.GetTokenAdapter(family, version)
			if !ok {
				return cldf.ChangesetOutput{}, fmt.Errorf("revocation[%d]: no token adapter registered for chain family '%s' and version '%v'", i, family, version)
			}
			roleAdapter, ok := tokenAdapter.(TokenAdminRoleAdapter)
			if !ok {
				return cldf.ChangesetOutput{}, fmt.Errorf("revocation[%d]: token adapter for chain family '%s' and version '%v' does not support token admin role revocation", i, family, version)
			}
			cleanRef, err := deploy.TryNormalizeAddressRef(selector, revocation.TokenRef)
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("revocation[%d]: failed to normalize token ref %s: %w", i, datastore_utils.SprintRef(revocation.TokenRef), err)
			}
			tokenRef, err := datastore_utils.FindAndFormatRef(e.DataStore, cleanRef, selector, datastore_utils.FullRef)
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("revocation[%d]: failed to resolve token ref %s: %w", i, datastore_utils.SprintRef(cleanRef), err)
			}

			// NOTE: if after resolution, the timelock address is still empty, the adapter should fall back to the deployer key
			var timelockAddress string
			if mcmsReader, ok := mcmsRegistry.GetMCMSReader(family); ok {
				timelockRef, err := mcmsReader.GetTimelockRef(e, selector, cfg.MCMS)
				switch {
				case err != nil:
					e.Logger.Warnf("failed to resolve timelock address for revocation[%d] on chain selector %d: %v", i, selector, err)
				case datastore_utils.IsAddressRefEmpty(timelockRef):
					e.Logger.Warnf("timelock ref is empty for revocation[%d] on chain selector %d", i, selector)
				default:
					timelockAddress = timelockRef.Address
				}
			}

			// AdminAddress is left as provided. When empty, the chain adapter resolves the target
			// (see the AdminAddress field doc).
			report, err := cldf_ops.ExecuteSequence(e.OperationsBundle, roleAdapter.RevokeTokenAdminRole(), e.BlockChains, RevokeTokenAdminRoleSequenceInput{
				ChainSelector:   revocation.ChainSelector,
				FallbackAddress: revocation.FallbackAddress,
				TimelockAddress: timelockAddress,
				AdminAddress:    revocation.AdminAddress,
				TokenRef:        tokenRef,
			})
			if err != nil {
				return cldf.ChangesetOutput{}, fmt.Errorf("revocation[%d]: failed to revoke token admin role: %w", i, err)
			}

			batchOps = append(batchOps, report.Output.BatchOps...)
			reports = append(reports, report.ExecutionReports...)
		}

		return changesets.NewOutputBuilder(e, mcmsRegistry).
			WithReports(reports).
			WithBatchOps(batchOps).
			Build(cfg.MCMS)
	}
}
