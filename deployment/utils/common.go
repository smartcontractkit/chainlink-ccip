package utils

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/Masterminds/semver/v3"

	chain_selectors "github.com/smartcontractkit/chain-selectors"

	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
)

type ConfigType string

const (
	ConfigTypeActive           ConfigType        = "active"
	ConfigTypeCandidate        ConfigType        = "candidate"
	BypasserManyChainMultisig  cldf.ContractType = "BypasserManyChainMultiSig"
	CancellerManyChainMultisig cldf.ContractType = "CancellerManyChainMultiSig"
	ProposerManyChainMultisig  cldf.ContractType = "ProposerManyChainMultiSig"
	RBACTimelock               cldf.ContractType = "RBACTimelock"
	CallProxy                  cldf.ContractType = "CallProxy"
	CapabilitiesRegistry       cldf.ContractType = "CapabilitiesRegistry"
	CCIPHome                   cldf.ContractType = "CCIPHome"
	RMNHome                    cldf.ContractType = "RMNHome"
	RMN                        cldf.ContractType = "RMN"
	TokenPoolLookupTable       cldf.ContractType = "TokenPoolLookupTable"
	BurnWithFromMintTokenPool  cldf.ContractType = "BurnWithFromMintTokenPool"
	BurnFromMintTokenPool      cldf.ContractType = "BurnFromMintTokenPool"
	BurnToAddressMintTokenPool cldf.ContractType = "BurnToAddressMintTokenPool"
	CCTPTokenPool              cldf.ContractType = "CCTPTokenPool"
	FeeQuoter                  cldf.ContractType = "FeeQuoter"
	Router                     cldf.ContractType = "Router"
	RegistryModule             cldf.ContractType = "RegistryModuleOwnerCustom"
	// RegistryModuleExternalAccessControl is the TAR registry module that registers admins via
	// getCCIPAdmin, owner, DEFAULT_ADMIN_ROLE, or CCIP_TOKEN_REGISTRY_ADMIN_ROLE.
	RegistryModuleExternalAccessControl cldf.ContractType = "RegistryModuleExternalAccessControl"
	EVMSignerRegistry                   cldf.ContractType = "SignerRegistry"

	// Pools
	TokenPoolFactory            cldf.ContractType = "TokenPoolFactory"
	LinkToken                   cldf.ContractType = "LinkToken"
	BurnMintToken               cldf.ContractType = "BurnMintToken"
	FactoryBurnMintERC20Token   cldf.ContractType = "FactoryBurnMintERC20Token"
	ERC677TokenHelper           cldf.ContractType = "ERC677TokenHelper"
	USDCTokenPool               cldf.ContractType = "USDCTokenPool"
	CCTPMessageTransmitterProxy cldf.ContractType = "CCTPMessageTransmitterProxy"
	SiloedLockReleaseTokenPool  cldf.ContractType = "SiloedLockReleaseTokenPool"
	// SiloedWithUnsiloedXERC20GroupTokenPool is the legacy (v1.6.0) custom pool that stores its
	// unsiloed liquidity in an XERC20LockBox. It implements the v1.6.1 siloed pool interface and is
	// migrated through the siloed source, but is NOT a deployable type in this repo: it is
	// deliberately excluded from IsLockReleasePoolType (see below).
	SiloedWithUnsiloedXERC20GroupTokenPool cldf.ContractType = "SiloedWithUnsiloedXERC20GroupTokenPool"
	HybridLockReleaseUSDCTokenPool         cldf.ContractType = "HybridLockReleaseUSDCTokenPool"
	BurnMintWithExternalMinterTokenPool    cldf.ContractType = "BurnMintWithExternalMinterTokenPool"
	HybridWithExternalMinterTokenPool      cldf.ContractType = "HybridWithExternalMinterTokenPool"
	BurnMintTokenPool                      cldf.ContractType = "BurnMintTokenPool"
	BurnMintTokenPoolAndProxy              cldf.ContractType = "BurnMintTokenPoolAndProxy"
	LockReleaseTokenPool                   cldf.ContractType = "LockReleaseTokenPool"
	// LockReleaseTokenPoolAndProxy is the v1.5.0 lock-release pool, which is its own proxy (one
	// contract, one address). Like BurnMintTokenPoolAndProxy it has no equivalent at v1.5.1 or
	// later.
	LockReleaseTokenPoolAndProxy cldf.ContractType = "LockReleaseTokenPoolAndProxy"
	BurnMintWithLockReleaseFlag  cldf.ContractType = "BurnMintWithLockReleaseFlag"
	TokenGovernor                cldf.ContractType = "TokenGovernor"
	ERC20LockBox                 cldf.ContractType = "ERC20LockBox"

	// CLL Identifiers
	CLLQualifier         = "CLLCCIP"
	RMNTimelockQualifier = "RMNMCMS"
	// UltraFastCurseMCMSQualifier qualifies the dedicated MCMS deployment used for Ultra Fast Curse
	// (RMN 2.1.0 authorized caller / curse admin).
	UltraFastCurseMCMSQualifier = "UltraFastCurse"
)

