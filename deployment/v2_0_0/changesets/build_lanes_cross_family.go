package changesets

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"

	chainsel "github.com/smartcontractkit/chain-selectors"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"

	"github.com/smartcontractkit/chainlink-ccip/deployment/finality"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/offchain"
)

// ChainOverrides holds per-chain lane settings that differ from chain-family adapter defaults.
// Only set fields you need to override; omitted fields use adapter defaults at apply time.
type ChainOverrides struct {
	AllowlistEnabled                    *bool                    `json:"allowlistEnabled,omitempty" yaml:"allowlistEnabled,omitempty"`
	AllowList                           []string                 `json:"allowList,omitempty" yaml:"allowList,omitempty"`
	CommitteeVerifierFinalityConfig     *finality.Config         `json:"committeeVerifierFinalityConfig,omitempty" yaml:"committeeVerifierFinalityConfig,omitempty"`
	CommitteeVerifierFeeUSDCents        *uint16                  `json:"committeeVerifierFeeUSDCents,omitempty" yaml:"committeeVerifierFeeUSDCents,omitempty"`
	CommitteeVerifierGasForVerification *uint32                  `json:"committeeVerifierGasForVerification,omitempty" yaml:"committeeVerifierGasForVerification,omitempty"`
	CommitteeVerifierPayloadSizeBytes   *uint16                  `json:"committeeVerifierPayloadSizeBytes,omitempty" yaml:"committeeVerifierPayloadSizeBytes,omitempty"`
	RemoteChainCfg                      PartialRemoteChainConfig `json:"remoteChainCfg,omitempty" yaml:"remoteChainCfg,omitempty"`
}

// CrossFamilyLanePair defines a bidirectional lane with optional per-chain overrides.
// ChainAOverrides apply on chain A when configuring the leg to chain B (and committee verifier
// remote chain B). ChainBOverrides apply symmetrically on chain B toward chain A.
type CrossFamilyLanePair struct {
	ChainA          uint64          `json:"chainA" yaml:"chainA"`
	ChainB          uint64          `json:"chainB" yaml:"chainB"`
	ChainAOverrides *ChainOverrides `json:"chainAOverrides,omitempty" yaml:"chainAOverrides,omitempty"`
	ChainBOverrides *ChainOverrides `json:"chainBOverrides,omitempty" yaml:"chainBOverrides,omitempty"`
}

// BuildLanesCrossFamilyConfig is the durable-pipeline payload for build_lanes_cross_family
// on the CCV domain. Same top-level YAML shape as CCIP 1.6 ConnectChains lane list.
//
// Override priority (highest to lowest):
//  1. YAML ChainOverrides on CrossFamilyLanePair (per-lane user input)
//  2. Chain-family adapter defaults (applied inside ConfigureChainsForLanesFromTopology)
//
// CommitteeVerifierFinalityConfig has no adapter default. When it is not set,
// the current onchain finality config of the CommitteeVerifier does not change.
type BuildLanesCrossFamilyConfig struct {
	Lanes []CrossFamilyLanePair `json:"lanes" yaml:"lanes"`
	MCMS  mcms.Input            `json:"mcms" yaml:"mcms"`
	// TestRouter wires the lanes' EVM ends to the TestRouter instead of the production Router. It
	// applies to the whole run rather than per lane, because each chain's lanes are all configured
	// against the one router resolved for that chain. Solana ends are staged per lane through
	// PartialRemoteChainConfig.TestSenders instead.
	TestRouter *bool `json:"testRouter,omitempty" yaml:"testRouter,omitempty"`
	// AllowOnrampOverride permits replacing an existing OnRamp mapping in the production Router
	// with a different OnRamp address. This should only be used for v2 migrations.
	AllowOnrampOverride bool `json:"allowOnrampOverride,omitempty" yaml:"allowOnrampOverride,omitempty"`
	// AllowLoweringBaseExecutionGasCost permits writing a baseExecutionGasCost below the
	// value already on chain. Set it only to deliberately reduce a destination's gas
	// allocation; leaving it unset stops a lane re-run from resetting a hand-raised value
	// back to the family default.
	AllowLoweringBaseExecutionGasCost bool `json:"allowLoweringBaseExecutionGasCost,omitempty" yaml:"allowLoweringBaseExecutionGasCost,omitempty"`
	// AllowDowngrade permits reconfiguring a lane to a lower version than the one currently
	// on chain. Off by default: a payload still pinned to an older version cannot silently
	// downgrade a lane that has already been migrated to a newer one.
	AllowDowngrade bool `json:"allowDowngrade,omitempty" yaml:"allowDowngrade,omitempty"`
}

