package tokens_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	chain_selectors "github.com/smartcontractkit/chain-selectors"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/deployment/deploy"
	"github.com/smartcontractkit/chainlink-ccip/deployment/tokens"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/mcms"
	"github.com/smartcontractkit/chainlink-ccip/deployment/utils/sequences"
	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	"github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	cldf_ops "github.com/smartcontractkit/chainlink-deployments-framework/operations"
)

type MockReader struct{}

const OP_COUNT = 42

func (m *MockReader) GetChainMetadata(_ deployment.Environment, _ uint64, input mcms.Input) (mcms_types.ChainMetadata, error) {
	return mcms_types.ChainMetadata{
		StartingOpCount: OP_COUNT,
	}, nil
}

func (m *MockReader) GetTimelockRef(_ deployment.Environment, selector uint64, _ mcms.Input) (datastore.AddressRef, error) {
	return datastore.AddressRef{
		ChainSelector: selector,
		Address:       "0x01",
		Type:          datastore.ContractType("Timelock"),
		Version:       semver.MustParse("1.0.0"),
	}, nil
}

func (m *MockReader) GetMCMSRef(_ deployment.Environment, selector uint64, _ mcms.Input) (datastore.AddressRef, error) {
	return datastore.AddressRef{
		ChainSelector: selector,
		Address:       "0x02",
		Type:          datastore.ContractType("MCM"),
		Version:       semver.MustParse("1.0.0"),
	}, nil
}

var transfersTest_NewTokenAdapterRegistry = tokens.GetTokenAdapterRegistry()

type transfersTest_MockTokenAdapter struct {
	deriveTokenErrorMsg  string
	sequenceErrorMsg     string
	deriveFailQualifiers map[string]struct{}
	// gotTokenPoolVersion records the pool version the changeset passed to the adapter, so a test can
	// assert the resolved version actually reaches it.
	gotTokenPoolVersion *semver.Version
}

func (ma *transfersTest_MockTokenAdapter) AddressRefToBytes(ref datastore.AddressRef) ([]byte, error) {
	return []byte(ref.Address), nil
}

func (ma *transfersTest_MockTokenAdapter) ConfigureTokenForTransfersSequence() *cldf_ops.Sequence[tokens.ConfigureTokenForTransfersInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return cldf_ops.NewSequence(
		"mock-configure-token-sequence",
		semver.MustParse("1.0.0"),
		"Mock sequence for testing token configuration",
		func(bundle cldf_ops.Bundle, deps cldf_chain.BlockChains, input tokens.ConfigureTokenForTransfersInput) (sequences.OnChainOutput, error) {
			ma.gotTokenPoolVersion = input.TokenPoolVersion
			if ma.sequenceErrorMsg != "" {
				return sequences.OnChainOutput{}, errors.New(ma.sequenceErrorMsg)
			}
			batchOps := make([]mcms_types.BatchOperation, 0, len(input.RemoteChains))
			for remoteChainSel, remoteChain := range input.RemoteChains {
				batchOps = append(batchOps, mcms_types.BatchOperation{
					ChainSelector: mcms_types.ChainSelector(remoteChainSel),
					Transactions: []mcms_types.Transaction{
						{
							To:               string(remoteChain.RemotePool),
							Data:             remoteChain.RemoteToken,
							AdditionalFields: []byte{0x7B, 0x7D}, // "{}" in bytes
						},
					},
				})
			}
			return sequences.OnChainOutput{
				Addresses: []datastore.AddressRef{
					{
						ChainSelector: input.ChainSelector,
						Address:       input.RegistryAddress,
						Type:          datastore.ContractType("Registry"),
						Version:       semver.MustParse("1.0.0"),
					},
					{
						ChainSelector: input.ChainSelector,
						Address:       input.TokenPoolAddress,
						Type:          datastore.ContractType("TokenPool"),
						Version:       semver.MustParse("1.0.0"),
					},
					{
						ChainSelector: input.ChainSelector,
						Address:       input.ExternalAdmin,
						Type:          datastore.ContractType("EOA"),
						Version:       semver.MustParse("1.0.0"),
					},
				},
				BatchOps: batchOps,
			}, nil
		},
	)
}

func (r *transfersTest_MockTokenAdapter) ResolveTokenPoolRef(_ cldf_ops.Bundle, _ cldf_chain.BlockChains, _ datastore.DataStore, _ uint64, _ string) (datastore.AddressRef, error) {
	return datastore.AddressRef{}, errors.New("unexpected pool resolve in transfers test")
}

func (r *transfersTest_MockTokenAdapter) ResolveTokenRef(_ cldf_ops.Bundle, _ cldf_chain.BlockChains, _ datastore.DataStore, chainSelector uint64, address string) (datastore.AddressRef, error) {
	const derived = "mocked-remote-token-address"

	if address == derived {
		return datastore.AddressRef{
			ChainSelector: chainSelector,
			Address:       address,
			Type:          datastore.ContractType("Token"),
			Version:       semver.MustParse("1.0.0"),
		}, nil
	}

	return datastore.AddressRef{}, fmt.Errorf("unexpected address: %s", address)
}

func (ma *transfersTest_MockTokenAdapter) DeriveTokenAddress(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef) (string, error) {
	const derived = "mocked-remote-token-address"

	if len(ma.deriveFailQualifiers) > 0 {
		if _, blocked := ma.deriveFailQualifiers[poolRef.Qualifier]; blocked {
			msg := ma.deriveTokenErrorMsg
			if msg == "" {
				msg = "failed to derive remote token address"
			}
			return "", errors.New(msg)
		}
		return derived, nil
	}
	if ma.deriveTokenErrorMsg != "" {
		return "", errors.New(ma.deriveTokenErrorMsg)
	}

	return derived, nil
}

func (ma *transfersTest_MockTokenAdapter) DeriveTokenDecimals(e deployment.Environment, chainSelector uint64, poolRef datastore.AddressRef, token []byte) (uint8, error) {
	return 18, nil
}

// GetOnchainRateLimits makes transfersTest_MockTokenAdapter implement RateLimitReaderAdapter while
// deliberately NOT implementing TokenPoolMigrator. This mirrors the shape of a real non-V2 adapter
// (e.g. Solana): it can read rate limits but has no pool migrator.
func (ma *transfersTest_MockTokenAdapter) GetOnchainRateLimits(_ cldf_ops.Bundle, _ cldf_chain.BlockChains, _ datastore.DataStore, _ uint64, _ datastore.AddressRef, _ datastore.AddressRef, _ uint64, _ bool) (tokens.OnchainRateLimits, error) {
	return tokens.OnchainRateLimits{}, nil
}

