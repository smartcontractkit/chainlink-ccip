package tokens

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"sync"

	"github.com/Masterminds/semver/v3"

	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"

	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
)

// ArtificialAddressRefLabel is a special label that can be used by adapters that implement
// TokenRefResolver. Adapters can add this label to reconstructed `AddressRefs` to indicate
// that the ref is artificial. It's not required to use this label - if there is no need to
// distinguish between artificial AddressRefs and datastore AddressRefs in the adapter then
// this label can be ignored.
const ArtificialAddressRefLabel = "ArtificialAddressRef"

type tokenAdapterID string

// TokenFeeAdapter is an optional interface that can be implemented by TokenAdapters to support setting token transfer fee configurations.
type TokenFeeAdapter interface {
	SetAllowedFinalityConfig(e *deployment.Environment) *cldf_ops.Sequence[SetAllowedFinalityConfigSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	SetTokenTransferFee(e *deployment.Environment) *cldf_ops.Sequence[SetTokenTransferFeeSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	GetOnchainTokenTransferFeeConfig(e deployment.Environment, poolAddress string, src uint64, dst uint64) (TokenTransferFeeConfig, error)
	GetDefaultTokenTransferFeeConfig(src uint64, dst uint64) TokenTransferFeeConfig
}

// TokenPoolDynamicConfigAdapter is an optional interface for adapters that support updating a
// token pool's dynamic configuration: its router and its admin roles. These are bundled
// because v2.0+ EVM pools write router and both admins in a single SetDynamicConfig call.
// Implementations must read the current on-chain values and emit no writes when the desired
// values already match (idempotent apply).
type TokenPoolDynamicConfigAdapter interface {
	SetTokenPoolDynamicConfig() *cldf_ops.Sequence[SetTokenPoolDynamicConfigSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
}

// TokenPoolOwnershipChecker is an optional interface for adapters that can report whether a
// token pool is owned by a third party. It is used by ConfigureTokensForTransfers to skip
// owner-gated writes on pools we do not control when SkipIfMissingPermissions is enabled.
type TokenPoolOwnershipChecker interface {
	// IsPoolExternallyOwned reports whether neither the MCMS timelock nor the chain deployer owns the
	// pool referenced by poolRef on chainSelector. Implementations read the owner on-chain and compare
	// against the timelock (from the datastore) and the chain deployer (from env). tokenRef is needed by
	// families whose ownership is per token (e.g. Solana, where one pool program serves many mints) and
	// may be ignored by others. A failure to read the owner is returned as an error and must be treated
	// as fatal (never treated as a skip).
	IsPoolExternallyOwned(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef, tokenRef datastore.AddressRef) (bool, error)
}

// SetTokenPoolDynamicConfigSequenceInput defines the input for updating a token pool's router
// and admin roles. Nil fields are left unchanged on-chain.
type SetTokenPoolDynamicConfigSequenceInput struct {
	// Selector is the chain selector for the chain on which the pool lives.
	Selector uint64 `json:"selector" yaml:"selector"`
	// Router, if non-nil, is the desired router address (already resolved to a
	// family-specific string by the changeset).
	Router *string `json:"router,omitempty" yaml:"router,omitempty"`
	// RateLimitAdmin, if non-nil, is the desired rate limit admin.
	RateLimitAdmin *string `json:"rateLimitAdmin,omitempty" yaml:"rateLimitAdmin,omitempty"`
	// FeeAdmin, if non-nil, is the desired fee admin.
	FeeAdmin *string `json:"feeAdmin,omitempty" yaml:"feeAdmin,omitempty"`
	// TokenPoolRef is the fully resolved pool reference. Address is the token pool address
	// in family-specific string form. Solana additionally needs Type to select the burnmint
	// or lockrelease program, because a Solana pool address is a program ID shared across
	// many token mints.
	TokenPoolRef datastore.AddressRef `json:"tokenPoolRef" yaml:"tokenPoolRef"`
	// TokenRef is the fully resolved token reference. EVM adapters ignore it; Solana needs
	// Address as the token mint to derive the pool config PDA.
	TokenRef datastore.AddressRef `json:"tokenRef" yaml:"tokenRef"`
}

// TokenAdminRoleAdapter is an optional interface for chain families that support token admin role management.
type TokenAdminRoleAdapter interface {
	RevokeTokenAdminRole() *cldf_ops.Sequence[RevokeTokenAdminRoleSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	GrantTokenAdminRole() *cldf_ops.Sequence[GrantTokenAdminRoleSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
}

// RemotePoolRemover is an optional interface for adapters that support removing remote pool
// entries from a token pool. Implementations must read the current on-chain remote pools and skip
// (with a warning) a requested remote pool that is not currently configured, rather than emitting a
// no-op transaction, so removals are idempotent across re-runs.
type RemotePoolRemover interface {
	RemoveRemotePools() *cldf_ops.Sequence[RemoveRemotePoolsSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
}

// RemoveRemotePoolsSequenceInput defines the input for removing remote pool entries from a
// token pool. Each entry in RemotePoolsToRemove names one remote pool to remove.
type RemoveRemotePoolsSequenceInput struct {
	Selector            uint64               `json:"selector" yaml:"selector"`
	TokenPoolRef        datastore.AddressRef `json:"tokenPoolRef" yaml:"tokenPoolRef"`
	TokenRef            datastore.AddressRef `json:"tokenRef" yaml:"tokenRef"`
	RemotePoolsToRemove []RemotePoolToRemove `json:"remotePoolsToRemove" yaml:"remotePoolsToRemove"`
}

// RemotePoolToRemove identifies a single remote pool entry to remove from a token pool. The
// remote pool's Address is required: it is the address the pool stores for the remote (in the
// remote chain family's address format), and is what the removal matches against on-chain.
type RemotePoolToRemove struct {
	Selector uint64               `json:"selector" yaml:"selector"`
	Remote   datastore.AddressRef `json:"remote" yaml:"remote"`
}

// RemoteChainConfigRemover is an interface for adapters that can remove a token pool's remote
// chain configuration, not just its remote pool entries. Removing a chain config deletes the remote
// token and rate-limit buckets for that selector as well as every remote pool entry, so
// implementations must only remove selectors the caller has deliberately decided to retire.
// RemoveRemotePools gates the selectors it passes on the pool's live supported chains, so
// implementations emit the removal directly rather than re-checking it. An adapter may implement
// this interface while a specific pool version cannot remove chain configs (e.g. EVM 1.2.0/1.4.0):
// SupportsRemoteChainConfigRemoval reports false and the planner rejects the request before
// planning any write.
type RemoteChainConfigRemover interface {
	RemoveRemoteChainConfigs() *cldf_ops.Sequence[RemoveRemoteChainConfigsSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	// SupportsRemoteChainConfigRemoval reports whether this adapter can remove chain configs for the
	// resolved pool version. Adapters that cannot return false, so the planner fails before any
	// write and can route unsupported peers through skipUnsupportedPeers.
	SupportsRemoteChainConfigRemoval() bool
}

// RemoveRemoteChainConfigsSequenceInput defines the input for removing remote chain configurations
// from a token pool. Each selector in RemoteChainSelectors has its whole remote chain config
// removed (remote pools, remote token and rate limits).
type RemoveRemoteChainConfigsSequenceInput struct {
	Selector             uint64               `json:"selector" yaml:"selector"`
	TokenPoolRef         datastore.AddressRef `json:"tokenPoolRef" yaml:"tokenPoolRef"`
	TokenRef             datastore.AddressRef `json:"tokenRef" yaml:"tokenRef"`
	RemoteChainSelectors []uint64             `json:"remoteChainSelectors" yaml:"remoteChainSelectors"`
}

// TokenRefResolver is an optional interface that can be implemented by TokenAdapters. It acts as a form of middleware that allows token
// and pool references to be resolved in a particular way before they are passed into the adapter logic. For example, a ref resolver can
// reconstruct refs from onchain data, normalize addresses, apply transformations on the raw input ref, etc.
type TokenRefResolver interface {
	ResolveTokenPoolRef(b cldf_ops.Bundle, chains cldf_chain.BlockChains, ds datastore.DataStore, chainSelector uint64, address string) (datastore.AddressRef, error)
	ResolveTokenRef(b cldf_ops.Bundle, chains cldf_chain.BlockChains, ds datastore.DataStore, chainSelector uint64, address string) (datastore.AddressRef, error)
}

// RateLimitReaderAdapter is an optional interface that exposes on-chain rate limit reads
// for a token pool's lane. The OutboundOnly TPRL path uses it to read the current inbound
// and pass it through unchanged (when the on-chain setter takes both directions atomically),
// and to validate a counterpart's existing inbound against a new outbound.
type RateLimitReaderAdapter interface {
	// GetOnchainRateLimits returns the existing on-chain outbound and inbound RateLimiterConfig
	// for the given lane (chainSelector, remoteSelector) and FastFinality bucket. Adapters that do
	// not distinguish FastFinality buckets should return an error when called with fastFinality=true.
	// If no bucket has been configured on-chain for the lane, both configs are zero-value
	// (IsEnabled=false, Capacity=0, Rate=0) with no error.
	//
	// poolRef and tokenRef may be unresolved filters; ds is used to resolve addresses when needed.
	// Some chain families (Solana) need the token mint to derive the PDA holding the lane config.
	GetOnchainRateLimits(
		b cldf_ops.Bundle,
		chains cldf_chain.BlockChains,
		ds datastore.DataStore,
		chainSelector uint64,
		poolRef datastore.AddressRef,
		tokenRef datastore.AddressRef,
		remoteSelector uint64,
		fastFinality bool,
	) (OnchainRateLimits, error)
}

// TokenAdminRegistryReader is a versionless interface for reading the active pool from a chain's
// TokenAdminRegistry (or equivalent). Implementations are registered per chain family via
// TokenAdapterRegistry.RegisterTokenAdminRegistryReader, or implicitly by registering a
// TokenAdminRegistryManager, and can be looked up by family regardless of pool version.
type TokenAdminRegistryReader interface {
	// GetActivePool returns the pool currently registered for tokenRef in the TokenAdminRegistry
	// as raw address bytes. Returns empty bytes (no error) when no pool is registered; any other
	// failure to read the registry must be returned as an error, not reported as "no pool".
	// The bytes must be in the same form the family's TokenAdapter.AddressRefToBytes returns for
	// the resolved pool ref, so callers can compare them chain-agnostically with bytes.Equal (e.g.
	// EVM: the pool contract address; Solana: the pool program ID).
	// Overrides are optional registry refs to use instead of the datastore default;
	// the first one that resolves from the datastore is used.
	GetActivePool(e deployment.Environment, chainSelector uint64, tokenRef datastore.AddressRef, overrides ...datastore.AddressRef) ([]byte, error)
	// GetTokenAdminRegistryRef resolves the TokenAdminRegistry ref for the given chain from the datastore.
	GetTokenAdminRegistryRef(e deployment.Environment, chainSelector uint64) (datastore.AddressRef, error)
}

// TokenAdminRegistryWriter is a versionless interface for write operations on a chain's
// TokenAdminRegistry (or equivalent). A family provides it by registering a
// TokenAdminRegistryManager. There is no official unregister on-chain: a pool is unregistered by
// setting the registry's pool to the null/zero pool.
//
// UnregisterToken is unconditional: it clears the token's registry entry whatever pool it
// currently points at. Callers that must not clobber a registration that has moved on to another
// pool are responsible for checking the active pool first (e.g. compare GetActivePool with the
// family adapter's AddressRefToBytes for the pool being removed), as RemoveRemotePools does.
type TokenAdminRegistryWriter interface {
	// UnregisterToken returns a sequence that sets the token's registry pool to the null/zero pool.
	UnregisterToken() *cldf_ops.Sequence[UnregisterTokenSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
}

// TokenAdminRegistryManager combines the versionless TAR reader and writer for a chain family. A
// family whose TAR can only be read registers a TokenAdminRegistryReader instead.
type TokenAdminRegistryManager interface {
	TokenAdminRegistryReader
	TokenAdminRegistryWriter
}

// UnregisterTokenSequenceInput defines the input for unregistering a token from the
// TokenAdminRegistry. The token is unregistered by setting its registry pool to the null/zero
// pool; see TokenAdminRegistryWriter for the caller's responsibility to check the active pool.
type UnregisterTokenSequenceInput struct {
	// Selector is the chain selector for the chain on which the registry lives.
	Selector uint64 `json:"selector" yaml:"selector"`
	// TokenRef is the fully resolved token reference.
	TokenRef datastore.AddressRef `json:"tokenRef" yaml:"tokenRef"`
	// RegistryRef optionally overrides the registry ref used instead of the datastore default.
	RegistryRef datastore.AddressRef `json:"registryRef,omitempty" yaml:"registryRef,omitempty"`
	// ExistingDataStore is the datastore containing existing deployment data.
	ExistingDataStore datastore.DataStore `json:"-" yaml:"-"`
}

// TokenPoolMigrator is an optional interface implemented by adapters that can read an existing pool's
// cross-chain configuration on-chain. It powers AutoMigrateRemoteChains: during an upgrade, the remote
// chains/tokens/pools the active pool is configured for are read back (as raw bytes) and carried forward
// onto the new pool. It is also used by RemoveRemotePools to discover a pool's remotes for the
// allRemotes/deactivate modes and to read a peer's remote list during the reverse pass. All addresses
// are raw on-chain bytes so the interface stays chain-family-agnostic; callers convert them per family
// via the AddressNormalizer registry when a string form is needed.
//
// NOTE: a Solana pool implementing these reads is NOT a migration source. The auto-migrate gate requires
// a v2.0.0+ target pool, which no Solana pool has, so Solana always bails at the graceful skip before the
// TokenPoolMigrator assert.
//
// tokenAddr is the token (mint) the pool serves, as raw on-chain bytes. EVM adapters ignore it (the pool
// contract alone identifies the token), but Solana needs it to derive the pool config PDA, which is keyed
// by (chain_selector, mint, program_id). poolAddr may be either the pool program ID or the pool config PDA
// on Solana; implementations must accept both forms.
type TokenPoolMigrator interface {
	// GetSupportedChains returns the remote chain selectors the pool at poolAddr is configured for.
	GetSupportedChains(e deployment.Environment, chainSelector uint64, poolAddr, tokenAddr []byte) ([]uint64, error)
	// GetRemoteToken returns the remote token (raw bytes) the pool at poolAddr uses for remoteSelector.
	GetRemoteToken(e deployment.Environment, chainSelector uint64, poolAddr, tokenAddr []byte, remoteSelector uint64) ([]byte, error)
	// GetRemotePools returns the remote pools (raw bytes) the pool at poolAddr is linked to for remoteSelector.
	// A pool may have more than one during a remote-side upgrade.
	GetRemotePools(e deployment.Environment, chainSelector uint64, poolAddr, tokenAddr []byte, remoteSelector uint64) ([][]byte, error)
}

// TokenCounterpartDeriver is an OPTIONAL TokenAdapter extension, symmetric with
// DeriveTokenPoolCounterpart, for families whose remote-token encoding differs
// from AddressRefToBytes: the remote POOL slot stores DeriveTokenPoolCounterpart's
// output, while the remote TOKEN slot stores DeriveTokenCounterpart's output
// (shared code left-pads values shorter than 32 bytes). Adapters that don't
// implement this interface store the native token bytes.
type TokenCounterpartDeriver interface {
	// DeriveTokenCounterpart returns the destination-form remote-token bytes for
	// sends to this family. pool and token are the remote family's native pool and
	// token bytes, in the same order as DeriveTokenPoolCounterpart.
	DeriveTokenCounterpart(e deployment.Environment, chainSelector uint64, pool, token []byte) ([]byte, error)
}

// TokenAdapter defines the interface that each chain family + token pool version combo must implement to support cross-chain token configuration.
type TokenAdapter interface {
	// ConfigureTokenForTransfersSequence returns a sequence that configures a token pool for cross-chain transfers.
	// The sequence should target a single chain, performing anything required on that chain to enable the token for CCIP transfers.
	// This assumes that the token and token pool are already deployed and registered on-chain.
	ConfigureTokenForTransfersSequence() *cldf_ops.Sequence[ConfigureTokenForTransfersInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	// AddressRefToBytes converts an AddressRef to a byte slice representing the address.
	// Each chain family has their own way of serializing addresses from strings and needs to specify this logic.
	AddressRefToBytes(ref datastore.AddressRef) ([]byte, error)
	// DeriveTokenAddress derives the token address (as a string) from the given token pool reference.
	// For example, if this address is stored on the pool, this method should fetch it.
	DeriveTokenAddress(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef) (string, error)
	// DeriveTokenDecimals derives the token decimals from the given token pool reference.
	DeriveTokenDecimals(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef, token []byte) (uint8, error)
	// For some chains, the token pool address is not the deployed address and must be derived from the token reference.
	// This method performs that derivation.
	DeriveTokenPoolCounterpart(e deployment.Environment, chainSelector uint64, tokenPool []byte, token []byte) ([]byte, error)
	// ManualRegistration manually registers a customer token with the token admin registry.
	// This is usally done as they no longer have mint authority over the token.
	ManualRegistration() *cldf_ops.Sequence[ManualRegistrationSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	// SetTokenPoolRateLimits returns a sequence that sets rate limits on a token pool.
	SetTokenPoolRateLimits() *cldf_ops.Sequence[TPRLRemotes, sequences.OnChainOutput, cldf_chain.BlockChains]
	DeployToken() *cldf_ops.Sequence[DeployTokenInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	DeployTokenVerify(e deployment.Environment, in DeployTokenInput) error
	DeployTokenPoolForToken() *cldf_ops.Sequence[DeployTokenPoolInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	UpdateAuthorities() *cldf_ops.Sequence[UpdateAuthoritiesInput, sequences.OnChainOutput, *deployment.Environment]
	// MigrateLockReleasePoolLiquiditySequence returns the adapter's half of a lock-release liquidity
	// migration. Returns nil if not supported. Used by the standalone MigrateLockReleasePoolLiquidity
	// changeset and the token expansion liquidity seed.
	//
	// A migration is composed of two sequences from two adapters:
	//   - the SOURCE, resolved from the OLD pool's version, extracts liquidity to the timelock with
	//     that version's own bindings and records the amounts it moved in input.Resolved;
	//   - the SINK, always the v2.0.0 adapter, funds the new pool's lockbox(es) with those amounts.
	//
	// A legacy adapter therefore returns its source here, and the v2.0.0 adapter returns its sink.
	MigrateLockReleasePoolLiquiditySequence() *cldf_ops.Sequence[MigrateLockReleasePoolLiquidityInput, sequences.OnChainOutput, cldf_chain.BlockChains]
}

// MigrateLockReleasePoolLiquidityInput is the input for the liquidity migration sequence.
type MigrateLockReleasePoolLiquidityInput struct {
	ChainSelector  uint64
	OldPoolAddress string
	NewPoolAddress string
	// TimelockAddress is the MCMS timelock address that will execute the migration operations.
	// Required because the timelock must be set as the rebalancer and authorized caller.
	TimelockAddress string
	// Amount specifies an exact token amount to migrate. Mutually exclusive with BasisPoints.
	Amount *big.Int
	// BasisPoints specifies a percentage of the old pool's balance to migrate (1-10000, where 10000 = 100%).
	// Mutually exclusive with Amount.
	BasisPoints *uint16
	// SiloExactAmounts specifies exact per-silo migration amounts, keyed by remote chain selector.
	// Mutually exclusive with Amount/BasisPoints. When set, every siloed chain on the old pool must
	// have a corresponding entry (exact mode is explicit, not inferred). Amounts are raw base units.
	SiloExactAmounts []SiloExactAmount
	// UnsiloedExactAmount specifies the exact amount to migrate from the unsiloed (shared) balance.
	// Mutually exclusive with Amount/BasisPoints. Required when SiloExactAmounts is set and the old
	// pool holds unsiloed liquidity, unless SkipUnsiloed is set. Nil means unset, not zero.
	UnsiloedExactAmount *big.Int
	// SkipUnsiloed, when true, migrates nothing from the unsiloed (shared) balance even when the old
	// pool holds some. Valid only in exact mode (SiloExactAmounts set) and mutually exclusive with
	// UnsiloedExactAmount. Use when the shared bucket has no destination on the new pool or is not
	// part of this migration; the balance is left untouched in the old pool.
	SkipUnsiloed bool
	// UnsiloedLockBoxAddress names the lockbox that receives the old pool's unsiloed (shared) balance.
	//
	// Required when migrating a siloed pool that holds unsiloed liquidity, unless SkipUnsiloed is
	// set. The shared balance backs the pool's non-siloed chains, and those chains may map to a
	// different lockbox than any siloed chain, so there is nothing on-chain to infer the destination
	// from. Guessing here would send the shared balance to a silo that does not own it: no funds are
	// lost, but the chains that should draw on the shared balance cannot release.
	//
	// Must match one of the lockboxes in the new pool's getAllLockBoxConfigs. Ignored for
	// non-siloed pools, which have a single lockbox.
	UnsiloedLockBoxAddress string
	// UsePlainTransfer, when true, transfers tokens directly to the lockbox via ERC20.transfer
	// instead of using the lockbox's deposit() function. This bypasses the Deposit event emission.
	// Use only as a break-glass option when the standard deposit path is unavailable.
	UsePlainTransfer bool
	// SetPoolConfig, if provided, triggers a setPool call on the TokenAdminRegistry after migration.
	SetPoolConfig *MigrationSetPoolConfig

	// Below is not provided by the user and populated programmatically.

	// Resolved is written by the source sequence and read by the caller to fund the v2.0.0 sink. The
	// caller pre-allocates it before executing the source; the source mutates it through the
	// value-passed input.
	Resolved *MigrateLockReleasePoolLiquidityResolved
}

// MigrateLockReleasePoolLiquidityResolved carries the amounts the SOURCE resolved (the amounts it
// moves to the timelock), so the caller can feed them to the v2.0.0 SINK.
type MigrateLockReleasePoolLiquidityResolved struct {
	// Amount is the raw token amount the source moves to the timelock (bps/raw resolved). Unset for
	// siloed sources, which populate SiloAmounts/UnsiloedAmount instead.
	Amount *big.Int
	// SiloAmounts is populated only by siloed sources.
	SiloAmounts []SiloExactAmount
	// UnsiloedAmount is populated only by siloed sources; nil/zero means none.
	UnsiloedAmount *big.Int
}

// Validate checks the user-provided migration parameters. It does not touch the chain.
func (input MigrateLockReleasePoolLiquidityInput) Validate() error {
	exactMode := input.IsExactSiloMode()
	legacyMode := input.Amount != nil || input.BasisPoints != nil

	// Checked before the mode checks so a SkipUnsiloed misuse gets its own message rather than the
	// generic "one of ... must be provided".
	if input.SkipUnsiloed {
		if input.UnsiloedExactAmount != nil {
			return errors.New("SkipUnsiloed and UnsiloedExactAmount are mutually exclusive")
		}
		if len(input.SiloExactAmounts) == 0 {
			return errors.New("SkipUnsiloed requires SiloExactAmounts to also be set; exact mode cannot migrate the unsiloed bucket alone")
		}
	}
	if exactMode && legacyMode {
		return errors.New("SiloExactAmounts/UnsiloedExactAmount are mutually exclusive with Amount/BasisPoints")
	}
	if !exactMode && !legacyMode {
		return errors.New("one of Amount, BasisPoints, or SiloExactAmounts/UnsiloedExactAmount must be provided")
	}
	if input.Amount != nil && input.BasisPoints != nil {
		return errors.New("Amount and BasisPoints are mutually exclusive")
	}
	if input.BasisPoints != nil {
		bp := *input.BasisPoints
		if bp == 0 || bp > 10000 {
			return fmt.Errorf("BasisPoints must be between 1 and 10000, got %d", bp)
		}
	}
	if input.Amount != nil && input.Amount.Sign() <= 0 {
		return errors.New("Amount must be positive")
	}
	if exactMode {
		// UnsiloedExactAmount is a companion to SiloExactAmounts, not a standalone mode: migrating
		// only the shared bucket while leaving every silo untouched isn't supported by the siloed
		// source (it would migrate all siloed chains too), so reject it outright rather than silently
		// draining silos the operator didn't intend to touch.
		if input.UnsiloedExactAmount != nil && len(input.SiloExactAmounts) == 0 {
			return errors.New("UnsiloedExactAmount requires SiloExactAmounts to also be set; exact mode cannot migrate the unsiloed bucket alone")
		}
		seen := make(map[uint64]bool, len(input.SiloExactAmounts))
		for i, sa := range input.SiloExactAmounts {
			if seen[sa.ChainSelector] {
				return fmt.Errorf("duplicate ChainSelector %d in SiloExactAmounts", sa.ChainSelector)
			}
			seen[sa.ChainSelector] = true
			if sa.Amount == nil || sa.Amount.Sign() < 0 {
				return fmt.Errorf("SiloExactAmounts[%d].Amount must be positive", i)
			}
		}
		if input.UnsiloedExactAmount != nil && input.UnsiloedExactAmount.Sign() <= 0 {
			return errors.New("UnsiloedExactAmount must be positive")
		}
	}
	if input.OldPoolAddress == "" || input.NewPoolAddress == "" {
		return errors.New("OldPoolAddress and NewPoolAddress must be provided")
	}
	if input.TimelockAddress == "" {
		return errors.New("TimelockAddress must be provided")
	}
	return nil
}

// IsExactSiloMode reports whether the input requests exact-amount migration (per-silo and/or
// unsiloed shared bucket) rather than the legacy Amount/BasisPoints proportional mode.
func (input MigrateLockReleasePoolLiquidityInput) IsExactSiloMode() bool {
	return len(input.SiloExactAmounts) > 0 || input.UnsiloedExactAmount != nil
}

// SiloExactAmount returns the exact amount configured for the given remote chain's silo, if any.
func (input MigrateLockReleasePoolLiquidityInput) SiloExactAmount(chainSel uint64) (*big.Int, bool) {
	for _, sa := range input.SiloExactAmounts {
		if sa.ChainSelector == chainSel {
			return sa.Amount, true
		}
	}
	return nil, false
}

// ComputeAmount resolves the legacy Amount/BasisPoints mode against balance. A raw Amount is
// returned as-is; BasisPoints is applied to balance, rounding down.
func (input MigrateLockReleasePoolLiquidityInput) ComputeAmount(balance *big.Int) (*big.Int, error) {
	if input.Amount != nil {
		return new(big.Int).Set(input.Amount), nil
	}
	if input.BasisPoints == nil {
		return nil, errors.New("one of Amount or BasisPoints must be provided")
	}
	bp := *input.BasisPoints
	if bp == 0 || bp > 10000 {
		return nil, fmt.Errorf("BasisPoints must be between 1 and 10000, got %d", bp)
	}
	if bp == 10000 {
		return new(big.Int).Set(balance), nil
	}
	amount := new(big.Int).Mul(balance, big.NewInt(int64(bp)))
	return amount.Div(amount, big.NewInt(10000)), nil
}

// SiloExactAmount specifies an exact migration amount for a single silo, keyed by the remote chain
// selector whose silo it funds.
type SiloExactAmount struct {
	// ChainSelector is the remote chain whose silo this amount funds.
	ChainSelector uint64
	// Amount is the exact amount, in raw base units, to migrate for this silo.
	Amount *big.Int
}

// MigrationSetPoolConfig configures the optional setPool call during migration.
type MigrationSetPoolConfig struct {
	RegistryAddress string
	TokenAddress    string
}

// RateLimiterConfig specifies configuration for a rate limiter on a token pool.
type RateLimiterConfig struct {
	// IsEnabled specifies whether the rate limiter should be enabled.
	IsEnabled bool
	// Capacity is the maximum number of tokens that can be in a rate limiter bucket.
	Capacity *big.Int
	// Rate is the rate at which the rate limiter bucket refills, in tokens per second.
	Rate *big.Int
}

// OnchainRateLimits is the outbound/inbound rate limiter pair stored on-chain for a remote lane.
type OnchainRateLimits struct {
	Outbound RateLimiterConfig
	Inbound  RateLimiterConfig
}

// PartialTokenTransferFeeConfig is a version of TokenTransferFeeConfig where all fields are optional. This
// is used for user input, where the user may only want to specify a subset of the fields and have the rest
// be filled in with defaults or existing on-chain values.
type PartialTokenTransferFeeConfig struct {
	DefaultFinalityTransferFeeBps utils.Optional[uint16] `yaml:"defaultFinalityTransferFeeBps" json:"defaultFinalityTransferFeeBps"`
	CustomFinalityTransferFeeBps  utils.Optional[uint16] `yaml:"customFinalityTransferFeeBps" json:"customFinalityTransferFeeBps"`
	DefaultFinalityFeeUSDCents    utils.Optional[uint32] `yaml:"defaultFinalityFeeUSDCents" json:"defaultFinalityFeeUSDCents"`
	CustomFinalityFeeUSDCents     utils.Optional[uint32] `yaml:"customFinalityFeeUSDCents" json:"customFinalityFeeUSDCents"`
	DestBytesOverhead             utils.Optional[uint32] `yaml:"destBytesOverhead" json:"destBytesOverhead"`
	DestGasOverhead               utils.Optional[uint32] `yaml:"destGasOverhead" json:"destGasOverhead"`
	IsEnabled                     utils.Optional[bool]   `yaml:"isEnabled" json:"isEnabled"`
}

// Populate fills in the fields of the PartialTokenTransferFeeConfig with values from the provided TokenTransferFeeConfig
// and returns a new PartialTokenTransferFeeConfig.
func (cfg PartialTokenTransferFeeConfig) Populate(input TokenTransferFeeConfig) PartialTokenTransferFeeConfig {
	return PartialTokenTransferFeeConfig{
		DefaultFinalityTransferFeeBps: utils.NewOptional(input.DefaultFinalityTransferFeeBps),
		CustomFinalityTransferFeeBps:  utils.NewOptional(input.CustomFinalityTransferFeeBps),
		DefaultFinalityFeeUSDCents:    utils.NewOptional(input.DefaultFinalityFeeUSDCents),
		CustomFinalityFeeUSDCents:     utils.NewOptional(input.CustomFinalityFeeUSDCents),
		DestBytesOverhead:             utils.NewOptional(input.DestBytesOverhead),
		DestGasOverhead:               utils.NewOptional(input.DestGasOverhead),
		IsEnabled:                     utils.NewOptional(input.IsEnabled),
	}
}

// IsEmpty reports whether no fields have been explicitly set.
func (cfg PartialTokenTransferFeeConfig) IsEmpty() bool {
	return !cfg.DefaultFinalityTransferFeeBps.IsPresent() &&
		!cfg.CustomFinalityTransferFeeBps.IsPresent() &&
		!cfg.DefaultFinalityFeeUSDCents.IsPresent() &&
		!cfg.CustomFinalityFeeUSDCents.IsPresent() &&
		!cfg.DestBytesOverhead.IsPresent() &&
		!cfg.DestGasOverhead.IsPresent() &&
		!cfg.IsEnabled.IsPresent()
}

// MergeWith fills in the missing fields in the PartialTokenTransferFeeConfig with values from
// the provided fallbacks TokenTransferFeeConfig and returns a complete TokenTransferFeeConfig.
func (cfg PartialTokenTransferFeeConfig) MergeWith(fallbacks TokenTransferFeeConfig) TokenTransferFeeConfig {
	return TokenTransferFeeConfig{
		DefaultFinalityTransferFeeBps: cfg.DefaultFinalityTransferFeeBps.GetOrDefault(fallbacks.DefaultFinalityTransferFeeBps),
		CustomFinalityTransferFeeBps:  cfg.CustomFinalityTransferFeeBps.GetOrDefault(fallbacks.CustomFinalityTransferFeeBps),
		DefaultFinalityFeeUSDCents:    cfg.DefaultFinalityFeeUSDCents.GetOrDefault(fallbacks.DefaultFinalityFeeUSDCents),
		CustomFinalityFeeUSDCents:     cfg.CustomFinalityFeeUSDCents.GetOrDefault(fallbacks.CustomFinalityFeeUSDCents),
		DestBytesOverhead:             cfg.DestBytesOverhead.GetOrDefault(fallbacks.DestBytesOverhead),
		DestGasOverhead:               cfg.DestGasOverhead.GetOrDefault(fallbacks.DestGasOverhead),
		IsEnabled:                     cfg.IsEnabled.GetOrDefault(fallbacks.IsEnabled),
	}
}

// TokenTransferFeeConfig specifies configuration for a token transfer fee on a token pool.
type TokenTransferFeeConfig struct {
	DefaultFinalityTransferFeeBps uint16 `yaml:"defaultFinalityTransferFeeBps" json:"defaultFinalityTransferFeeBps"`
	CustomFinalityTransferFeeBps  uint16 `yaml:"customFinalityTransferFeeBps" json:"customFinalityTransferFeeBps"`
	DefaultFinalityFeeUSDCents    uint32 `yaml:"defaultFinalityFeeUSDCents" json:"defaultFinalityFeeUSDCents"`
	CustomFinalityFeeUSDCents     uint32 `yaml:"customFinalityFeeUSDCents" json:"customFinalityFeeUSDCents"`
	DestBytesOverhead             uint32 `yaml:"destBytesOverhead" json:"destBytesOverhead"`
	DestGasOverhead               uint32 `yaml:"destGasOverhead" json:"destGasOverhead"`
	IsEnabled                     bool   `yaml:"isEnabled" json:"isEnabled"`
}

// RateLimiterConfigFloatInput is the user-friendly version of RateLimiterConfig that accepts
// float inputs for capacity and rate, which are then converted to big.Int internally after scaling by token decimals.
type RateLimiterConfigFloatInput struct {
	// IsEnabled specifies whether the rate limiter should be enabled.
	IsEnabled bool `yaml:"isEnabled" json:"isEnabled"`
	// Capacity is the maximum number of tokens that can be in a rate limiter bucket.
	Capacity float64 `yaml:"capacity" json:"capacity"`
	// Rate is the rate at which the rate limiter bucket refills, in tokens per second.
	Rate float64 `yaml:"rate" json:"rate"`
}

// Validate checks the validity of the RateLimiterConfigFloatInput.
func (rl RateLimiterConfigFloatInput) Validate() error {
	// NOTE: EVM v1.5.1 token pools reject IsEnabled=true,rate=0,capacity=0
	// whereas v1.6+ pools (for most if not all chain families) treat it as
	// a valid config. We intentionally enforce a more lenient check at the
	// top-level so that an adapter can superimpose more strict checks at a
	// lower level if needed.
	if rl.IsEnabled {
		if rl.Rate < 0 || rl.Capacity < 0 {
			return errors.New("rate limiter config cannot have negative capacity or rate")
		}
		if rl.Rate > rl.Capacity {
			return errors.New("rate limiter config has rate greater than capacity")
		}
	} else {
		if rl.Capacity != 0 || rl.Rate != 0 {
			return errors.New("rate limiter config is disabled but capacity or rate is non-zero")
		}
	}

	return nil
}

// ValidatePrecision rejects capacity/rate that cannot be represented exactly at
// the given number of token decimals. Disabled configs carry no amount and are skipped.
func (rl RateLimiterConfigFloatInput) ValidatePrecision(decimals uint8) error {
	if !rl.IsEnabled {
		return nil
	}
	for _, f := range []struct {
		name  string
		value float64
	}{{"capacity", rl.Capacity}, {"rate", rl.Rate}} {
		if math.IsNaN(f.value) || math.IsInf(f.value, 0) {
			return fmt.Errorf("%s %v is not a finite number", f.name, f.value)
		}
		if n := utils.FractionalDigits(f.value); n > int(decimals) {
			return fmt.Errorf("%s %v has %d decimal places but the token has only %d", f.name, f.value, n, decimals)
		}
	}
	return nil
}

// MigrationMetadata carries programmatic metadata produced during auto-migrate discovery in
// ConfigureTokensForTransfers. It is chain-agnostic: each family populates only the fields it
// needs during an upgrade; others leave the struct zero.
//
// All resolved legacy import state for auto-migrate (fees, rate limits, remote pool cutover) lives
// here—not on the YAML-facing fields of RemoteChainConfig. TokenTransferFeeConfig and rate limit
// float fields on RemoteChainConfig remain user deployment input only.
//
// Users must not set this in YAML. A zero value means normal configure with no migration baggage.
type MigrationMetadata struct {
	// LegacyPoolVersion is the version of the active pool being upgraded from.
	LegacyPoolVersion *semver.Version

	// LegacyPoolType is the contract type of the active pool being upgraded from.
	// EVM uses this with LegacyPoolVersion for inbound rate limit decimal normalization.
	LegacyPoolType string

	// LegacyPoolAddress is the address of the active (TAR-registered) pool being
	// upgraded from, as raw on-chain bytes. EVM uses it to consult a v1.5.0
	// *AndProxy pool's getPreviousPool() when resolving the effective rate limits.
	LegacyPoolAddress []byte

	// LegacyRemotePools is the full set of remote pool addresses registered on the legacy active pool
	// for this lane. EVM v2 uses this for upgrade cutover (inflight message protection).
	// RemotePool on RemoteChainConfig remains the primary/target pool; this is the extra legacy set.
	LegacyRemotePools [][]byte

	// LegacyRateLimits holds default-bucket rate limits read from the active pool during auto-migrate
	// when YAML omits rate limits. Apply passes these through as on-chain bigints (no float conversion).
	LegacyRateLimits *OnchainRateLimits

	// LegacyTokenTransferFeeConfig holds resolved fee config from auto-migrate discovery.
	// nil means no fee transactions for this lane (legacy disabled and YAML omitted, or explicit disable).
	LegacyTokenTransferFeeConfig *PartialTokenTransferFeeConfig
}

// IsPopulated reports whether auto-migrate discovery populated this metadata
// (as opposed to a zero-value struct on a normal configure path).
func (m MigrationMetadata) IsPopulated() bool {
	return m.LegacyPoolVersion != nil
}

// RemoteChainConfig specifies configuration for a remote chain on a token pool.
type RemoteChainConfig[R any, CCV any] struct {
	// The token on the remote chain.
	// If not provided, the token will be derived from the pool reference.
	RemoteToken R `yaml:"remoteToken" json:"remoteToken"`
	// The token pool on the remote chain.
	RemotePool R `yaml:"remotePool" json:"remotePool"`
	// InboundRateLimiterConfig specifies the desired rate limiter configuration for inbound traffic.
	// DO NOT SET THIS VALUE WHEN PASSING IN INPUTS.
	// This value is derived from the configuration specified for outbound traffic to the remote chain, as the same limits should apply in both directions.
	InboundRateLimiterConfig *RateLimiterConfigFloatInput `yaml:"inboundRateLimiterConfig,omitempty" json:"inboundRateLimiterConfig,omitempty"`
	// OutboundRateLimiterConfig specifies the desired rate limiter configuration for outbound traffic.
	// This is a backwards compatible alias for the default rate limit bucket. If OutboundRateLimits is
	// defined and it has a FastFinality=false bucket, then that bucket takes precedence as the default
	// rate limit bucket and this config is ignored. Otherwise, this config is used.
	OutboundRateLimiterConfig *RateLimiterConfigFloatInput `yaml:"outboundRateLimiterConfig,omitempty" json:"outboundRateLimiterConfig,omitempty"`
	// InboundRateLimits is populated by ConfigureTokensForTransfers from the counterpart chain's outbound buckets.
	// Do not set in YAML. Follows the same semantics as OutboundRateLimits, but for inbound traffic.
	InboundRateLimits []RateLimitConfig `yaml:"inboundRateLimits" json:"inboundRateLimits"`
	// OutboundRateLimits specifies outbound rate limits per bucket for token pools that distinguish default vs fast-finality.
	// This has higher precedence than OutboundRateLimiterConfig when a FastFinality=false bucket is present. Only v2 adapters
	// support FastFinality=true rate limits; older adapters will ignore the FastFinality field.
	OutboundRateLimits []RateLimitConfig `yaml:"outboundRateLimits" json:"outboundRateLimits"`
	// Decimals of the token on the remote chain.
	RemoteDecimals uint8 `yaml:"remoteDecimals,string" json:"remoteDecimals,string"`
	// OutboundCCVs specifies the verifiers to apply to outbound traffic.
	OutboundCCVs []CCV `yaml:"outboundCCVs" json:"outboundCCVs"`
	// InboundCCVs specifies the verifiers to apply to inbound traffic.
	InboundCCVs []CCV `yaml:"inboundCCVs" json:"inboundCCVs"`
	// OutboundCCVsToAddAboveThreshold specifies the verifiers to apply to outbound traffic above the threshold.
	OutboundCCVsToAddAboveThreshold []CCV `yaml:"outboundCCVsToAddAboveThreshold" json:"outboundCCVsToAddAboveThreshold"`
	// InboundCCVsToAddAboveThreshold specifies the verifiers to apply to inbound traffic above the threshold.
	InboundCCVsToAddAboveThreshold []CCV `yaml:"inboundCCVsToAddAboveThreshold" json:"inboundCCVsToAddAboveThreshold"`
	// TokenTransferFeeConfig specifies the desired token transfer fee configuration for this remote chain.
	TokenTransferFeeConfig *PartialTokenTransferFeeConfig `yaml:"tokenTransferFeeConfig" json:"tokenTransferFeeConfig"`
	// MigrationMetadata is populated programmatically during auto-migrate discovery. Do not set in YAML.
	MigrationMetadata MigrationMetadata `yaml:"-" json:"-"`
}

// GetOutboundRateLimitBuckets returns the outbound RL configuration as a RemoteOutbounds struct. The
// methods on the RemoteOutbounds struct should be used to reconcile the rate limit buckets between V2
// and older versions.
func (c RemoteChainConfig[R, CCV]) GetOutboundRateLimitBuckets() RemoteOutbounds {
	return RemoteOutbounds{RateLimit: c.OutboundRateLimiterConfig, Outbounds: c.OutboundRateLimits}
}

// GetInboundRateLimitBuckets returns the inbound RL configuration as a RemoteOutbounds struct. The
// methods on the RemoteOutbounds struct should be used to reconcile the rate limit buckets between
// V2 and older versions.
func (c RemoteChainConfig[R, CCV]) GetInboundRateLimitBuckets() RemoteOutbounds {
	return RemoteOutbounds{RateLimit: c.InboundRateLimiterConfig, Outbounds: c.InboundRateLimits}
}

// Validate checks the validity of the RemoteChainConfig, including its rate limiter configurations.
func (c RemoteChainConfig[R, CCV]) Validate() error {
	if err := c.GetOutboundRateLimitBuckets().Validate(); err != nil {
		return fmt.Errorf("outbound rate limit config for remote chain: %w", err)
	}
	if err := c.GetInboundRateLimitBuckets().Validate(); err != nil {
		return fmt.Errorf("inbound rate limit config for remote chain: %w", err)
	}
	return nil
}

// ConfigureTokenForTransfersInput is the input for the ConfigureTokenForTransfers sequence.
type ConfigureTokenForTransfersInput struct {
	// ChainSelector is the chain selector for the chain being configured.
	ChainSelector uint64
	// TokenAddress is the address of the token being registered and configured.
	TokenAddress string
	// TokenPoolAddress is the address of the token pool to be configured.
	TokenPoolAddress string
	// TokenPoolVersion is the version of the token pool ref this call resolved, i.e. the version the
	// adapter was selected with. Families whose pools share one program address across versions
	// (Solana) use it to tell a 1.x pool instance from a 2.x one; on other families it is advisory only.
	//
	// It describes an instance only when the resolved ref does: a ref given by address alone resolves
	// to the newest ref at a shared program, which says nothing about the instance. A caller that must
	// distinguish instances under a shared program should resolve a ref carrying the instance's version
	// or qualifier first. Callers that only extend a pool's connectivity (reverse propagation) set
	// SkipTokenAdminRegistrySetup instead and pass no version, which is what keeps the registry
	// untouched for that mint.
	TokenPoolVersion *semver.Version
	// RegistryTokenPoolAddress overrides the pool address to register in the token admin registry.
	// If empty, TokenPoolAddress is used.
	RegistryTokenPoolAddress string
	// RemoteChains specifies the remote chains to configure on the token pool.
	RemoteChains map[uint64]RemoteChainConfig[[]byte, string]
	// ExternalAdmin is specified when we want to propose an admin that we don't control.
	ExternalAdmin string
	// RegistryAddress is the address of the contract on which the token pool must be registered.
	RegistryAddress       string
	AllowedFinalityConfig finality.Config
	// SkipActivePoolSupportedChainsCheck disables the upgrade-safety check that requires remoteChains
	// to cover all chains the currently-registered pool supports. Set this when the pool being configured
	// is not a direct replacement for the registered pool (e.g. CCTP-through-CCV alongside USDCTokenPoolProxy).
	SkipActivePoolSupportedChainsCheck bool
	// SkipTokenAdminRegistrySetup suppresses the TokenAdminRegistry registration (proposeAdministrator /
	// acceptAdminRole / setPool). Set it when the registration ops were already emitted by an earlier
	// changeset in the same MCMS batch: re-emitting them would revert AlreadyRegistered at execution
	// time. The pool remote-chain configuration is unaffected by this flag.
	SkipTokenAdminRegistrySetup bool
	// Below are not provided by the user and populated programmatically.
	// ExistingDataStore is the datastore containing existing deployment data.
	ExistingDataStore datastore.DataStore
	// PoolType specifies the type of the token pool. Needed for Solana token pools.
	PoolType string
	// TokenAddress is the address of the token being configured.
	TokenRef datastore.AddressRef
}

// SetAllowedFinalityConfigSequenceInput defines the input for setting the allowed finality config on a V2 token pool.
type SetAllowedFinalityConfigSequenceInput struct {
	// Settings are provided as a map of pool address to finality config.
	Settings map[string]finality.Config `json:"settings" yaml:"settings"`
	// Selector is the chain selector for the chain on which to set the allowed finality configs.
	Selector uint64 `json:"selector" yaml:"selector"`
}

// SetTokenTransferFeeSequenceInput defines the input for setting token transfer fee configurations in a sequence.
type SetTokenTransferFeeSequenceInput struct {
	// Settings are provided as a map of pool address to a map of dest chain selector to fee config (use nil to disable the fee config for a dest).
	Settings map[string]map[uint64]*TokenTransferFeeConfig `json:"settings" yaml:"settings"`
	// Selector is the chain selector for the chain on which to set the token transfer fee configs.
	Selector uint64 `json:"selector" yaml:"selector"`
}

// TokenAdapterRegistry maintains a registry of TokenAdapters.
type TokenAdapterRegistry struct {
	tokenRefResolverReg          map[string]TokenRefResolver
	tokenAdminRegistryReaderReg  map[string]TokenAdminRegistryReader
	tokenAdminRegistryManagerReg map[string]TokenAdminRegistryManager
	tokenAdapterReg              map[tokenAdapterID]TokenAdapter
	tokenAdapterVersions         map[string][]*semver.Version // registered versions per chain family
	tokenRefResolverMu           sync.Mutex
	tokenAdminRegistryMu         sync.Mutex // guards both TAR maps, so a manager registration updates them together
	tokenAdapterMu               sync.Mutex
}

func newTokenAdapterRegistry() *TokenAdapterRegistry {
	return &TokenAdapterRegistry{
		tokenRefResolverReg:          make(map[string]TokenRefResolver),
		tokenAdminRegistryReaderReg:  make(map[string]TokenAdminRegistryReader),
		tokenAdminRegistryManagerReg: make(map[string]TokenAdminRegistryManager),
		tokenAdapterReg:              make(map[tokenAdapterID]TokenAdapter),
		tokenAdapterVersions:         make(map[string][]*semver.Version),
	}
}

// Given a chain family, RegisterTokenRefResolver registers a TokenRefResolver that can resolve token and pool references for that chain family.
// It panics if the chain family already has one, so two adapters cannot silently fight over a family.
func (r *TokenAdapterRegistry) RegisterTokenRefResolver(chainFamily string, resolver TokenRefResolver) {
	r.tokenRefResolverMu.Lock()
	defer r.tokenRefResolverMu.Unlock()
	if existing, exists := r.tokenRefResolverReg[chainFamily]; exists {
		panic(fmt.Errorf("token ref resolver for chain family %q already registered: existing %T, attempted %T", chainFamily, existing, resolver))
	}
	r.tokenRefResolverReg[chainFamily] = resolver
}

// ResetTokenRefResolversForTest clears the registered token ref resolvers. It is meant for tests
// that must inject a mock for a family a production adapter (or another test) already registered.
func (r *TokenAdapterRegistry) ResetTokenRefResolversForTest() {
	r.tokenRefResolverMu.Lock()
	defer r.tokenRefResolverMu.Unlock()
	r.tokenRefResolverReg = make(map[string]TokenRefResolver)
}

// GetTokenRefResolver retrieves a registered TokenRefResolver for the given chain family.
func (r *TokenAdapterRegistry) GetTokenRefResolver(chainFamily string) (TokenRefResolver, bool) {
	r.tokenRefResolverMu.Lock()
	defer r.tokenRefResolverMu.Unlock()
	resolver, ok := r.tokenRefResolverReg[chainFamily]
	return resolver, ok
}

// RegisterTokenAdminRegistryReader registers a versionless TAR reader for the given chain family.
// It is ignored when the family already has a reader, including one registered as a manager.
func (r *TokenAdapterRegistry) RegisterTokenAdminRegistryReader(family string, reader TokenAdminRegistryReader) {
	r.tokenAdminRegistryMu.Lock()
	defer r.tokenAdminRegistryMu.Unlock()
	if _, exists := r.tokenAdminRegistryReaderReg[family]; !exists {
		r.tokenAdminRegistryReaderReg[family] = reader
	}
}

// GetTokenAdminRegistryReader retrieves the TAR reader for the given chain family: its manager if
// one is registered, otherwise its registered reader.
func (r *TokenAdapterRegistry) GetTokenAdminRegistryReader(family string) (TokenAdminRegistryReader, bool) {
	r.tokenAdminRegistryMu.Lock()
	defer r.tokenAdminRegistryMu.Unlock()
	reader, ok := r.tokenAdminRegistryReaderReg[family]
	return reader, ok
}

// RegisterTokenAdminRegistryManager registers a versionless TAR manager (reader + writer) for the
// given chain family. The first manager registered for a family also becomes its reader, replacing
// a reader-only registration, so reads and writes always go through the same implementation.
func (r *TokenAdapterRegistry) RegisterTokenAdminRegistryManager(family string, manager TokenAdminRegistryManager) {
	r.tokenAdminRegistryMu.Lock()
	defer r.tokenAdminRegistryMu.Unlock()
	if _, exists := r.tokenAdminRegistryManagerReg[family]; !exists {
		r.tokenAdminRegistryManagerReg[family] = manager
		r.tokenAdminRegistryReaderReg[family] = manager
	}
}

// GetTokenAdminRegistryManager retrieves a registered TokenAdminRegistryManager for the given
// chain family. A family registered only as a reader has none.
func (r *TokenAdapterRegistry) GetTokenAdminRegistryManager(family string) (TokenAdminRegistryManager, bool) {
	r.tokenAdminRegistryMu.Lock()
	defer r.tokenAdminRegistryMu.Unlock()
	manager, ok := r.tokenAdminRegistryManagerReg[family]
	return manager, ok
}

// RegisterTokenAdapter allows chains to register their changeset logic.
// Configuration logic not only differs by chain family, but also by version.
// For example, 2.0.0 token pools require CCV configuration, while earlier versions do not.
// 1.5.0 pools require remote pool addresses to be set, while earlier versions do not.
// Thus each version of a token pool on a chain family should have its own adapter implementation.
func (r *TokenAdapterRegistry) RegisterTokenAdapter(chainFamily string, version *semver.Version, adapter TokenAdapter) {
	id := newTokenAdapterID(chainFamily, version)
	r.tokenAdapterMu.Lock()
	defer r.tokenAdapterMu.Unlock()
	if _, exists := r.tokenAdapterReg[id]; !exists {
		r.tokenAdapterReg[id] = adapter
		r.tokenAdapterVersions[chainFamily] = append(r.tokenAdapterVersions[chainFamily], version)
	}
}

// ResetTokenAdaptersForTest clears the registered token adapters and their version lists. It is meant
// for tests that must inject mocks without leaking them into the rest of the test binary.
func (r *TokenAdapterRegistry) ResetTokenAdaptersForTest() {
	r.tokenAdapterMu.Lock()
	defer r.tokenAdapterMu.Unlock()
	r.tokenAdapterReg = make(map[tokenAdapterID]TokenAdapter)
	r.tokenAdapterVersions = make(map[string][]*semver.Version)
}

// ResetTokenAdminRegistryRegistriesForTest clears the registered TokenAdminRegistry readers and
// managers. It is meant for tests that must inject mocks without leaking them into the rest of the
// test binary.
func (r *TokenAdapterRegistry) ResetTokenAdminRegistryRegistriesForTest() {
	r.tokenAdminRegistryMu.Lock()
	defer r.tokenAdminRegistryMu.Unlock()
	r.tokenAdminRegistryReaderReg = make(map[string]TokenAdminRegistryReader)
	r.tokenAdminRegistryManagerReg = make(map[string]TokenAdminRegistryManager)
}

// GetTokenAdapter retrieves a registered TokenAdapter for the given chain family and version.
// The boolean return value indicates whether an adapter was found.
// Returns (nil, false) if version is nil to avoid panics when token config has no version set.
func (r *TokenAdapterRegistry) GetTokenAdapter(chainFamily string, version *semver.Version) (TokenAdapter, bool) {
	if version == nil {
		return nil, false
	}
	r.tokenAdapterMu.Lock()
	defer r.tokenAdapterMu.Unlock()
	// Exact registration first, then the same major from 2.0.0 up (a 2.0.1 ref uses the 2.0.0 adapter).
	registered, ok := utils.ResolveRegisteredVersion(r.tokenAdapterVersions[chainFamily], version)
	if !ok {
		return nil, false
	}
	adapter, ok := r.tokenAdapterReg[newTokenAdapterID(chainFamily, registered)]
	return adapter, ok
}

var (
	singletonRegistry *TokenAdapterRegistry
	once              sync.Once
)

// GetTokenAdapterRegistry returns the global singleton instance.
// The first call creates the registry; subsequent calls return the same pointer.
func GetTokenAdapterRegistry() *TokenAdapterRegistry {
	once.Do(func() {
		singletonRegistry = newTokenAdapterRegistry()
	})
	return singletonRegistry
}

func newTokenAdapterID(chainFamily string, version *semver.Version) tokenAdapterID {
	return tokenAdapterID(fmt.Sprintf("%s-%s", chainFamily, version.String()))
}
