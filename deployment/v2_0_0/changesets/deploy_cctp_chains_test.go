package changesets_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Masterminds/semver/v3"
	chain_selectors "github.com/smartcontractkit/chain-selectors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	datastore_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils/datastore"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	"github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/adapters"
	v2_0_0_changesets "github.com/smartcontractkit/chainlink-ccip/deployment/v2_0_0/changesets"
)

type cctpTest_MockReader struct{}

func (m *cctpTest_MockReader) GetMCMSRef(e deployment.Environment, selector uint64, input mcms.Input) (datastore.AddressRef, error) {
	return datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: selector,
		Type:          datastore.ContractType("MCM"),
		Version:       semver.MustParse("1.0.0"),
	}, selector, datastore_utils.FullRef)
}

func (m *cctpTest_MockReader) GetChainMetadata(e deployment.Environment, selector uint64, input mcms.Input) (mcms_types.ChainMetadata, error) {
	mcmsRef, err := datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: selector,
		Type:          datastore.ContractType("MCM"),
		Version:       semver.MustParse("1.0.0"),
	}, selector, datastore_utils.FullRef)
	if err != nil {
		return mcms_types.ChainMetadata{}, err
	}
	return mcms_types.ChainMetadata{
		StartingOpCount: 10,
		MCMAddress:      mcmsRef.Address,
	}, nil
}

func (m *cctpTest_MockReader) GetTimelockRef(e deployment.Environment, selector uint64, input mcms.Input) (datastore.AddressRef, error) {
	return datastore_utils.FindAndFormatRef(e.DataStore, datastore.AddressRef{
		ChainSelector: selector,
		Type:          "Timelock",
		Version:       semver.MustParse("1.0.0"),
	}, selector, datastore_utils.FullRef)
}

type cctpTest_MockCCTPChain struct {
	sequenceErrorMsg      string
	updateAuthoritiesCall int
}

// DeployCCTPChain returns a sequence that accepts resolved adapter input (with string addresses)
func (m *cctpTest_MockCCTPChain) DeployCCTPChain() *cldf_ops.Sequence[adapters.DeployCCTPInput, sequences.OnChainOutput, adapters.DeployCCTPChainDeps] {
	return cldf_ops.NewSequence(
		"mock-deploy-cctp-chain-sequence",
		semver.MustParse("1.0.0"),
		"Mock sequence for testing CCTP deployment",
		func(bundle cldf_ops.Bundle, deps adapters.DeployCCTPChainDeps, input adapters.DeployCCTPInput) (sequences.OnChainOutput, error) {
			if m.sequenceErrorMsg != "" {
				return sequences.OnChainOutput{}, errors.New(m.sequenceErrorMsg)
			}
			// In a real implementation, the adapter would convert adapter input to sequence input
			// and execute the actual DeployCCTPChain sequence. For testing, we just return mock output.
			return sequences.OnChainOutput{
				Addresses: []datastore.AddressRef{
					{
						ChainSelector: input.ChainSelector,
						Address:       "0x6666666666666666666666666666666666666666",
						Type:          datastore.ContractType("USDCTokenPoolProxy"),
						Version:       semver.MustParse("2.0.0"),
					},
				},
				BatchOps: []mcms_types.BatchOperation{},
			}, nil
		},
	)
}

// ConfigureCCTPChainForLanes returns a sequence that configures CCTP for lanes
func (m *cctpTest_MockCCTPChain) ConfigureCCTPChainForLanes() *cldf_ops.Sequence[adapters.ConfigureCCTPChainForLanesInput, sequences.OnChainOutput, adapters.ConfigureCCTPChainForLanesDeps] {
	return cldf_ops.NewSequence(
		"mock-configure-cctp-chain-for-lanes-sequence",
		semver.MustParse("1.0.0"),
		"Mock sequence for testing CCTP configuration",
		func(bundle cldf_ops.Bundle, deps adapters.ConfigureCCTPChainForLanesDeps, input adapters.ConfigureCCTPChainForLanesInput) (sequences.OnChainOutput, error) {
			return sequences.OnChainOutput{
				Addresses: []datastore.AddressRef{},
				BatchOps:  []mcms_types.BatchOperation{},
			}, nil
		},
	)
}