func (ma *transfersTest_MockTokenAdapter) DeriveTokenPoolCounterpart(e deployment.Environment, chainSelector uint64, tokenPool []byte, token []byte) ([]byte, error) {
	return tokenPool, nil
}

func (ma *transfersTest_MockTokenAdapter) ManualRegistration() *cldf_ops.Sequence[tokens.ManualRegistrationSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return &cldf_ops.Sequence[tokens.ManualRegistrationSequenceInput, sequences.OnChainOutput, cldf_chain.BlockChains]{}
}

func (ma *transfersTest_MockTokenAdapter) SetTokenPoolRateLimits() *cldf_ops.Sequence[tokens.TPRLRemotes, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return &cldf_ops.Sequence[tokens.TPRLRemotes, sequences.OnChainOutput, cldf_chain.BlockChains]{}
}

func (ma *transfersTest_MockTokenAdapter) DeployToken() *cldf_ops.Sequence[tokens.DeployTokenInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return &cldf_ops.Sequence[tokens.DeployTokenInput, sequences.OnChainOutput, cldf_chain.BlockChains]{}
}

func (ma *transfersTest_MockTokenAdapter) DeployTokenVerify(e deployment.Environment, in tokens.DeployTokenInput) error {
	return nil
}

func (ma *transfersTest_MockTokenAdapter) DeployTokenPoolForToken() *cldf_ops.Sequence[tokens.DeployTokenPoolInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return &cldf_ops.Sequence[tokens.DeployTokenPoolInput, sequences.OnChainOutput, cldf_chain.BlockChains]{}
}

func (ma *transfersTest_MockTokenAdapter) UpdateAuthorities() *cldf_ops.Sequence[tokens.UpdateAuthoritiesInput, sequences.OnChainOutput, *deployment.Environment] {
	return &cldf_ops.Sequence[tokens.UpdateAuthoritiesInput, sequences.OnChainOutput, *deployment.Environment]{}
}

func (ma *transfersTest_MockTokenAdapter) MigrateLockReleasePoolLiquiditySequence() *cldf_ops.Sequence[tokens.MigrateLockReleasePoolLiquidityInput, sequences.OnChainOutput, cldf_chain.BlockChains] {
	return nil
}

var basicMCMSInput = mcms.Input{
	OverridePreviousRoot: true,
	ValidUntil:           3759765795,
	TimelockAction:       mcms_types.TimelockActionSchedule,
}

func makeBaseDataStore(t *testing.T, chains []uint64) *datastore.MemoryDataStore {
	ds := datastore.NewMemoryDataStore()

	for _, chain := range chains {
		err := ds.Addresses().Add(datastore.AddressRef{
			ChainSelector: chain,
			Address:       fmt.Sprintf("%d-token-pool", chain),
			Type:          datastore.ContractType("TokenPool"),
			Version:       semver.MustParse("1.0.0"),
			Qualifier:     "default",
		})
		require.NoError(t, err)
		ds.Addresses().Add(datastore.AddressRef{
			ChainSelector: chain,
			Address:       fmt.Sprintf("%d-registry", chain),
			Type:          datastore.ContractType("Registry"),
			Version:       semver.MustParse("1.0.0"),
		})
		err = ds.Addresses().Add(datastore.AddressRef{
			ChainSelector: chain,
			Address:       fmt.Sprintf("%d-token", chain),
			Type:          datastore.ContractType("Token"),
			Version:       semver.MustParse("1.0.0"),
		})
		require.NoError(t, err)
		err = ds.Addresses().Add(datastore.AddressRef{
			ChainSelector: chain,
			Address:       fmt.Sprintf("%d-mcm", chain),
			Type:          datastore.ContractType("MCM"),
			Version:       semver.MustParse("1.0.0"),
		})
		require.NoError(t, err)
		err = ds.Addresses().Add(datastore.AddressRef{
			ChainSelector: chain,
			Address:       fmt.Sprintf("%d-timelock", chain),
			Type:          datastore.ContractType("Timelock"),
			Version:       semver.MustParse("1.0.0"),
		})
		require.NoError(t, err)
	}

	return ds
}

// makeTwoChainDSWithRemoteEdgePools is like makeBaseDataStore for the two standard test chains but adds
// a second TokenPool per chain (Address "%d-remote-token-pool", Qualifier "remote-edge").
func makeTwoChainDSWithRemoteEdgePools(t *testing.T) *datastore.MemoryDataStore {
	t.Helper()
	const (
		chainA = 5009297550715157269
		chainB = 15971525489660198786
	)
	ds := makeBaseDataStore(t, []uint64{chainA, chainB})
	for _, chain := range []uint64{chainA, chainB} {
		err := ds.Addresses().Add(datastore.AddressRef{
			ChainSelector: chain,
			Address:       fmt.Sprintf("%d-remote-token-pool", chain),
			Type:          datastore.ContractType("TokenPool"),
			Version:       semver.MustParse("1.0.0"),
			Qualifier:     "remote-edge",
		})
		require.NoError(t, err)
	}
	return ds
}

