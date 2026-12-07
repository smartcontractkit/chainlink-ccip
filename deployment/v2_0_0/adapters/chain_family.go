package adapters

import (
	"math/big"
	"sync"

	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"

	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
)

// CommitteeVerifierSignatureQuorumConfig specifies the quorum required for any given message.
type CommitteeVerifierSignatureQuorumConfig struct {
	Signers   []string
	Threshold uint8
}

// CommitteeVerifierRemoteChainConfig configures the CommitteeVerifier for a remote chain.
type CommitteeVerifierRemoteChainConfig struct {
	AllowlistEnabled          bool
	AddedAllowlistedSenders   []string
	RemovedAllowlistedSenders []string
	FeeUSDCents               uint16
	GasForVerification        uint32
	PayloadSizeBytes          uint16
	SignatureConfig           CommitteeVerifierSignatureQuorumConfig
}

// CommitteeVerifierConfig configures a CommitteeVerifier contract.
type CommitteeVerifierConfig[C any] struct {
	CommitteeVerifier     []C
	RemoteChains          map[uint64]CommitteeVerifierRemoteChainConfig
	// AllowedFinalityConfig sets the allowed finality on the CommitteeVerifier.
	// A zero config keeps the current onchain value.
	AllowedFinalityConfig finality.Config `json:"allowedFinalityConfig" yaml:"allowedFinalityConfig"`
}

// ExecutorDestChainConfig configures the Executor for a remote chain.
type ExecutorDestChainConfig struct {
	USDCentsFee uint16 `json:"usdCentsFee,omitempty" yaml:"usdCentsFee,omitempty"`
	Enabled     bool   `json:"enabled,omitempty" yaml:"enabled,omitempty"`
}

// CommitteeVerifierRemoteChainDefaults provides sensible defaults for CommitteeVerifier
// remote chain configuration fields. Each ChainFamily adapter returns its own defaults;
// callers override individual fields as needed via pointer overrides.
type CommitteeVerifierRemoteChainDefaults struct {
	AllowlistEnabled   bool
	FeeUSDCents        uint16
	GasForVerification uint32
	PayloadSizeBytes   uint16
}

// RemoteChainDefaults provides sensible defaults for remote chain configuration
// fields that are chain-family-specific. Each ChainFamily adapter returns its own
// defaults for a source→remote lane pair; callers override individual fields as needed.
type RemoteChainDefaults struct {
	AllowTrafficFrom          bool
	ExecutorDestChainConfig   ExecutorDestChainConfig
	BaseExecutionGasCost      uint32
	TokenReceiverAllowed      bool
	MessageNetworkFeeUSDCents uint16
	TokenNetworkFeeUSDCents   uint16
	// SkipExecutorConfig tells the local chain's sequence not to configure an Executor
	// contract for this lane. A remote adapter sets it when that destination has no
	// executor because its messages are executed manually. The local chain's sequence
	// decides what that means in its own terms — an EVM source, for example, writes its
	// own no-execution sentinel into the OnRamp — so no family-specific address crosses
	// this boundary.
	SkipExecutorConfig bool
}

// RemoteChainConfig defines the configuration for a remote chain.
type RemoteChainConfig[RemoteContract any, LocalContract any] struct {
	AllowTrafficFrom *bool
	// OnRamps are the remote chain's OnRamp addresses as returned by that chain's
	// GetOnRampAddress: the encoding it writes into the messages it sends.
	OnRamps []RemoteContract
	// OffRamp is the remote chain's OffRamp address in that chain's native
	// encoding: destination-side addresses travel unpadded, so this is the
	// 20-byte address for an EVM remote. GetOffRampAddress returns it directly.
	OffRamp                  RemoteContract
	DefaultInboundCCVs       []LocalContract
	LaneMandatedInboundCCVs  []LocalContract
	DefaultOutboundCCVs      []LocalContract
	LaneMandatedOutboundCCVs []LocalContract
	DefaultExecutor          LocalContract
	FeeQuoterDestChainConfig FeeQuoterDestChainConfigOverrides
	// USDPerUnitGasDefaultOnly initializes an unset gas price without replacing an
	// existing one; explicit caller overrides leave this false.
	USDPerUnitGasDefaultOnly bool
	ExecutorDestChainConfig  ExecutorDestChainConfig
	// SkipExecutorConfig mirrors RemoteChainDefaults.SkipExecutorConfig: when set, the
	// local chain's sequence must not read or write an Executor contract for this lane.
	SkipExecutorConfig        bool
	AddressBytesLength        uint8
	BaseExecutionGasCost      uint32
	TokenReceiverAllowed      *bool
	MessageNetworkFeeUSDCents uint16
	TokenNetworkFeeUSDCents   uint16
	// TestSenders stages the lane on a family without a test router (e.g. Solana): when set, the
	// lane only accepts these senders, in the local family's address encoding, until it is
	// promoted. Families with a test router (EVM) stage lanes through it instead and never get
	// test senders.
	TestSenders []string
}

