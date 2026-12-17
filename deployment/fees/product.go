package fees

import (
	"fmt"
	"sync"

	"github.com/Masterminds/semver/v3"
	"github.com/smartcontractkit/chainlink-ccip/deployment/lanes"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

var (
	singletonRegistry *FeeAdapterRegistry
	once              sync.Once
)

// feeResolverID is a unique identifier for a fee resolver based on chain family.
type feeResolverID string

// feeAdapterID is a unique identifier for a fee adapter based on chain family and version.
type feeAdapterID string

// FeeResolver defines the interface for fee resolvers that can infer the appropriate fee adapter version based on the chain family.
type FeeResolver interface {
	GetOnRampRef(b cldf_ops.Bundle, chains cldf_chain.BlockChains, ds datastore.DataStore, src uint64, dst uint64) (datastore.AddressRef, error)
}

// FeeAdapter defines the interface for fee adapters.
//
// NOTE: GetDefaultTokenTransferFeeConfig returns the default token transfer fee for this adapter's CCIP
// version, encoding that version's fee model. EVM's 2.0 adapter returns a zero FeeQuoter fee because the
// OnRamp's token network fee carries the charge; Solana's 2.0 adapter returns the 1.x lane default because
// its FeeQuoter fee stacks with the network fee and the 1.6 send path stays open on the same per-token
// config. Callers must invoke this on the adapter resolved from the OnRamp version, not the FeeQuoter
// version: on a mixed lane (e.g. 1.6 OnRamp + 2.0 FeeQuoter) those differ and only the OnRamp adapter
// gives the correct answer.
type FeeAdapter interface {
	GetFeeContractRef(b cldf_ops.Bundle, chains cldf_chain.BlockChains, ds datastore.DataStore, onRamp datastore.AddressRef, src uint64, dst uint64) (datastore.AddressRef, error)

	SetTokenTransferFee(ds datastore.DataStore, fq datastore.AddressRef) *cldf_ops.Sequence[SetTokenTransferFeeSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	GetOnchainTokenTransferFeeConfig(b cldf_ops.Bundle, chains cldf_chain.BlockChains, fq datastore.AddressRef, src uint64, dst uint64, token string) (TokenTransferFeeArgs, error)
	GetDefaultTokenTransferFeeConfig(src uint64, dst uint64) TokenTransferFeeArgs

	ApplyDestChainConfigUpdates(ds datastore.DataStore, fq datastore.AddressRef) *cldf_ops.Sequence[ApplyDestChainConfigSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	GetOnchainDestChainConfig(b cldf_ops.Bundle, chains cldf_chain.BlockChains, fq datastore.AddressRef, src uint64, dst uint64) (lanes.FeeQuoterDestChainConfig, error)
	GetDefaultDestChainConfig(src, dst uint64) lanes.FeeQuoterDestChainConfig
}

// OnRampDestChainConfig is a chain-agnostic view of an OnRamp's destination chain config. Fields are
// version-dependent: consumers must check Ref.Version before reading any other field, and only the
// fields valid for that version are populated.
type OnRampDestChainConfig struct {
	// Ref is the resolved OnRamp contract reference this config was read from.
	Ref datastore.AddressRef
	// TokenNetworkFeeUSDCents is the flat fee the OnRamp charges for a token transfer, in USD cents.
	// Populated on CCIP 2.0+.
	TokenNetworkFeeUSDCents uint16
}

// OnRampDestChainConfigReader is an optional interface implemented by FeeAdapters that can read their
// lane's OnRamp destination chain config. Note this reads the OnRamp contract, not the FeeQuoter.
// Versions whose OnRamp has no readable destination chain config (e.g. pre-2.0 EVM) do not implement it.
type OnRampDestChainConfigReader interface {
	GetOnchainOnRampDestChainConfig(b cldf_ops.Bundle, chains cldf_chain.BlockChains, onRamp datastore.AddressRef, src uint64, dst uint64) (OnRampDestChainConfig, error)
}

// FeeAdapterRegistry maintains a registry of FeeAdapters for different chain families and versions.
type FeeAdapterRegistry struct {
	muResolvers sync.Mutex
	muAdapters  sync.Mutex
	resolvers   map[feeResolverID]FeeResolver
	adapters    map[feeAdapterID]FeeAdapter
	// versions are the registered adapter versions per chain family.
	versions map[string][]*semver.Version
}

// newFeeResolverID constructs a unique identifier for a fee resolver based on chain family.
func newFeeResolverID(chainFamily string) feeResolverID {
	return feeResolverID(chainFamily)
}

// newFeeAdapterID constructs a unique identifier for a fee adapter based on chain family and version.
func newFeeAdapterID(chainFamily string, version *semver.Version) feeAdapterID {
	return feeAdapterID(fmt.Sprintf("%s-%s", chainFamily, version.String()))
}

// newFeeAdapterRegistry creates a fresh registry.
func newFeeAdapterRegistry() *FeeAdapterRegistry {
	return &FeeAdapterRegistry{
		resolvers: make(map[feeResolverID]FeeResolver),
		adapters:  make(map[feeAdapterID]FeeAdapter),
		versions:  make(map[string][]*semver.Version),
	}
}

// RegisterFeeResolver registers a resolver and panics if the chain family already has one.
func (r *FeeAdapterRegistry) RegisterFeeResolver(chainFamily string, resolver FeeResolver) {
	id := newFeeResolverID(chainFamily)

	r.muResolvers.Lock()
	defer r.muResolvers.Unlock()

	if existing, exists := r.resolvers[id]; exists {
		panic(fmt.Errorf("fee resolver for chain family %q already registered: existing %T, attempted %T", chainFamily, existing, resolver))
	}
	r.resolvers[id] = resolver
}

// RegisterFeeAdapter registers a new adapter.
func (r *FeeAdapterRegistry) RegisterFeeAdapter(chainFamily string, version *semver.Version, adapter FeeAdapter) {
	id := newFeeAdapterID(chainFamily, version)

	r.muAdapters.Lock()
	defer r.muAdapters.Unlock()

	if _, exists := r.adapters[id]; !exists {
		r.adapters[id] = adapter
		r.versions[chainFamily] = append(r.versions[chainFamily], version)
	}
}

// GetFeeResolver looks up a fee resolver; the second return value tells you if it was found.
func (r *FeeAdapterRegistry) GetFeeResolver(chainFamily string) (FeeResolver, bool) {
	id := newFeeResolverID(chainFamily)

	r.muResolvers.Lock()
	defer r.muResolvers.Unlock()

	adapter, ok := r.resolvers[id]
	return adapter, ok
}

// GetFeeAdapter looks up an adapter; the second return value tells you if it was found.
func (r *FeeAdapterRegistry) GetFeeAdapter(chainFamily string, version *semver.Version) (FeeAdapter, bool) {
	r.muAdapters.Lock()
	defer r.muAdapters.Unlock()

	// Exact registration first, then the same major from 2.0.0 up (a 2.0.1 ref uses the 2.0.0 adapter).
	registered, ok := utils.ResolveRegisteredVersion(r.versions[chainFamily], version)
	if !ok {
		return nil, false
	}
	adapter, ok := r.adapters[newFeeAdapterID(chainFamily, registered)]
	return adapter, ok
}

// GetRegistry returns the global singleton instance.
func GetRegistry() *FeeAdapterRegistry {
	once.Do(func() {
		singletonRegistry = newFeeAdapterRegistry()
	})
	return singletonRegistry
}