func TestConfigureTokensForTransfers_Apply(t *testing.T) {
	tests := []struct {
		desc                            string
		makeDataStore                   func(t *testing.T) *datastore.MemoryDataStore
		cfg                             tokens.ConfigureTokensForTransfersConfig
		shouldDeriveToken               bool
		expectedSequenceErrorMsg        string
		expectedTokenDerivationErrorMsg string
		tokenPoolDeriveFailQualifiers   map[string]struct{}
	}{
		{
			desc: "success - inputted remote token",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				return makeTwoChainDSWithRemoteEdgePools(t)
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
							Qualifier:     "default",
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							15971525489660198786: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
									Address:       "15971525489660198786-remote-token-pool",
									Qualifier:     "remote-edge",
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{
									IsEnabled: true,
									Capacity:  1000,
									Rate:      100,
								},
							},
						},
					},
					{
						ChainSelector: 15971525489660198786,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
							Qualifier:     "default",
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							5009297550715157269: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
									Address:       "5009297550715157269-remote-token-pool",
									Qualifier:     "remote-edge",
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{
									IsEnabled: true,
									Capacity:  1000,
									Rate:      100,
								},
							},
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			tokenPoolDeriveFailQualifiers: map[string]struct{}{"remote-edge": {}},
		},
		{
			desc: "success - derived remote token",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				return makeBaseDataStore(t, []uint64{5009297550715157269, 15971525489660198786})
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							15971525489660198786: {
								RemoteToken: nil, // This will trigger derivation
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{
									IsEnabled: true,
									Capacity:  1000,
									Rate:      100,
								},
							},
						},
					},
					{
						ChainSelector: 15971525489660198786,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							5009297550715157269: {
								RemoteToken: nil, // This will trigger derivation
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{
									IsEnabled: true,
									Capacity:  1000,
									Rate:      100,
								},
							},
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			shouldDeriveToken: true,
		},
		{
			desc: "failure to resolve token pool ref",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				ds := datastore.NewMemoryDataStore()
				// Don't add token pool address - only add registry
				err := ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: 5009297550715157269,
					Address:       "5009297550715157269-registry",
					Type:          datastore.ContractType("Registry"),
					Version:       semver.MustParse("1.0.0"),
				})
				require.NoError(t, err)
				return ds
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			expectedSequenceErrorMsg: "failed to resolve token pool ref",
		},
		{
			desc: "failure to resolve registry ref",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				ds := datastore.NewMemoryDataStore()
				// Only add token pool, not registry
				err := ds.Addresses().Add(datastore.AddressRef{
					ChainSelector: 5009297550715157269,
					Address:       "5009297550715157269-token-pool",
					Type:          datastore.ContractType("TokenPool"),
					Version:       semver.MustParse("1.0.0"),
				})
				require.NoError(t, err)
				return ds
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			expectedSequenceErrorMsg: "failed to resolve registry ref",
		},
		{
			desc: "invalid chain selector",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				return makeBaseDataStore(t, []uint64{5009297550715157269})
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 0, // Invalid chain selector
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			expectedSequenceErrorMsg: "unknown chain selector",
		},
		{
			desc: "failure to resolve remote pool ref",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				ds := makeBaseDataStore(t, []uint64{5009297550715157269})
				// Don't add remote chain data
				return ds
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							15971525489660198786: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
					{
						ChainSelector: 15971525489660198786,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							5009297550715157269: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			// Datastore has no addresses for chain 15971525489660198786; error may be "failed to resolve token pool ref" or "failed to resolve remote pool ref" depending on map iteration order.
			expectedSequenceErrorMsg: "failed to resolve",
		},
		{
			desc: "failure to resolve remote token ref",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				ds := makeBaseDataStore(t, []uint64{5009297550715157269, 15971525489660198786})
				// Remove remote token
				err := ds.Addresses().Delete(datastore.NewAddressRefKey(15971525489660198786, "Token", semver.MustParse("1.0.0"), ""))
				require.NoError(t, err)
				return ds
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							15971525489660198786: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
					{
						ChainSelector: 15971525489660198786,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							5009297550715157269: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			expectedSequenceErrorMsg: "failed to resolve remote token after derivation",
		},
		{
			desc: "failure to derive remote token address",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				return makeTwoChainDSWithRemoteEdgePools(t)
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
							Qualifier:     "default",
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							15971525489660198786: {
								RemoteToken: nil, // Will trigger derivation which should fail
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
									Address:       "15971525489660198786-remote-token-pool",
									Qualifier:     "remote-edge",
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
					{
						ChainSelector: 15971525489660198786,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
							Qualifier:     "default",
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							5009297550715157269: {
								RemoteToken: nil, // Will trigger derivation which should fail
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
									Address:       "5009297550715157269-remote-token-pool",
									Qualifier:     "remote-edge",
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			expectedTokenDerivationErrorMsg: "failed to derive remote token address",
			tokenPoolDeriveFailQualifiers:   map[string]struct{}{"remote-edge": {}},
		},
		{
			desc: "failure to execute sequence",
			makeDataStore: func(t *testing.T) *datastore.MemoryDataStore {
				return makeBaseDataStore(t, []uint64{5009297550715157269, 15971525489660198786})
			},
			cfg: tokens.ConfigureTokensForTransfersConfig{
				Tokens: []tokens.TokenTransferConfig{
					{
						ChainSelector: 5009297550715157269,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 5009297550715157269,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							15971525489660198786: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 15971525489660198786,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
					{
						ChainSelector: 15971525489660198786,
						TokenPoolRef: datastore.AddressRef{
							Type:          "TokenPool",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RegistryRef: datastore.AddressRef{
							Type:          "Registry",
							Version:       semver.MustParse("1.0.0"),
							ChainSelector: 15971525489660198786,
						},
						RemoteChains: map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
							5009297550715157269: {
								RemoteToken: &datastore.AddressRef{
									Type:          "Token",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								RemotePool: &datastore.AddressRef{
									Type:          "TokenPool",
									Version:       semver.MustParse("1.0.0"),
									ChainSelector: 5009297550715157269,
								},
								OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: false},
							},
						},
					},
				},
				MCMS: basicMCMSInput,
			},
			expectedSequenceErrorMsg: "sequence execution failed",
		},
	}
	// Register MCMS reader
	mcmsRegistry := changesets.GetRegistry()
	mcmsRegistry.RegisterMCMSReader("evm", &MockReader{})
	tokenAdapterRegistry := tokens.GetTokenAdapterRegistry()
	mockAdapter := &transfersTest_MockTokenAdapter{}
	tokenAdapterRegistry.RegisterTokenAdapter("evm", semver.MustParse("1.0.0"), mockAdapter)
	tokenAdapterRegistry.ResetTokenRefResolversForTest()
	tokenAdapterRegistry.RegisterTokenRefResolver("evm", mockAdapter)

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			// Register token adapter with appropriate error condition

			// Set error conditions for specific test cases
			mockAdapter.deriveTokenErrorMsg = tt.expectedTokenDerivationErrorMsg
			mockAdapter.sequenceErrorMsg = tt.expectedSequenceErrorMsg
			mockAdapter.deriveFailQualifiers = tt.tokenPoolDeriveFailQualifiers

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
				Logger:           lggr,
				DataStore:        ds.Seal(),
			}

			// Run changeset
			changeset := tokens.ConfigureTokensForTransfers(tokenAdapterRegistry, mcmsRegistry)
			out, err := changeset.Apply(e, tt.cfg)
			if tt.expectedSequenceErrorMsg != "" {
				require.ErrorContains(t, err, tt.expectedSequenceErrorMsg)
				return
			}
			if tt.expectedTokenDerivationErrorMsg != "" {
				require.ErrorContains(t, err, tt.expectedTokenDerivationErrorMsg)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, mockAdapter.gotTokenPoolVersion,
				"the changeset must pass the resolved pool version to the adapter")
			require.Equal(t, tt.cfg.Tokens[0].TokenPoolRef.Version, mockAdapter.gotTokenPoolVersion,
				"the adapter must receive the version of the pool ref the changeset resolved")

			// Validate output
			require.Len(t, out.MCMSTimelockProposals, 1)
			for _, proposal := range out.MCMSTimelockProposals {
				require.Equal(t, tt.cfg.MCMS.Description, proposal.Description)
				require.Equal(t, tt.cfg.MCMS.OverridePreviousRoot, proposal.OverridePreviousRoot)
				require.Equal(t, tt.cfg.MCMS.ValidUntil, proposal.ValidUntil)
				require.Equal(t, tt.cfg.MCMS.TimelockAction, proposal.Action)

				require.Len(t, proposal.Operations, len(tt.cfg.Tokens))
				for _, op := range proposal.Operations {
					// For derived remote token test, expect mocked address
					if tt.shouldDeriveToken {
						require.Equal(t, common.LeftPadBytes([]byte("mocked-remote-token-address"), 32), op.Transactions[0].Data)
					} else {
						require.Equal(t, common.LeftPadBytes([]byte(fmt.Sprintf("%d-token", op.ChainSelector)), 32), op.Transactions[0].Data)
					}
					if len(tt.tokenPoolDeriveFailQualifiers) > 0 {
						require.Equal(t, fmt.Sprintf("%d-remote-token-pool", op.ChainSelector), op.Transactions[0].To)
					} else {
						require.Equal(t, fmt.Sprintf("%d-token-pool", op.ChainSelector), op.Transactions[0].To)
					}
				}
			}
		})
	}
}