// MigrateHybridLockReleaseLiquidity returns a mock sequence for migrating liquidity.
func (m *cctpTest_MockCCTPChain) MigrateHybridLockReleaseLiquidity() *cldf_ops.Sequence[adapters.MigrateHybridLockReleaseLiquidityInput, sequences.OnChainOutput, adapters.MigrateHybridLockReleaseLiquidityDeps] {
	return cldf_ops.NewSequence(
		"mock-migrate-hybrid-lock-release-liquidity-sequence",
		semver.MustParse("1.0.0"),
		"Mock sequence for testing hybrid lock-release liquidity migration",
		func(bundle cldf_ops.Bundle, deps adapters.MigrateHybridLockReleaseLiquidityDeps, input adapters.MigrateHybridLockReleaseLiquidityInput) (sequences.OnChainOutput, error) {
			if m.sequenceErrorMsg != "" {
				return sequences.OnChainOutput{}, errors.New(m.sequenceErrorMsg)
			}
			return sequences.OnChainOutput{}, nil
		},
	)
}

// UpdateAuthorities returns a mock sequence for transferring ownership of CCTP contracts.
func (m *cctpTest_MockCCTPChain) UpdateAuthorities() *cldf_ops.Sequence[adapters.UpdateAuthoritiesInput, sequences.OnChainOutput, *deployment.Environment] {
	return cldf_ops.NewSequence(
		"mock-update-authorities-sequence",
		semver.MustParse("1.0.0"),
		"Mock sequence for transferring CCTP contract ownership",
		func(bundle cldf_ops.Bundle, deps *deployment.Environment, input adapters.UpdateAuthoritiesInput) (sequences.OnChainOutput, error) {
			m.updateAuthoritiesCall++
			if m.sequenceErrorMsg != "" {
				return sequences.OnChainOutput{}, errors.New(m.sequenceErrorMsg)
			}
			return sequences.OnChainOutput{}, nil
		},
	)
}

// PoolAddress returns the address of the token pool on the remote chain in bytes
func (m *cctpTest_MockCCTPChain) PoolAddress(d datastore.DataStore, b cldf_chain.BlockChains, chainSelector uint64, registeredPoolRef datastore.AddressRef) ([]byte, error) {
	return []byte("pool-address"), nil
}

// TokenAddress returns the address of the token on the remote chain in bytes
func (m *cctpTest_MockCCTPChain) TokenAddress(d datastore.DataStore, b cldf_chain.BlockChains, chainSelector uint64) ([]byte, error) {
	return []byte("token-address"), nil
}

// CCTPV1AllowedCallerOnDest returns the address allowed to trigger message reception on the remote domain for CCTP V1.
func (m *cctpTest_MockCCTPChain) CCTPV1AllowedCallerOnDest(d datastore.DataStore, b cldf_chain.BlockChains, chainSelector uint64) ([]byte, error) {
	return []byte("allowed-caller-dest-v1"), nil
}

// CCTPV2AllowedCallerOnDest returns the address allowed to trigger message reception on the remote domain for CCTP V2.
func (m *cctpTest_MockCCTPChain) CCTPV2AllowedCallerOnDest(d datastore.DataStore, b cldf_chain.BlockChains, chainSelector uint64) ([]byte, error) {
	return []byte("allowed-caller-dest-v2"), nil
}

// AllowedCallerOnSource returns the address allowed to deposit tokens for burn on the remote chain
func (m *cctpTest_MockCCTPChain) AllowedCallerOnSource(d datastore.DataStore, b cldf_chain.BlockChains, chainSelector uint64) ([]byte, error) {
	return []byte("allowed-caller-source"), nil
}

// MintRecipientOnDest returns the address that will receive tokens on the remote domain
func (m *cctpTest_MockCCTPChain) MintRecipientOnDest(d datastore.DataStore, b cldf_chain.BlockChains, chainSelector uint64) ([]byte, error) {
	return []byte("mint-recipient"), nil
}

// USDCType returns the type of the USDC on the remote chain
func (m *cctpTest_MockCCTPChain) USDCType() adapters.USDCType {
	return adapters.Canonical
}