// IsLockReleasePoolType reports whether poolType is a standard or siloed lock-release pool.
// HybridLockReleaseUSDCTokenPool and BurnMintWithLockReleaseFlag are intentionally excluded:
// the former uses the CCTP hybrid migration path; the latter is not a lock-release pool.
//
// LockReleaseTokenPoolAndProxy (the v1.5.0 lock-release pool) is also excluded, deliberately and
// asymmetrically with IsBurnMintPoolType below. The sole consumer of this predicate is the v2.0.0
// DeployTokenPool dispatch, which has no v1.5.0 contract to offer: including the type there would
// route it into DeployLockReleaseTokenPool, which deploys a lockbox and an AdvancedPoolHooks
// before failing on the missing bytecode, leaving both orphaned on-chain. The v1.5.0 deploy
// sequence keys on the full "Type Version" string and needs no predicate.
func IsLockReleasePoolType(poolType string) bool {
	return poolType == LockReleaseTokenPool.String() ||
		poolType == SiloedLockReleaseTokenPool.String()
}

// IsSiloedLockReleasePoolType reports whether poolType is a siloed lock-release variant that the
// liquidity migration treats as siloed. Unlike IsLockReleasePoolType, this predicate is about the
// migration source shape, not the v2.0.0 deploy dispatch, so it also accepts the legacy
// SiloedWithUnsiloedXERC20GroupTokenPool: that pool exposes the v1.6.1 siloed interface
// (getSupportedChains/isSiloed/getAvailableTokens/withdrawSiloedLiquidity, plus the unsiloed
// getUnsiloedLiquidity/withdrawLiquidity) and must take the siloed source path rather than the plain
// one. The unsiloed calls are NOT equivalent across types, though: for the custom pool they operate
// on shared XERC20LockBox collateral, not pool-owned liquidity (see IsSharedCollateralUnsiloedPool).
// It is intentionally NOT added to IsLockReleasePoolType: the deploy dispatch has no contract
// for the custom type and would deploy an orphaned lockbox and hooks before failing.
func IsSiloedLockReleasePoolType(poolType string) bool {
	return poolType == SiloedLockReleaseTokenPool.String() ||
		poolType == SiloedWithUnsiloedXERC20GroupTokenPool.String()
}

// IsSharedCollateralUnsiloedPool reports whether poolType's unsiloed balance is shared XERC20LockBox
// collateral rather than pool-owned liquidity. The custom SiloedWithUnsiloedXERC20GroupTokenPool
// holds the token in a public lockbox that backs every XERC20 minted against it; withdrawing it
// would leave that XERC20 under-collateralized, so the migration must never touch that balance.
func IsSharedCollateralUnsiloedPool(poolType string) bool {
	return poolType == SiloedWithUnsiloedXERC20GroupTokenPool.String()
}

// IsBurnMintPoolType reports whether poolType is a standard burn-mint pool variant.
//
// BurnMintTokenPoolAndProxy is included because the mint/burn role grant in
// EVMPoolAdapter.TidyTokenPoolRoles is gated on this predicate and the v1.5.0 pool needs it. That is
// the only reason; it exists ONLY at v1.5.0.
//
// ⚠️ Callers that branch on this predicate to pick a contract to DEPLOY must reject it explicitly
// rather than relying on the predicate alone. The v2.0.0 DeployTokenPool dispatch does not: it
// routes the type into DeployBurnMintTokenPool, which deploys an AdvancedPoolHooks before hitting
// its own "unsupported burn mint token pool type" default, leaving the hooks orphaned on-chain.
func IsBurnMintPoolType(poolType string) bool {
	return poolType == BurnMintTokenPool.String() ||
		poolType == BurnFromMintTokenPool.String() ||
		poolType == BurnWithFromMintTokenPool.String() ||
		poolType == BurnToAddressMintTokenPool.String() ||
		poolType == BurnMintTokenPoolAndProxy.String()
}

// familySelectors is a concurrent-safe registry of chain family → 4-byte
// on-chain selector. It is populated automatically when adapters that implement
// ChainMetadataProvider are registered via LaneAdapterRegistry.RegisterLaneAdapter.
var familySelectors sync.Map

// RegisterChainFamilySelector records the 4-byte on-chain selector for a chain
// family (e.g. "evm" → [0x28,0x12,0xd5,0x2c]). Adapters call this indirectly
// through LaneAdapterRegistry.RegisterLaneAdapter.
func RegisterChainFamilySelector(family string, selector [4]byte) {
	familySelectors.Store(family, selector)
}