func TestRemoteOutbounds_DefaultBucket_legacyRateLimitAlias(t *testing.T) {
	rl := tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 100, Rate: 10}
	ro := tokens.RemoteOutbounds{RateLimit: &rl}
	require.NoError(t, ro.Validate())

	d, dOk := ro.DefaultBucket()
	require.True(t, dOk)
	_, fOk := ro.FastFinalityBucket()
	require.False(t, fOk)
	require.Equal(t, rl, d.RateLimit)
	require.False(t, d.FastFinality)
}

func TestRemoteOutbounds_DefaultAndFastFinality_slices(t *testing.T) {
	ro := tokens.RemoteOutbounds{
		Outbounds: []tokens.RateLimitConfig{
			{RateLimit: tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 50, Rate: 5}, FastFinality: false},
			{RateLimit: tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 200, Rate: 20}, FastFinality: true},
		},
	}
	require.NoError(t, ro.Validate())

	d, dOk := ro.DefaultBucket()
	f, fOk := ro.FastFinalityBucket()
	require.True(t, dOk)
	require.True(t, fOk)
	require.NoError(t, d.RateLimit.Validate())
	require.NoError(t, f.RateLimit.Validate())
	require.Equal(t, ro.Outbounds[0].RateLimit, d.RateLimit)
	require.Equal(t, ro.Outbounds[1].RateLimit, f.RateLimit)
	require.False(t, d.FastFinality)
	require.True(t, f.FastFinality)
}

func TestRemoteOutbounds_FastFinalitySliceWithLegacyAlias(t *testing.T) {
	ro := tokens.RemoteOutbounds{
		RateLimit: &tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 7010, Rate: 701},
		Outbounds: []tokens.RateLimitConfig{
			{
				RateLimit:    tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 6060, Rate: 606},
				FastFinality: true,
			},
		},
	}
	require.NoError(t, ro.Validate())

	d, dOk := ro.DefaultBucket()
	f, fOk := ro.FastFinalityBucket()
	require.True(t, dOk)
	require.True(t, fOk)
	require.NoError(t, d.RateLimit.Validate())
	require.NoError(t, f.RateLimit.Validate())
	require.Equal(t, *ro.RateLimit, d.RateLimit)
	require.Equal(t, ro.Outbounds[0].RateLimit, f.RateLimit)
	require.False(t, d.FastFinality)
	require.True(t, f.FastFinality)
}

func TestRemoteChainConfig_GetOutboundInboundRateLimitBuckets(t *testing.T) {
	cfg := tokens.RemoteChainConfig[[]byte, string]{
		OutboundRateLimits: []tokens.RateLimitConfig{
			{RateLimit: tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1, Rate: 1}, FastFinality: false},
			{RateLimit: tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 2, Rate: 2}, FastFinality: true},
		},
		InboundRateLimits: []tokens.RateLimitConfig{
			{RateLimit: tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 3, Rate: 3}, FastFinality: false},
			{RateLimit: tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 4, Rate: 4}, FastFinality: true},
		},
	}

	ffOB, ok := cfg.GetOutboundRateLimitBuckets().FastFinalityBucket()
	require.True(t, ok)
	require.Equal(t, 2.0, ffOB.RateLimit.Capacity)

	ffIB, ok := cfg.GetInboundRateLimitBuckets().FastFinalityBucket()
	require.True(t, ok)
	require.Equal(t, 4.0, ffIB.RateLimit.Capacity)
}

type mockRateLimitReader struct {
	limits tokens.OnchainRateLimits
	err    error
}

func (m *mockRateLimitReader) GetOnchainRateLimits(
	_ cldf_ops.Bundle,
	_ cldf_chain.BlockChains,
	_ datastore.DataStore,
	_ uint64,
	_ datastore.AddressRef,
	_ datastore.AddressRef,
	_ uint64,
	_ bool,
) (tokens.OnchainRateLimits, error) {
	return m.limits, m.err
}