// UseTestRouter reports whether the test router should be used instead of the production router.
func (c BuildLanesCrossFamilyConfig) UseTestRouter() bool {
	return c.TestRouter != nil && *c.TestRouter
}

// ValidateTestSendersChain checks that a chain can be staged through test senders, which only
// Solana chains are.
func ValidateTestSendersChain(chainSelector uint64) error {
	family, err := chainsel.GetSelectorFamily(chainSelector)
	if err != nil {
		return fmt.Errorf("failed to get family of chain %d: %w", chainSelector, err)
	}
	if family != chainsel.FamilySolana {
		return fmt.Errorf("testSenders are set on %s chain %d, but only Solana chains are staged through them (EVM chains use testRouter)", family, chainSelector)
	}
	return nil
}

// validateTestSenders checks that test senders are only set on the Solana end of a lane, the only
// family staged through them. EVM chains are staged through TestRouter instead.
func (c BuildLanesCrossFamilyConfig) validateTestSenders() error {
	for _, lane := range c.Lanes {
		ends := []struct {
			chain     uint64
			overrides *ChainOverrides
		}{{lane.ChainA, lane.ChainAOverrides}, {lane.ChainB, lane.ChainBOverrides}}
		for _, end := range ends {
			if end.overrides == nil || len(end.overrides.RemoteChainCfg.TestSenders) == 0 {
				continue
			}
			if err := ValidateTestSendersChain(end.chain); err != nil {
				return fmt.Errorf("lane %d<->%d: %w", lane.ChainA, lane.ChainB, err)
			}
		}
	}
	return nil
}

// ConfigureChainsForLanesFromTopologyConfig configures CCIP 2.0 lanes from topology plus
// bidirectional lane pairs. Contract addresses, CCVs, executors, and fee-quoter defaults are
// resolved automatically; only ChainOverrides fields need to be set when defaults are wrong.
type ConfigureChainsForLanesFromTopologyConfig struct {
	Topology *offchain.EnvironmentTopology `json:"topology" yaml:"topology"`
	BuildLanesCrossFamilyConfig
}

var (
	// ErrChainMissingFromCommittees means a lane chain has no chain_configs entry in
	// any committee.
	ErrChainMissingFromCommittees = errors.New("chain missing from all committee chain_configs")
	// ErrChainsShareNoCommittee means both lane chains are configured, but never in
	// the same committee.
	ErrChainsShareNoCommittee = errors.New("lane chains share no committee")
)

// committeeQualifiersForLaneLeg returns the committee qualifiers that apply to the leg
// from local → remote. A committee applies only if both the local and remote chain
// selectors appear in its ChainConfigs — meaning the committee is configured for both
// sides of the lane. When committees is nil, the single default qualifier is returned.
//
// A leg with no applicable committee is an error: the lane would still be wired end to
// end while carrying traffic no committee can verify.
func committeeQualifiersForLaneLeg(local, remote uint64, committees map[string]offchain.CommitteeConfig) ([]string, error) {
	if committees == nil {
		return []string{defaultQualifier}, nil
	}
	localKey := strconv.FormatUint(local, 10)
	remoteKey := strconv.FormatUint(remote, 10)
	qualifiers := make([]string, 0, len(committees))
	var anyHasLocal, anyHasRemote bool
	for q, committee := range committees {
		_, hasLocal := committee.ChainConfigs[localKey]
		_, hasRemote := committee.ChainConfigs[remoteKey]
		anyHasLocal = anyHasLocal || hasLocal
		anyHasRemote = anyHasRemote || hasRemote
		if hasLocal && hasRemote {
			qualifiers = append(qualifiers, q)
		}
	}

	switch {
	case !anyHasLocal && !anyHasRemote:
		return nil, fmt.Errorf("chains %d, %d: %w", local, remote, ErrChainMissingFromCommittees)
	case !anyHasLocal:
		return nil, fmt.Errorf("chain %d: %w", local, ErrChainMissingFromCommittees)
	case !anyHasRemote:
		return nil, fmt.Errorf("chain %d: %w", remote, ErrChainMissingFromCommittees)
	case len(qualifiers) == 0:
		return nil, fmt.Errorf("chains %d, %d: %w", local, remote, ErrChainsShareNoCommittee)
	}

	sort.Strings(qualifiers)
	return qualifiers, nil
}