// GetSelectorHex returns the 4-byte on-chain family selector for a given chain
// selector. It first checks the adapter-populated registry (populated when
// adapters that implement ChainMetadataProvider register via
// LaneAdapterRegistry.RegisterLaneAdapter). For chain families whose adapters
// live in external repos and haven't adopted ChainMetadataProvider yet, it
// falls back to inline constants.
func GetSelectorHex(selector uint64) [4]byte {
	destFamily, _ := chain_selectors.GetSelectorFamily(selector)

	if val, ok := familySelectors.Load(destFamily); ok {
		return val.([4]byte)
	}

	// Fallback for chain families whose adapters haven't implemented
	// ChainMetadataProvider yet (external repos).
	var hexStr string
	switch destFamily {
	case chain_selectors.FamilyAptos:
		hexStr = "ac77ffec"
	case chain_selectors.FamilyTon:
		hexStr = "647e2ba9"
	case chain_selectors.FamilySui:
		hexStr = "c4e05953"
	default:
		panic(fmt.Sprintf("unsupported chain family: %s", destFamily))
	}

	return GetHexFromString(hexStr)
}

func GetHexFromString(hexstr string) [4]byte {
	b, _ := hex.DecodeString(hexstr)
	var out [4]byte
	copy(out[:], b)
	return out
}

var (
	ErrZeroAddress         = errors.New("address cannot be zero address")
	ErrNoAdapterRegistered = func(family string, version *semver.Version) error {
		return fmt.Errorf("no adapter registered for chain family %s and version %s", family, version.String())
	}
	ErrNoAdapterForSelectorRegistered = func(adapetrName string, selector uint64, version *semver.Version) error {
		if version != nil {
			return fmt.Errorf("no %s adapter registered for chain selector %d and version %s", adapetrName, selector, version.String())
		}
		return fmt.Errorf("no %s adapter registered for chain selector %d", adapetrName, selector)
	}
)

var (
	Version_1_0_0 = semver.MustParse("1.0.0")
	Version_1_2_0 = semver.MustParse("1.2.0")
	Version_1_4_0 = semver.MustParse("1.4.0")
	Version_1_5_0 = semver.MustParse("1.5.0")
	Version_1_5_1 = semver.MustParse("1.5.1")
	Version_1_6_0 = semver.MustParse("1.6.0")
	Version_1_6_1 = semver.MustParse("1.6.1")
	Version_1_6_2 = semver.MustParse("1.6.2")
	Version_1_6_3 = semver.MustParse("1.6.3")
	Version_2_0_0 = semver.MustParse("2.0.0")
)

// DefaultQualifier returns a synthetic qualifier constructed from an address and
// contract type. Used when a qualifier cannot be obtained from the datastore,
// e.g. when resolving contract refs from on-chain data via typeAndVersion().
func DefaultQualifier(address string, contractType cldf.ContractType) string {
	return fmt.Sprintf("%s-%s", address, contractType)
}

// StripPatchVersion returns a copy of the version with the patch component set
// to 0, preserving major and minor. Useful for adapter registry lookups where
// patch versions should not affect compatibility.
func StripPatchVersion(version *semver.Version) *semver.Version {
	return semver.New(version.Major(), version.Minor(), 0, version.Prerelease(), version.Metadata())
}

func NewRegistererID(chainFamily string, version *semver.Version) string {
	return fmt.Sprintf("%s-%s", chainFamily, version.String())
}

func NewIDFromSelector(chainSelector uint64, version *semver.Version) string {
	chainFamily, err := chain_selectors.GetSelectorFamily(chainSelector)
	if err != nil {
		panic(fmt.Sprintf("invalid chain selector: %d", chainSelector))
	}
	return NewRegistererID(chainFamily, version)
}

const (
	EXECUTION_STATE_UNTOUCHED  = 0
	EXECUTION_STATE_INPROGRESS = 1
	EXECUTION_STATE_SUCCESS    = 2
	EXECUTION_STATE_FAILURE    = 3
)

func ExecutionStateToString(state uint8) string {
	switch state {
	case EXECUTION_STATE_UNTOUCHED:
		return "UNTOUCHED"
	case EXECUTION_STATE_INPROGRESS:
		return "IN_PROGRESS"
	case EXECUTION_STATE_SUCCESS:
		return "SUCCESS"
	case EXECUTION_STATE_FAILURE:
		return "FAILURE"
	default:
		return "UNKNOWN"
	}
}

// Coalesce returns the dereferenced override if non-nil, otherwise returns def.
func Coalesce[T any](override *T, def T) T {
	if override != nil {
		return *override
	}
	return def
}

// CoalescePtr returns override if non-nil, otherwise returns def.
func CoalescePtr[T any](override, def *T) *T {
	if override != nil {
		return override
	}
	return def
}

// FractionalDigits returns the number of digits after the decimal point in the
// shortest decimal representation of v (0.29 -> 2, 1e-9 -> 9, 100 -> 0).
// NaN and ±Inf have no decimal point and return 0; callers must check finiteness.
func FractionalDigits(v float64) int {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		return len(s) - dot - 1
	}
	return 0
}

// StringPtr returns a pointer to s.
func StringPtr(s string) *string {
	return &s
}