func TestLegacyRateLimitsForAutoMigrate(t *testing.T) {
	remoteSelector := chain_selectors.ETHEREUM_TESTNET_SEPOLIA.Selector
	localSelector := chain_selectors.ETHEREUM_MAINNET.Selector
	const (
		remoteDecimals = uint8(18)
		localDecimals  = uint8(6)
	)

	enabledInbound18 := tokens.RateLimiterConfig{
		IsEnabled: true,
		Capacity:  new(big.Int).Mul(big.NewInt(50_000), new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)),
		Rate:      new(big.Int).Mul(big.NewInt(100), new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)),
	}
	enabledInbound6 := tokens.RateLimiterConfig{
		IsEnabled: true,
		Capacity:  new(big.Int).Mul(big.NewInt(50_000), new(big.Int).Exp(big.NewInt(10), big.NewInt(6), nil)),
		Rate:      new(big.Int).Mul(big.NewInt(100), new(big.Int).Exp(big.NewInt(10), big.NewInt(6), nil)),
	}
	enabledOutbound := tokens.RateLimiterConfig{
		IsEnabled: true,
		Capacity:  big.NewInt(1_000_000),
		Rate:      big.NewInt(100),
	}
	disabledInbound := tokens.RateLimiterConfig{
		IsEnabled: false,
		Capacity:  big.NewInt(0),
		Rate:      big.NewInt(0),
	}

	legacyPoolRef := func(version *semver.Version, poolType datastore.ContractType) datastore.AddressRef {
		return datastore.AddressRef{Version: version, Type: poolType}
	}
	omitYAML := func(remoteDecimals uint8) tokens.RemoteChainConfig[struct{}, struct{}] {
		return tokens.RemoteChainConfig[struct{}, struct{}]{RemoteDecimals: remoteDecimals}
	}

	tests := []struct {
		name          string
		reader        *mockRateLimitReader
		rc            tokens.RemoteChainConfig[struct{}, struct{}]
		legacyPoolRef datastore.AddressRef
		errContains   string
		wantNil       bool
		wantOutbound  tokens.RateLimiterConfig
		wantInbound   tokens.RateLimiterConfig
	}{
		{
			name:          "yaml both set and valid returns nil",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			wantNil:       true,
			rc: tokens.RemoteChainConfig[struct{}, struct{}]{
				OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 10},
				InboundRateLimiterConfig:  &tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 10},
			},
		},
		{
			name:          "yaml both set invalid outbound errors",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			errContains:   "outbound rate limiter config",
			rc: tokens.RemoteChainConfig[struct{}, struct{}]{
				OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 10, Rate: 100},
				InboundRateLimiterConfig:  &tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 10},
			},
		},
		{
			name:          "partial yaml outbound only errors",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			errContains:   "default outbound and inbound rate limits must both be specified together",
			rc: tokens.RemoteChainConfig[struct{}, struct{}]{
				OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 10},
			},
		},
		{
			name:          "partial yaml inbound only errors",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			errContains:   "default outbound and inbound rate limits must both be specified together",
			rc: tokens.RemoteChainConfig[struct{}, struct{}]{
				InboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{IsEnabled: true, Capacity: 1000, Rate: 10},
			},
		},
		{
			name:          "reader error is wrapped",
			reader:        &mockRateLimitReader{err: errors.New("rpc down")},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			errContains:   "failed to read on-chain rate limits from legacy pool",
			rc:            omitYAML(remoteDecimals),
		},
		{
			name:          "yaml omitted enabled legacy passthrough",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_6_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			wantOutbound:  enabledOutbound,
			wantInbound:   enabledInbound18,
			rc:            omitYAML(remoteDecimals),
		},
		{
			name:          "yaml omitted disabled legacy still imported",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: disabledInbound}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_6_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			wantOutbound:  enabledOutbound,
			wantInbound:   disabledInbound,
			rc:            omitYAML(remoteDecimals),
		},
		{
			name:          "yaml omitted mixed enablement passthrough",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: disabledInbound}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			wantOutbound:  enabledOutbound,
			wantInbound:   disabledInbound,
			rc:            omitYAML(remoteDecimals),
		},
		{
			name:          "evm pre-1.6.1 standard pool normalizes inbound",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			wantOutbound:  enabledOutbound,
			wantInbound:   enabledInbound6,
			rc:            omitYAML(remoteDecimals),
		},
		{
			name:          "evm v1.6.0 external minter skips inbound normalize",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_6_0, datastore.ContractType(utils.BurnMintWithExternalMinterTokenPool.String())),
			wantOutbound:  enabledOutbound,
			wantInbound:   enabledInbound18,
			rc:            omitYAML(remoteDecimals),
		},
		{
			name:          "remote decimals zero skips inbound normalize",
			reader:        &mockRateLimitReader{limits: tokens.OnchainRateLimits{Outbound: enabledOutbound, Inbound: enabledInbound18}},
			legacyPoolRef: legacyPoolRef(utils.Version_1_5_1, datastore.ContractType(utils.BurnMintTokenPool.String())),
			wantOutbound:  enabledOutbound,
			wantInbound:   enabledInbound18,
			rc:            omitYAML(0),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tokens.LegacyRateLimitsForAutoMigrate(
				deployment.Environment{},
				tt.reader,
				localSelector,
				remoteSelector,
				tt.legacyPoolRef,
				datastore.AddressRef{},
				localDecimals,
				tt.rc,
			)
			if tt.errContains != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.errContains)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			if tt.wantNil {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Equal(t, tt.wantOutbound.IsEnabled, got.Outbound.IsEnabled)
			require.Equal(t, 0, tt.wantOutbound.Capacity.Cmp(got.Outbound.Capacity))
			require.Equal(t, 0, tt.wantOutbound.Rate.Cmp(got.Outbound.Rate))
			require.Equal(t, tt.wantInbound.IsEnabled, got.Inbound.IsEnabled)
			require.Equal(t, 0, tt.wantInbound.Capacity.Cmp(got.Inbound.Capacity))
			require.Equal(t, 0, tt.wantInbound.Rate.Cmp(got.Inbound.Rate))
		})
	}
}

type transfersTest_MockTokenAdminRegistryReader struct {
	activePool []byte
}

func (r *transfersTest_MockTokenAdminRegistryReader) GetActivePool(_ deployment.Environment, _ uint64, _ datastore.AddressRef, _ ...datastore.AddressRef) ([]byte, error) {
	return r.activePool, nil
}

func (r *transfersTest_MockTokenAdminRegistryReader) GetTokenAdminRegistryRef(_ deployment.Environment, chainSelector uint64) (datastore.AddressRef, error) {
	return datastore.AddressRef{ChainSelector: chainSelector}, nil
}

// transfersTest_IdentityNormalizer passes addresses through unchanged. It is registered for the
// EVM family only in tests that need to reach the auto-migrate discovery path (which requires an
// address normalizer). It is safe for sibling tests, which use non-hexaddresses that would trip a
// real EVM normalizer.
type transfersTest_IdentityNormalizer struct{}

func (transfersTest_IdentityNormalizer) NormalizeAddress(address string) (string, error) {
	return address, nil
}

func (transfersTest_IdentityNormalizer) BytesToString(address []byte) (string, error) {
	return string(address), nil
}

func (transfersTest_IdentityNormalizer) StringToBytes(address string) ([]byte, error) {
	return []byte(address), nil
}