// expandLanesToPartialChainConfigs converts bidirectional lane pairs into the internal
// chain-centric representation used by the changeset apply path.
func expandLanesToPartialChainConfigs(lanes []CrossFamilyLanePair, committees map[string]offchain.CommitteeConfig) ([]partialChainConfig, error) {
	if len(lanes) == 0 {
		return nil, fmt.Errorf("at least one lane must be specified")
	}

	byChain := make(map[uint64]*partialChainConfig)
	for i, lane := range lanes {
		if lane.ChainA == 0 || lane.ChainB == 0 {
			return nil, fmt.Errorf("lane %d: chainA and chainB are required", i)
		}
		if lane.ChainA == lane.ChainB {
			return nil, fmt.Errorf("lane %d: chainA and chainB must differ", i)
		}
		var qualifiers []string
		qualifiers, err := committeeQualifiersForLaneLeg(lane.ChainA, lane.ChainB, committees)
		if err != nil {
			return nil, fmt.Errorf("lane %d: %w", i, err)
		}
		mergeLaneLeg(byChain, lane.ChainA, lane.ChainB, qualifiers, lane.ChainAOverrides)
		qualifiers, err = committeeQualifiersForLaneLeg(lane.ChainB, lane.ChainA, committees)
		if err != nil {
			return nil, fmt.Errorf("lane %d: %w", i, err)
		}
		mergeLaneLeg(byChain, lane.ChainB, lane.ChainA, qualifiers, lane.ChainBOverrides)
	}

	out := make([]partialChainConfig, 0, len(byChain))
	for _, sel := range sortedKeys(byChain) {
		out = append(out, *byChain[sel])
	}
	return out, nil
}

// filterPartialChainsToEnvironment keeps only chains deployed in the environment.
// Remote counterparts may be absent from BlockChains; they are still referenced on each
// local chain's RemoteChains map and resolved via the remote chain family adapter.
func filterPartialChainsToEnvironment(blockChains cldf_chain.BlockChains, chains []partialChainConfig) []partialChainConfig {
	available := blockChains.ListChainSelectors()
	filtered := make([]partialChainConfig, 0, len(chains))
	for _, chainCfg := range chains {
		if !slices.Contains(available, chainCfg.ChainSelector) {
			continue
		}
		filtered = append(filtered, chainCfg)
	}
	return filtered
}