// TokenDecimals returns the number of decimals of the token on the chain.
func (m *cctpTest_MockCCTPChain) TokenDecimals(bundle cldf_ops.Bundle, ds datastore.DataStore, chains cldf_chain.BlockChains, selector uint64, token string) (uint8, error) {
	return 6, nil
}

var cctpTest_BasicMCMSInput = mcms.Input{
	OverridePreviousRoot: true,
	ValidUntil:           3759765795,
	TimelockAction:       mcms_types.TimelockActionSchedule,
}

func TestDeployCCTPChains_Apply(t *testing.T) {
	tests := []struct {
		desc                     string
		makeDataStore            func(t *testing.T) *datastore.MemoryDataStore
		cfg                      v2_0_0_changesets.DeployCCTPChainsConfig
		expectedSequenceErrorMsg string
		expectedError            string
	}{
		{
			desc: "success - basic CCTP deployment",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				ds := datastore.NewMemoryDataStore()
				chainSelector := uint64(5009297550715157269)
				// Add required addresses to datastore
				err := ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x1111111111111111111111111111111111111111",
					Type:          datastore.ContractType("Router"),
					Version:       semver.MustParse("1.0.0"),
				})
				require.NoError(t, err)
				err = ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x2222222222222222222222222222222222222222",
					Type:          datastore.ContractType("RMN"),
					Version:       semver.MustParse("1.0.0"),
				})
				require.NoError(t, err)
				err = ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x3333333333333333333333333333333333333333",
					Type:          datastore.ContractType("TokenAdminRegistry"),
					Version:       semver.MustParse("1.0.0"),
				})
				require.NoError(t, err)
				err = ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x4444444444444444444444444444444444444444",
					Type:          datastore.ContractType("MCM"),
					Version:       semver.MustParse("1.0.0"),
				})
				require.NoError(t, err)
				err = ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x5555555555555555555555555555555555555555",
					Type:          datastore.ContractType("Timelock"),
					Version:       semver.MustParse("1.0.0"),
				})
				require.NoError(t, err)
				// Add CCTP-specific addresses
				err = ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x6666666666666666666666666666666666666666",
					Type:          datastore.ContractType("USDCTokenPoolProxy"),
					Version:       semver.MustParse("2.0.0"),
				})
				require.NoError(t, err)
				err = ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x7777777777777777777777777777777777777777",
					Type:          datastore.ContractType("CCTPVerifier"),
					Version:       semver.MustParse("2.0.0"),
				})
				require.NoError(t, err)
				err = ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: chainSelector,
					Address:       "0x8888888888888888888888888888888888888888",
					Type:          datastore.ContractType("MessageTransmitterProxy"),
					Version:       semver.MustParse("2.0.0"),
				})
				require.NoError(t, err)
				return ds
			},
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x9999999999999999999999999999999999999999",
						TokenMessengerV2: "0x9999999999999999999999999999999999999999",
						USDCToken:        "0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
						StorageLocations: []string{"storage1", "storage2"},
						FeeAggregator:    "0xCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC",
						FastFinalityBps:  100,
						RemoteChains:     make(map[uint64]adapters.RemoteCCTPChainConfig),
					},
				},
				MCMS: &cctpTest_BasicMCMSInput,
			},
		},
		{
			desc: "error - no adapter registered",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				return datastore.NewMemoryDataStore()
			},
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType: adapters.Canonical,
					},
				},
				MCMS: &cctpTest_BasicMCMSInput,
			},
			expectedError: "no CCTP adapter registered",
		},
		{
			desc: "error - sequence execution fails",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				return datastore.NewMemoryDataStore()
			},
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType: adapters.Canonical,
					},
				},
				MCMS: &cctpTest_BasicMCMSInput,
			},
			expectedSequenceErrorMsg: "sequence execution failed",
			expectedError:            "failed to deploy CCTP on chain",
		},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			// Create environment with datastore
			ds := tt.makeDataStore(t)
			lggr, err := logger.New()
			require.NoError(t, err, "Failed to create logger")
			bundle := cldf_ops.NewBundle(
				func() context.Context { return context.Background() },
				lggr,
				cldf_ops.NewMemoryReporter(),
			)
			e := deployment.Environment{
				OperationsBundle: bundle,
				DataStore:        ds.Seal(),
			}

			cctpChainRegistry := adapters.NewCCTPChainRegistry()
			mcmsRegistry := changesets.GetRegistry()
			mcmsRegistry.RegisterMCMSReader("evm", &cctpTest_MockReader{})

			// Register mock adapter for successful tests
			if tt.expectedError == "" || tt.expectedSequenceErrorMsg != "" {
				mockAdapter := &cctpTest_MockCCTPChain{
					sequenceErrorMsg: tt.expectedSequenceErrorMsg,
				}
				cctpChainRegistry.RegisterCCTPChain("evm", mockAdapter)
			}

			changeset := v2_0_0_changesets.DeployCCTPChains(cctpChainRegistry, mcmsRegistry)
			output, err := changeset.Apply(e, tt.cfg)

			if tt.expectedError != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.expectedError)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, output)
		})
	}
}