// TestAutoMigrate_NonMigratableSourceSkips exercises the case where a chain sets AutoMigrateRemoteChains=true
// for a source whose configured target pool is not v2.0.0+ and whose adapter does not implement TokenPoolMigrator.
// This must be treated as a no-op that skips auto-migration discovery for that chain rather than a hard error. The
// active pool is registered and differs from the target pool and is pre-V2, so the code genuinely reaches the
// migration gate.
func TestAutoMigrate_NonMigratableSourceSkips(t *testing.T) {
	const sel = 5009297550715157269
	const (
		targetPoolAddr = "target-pool"
		activePoolAddr = "legacy-active-pool"
	)

	// Register mocks idempotently on the singleton registries. The "evm" normalizer is an identity
	// normalizer so test addresses flow through unchanged.
	tokenRegistry := tokens.GetTokenAdapterRegistry()

	// Use a distinct pre-V2 version (1.5.0) so this test resolves its OWN adapter instance and is
	// isolated from the shared mock that TestConfigureTokensForTransfers_Apply mutates (it sets
	// error fields without clearing them, and RegisterTokenAdapter is a no-op once registered).
	mockAdapter := &transfersTest_MockTokenAdapter{}
	tokenRegistry.RegisterTokenAdapter("evm", semver.MustParse("1.5.0"), mockAdapter)
	tokenRegistry.ResetTokenRefResolversForTest()
	tokenRegistry.RegisterTokenRefResolver("evm", mockAdapter)
	tokenRegistry.RegisterTokenAdminRegistryReader("evm", &transfersTest_MockTokenAdminRegistryReader{activePool: []byte(activePoolAddr)})
	deploy.GetAddressNormalizerRegistry().ResetAddressNormalizersForTest()
	deploy.GetAddressNormalizerRegistry().RegisterAddressNormalizer(chain_selectors.FamilyEVM, transfersTest_IdentityNormalizer{})
	changesets.GetRegistry().RegisterMCMSReader("evm", &MockReader{})

	legacyVersion := semver.MustParse("1.5.0")
	ds := datastore.NewMemoryDataStore()
	require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
		ChainSelector: sel, Address: targetPoolAddr, Type: "TokenPool", Version: legacyVersion, Qualifier: "default",
	}))
	require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
		ChainSelector: sel, Address: activePoolAddr, Type: "TokenPool", Version: legacyVersion, Qualifier: "legacy-active",
	}))
	require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
		ChainSelector: sel, Address: "registry", Type: "Registry", Version: legacyVersion,
	}))

	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(func() context.Context { return context.Background() }, lggr, cldf_ops.NewMemoryReporter())
	env := deployment.Environment{OperationsBundle: bundle, Logger: lggr, DataStore: ds.Seal()}

	cfg := tokens.ConfigureTokensForTransfersConfig{
		Tokens: []tokens.TokenTransferConfig{
			{
				AutoMigrateRemoteChains: true,
				ChainSelector:           sel,
				TokenPoolRef: datastore.AddressRef{
					Type: "TokenPool", Version: legacyVersion, ChainSelector: sel, Qualifier: "default",
				},
				RegistryRef: datastore.AddressRef{
					Type: "Registry", Version: legacyVersion, ChainSelector: sel,
				},
			},
		},
		MCMS: basicMCMSInput,
	}

	// Regression: a pre-V2 source whose adapter has no TokenPoolMigrator must not error. Auto-migrate
	// discovery and reverse-propagation are skipped for the non-migratable source (no batch ops are
	// fabricated for it), and the changeset otherwise completes normally.
	changeset := tokens.ConfigureTokensForTransfers(tokenRegistry, changesets.GetRegistry())
	_, err = changeset.Apply(env, cfg)
	require.NoError(t, err)
}

// transfersTest_MigratingMockTokenAdapter is transfersTest_MockTokenAdapter extended to implement
// TokenPoolMigrator, so it can model a source whose adapter HAS a migrator while the chain is still
// not on V2 (e.g. Solana after #2273). getSupportedChainsCalls records whether forward discovery ran.
type transfersTest_MigratingMockTokenAdapter struct {
	*transfersTest_MockTokenAdapter
	getSupportedChainsCalls int
}

func (ma *transfersTest_MigratingMockTokenAdapter) GetSupportedChains(_ deployment.Environment, _ uint64, _, _ []byte) ([]uint64, error) {
	ma.getSupportedChainsCalls++
	return []uint64{5009297550715157269}, nil
}

func (ma *transfersTest_MigratingMockTokenAdapter) GetRemoteToken(_ deployment.Environment, _ uint64, _, _ []byte, _ uint64) ([]byte, error) {
	return []byte("mocked-remote-token-address"), nil
}

func (ma *transfersTest_MigratingMockTokenAdapter) GetRemotePools(_ deployment.Environment, _ uint64, _, _ []byte, _ uint64) ([][]byte, error) {
	return [][]byte{[]byte("mocked-remote-pool")}, nil
}

// TestAutoMigrate_V2TargetRequired exercises the case where a source's adapter DOES implement
// TokenPoolMigrator but its configured target pool is not v2.0.0+ (a non-V2 family that has grown a
// migrator). Auto-migration must still be a no-op — forward discovery must not run — because there is
// no V2 pool to migrate to.
func TestAutoMigrate_V2TargetRequired(t *testing.T) {
	const sel = 5009297550715157269
	const (
		targetPoolAddr = "target-pool"
		activePoolAddr = "legacy-active-pool"
	)

	tokenRegistry := tokens.GetTokenAdapterRegistry()
	// Distinct version (1.5.1) so Register records THIS instance and we can observe discovery calls. The test is
	// self-contained (registers the resolver + evm identity normalizer + MCMS reader) so it passes standalone.
	mockAdapter := &transfersTest_MigratingMockTokenAdapter{transfersTest_MockTokenAdapter: &transfersTest_MockTokenAdapter{}}
	tokenRegistry.RegisterTokenAdapter("evm", semver.MustParse("1.5.1"), mockAdapter)
	tokenRegistry.ResetTokenRefResolversForTest()
	tokenRegistry.RegisterTokenRefResolver("evm", mockAdapter)
	tokenRegistry.RegisterTokenAdminRegistryReader("evm", &transfersTest_MockTokenAdminRegistryReader{activePool: []byte(activePoolAddr)})
	deploy.GetAddressNormalizerRegistry().ResetAddressNormalizersForTest()
	deploy.GetAddressNormalizerRegistry().RegisterAddressNormalizer(chain_selectors.FamilyEVM, transfersTest_IdentityNormalizer{})
	changesets.GetRegistry().RegisterMCMSReader("evm", &MockReader{})

	legacyVersion := semver.MustParse("1.5.1")
	ds := datastore.NewMemoryDataStore()
	require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
		ChainSelector: sel, Address: targetPoolAddr, Type: "TokenPool", Version: legacyVersion, Qualifier: "default",
	}))
	require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
		ChainSelector: sel, Address: activePoolAddr, Type: "TokenPool", Version: legacyVersion, Qualifier: "legacy-active",
	}))
	require.NoError(t, ds.Addresses().Add(datastore.AddressRef{
		ChainSelector: sel, Address: "registry", Type: "Registry", Version: legacyVersion,
	}))

	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(func() context.Context { return context.Background() }, lggr, cldf_ops.NewMemoryReporter())
	env := deployment.Environment{OperationsBundle: bundle, Logger: lggr, DataStore: ds.Seal()}

	cfg := tokens.ConfigureTokensForTransfersConfig{
		Tokens: []tokens.TokenTransferConfig{
			{
				AutoMigrateRemoteChains: true,
				ChainSelector:           sel,
				TokenPoolRef: datastore.AddressRef{
					Type: "TokenPool", Version: legacyVersion, ChainSelector: sel, Qualifier: "default",
				},
				RegistryRef: datastore.AddressRef{
					Type: "Registry", Version: legacyVersion, ChainSelector: sel,
				},
			},
		},
		MCMS: basicMCMSInput,
	}

	changeset := tokens.ConfigureTokensForTransfers(tokenRegistry, changesets.GetRegistry())
	_, err = changeset.Apply(env, cfg)
	require.NoError(t, err)
	// Even though this adapter implements TokenPoolMigrator, forward discovery must NOT run: the target is
	// pre-V2, so auto-migration is a no-op (there is no V2 pool to migrate to).
	require.Zero(t, mockAdapter.getSupportedChainsCalls, "discovery should not run without a v2.0.0+ migration target")
}