func sortedKeys(m map[uint64]*partialChainConfig) []uint64 {
	keys := make([]uint64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func mergeLaneLeg(byChain map[uint64]*partialChainConfig, local, remote uint64, qualifiers []string, o *ChainOverrides) {
	cfg, ok := byChain[local]
	if !ok {
		cfg = &partialChainConfig{
			ChainSelector:      local,
			CommitteeVerifiers: make([]committeeVerifierInputConfig, 0, len(qualifiers)),
			RemoteChains:       make(map[uint64]PartialRemoteChainConfig),
		}
		byChain[local] = cfg
	}

	cv := chainOverridesToCommitteeVerifierRemote(o)
	rc := chainOverridesToPartialRemote(o)

	// Ensure we have a verifier entry per qualifier, and only attach this remote chain to those qualifiers.
	byQualifier := make(map[string]int, len(cfg.CommitteeVerifiers))
	for i := range cfg.CommitteeVerifiers {
		byQualifier[cfg.CommitteeVerifiers[i].CommitteeQualifier] = i
	}
	for _, q := range qualifiers {
		idx, ok := byQualifier[q]
		if !ok {
			cfg.CommitteeVerifiers = append(cfg.CommitteeVerifiers, committeeVerifierInputConfig{
				CommitteeQualifier: q,
				RemoteChains:       make(map[uint64]committeeVerifierRemoteChainInput),
			})
			idx = len(cfg.CommitteeVerifiers) - 1
			byQualifier[q] = idx
		}
		cfgCv := cfg.CommitteeVerifiers[idx]
		if o != nil && o.CommitteeVerifierFinalityConfig != nil {
			cfgCv.AllowedFinalityConfig = o.CommitteeVerifierFinalityConfig
		}
		if existingRemote, ok := cfgCv.RemoteChains[remote]; ok {
			cfgCv.RemoteChains[remote] = mergeCommitteeVerifierRemoteInput(existingRemote, cv)
		} else {
			cfgCv.RemoteChains[remote] = cv
		}
		cfg.CommitteeVerifiers[idx] = cfgCv
	}
	sort.Slice(cfg.CommitteeVerifiers, func(i, j int) bool {
		return cfg.CommitteeVerifiers[i].CommitteeQualifier < cfg.CommitteeVerifiers[j].CommitteeQualifier
	})

	if existing, ok := cfg.RemoteChains[remote]; ok {
		cfg.RemoteChains[remote] = mergePartialRemoteInput(existing, rc)
	} else {
		cfg.RemoteChains[remote] = rc
	}
}

func chainOverridesToPartialRemote(o *ChainOverrides) PartialRemoteChainConfig {
	if o == nil {
		return PartialRemoteChainConfig{}
	}
	return o.RemoteChainCfg
}

func chainOverridesToCommitteeVerifierRemote(o *ChainOverrides) committeeVerifierRemoteChainInput {
	if o == nil {
		return committeeVerifierRemoteChainInput{}
	}
	return committeeVerifierRemoteChainInput{
		AllowlistEnabled:        o.AllowlistEnabled,
		AddedAllowlistedSenders: append([]string(nil), o.AllowList...),
		FeeUSDCents:             o.CommitteeVerifierFeeUSDCents,
		GasForVerification:      o.CommitteeVerifierGasForVerification,
		PayloadSizeBytes:        o.CommitteeVerifierPayloadSizeBytes,
	}
}

func mergePartialRemoteInput(base, overlay PartialRemoteChainConfig) PartialRemoteChainConfig {
	if overlay.AllowTrafficFrom != nil {
		base.AllowTrafficFrom = overlay.AllowTrafficFrom
	}
	if overlay.MessageNetworkFeeUSDCents != nil {
		base.MessageNetworkFeeUSDCents = overlay.MessageNetworkFeeUSDCents
	}
	if overlay.TokenNetworkFeeUSDCents != nil {
		base.TokenNetworkFeeUSDCents = overlay.TokenNetworkFeeUSDCents
	}
	if overlay.TokenReceiverAllowed != nil {
		base.TokenReceiverAllowed = overlay.TokenReceiverAllowed
	}
	if overlay.DefaultExecutorQualifier != nil {
		base.DefaultExecutorQualifier = overlay.DefaultExecutorQualifier
	}
	if overlay.BaseExecutionGasCost != nil {
		base.BaseExecutionGasCost = overlay.BaseExecutionGasCost
	}
	if overlay.TestSenders != nil {
		base.TestSenders = overlay.TestSenders
	}
	base.FeeQuoterDestChainConfig = mergeFeeQuoterDestChainConfig(base.FeeQuoterDestChainConfig, overlay.FeeQuoterDestChainConfig)
	base.ExecutorDestChainConfig = utils.CoalescePtr(overlay.ExecutorDestChainConfig, base.ExecutorDestChainConfig)
	if overlay.DefaultInboundCCVs != nil {
		base.DefaultInboundCCVs = overlay.DefaultInboundCCVs
	}
	if overlay.DefaultOutboundCCVs != nil {
		base.DefaultOutboundCCVs = overlay.DefaultOutboundCCVs
	}
	if overlay.LaneMandatedOutboundCCVs != nil {
		base.LaneMandatedOutboundCCVs = overlay.LaneMandatedOutboundCCVs
	}
	if overlay.LaneMandatedInboundCCVs != nil {
		base.LaneMandatedInboundCCVs = overlay.LaneMandatedInboundCCVs
	}
	return base
}

func mergeCommitteeVerifierRemoteInput(base, overlay committeeVerifierRemoteChainInput) committeeVerifierRemoteChainInput {
	if overlay.AllowlistEnabled != nil {
		base.AllowlistEnabled = overlay.AllowlistEnabled
	}
	if len(overlay.AddedAllowlistedSenders) > 0 {
		base.AddedAllowlistedSenders = overlay.AddedAllowlistedSenders
	}
	if len(overlay.RemovedAllowlistedSenders) > 0 {
		base.RemovedAllowlistedSenders = overlay.RemovedAllowlistedSenders
	}
	if overlay.FeeUSDCents != nil {
		base.FeeUSDCents = overlay.FeeUSDCents
	}
	if overlay.GasForVerification != nil {
		base.GasForVerification = overlay.GasForVerification
	}
	if overlay.PayloadSizeBytes != nil {
		base.PayloadSizeBytes = overlay.PayloadSizeBytes
	}
	return base
}