// ConfigureChainForLanesInput is the input for the chain-centric lane configuration sequence.
type ConfigureChainForLanesInput struct {
	ChainSelector       uint64
	AllowOnrampOverride bool
	// AllowLoweringBaseExecutionGasCost permits writing a BaseExecutionGasCost below the
	// value already on chain. Off by default: the per-family default is a single flat
	// value, so re-running a lane whose gas cost was raised by hand would otherwise put
	// the default back and break execution on the destination.
	AllowLoweringBaseExecutionGasCost bool
	Router                            []byte
	// OnRamp is the local OnRamp as returned by this chain's GetOnRampAddress, so it
	// carries the family's message encoding rather than its plain contract address.
	// On EVM that means 32 abi-encoded bytes; the sequence decodes the address from it.
	OnRamp             []byte
	CommitteeVerifiers []CommitteeVerifierConfig[datastore.AddressRef]
	FeeQuoter          []byte
	OffRamp            []byte
	RemoteChains       map[uint64]RemoteChainConfig[[]byte, string]
	// FamilyExtras holds chain-family-specific configuration passed through
	// from the changeset. Each family adapter's sequence is responsible for
	// interpreting this map. All values must be serializable.
	FamilyExtras map[string]any
}

// ChainFamily is a configurable chain family for chain-centric lane setup.
// It provides both the lane configuration sequence and contract resolution
// methods so that callers don't need to construct datastore.AddressRef manually
// for well-known contract types (OnRamp, OffRamp, FeeQuoter, Router, Executor).
type ChainFamily interface {
	ConfigureChainForLanes() *cldf_ops.Sequence[ConfigureChainForLanesInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	AddressRefToBytes(ref datastore.AddressRef) ([]byte, error)
	// GetOnRampAddress returns the OnRamp address of chainSelector in the encoding that
	// chain writes into the onRampAddress field of the messages it sends. A destination
	// chain whitelists that exact byte string, because the OffRamp identifies the source
	// onramp by hashing the bytes carried in the message. For most families this is the
	// native address; EVM abi-encodes it, so it is 20 bytes left-padded to 32.
	GetOnRampAddress(ds datastore.DataStore, chainSelector uint64) ([]byte, error)
	// GetOffRampAddress returns the OffRamp address of chainSelector in that chain's
	// native encoding. Destination-side addresses are never padded, so an EVM OffRamp
	// is 20 bytes.
	GetOffRampAddress(ds datastore.DataStore, chainSelector uint64) ([]byte, error)
	GetFQAddress(ds datastore.DataStore, chainSelector uint64) ([]byte, error)
	GetRouterAddress(ds datastore.DataStore, chainSelector uint64) ([]byte, error)
	GetTestRouter(ds datastore.DataStore, chainSelector uint64) ([]byte, error)
	ResolveExecutor(ds datastore.DataStore, chainSelector uint64, qualifier string) (string, error)
	GetAddressBytesLength() uint8
	GetChainFamilySelector() [4]byte
	GetDefaultFeeQuoterDestChainConfig(chainSelector, remoteChainSelector uint64, chainFamilySelector [4]byte) FeeQuoterDestChainConfigOverrides
	GetDefaultRemoteChainConfig(sourceChainSelector, remoteChainSelector uint64) RemoteChainDefaults
	GetDefaultCommitteeVerifierRemoteChainConfig() CommitteeVerifierRemoteChainDefaults
	GetDefaultFinalityConfig() finality.Config
	ValidateNOPsTopology(chainSelector string, nopCount int) error
}

// GasPriceValidator is an optional interface a ChainFamily adapter can implement to expose a
// read-only gas-price preflight. applyConfigureChains runs it for every chain before
// dispatching any chain's sequence, so a missing or invalid gas price on a later chain fails
// before earlier chains are written (which would otherwise leave a partially-configured lane).
//
// Adapters that do not implement it are skipped; their sequence still enforces the rule per
// chain at apply time.
type GasPriceValidator interface {
	ValidateGasPricesForLanes(
		e deployment.Environment,
		chainSelector uint64,
		feeQuoter []byte,
		remoteChains map[uint64]RemoteChainConfig[[]byte, string],
	) error
}

// ChainFamilyRegistry maintains a registry of chain families.
type ChainFamilyRegistry struct {
	mu sync.Mutex
	m  map[string]ChainFamily
}

var (
	singletonChainFamilyRegistry *ChainFamilyRegistry
	chainFamilyRegistryOnce      sync.Once
)

func NewChainFamilyRegistry() *ChainFamilyRegistry {
	return &ChainFamilyRegistry{m: make(map[string]ChainFamily)}
}

func GetChainFamilyRegistry() *ChainFamilyRegistry {
	chainFamilyRegistryOnce.Do(func() {
		singletonChainFamilyRegistry = NewChainFamilyRegistry()
	})
	return singletonChainFamilyRegistry
}

func (r *ChainFamilyRegistry) RegisterChainFamily(chainFamily string, adapter ChainFamily) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.m[chainFamily]; !exists {
		r.m[chainFamily] = adapter
	}
}