// TestGetDefaultChainAgnosticTokenTransferFeeConfig_NoUnrequestedFee guards against the CCIP 2.0 double
// fee: the OnRamp already charges the lane's token network fee (tokenNetworkFeeUSDCents), so the default
// V2 pool fee must be zero. The worst case is an Ethereum destination, where the old 1.x default was 150c.
func TestGetDefaultChainAgnosticTokenTransferFeeConfig_NoUnrequestedFee(t *testing.T) {
	cfg := tokens.GetDefaultChainAgnosticTokenTransferFeeConfig(12345, chain_selectors.ETHEREUM_MAINNET.Selector)
	require.Equal(t, uint32(0), cfg.DefaultFinalityFeeUSDCents)
	require.Equal(t, uint32(0), cfg.CustomFinalityFeeUSDCents)
	require.True(t, cfg.IsEnabled)
	require.NotZero(t, cfg.DestGasOverhead, "v2 pools reject an enabled config with zero dest gas overhead")
	require.NotZero(t, cfg.DestBytesOverhead)

	// Explicit overrides still win, e.g. an agreed fee share with an asset issuer.
	cfg = tokens.GetDefaultChainAgnosticTokenTransferFeeConfig(
		12345,
		chain_selectors.ETHEREUM_MAINNET.Selector,
		func(c *tokens.TokenTransferFeeConfig) {
			c.DefaultFinalityFeeUSDCents = 500
			c.CustomFinalityFeeUSDCents = 500
		},
	)
	require.Equal(t, uint32(500), cfg.DefaultFinalityFeeUSDCents)
	require.Equal(t, uint32(500), cfg.CustomFinalityFeeUSDCents)
}

// transfersTest_DeriveTokenCounterpartAdapter extends the mock adapter with the optional
// TokenCounterpartDeriver. It records each call so a test can assert the deriver receives the remote
// family's native pool/token bytes, and returns a distinguishable destination form.
type transfersTest_DeriveTokenCounterpartAdapter struct {
	*transfersTest_MockTokenAdapter
	deriverCalls          []transfersTest_DeriveTokenCounterpartCall
	decimalsTokens        [][]byte
	poolCounterpartTokens [][]byte
}

type transfersTest_DeriveTokenCounterpartCall struct {
	chainSelector uint64
	pool, token   []byte
}

func (ma *transfersTest_DeriveTokenCounterpartAdapter) DeriveTokenCounterpart(
	_ deployment.Environment, chainSelector uint64, pool, token []byte,
) ([]byte, error) {
	ma.deriverCalls = append(ma.deriverCalls, transfersTest_DeriveTokenCounterpartCall{
		chainSelector: chainSelector,
		pool:          pool,
		token:         token,
	})
	// Distinct destination form longer than 32 bytes, so padding is a no-op and truncation fails.
	return append(bytes.Repeat([]byte{'S'}, 56-len(token)), token...), nil
}

func (ma *transfersTest_DeriveTokenCounterpartAdapter) DeriveTokenDecimals(
	_ deployment.Environment, _ uint64, _ datastore.AddressRef, token []byte,
) (uint8, error) {
	ma.decimalsTokens = append(ma.decimalsTokens, token)
	return 18, nil
}

func (ma *transfersTest_DeriveTokenCounterpartAdapter) DeriveTokenPoolCounterpart(
	_ deployment.Environment, _ uint64, tokenPool, token []byte,
) ([]byte, error) {
	ma.poolCounterpartTokens = append(ma.poolCounterpartTokens, token)
	// Distinguishable counterpart form so the test can tell the deriver saw the native pool, not this.
	return append([]byte("pda:"), tokenPool...), nil
}