// configureCCTPFailMock fails only during ConfigureCCTPChainForLanes, not Deploy.
type configureCCTPFailMock struct {
	cctpTest_MockCCTPChain
}

func (m *configureCCTPFailMock) ConfigureCCTPChainForLanes() *cldf_ops.Sequence[adapters.ConfigureCCTPChainForLanesInput, sequences.OnChainOutput, adapters.ConfigureCCTPChainForLanesDeps] {
	return cldf_ops.NewSequence(
		"fail-configure-cctp",
		semver.MustParse("1.0.0"),
		"Always fails configure",
		func(_ cldf_ops.Bundle, _ adapters.ConfigureCCTPChainForLanesDeps, _ adapters.ConfigureCCTPChainForLanesInput) (sequences.OnChainOutput, error) {
			return sequences.OnChainOutput{}, errors.New("configure boom")
		},
	)
}

func TestDeployCCTPChains_Apply_TwoChainSuccess_WithRemoteChains(t *testing.T) {
	// Exercises the combinedDS merge path and ConfigureCCTPChainForLanes with non-empty RemoteChains.
	selA := uint64(5009297550715157269)
	selB := uint64(15971525489660198786)

	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(
		func() context.Context { return context.Background() },
		lggr,
		cldf_ops.NewMemoryReporter(),
	)
	e := deployment.Environment{
		OperationsBundle: bundle,
		DataStore:        datastore.NewMemoryDataStore().Seal(),
	}

	cctpChainRegistry := adapters.NewCCTPChainRegistry()
	mcmsRegistry := changesets.GetRegistry()
	cctpChainRegistry.RegisterCCTPChain("evm", &cctpTest_MockCCTPChain{})

	cs := v2_0_0_changesets.DeployCCTPChains(cctpChainRegistry, mcmsRegistry)
	out, err := cs.Apply(e, v2_0_0_changesets.DeployCCTPChainsConfig{
		Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
			selA: {
				USDCType:         adapters.Canonical,
				TokenMessengerV2: "0x9999999999999999999999999999999999999999",
				RemoteChains:     map[uint64]adapters.RemoteCCTPChainConfig{selB: {}},
			},
			selB: {
				USDCType:         adapters.Canonical,
				TokenMessengerV2: "0x8888888888888888888888888888888888888888",
				RemoteChains:     map[uint64]adapters.RemoteCCTPChainConfig{selA: {}},
			},
		},
		MCMS: nil,
	})
	require.NoError(t, err)
	require.NotNil(t, out)

	// Both chains should have deployed their USDCTokenPoolProxy address.
	addrs, err := out.DataStore.Addresses().Fetch()
	require.NoError(t, err)
	assert.Len(t, addrs, 2)
}