func (r *ChainFamilyRegistry) GetChainFamily(chainFamily string) (ChainFamily, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	adapter, ok := r.m[chainFamily]
	return adapter, ok
}

// FeeQuoterDestChainConfigOverrides is the unified type used both for chain-family adapter
// defaults (returned by GetDefaultFeeQuoterDestChainConfig) and for lane-pair-specific
// user-provided overrides. Nil pointer fields are ignored during merge; non-nil fields
// (including those explicitly set to zero) replace the corresponding value. This ensures
// user-supplied zero values are honored rather than silently dropped.
type FeeQuoterDestChainConfigOverrides struct {
	OverrideExistingConfig      bool     `json:"overrideExistingConfig,omitempty" yaml:"overrideExistingConfig,omitempty"`
	IsEnabled                   *bool    `json:"isEnabled,omitempty" yaml:"isEnabled,omitempty"`
	MaxDataBytes                *uint32  `json:"maxDataBytes,omitempty" yaml:"maxDataBytes,omitempty"`
	MaxPerMsgGasLimit           *uint32  `json:"maxPerMsgGasLimit,omitempty" yaml:"maxPerMsgGasLimit,omitempty"`
	DestGasOverhead             *uint32  `json:"destGasOverhead,omitempty" yaml:"destGasOverhead,omitempty"`
	DestGasPerPayloadByteBase   *uint8   `json:"destGasPerPayloadByteBase,omitempty" yaml:"destGasPerPayloadByteBase,omitempty"`
	ChainFamilySelector         [4]byte  `json:"chainFamilySelector,omitempty" yaml:"chainFamilySelector,omitempty"`
	DefaultTokenFeeUSDCents     *uint16  `json:"defaultTokenFeeUSDCents,omitempty" yaml:"defaultTokenFeeUSDCents,omitempty"`
	DefaultTokenDestGasOverhead *uint32  `json:"defaultTokenDestGasOverhead,omitempty" yaml:"defaultTokenDestGasOverhead,omitempty"`
	DefaultTxGasLimit           *uint32  `json:"defaultTxGasLimit,omitempty" yaml:"defaultTxGasLimit,omitempty"`
	NetworkFeeUSDCents          *uint16  `json:"networkFeeUSDCents,omitempty" yaml:"networkFeeUSDCents,omitempty"`
	LinkFeeMultiplierPercent    *uint8   `json:"linkFeeMultiplierPercent,omitempty" yaml:"linkFeeMultiplierPercent,omitempty"`
	USDPerUnitGas               *big.Int `json:"usdPerUnitGas,omitempty" yaml:"usdPerUnitGas,omitempty"`
}