// TestConfigureTokensForTransfers_DeriveTokenCounterpart pins the remote-token slot seam on the
// forward path: when the remote adapter implements TokenCounterpartDeriver, the emitted RemoteToken
// is the destination form and the deriver receives the native pool/token bytes (so an argument-order
// swap is caught).
func TestConfigureTokensForTransfers_DeriveTokenCounterpart(t *testing.T) {
	const (
		chainA         = 5009297550715157269
		chainB         = 15971525489660198786
		deriverVersion = "1.7.0"
	)
	ver := semver.MustParse(deriverVersion)

	tokenRegistry := tokens.GetTokenAdapterRegistry()
	// Fresh version so this adapter is isolated from the shared mock registered at 1.0.0/1.5.x.
	// Register first (idempotent), then fetch the actually-registered adapter so the test is
	// repeatable under -count>1 and its recorder is reset.
	tokenRegistry.RegisterTokenAdapter("evm", ver, &transfersTest_DeriveTokenCounterpartAdapter{
		transfersTest_MockTokenAdapter: &transfersTest_MockTokenAdapter{},
	})
	registered, ok := tokenRegistry.GetTokenAdapter("evm", ver)
	require.True(t, ok)
	deriverAdapter, ok := registered.(*transfersTest_DeriveTokenCounterpartAdapter)
	require.True(t, ok)
	deriverAdapter.deriverCalls = nil
	deriverAdapter.decimalsTokens = nil
	deriverAdapter.poolCounterpartTokens = nil
	// The resolver registry is process-global and this test must be its only writer for "evm": an earlier
	// test's resolver would otherwise be reused (previously silently, now a duplicate-registration panic).
	// Both registries are process-global and duplicate registrations panic, so this test owns both slots
	// while it runs and leaves them clean for whatever runs next.
	tokenRegistry.ResetTokenRefResolversForTest()
	deploy.GetAddressNormalizerRegistry().ResetAddressNormalizersForTest()
	t.Cleanup(func() {
		tokens.GetTokenAdapterRegistry().ResetTokenRefResolversForTest()
		deploy.GetAddressNormalizerRegistry().ResetAddressNormalizersForTest()
	})
	tokenRegistry.RegisterTokenRefResolver("evm", deriverAdapter)
	deploy.GetAddressNormalizerRegistry().RegisterAddressNormalizer(chain_selectors.FamilyEVM, transfersTest_IdentityNormalizer{})
	changesets.GetRegistry().RegisterMCMSReader("evm", &MockReader{})

	ds := datastore.NewMemoryDataStore()
	for _, chain := range []uint64{chainA, chainB} {
		for _, ref := range []datastore.AddressRef{
			{ChainSelector: chain, Address: fmt.Sprintf("%d-token-pool", chain), Type: "TokenPool", Version: ver, Qualifier: "default"},
			{ChainSelector: chain, Address: fmt.Sprintf("%d-registry", chain), Type: "Registry", Version: ver},
			{ChainSelector: chain, Address: fmt.Sprintf("%d-token", chain), Type: "Token", Version: ver},
			{ChainSelector: chain, Address: fmt.Sprintf("%d-mcm", chain), Type: "MCM", Version: ver},
			{ChainSelector: chain, Address: fmt.Sprintf("%d-timelock", chain), Type: "Timelock", Version: ver},
		} {
			require.NoError(t, ds.Addresses().Add(ref))
		}
	}

	lggr, err := logger.New()
	require.NoError(t, err)
	bundle := cldf_ops.NewBundle(func() context.Context { return context.Background() }, lggr, cldf_ops.NewMemoryReporter())
	env := deployment.Environment{OperationsBundle: bundle, Logger: lggr, DataStore: ds.Seal()}

	remoteChain := func(chain uint64) tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef] {
		return tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{
			RemoteToken: &datastore.AddressRef{Type: "Token", Version: ver, ChainSelector: chain},
			RemotePool:  &datastore.AddressRef{Type: "TokenPool", Version: ver, ChainSelector: chain, Qualifier: "default"},
			OutboundRateLimiterConfig: &tokens.RateLimiterConfigFloatInput{
				IsEnabled: true, Capacity: 1000, Rate: 100,
			},
		}
	}

	cfg := tokens.ConfigureTokensForTransfersConfig{
		Tokens: []tokens.TokenTransferConfig{
			{
				ChainSelector: chainA,
				TokenPoolRef:  datastore.AddressRef{Type: "TokenPool", Version: ver, ChainSelector: chainA, Qualifier: "default"},
				RegistryRef:   datastore.AddressRef{Type: "Registry", Version: ver, ChainSelector: chainA},
				RemoteChains:  map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{chainB: remoteChain(chainB)},
			},
			{
				ChainSelector: chainB,
				TokenPoolRef:  datastore.AddressRef{Type: "TokenPool", Version: ver, ChainSelector: chainB, Qualifier: "default"},
				RegistryRef:   datastore.AddressRef{Type: "Registry", Version: ver, ChainSelector: chainB},
				RemoteChains:  map[uint64]tokens.RemoteChainConfig[*datastore.AddressRef, datastore.AddressRef]{chainA: remoteChain(chainA)},
			},
		},
		MCMS: basicMCMSInput,
	}

	changeset := tokens.ConfigureTokensForTransfers(tokenRegistry, changesets.GetRegistry())
	out, err := changeset.Apply(env, cfg)
	require.NoError(t, err)

	// The mock sequence records the emitted RemoteToken in the transaction data. The deriver returns
	// a 56-byte destination form, so padding to 32 is a no-op and any truncation to 32 would fail.
	nativeToken := []byte("mocked-remote-token-address")
	wantStoredToken := append(bytes.Repeat([]byte{'S'}, 56-len(nativeToken)), nativeToken...)
	require.Len(t, out.MCMSTimelockProposals, 1)
	require.Len(t, out.MCMSTimelockProposals[0].Operations, 2)
	poolToByRemote := map[uint64]string{}
	for _, op := range out.MCMSTimelockProposals[0].Operations {
		require.Equal(t, wantStoredToken, op.Transactions[0].Data,
			"emitted RemoteToken must be the deriver's destination form")
		require.Len(t, op.Transactions[0].Data, 56)
		poolToByRemote[uint64(op.ChainSelector)] = op.Transactions[0].To
	}
	// The pool slot goes through DeriveTokenPoolCounterpart; the deriver must still see the native pool.
	require.Equal(t, "pda:5009297550715157269-token-pool", poolToByRemote[chainA])
	require.Equal(t, "pda:15971525489660198786-token-pool", poolToByRemote[chainB])

	// The deriver must receive the native pool/token bytes, not the destination form.
	require.Len(t, deriverAdapter.deriverCalls, 2)
	poolByRemote := map[uint64]string{}
	for _, call := range deriverAdapter.deriverCalls {
		require.Equal(t, nativeToken, call.token,
			"deriver must receive the native AddressRefToBytes token bytes")
		poolByRemote[call.chainSelector] = string(call.pool)
	}
	require.Equal(t, "15971525489660198786-token-pool", poolByRemote[chainB])
	require.Equal(t, "5009297550715157269-token-pool", poolByRemote[chainA])

	// Decimals and pool derivation must also receive the native token bytes.
	require.Len(t, deriverAdapter.decimalsTokens, 2)
	for _, tok := range deriverAdapter.decimalsTokens {
		require.Equal(t, nativeToken, tok, "DeriveTokenDecimals must receive native token bytes")
	}
	require.Len(t, deriverAdapter.poolCounterpartTokens, 2)
	for _, tok := range deriverAdapter.poolCounterpartTokens {
		require.Equal(t, nativeToken, tok, "DeriveTokenPoolCounterpart must receive native token bytes")
	}
}