func TestDeployCCTPChains_Apply_ConfigureSequenceError(t *testing.T) {
	chainSelector := uint64(5009297550715157269)

	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(
		func() context.Context { return context.Background() },
		lggr,
		cldf_ops.NewMemoryReporter(),
	)
	e := deployment.Environment{
		OperationsBundle: bundle,
		DataStore:        datastore.NewMemoryDataStore().Seal(),
	}

	cctpChainRegistry := adapters.NewCCTPChainRegistry()
	mcmsRegistry := changesets.GetRegistry()
	cctpChainRegistry.RegisterCCTPChain("evm", &configureCCTPFailMock{})

	cs := v2_0_0_changesets.DeployCCTPChains(cctpChainRegistry, mcmsRegistry)
	_, err = cs.Apply(e, v2_0_0_changesets.DeployCCTPChainsConfig{
		Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
			chainSelector: {
				USDCType:         adapters.Canonical,
				TokenMessengerV2: "0x9999999999999999999999999999999999999999",
				RemoteChains:     make(map[uint64]adapters.RemoteCCTPChainConfig),
			},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to configure CCTP")
}

func TestDeployCCTPChains_Apply_NilMCMS_Succeeds(t *testing.T) {
	chainSelector := uint64(5009297550715157269)

	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(
		func() context.Context { return context.Background() },
		lggr,
		cldf_ops.NewMemoryReporter(),
	)
	e := deployment.Environment{
		OperationsBundle: bundle,
		DataStore:        datastore.NewMemoryDataStore().Seal(),
	}

	cctpChainRegistry := adapters.NewCCTPChainRegistry()
	mcmsRegistry := changesets.GetRegistry()
	cctpChainRegistry.RegisterCCTPChain("evm", &cctpTest_MockCCTPChain{})

	cs := v2_0_0_changesets.DeployCCTPChains(cctpChainRegistry, mcmsRegistry)
	out, err := cs.Apply(e, v2_0_0_changesets.DeployCCTPChainsConfig{
		Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
			chainSelector: {
				USDCType:         adapters.Canonical,
				TokenMessengerV2: "0x9999999999999999999999999999999999999999",
				RemoteChains:     make(map[uint64]adapters.RemoteCCTPChainConfig),
			},
		},
		MCMS: nil, // nil MCMS → mcmsInput is zero-value
	})
	require.NoError(t, err)
	require.NotNil(t, out)
}

func TestDeployCCTPChains_Apply_OwnershipTransfer(t *testing.T) {
	chainSelector := uint64(5009297550715157269)

	tests := []struct {
		desc      string
		skip      bool
		withMCMS  bool
		wantCalls int
	}{
		{desc: "transfers ownership when MCMS is configured", wantCalls: 1, withMCMS: true},
		{desc: "skips ownership transfer when requested", skip: true, withMCMS: true, wantCalls: 0},
		{desc: "skips ownership transfer without MCMS", withMCMS: false, wantCalls: 0},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			lggr, err := logger.New()
			require.NoError(t, err)
			bundle := cldf_ops.NewBundle(
				func() context.Context { return context.Background() },
				lggr,
				cldf_ops.NewMemoryReporter(),
			)

			ds := datastore.NewMemoryDataStore()
			require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
				ChainSelector: chainSelector,
				Address:       "0x4444444444444444444444444444444444444444",
				Type:          datastore.ContractType("MCM"),
				Version:       semver.MustParse("1.0.0"),
			}))
			require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
				ChainSelector: chainSelector,
				Address:       "0x5555555555555555555555555555555555555555",
				Type:          datastore.ContractType("Timelock"),
				Version:       semver.MustParse("1.0.0"),
			}))

			e := deployment.Environment{
				OperationsBundle: bundle,
				DataStore:        ds.Seal(),
			}

			mock := &cctpTest_MockCCTPChain{}
			cctpChainRegistry := adapters.NewCCTPChainRegistry()
			cctpChainRegistry.RegisterCCTPChain("evm", mock)
			mcmsRegistry := changesets.GetRegistry()
			mcmsRegistry.RegisterMCMSReader("evm", &cctpTest_MockReader{})

			cfg := v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					chainSelector: {
						USDCType:              adapters.Canonical,
						TokenMessengerV2:      "0x9999999999999999999999999999999999999999",
						SkipOwnershipTransfer: tt.skip,
						RemoteChains:          make(map[uint64]adapters.RemoteCCTPChainConfig),
					},
				},
			}
			if tt.withMCMS {
				cfg.MCMS = &cctpTest_BasicMCMSInput
			}

			_, err = v2_0_0_changesets.DeployCCTPChains(cctpChainRegistry, mcmsRegistry).Apply(e, cfg)
			require.NoError(t, err)
			require.Equal(t, tt.wantCalls, mock.updateAuthoritiesCall)
		})
	}
}

