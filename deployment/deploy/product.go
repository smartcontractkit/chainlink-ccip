package deploy

import (
	"fmt"
	"sync"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"

	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
)

var (
	MCMSVersion              = semver.MustParse("1.0.0")
	singletonRegistry        *DeployerRegistry
	once                     sync.Once
	singletonAdapterRegistry *TransferOwnershipAdapterRegistry
	chainAdapterOnce         sync.Once
)

type Deployer interface {
	DeployChainContracts() *cldf_ops.Sequence[ContractDeploymentConfigPerChainWithAddress, sequences.OnChainOutput, cldf_chain.BlockChains]
	DeployMCMS() *cldf_ops.Sequence[MCMSDeploymentConfigPerChainWithAddress, sequences.OnChainOutput, cldf_chain.BlockChains]
	// FinalizeDeployMCMS finalizes the deployment of MCM contracts, e.g., by initializing timelock ownership
	// Not all chain adapters may implement this method, and may be able to no-op
	// Concretely, this is useful for Solana where the timelock initialization is separate from the MCM deployment
	FinalizeDeployMCMS() *cldf_ops.Sequence[MCMSDeploymentConfigPerChainWithAddress, sequences.OnChainOutput, cldf_chain.BlockChains]
	SetOCR3Config() *cldf_ops.Sequence[SetOCR3ConfigInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	GrantAdminRoleToTimelock() *cldf_ops.Sequence[GrantAdminRoleToTimelockConfigPerChainWithSelector, sequences.OnChainOutput, cldf_chain.BlockChains]
	UpdateMCMSConfig() *cldf_ops.Sequence[UpdateMCMSConfigInputPerChainWithSelector, sequences.OnChainOutput, cldf_chain.BlockChains]
}

type DeployerRegistry struct {
	mu        sync.Mutex
	deployers map[string]Deployer
}

func (r *DeployerRegistry) RegisterDeployer(chainFamily string, version *semver.Version, deployer Deployer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := utils.NewRegistererID(chainFamily, version)
	if _, exists := r.deployers[id]; !exists {
		r.deployers[id] = deployer
	}
}

func newDeployerRegistry() *DeployerRegistry {
	return &DeployerRegistry{
		mu:        sync.Mutex{},
		deployers: make(map[string]Deployer),
	}
}

// GetRegistry returns the global singleton instance.
// The first call creates the registry; subsequent calls return the same pointer.
func GetRegistry() *DeployerRegistry {
	once.Do(func() {
		singletonRegistry = newDeployerRegistry()
	})
	return singletonRegistry
}

func (r *DeployerRegistry) GetDeployer(chainFamily string, version *semver.Version) (Deployer, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := utils.NewRegistererID(chainFamily, version)
	deployer, ok := r.deployers[id]
	return deployer, ok
}

func (r *DeployerRegistry) Blockchain(e cldf.Environment, chainSelector uint64) (cldf_chain.BlockChain, error) {
	allChains := e.BlockChains.All()
	for sel, chain := range allChains {
		if sel == chainSelector {
			return chain, nil
		}
	}
	return nil, fmt.Errorf("no blockchain found in environment for selector %d", chainSelector)
}

func (r *DeployerRegistry) ExistingAddressesForChain(e cldf.Environment, chainSelector uint64) []datastore.AddressRef {
	// filter addresses for the given chain selector
	return e.DataStore.Addresses().Filter(datastore.AddressRefByChainSelector(chainSelector))
}

type TransferOwnershipAdapter interface {
	InitializeTimelockAddress(e cldf.Environment, input mcms.Input) error
	SequenceTransferOwnershipViaMCMS() *cldf_ops.Sequence[TransferOwnershipPerChainInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	SequenceAcceptOwnership() *cldf_ops.Sequence[TransferOwnershipPerChainInput, sequences.OnChainOutput, cldf_chain.BlockChains]
	ShouldAcceptOwnershipWithTransferOwnership(e cldf.Environment, in TransferOwnershipPerChainInput) (bool, error)
}

type ConfigImporter interface {
	InitializeAdapter(e cldf.Environment, selectors uint64) error
	ConnectedChains(e cldf.Environment, chainsel uint64) ([]uint64, error)
	SupportedTokensPerRemoteChain(e cldf.Environment, chainSelector uint64, selectiveRemoteChains []uint64) (map[uint64][]common.Address, error)
	SequenceImportConfig() *cldf_ops.Sequence[ImportConfigPerChainInput, sequences.OnChainOutput, cldf_chain.BlockChains]
}

// LaneVersionResolver is an interface for resolving the versions of lane deployed on a chain.
// This is used to determine which version of the lane is connected to a remote chain from a particular chain.
// For example - in case of EVM chains, we can look at the onramps and offramps connected to the router to determine
// which version of the lane is deployed for each remote chain.
type LaneVersionResolver interface {
	// IsSupportedChain checks if the given chain selector corresponds to a chain that is supported by this lane version resolver.
	IsSupportedChain(e cldf.Environment, chainSel uint64) bool
	DeriveLaneVersionsForChain(e cldf.Environment, chainSel uint64) (map[uint64]*semver.Version, []*semver.Version, error)
	// LaneVersionForRemoteChain returns the version of the lane from chainSel to remoteChain,
	// read from on-chain state, or nil when no lane is configured to that remote. Unlike
	// DeriveLaneVersionsForChain it does not error when the chain has no lanes yet, so callers
	// can use it to compare a requested version against the one currently on chain.
	LaneVersionForRemoteChain(e cldf.Environment, chainSel, remoteChain uint64) (*semver.Version, error)
}

// AddressNormalizer canonicalizes VM-specific address strings so datastore lookups
// and config parsing behave consistently across deployments (same role as versioning
// of pool contracts is orthogonal).
type AddressNormalizer interface {
	NormalizeAddress(address string) (string, error)
	BytesToString(address []byte) (string, error)
	StringToBytes(address string) ([]byte, error)
}

type addressNormalizerID string

func newAddressNormalizerID(chainFamily string) addressNormalizerID {
	return addressNormalizerID(chainFamily)
}

// AddressNormalizerRegistry maps chain family strings to address normalizers.
// It is analogous to FeeAdapterRegistry's family-keyed FeeResolver slot.
type AddressNormalizerRegistry struct {
	mu sync.Mutex
	m  map[addressNormalizerID]AddressNormalizer
}

func newAddressNormalizerRegistry() *AddressNormalizerRegistry {
	return &AddressNormalizerRegistry{
		m: make(map[addressNormalizerID]AddressNormalizer),
	}
}

var (
	addressNormalizerSingleton *AddressNormalizerRegistry
	addressNormalizerOnce      sync.Once
)

// GetAddressNormalizerRegistry returns the singleton address normalizer registry.
func GetAddressNormalizerRegistry() *AddressNormalizerRegistry {
	addressNormalizerOnce.Do(func() {
		addressNormalizerSingleton = newAddressNormalizerRegistry()
	})
	return addressNormalizerSingleton
}

// RegisterAddressNormalizer registers normalizer for chainFamily. It panics if the chain family
// already has one, so two adapters cannot silently fight over a family.
func (r *AddressNormalizerRegistry) RegisterAddressNormalizer(chainFamily string, n AddressNormalizer) {
	id := newAddressNormalizerID(chainFamily)
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, exists := r.m[id]; exists {
		panic(fmt.Errorf("address normalizer for chain family %q already registered: existing %T, attempted %T", chainFamily, existing, n))
	}
	r.m[id] = n
}

// ResetAddressNormalizersForTest clears the registered address normalizers. It is meant for tests
// that must inject a mock for a family a production adapter (or another test) already registered.
func (r *AddressNormalizerRegistry) ResetAddressNormalizersForTest() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m = make(map[addressNormalizerID]AddressNormalizer)
}

// GetAddressNormalizer returns the AddressNormalizer registered for chainFamily.
func (r *AddressNormalizerRegistry) GetAddressNormalizer(chainFamily string) (AddressNormalizer, bool) {
	id := newAddressNormalizerID(chainFamily)
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.m[id]
	return a, ok
}