func TestDeployCCTPChains_VerifyPreconditions(t *testing.T) {
	tests := []struct {
		desc          string
		cfg           v2_0_0_changesets.DeployCCTPChainsConfig
		expectedError string
	}{
		{
			desc: "success - valid configuration",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x9999999999999999999999999999999999999999",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							15971525489660198786: {},
						},
					},
					15971525489660198786: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x7777777777777777777777777777777777777777",
						TokenMessengerV2: "0x6666666666666666666666666666666666666666",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							5009297550715157269: {},
						},
					},
				},
				MCMS: &cctpTest_BasicMCMSInput,
			},
		},
		{
			desc: "success - no MCMS config",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x9999999999999999999999999999999999999999",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
					},
				},
			},
		},
		{
			desc: "success - empty CCTP v1 token messenger for V2-only chain",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
					},
				},
			},
		},
		{
			desc: "success - solana chain does not require EVM token messengers",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					chain_selectors.SOLANA_DEVNET.Selector: {
						USDCType:  adapters.Canonical,
						USDCToken: "11111111111111111111111111111111",
					},
				},
			},
		},
		{
			desc: "success - solana lane with CCTP_V2_WITH_CCV",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							chain_selectors.SOLANA_DEVNET.Selector: {
								LockOrBurnMechanism: "CCTP_V2_WITH_CCV",
							},
						},
					},
					chain_selectors.SOLANA_DEVNET.Selector: {
						USDCType:  adapters.Canonical,
						USDCToken: "11111111111111111111111111111111",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							5009297550715157269: {
								LockOrBurnMechanism: "CCTP_V2_WITH_CCV",
							},
						},
					},
				},
			},
		},
		{
			desc: "success - empty CCTP v1 token messenger with CCTP_V1 lane in config",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							15971525489660198786: {
								LockOrBurnMechanism: "CCTP_V1",
							},
						},
					},
					15971525489660198786: {
						USDCType:         adapters.Canonical,
						TokenMessengerV2: "0x6666666666666666666666666666666666666666",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							5009297550715157269: {},
						},
					},
				},
			},
		},
		{
			desc: "failure - invalid CCTP type",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType: "invalid-type",
					},
				},
			},
			expectedError: "invalid CCTP type",
		},
		{
			desc: "failure - invalid CCTP v1 token messenger",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "not-an-address",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
					},
				},
			},
			expectedError: "invalid TokenMessengerV1",
		},
		{
			desc: "failure - CCTP v1 token messenger set while CCTP v1 is disabled",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x9999999999999999999999999999999999999999",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
						DisableCCTPV1:    true,
					},
				},
			},
			expectedError: "TokenMessengerV1 must be empty when DisableCCTPV1 is set",
		},
		{
			desc: "failure - invalid CCTP v2 token messenger",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x9999999999999999999999999999999999999999",
						TokenMessengerV2: "not-an-address",
					},
				},
			},
			expectedError: "invalid TokenMessengerV2",
		},
		{
			desc: "success - non-canonical chain does not require TokenMessengerV2",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					// Non-canonical chains do not use Circle's contracts, so an empty
					// TokenMessengerV2 must not fail verify.
					5009297550715157269: {
						USDCType: adapters.NonCanonical,
					},
				},
			},
		},
		{
			desc: "failure - unknown chain selector",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					0: {
						USDCType: adapters.Canonical,
					}, // Invalid chain selector
				},
			},
			expectedError: "unknown chain selector",
		},
		{
			desc: "failure - remote chain not in chains",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x9999999999999999999999999999999999999999",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							0: {}, // Invalid remote chain selector
						},
					},
				},
			},
			expectedError: "not found in chains",
		},
		{
			desc: "failure - invalid MCMS timelock action",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType: adapters.Canonical,
					},
				},
				MCMS: &mcms.Input{
					OverridePreviousRoot: true,
					ValidUntil:           3759765795,
					TimelockAction:       "InvalidAction", // Invalid action
				},
			},
			expectedError: "failed to validate MCMS input",
		},
		{
			desc: "failure - zero valid until timestamp",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {},
				},
				MCMS: &mcms.Input{
					OverridePreviousRoot: true,
					ValidUntil:           0, // Zero timestamp
					TimelockAction:       mcms_types.TimelockActionSchedule,
				},
			},
			expectedError: "failed to validate MCMS input",
		},
		{
			desc: "failure - multiple remote chains with one not pointing back",
			cfg: v2_0_0_changesets.DeployCCTPChainsConfig{
				Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
					5009297550715157269: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x9999999999999999999999999999999999999999",
						TokenMessengerV2: "0x8888888888888888888888888888888888888888",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							15971525489660198786: {},
							3478487238524512106:  {}, // No back-reference from this chain
						},
					},
					15971525489660198786: {
						USDCType:         adapters.Canonical,
						TokenMessengerV1: "0x7777777777777777777777777777777777777777",
						TokenMessengerV2: "0x6666666666666666666666666666666666666666",
						RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
							5009297550715157269: {},
						},
					},
					3478487238524512106: {
						USDCType:         adapters.Canonical,
						TokenMessengerV2: "0x5555555555555555555555555555555555555555",
					},
				},
			},
			expectedError: "does not define a remote chain config for",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.desc, func(t *testing.T) {
			// Create CCTP chain registry and MCMS registry (not used in verify, but required for changeset creation)
			cctpChainRegistry := adapters.NewCCTPChainRegistry()
			mcmsRegistry := changesets.GetRegistry()

			// Create changeset
			changeset := v2_0_0_changesets.DeployCCTPChains(cctpChainRegistry, mcmsRegistry)

			// Create minimal environment (verify doesn't use datastore or other fields)
			lggr, err := logger.New()
			require.NoError(t, err, "Failed to create logger")
			bundle := cldf_ops.NewBundle(
				func() context.Context { return context.Background() },
				lggr,
				cldf_ops.NewMemoryReporter(),
			)
			e := deployment.Environment{
				OperationsBundle: bundle,
				DataStore:        datastore.NewMemoryDataStore().Seal(),
			}

			// Run verify
			err = changeset.VerifyPreconditions(e, tt.cfg)
			if tt.expectedError != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tt.expectedError)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestDeployCCTPChains_Apply_EVMAndSolanaSuccess(t *testing.T) {
	evmSel := uint64(5009297550715157269)
	solSel := chain_selectors.SOLANA_DEVNET.Selector

	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(
		func() context.Context { return context.Background() },
		lggr,
		cldf_ops.NewMemoryReporter(),
	)
	e := deployment.Environment{
		OperationsBundle: bundle,
		DataStore:        datastore.NewMemoryDataStore().Seal(),
	}

	cctpChainRegistry := adapters.NewCCTPChainRegistry()
	mcmsRegistry := changesets.GetRegistry()
	cctpChainRegistry.RegisterCCTPChain("evm", &cctpTest_MockCCTPChain{})
	cctpChainRegistry.RegisterCCTPChain(chain_selectors.FamilySolana, &cctpTest_MockCCTPChain{})

	cs := v2_0_0_changesets.DeployCCTPChains(cctpChainRegistry, mcmsRegistry)
	out, err := cs.Apply(e, v2_0_0_changesets.DeployCCTPChainsConfig{
		Chains: map[uint64]v2_0_0_changesets.CCTPChainConfig{
			evmSel: {
				USDCType:         adapters.Canonical,
				TokenMessengerV2: "0x9999999999999999999999999999999999999999",
				USDCToken:        "0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
				RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
					solSel: {
						LockOrBurnMechanism: "CCTP_V1",
					},
				},
			},
			solSel: {
				USDCType:  adapters.Canonical,
				USDCToken: "11111111111111111111111111111111",
				RemoteChains: map[uint64]adapters.RemoteCCTPChainConfig{
					evmSel: {
						LockOrBurnMechanism: "CCTP_V1",
					},
				},
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, out)
}
