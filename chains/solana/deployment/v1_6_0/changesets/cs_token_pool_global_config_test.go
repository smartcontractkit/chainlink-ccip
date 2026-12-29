package changesets

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gagliardetto/solana-go"
	solRpc "github.com/gagliardetto/solana-go/rpc"
	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	"github.com/stretchr/testify/require"

	mcmsSolana "github.com/smartcontractkit/mcms/sdk/solana"
	mcmsTypes "github.com/smartcontractkit/mcms/types"

	cldf_chain "github.com/smartcontractkit/chainlink-deployments-framework/chain"
	cldf_solana "github.com/smartcontractkit/chainlink-deployments-framework/chain/solana"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf "github.com/smartcontractkit/chainlink-deployments-framework/deployment"

	"github.com/smartcontractkit/chainlink-ccip/chains/solana/deployment/shared"
	solCommonUtil "github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/common"
	solState "github.com/smartcontractkit/chainlink-ccip/chains/solana/utils/state"
)

func mockSolanaRPC(t *testing.T, accounts map[solana.PublicKey][]byte) *solRpc.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			JSONRPC string            `json:"jsonrpc"`
			ID      any               `json:"id"`
			Method  string            `json:"method"`
			Params  []json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("failed to decode request: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Method != "getAccountInfo" {
			t.Errorf("unexpected RPC method %q", req.Method)
			http.Error(w, "unexpected method", http.StatusBadRequest)
			return
		}
		var address string
		if len(req.Params) == 0 || json.Unmarshal(req.Params[0], &address) != nil {
			t.Errorf("failed to decode getAccountInfo params")
			http.Error(w, "bad params", http.StatusBadRequest)
			return
		}
		pubkey, err := solana.PublicKeyFromBase58(address)
		if err != nil {
			t.Errorf("invalid account address %q: %v", address, err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var result any
		data, ok := accounts[pubkey]
		if ok {
			result = map[string]any{
				"context": map[string]any{"slot": 1},
				"value": map[string]any{
					"lamports":   1,
					"owner":      solana.BPFLoaderUpgradeableProgramID.String(),
					"data":       []string{base64.StdEncoding.EncodeToString(data), "base64"},
					"executable": false,
					"rentEpoch":  0,
				},
			}
		} else {
			result = map[string]any{
				"context": map[string]any{"slot": 1},
				"value":   nil,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		}); err != nil {
			t.Errorf("failed to encode response: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	return solRpc.New(server.URL)
}

func encodeProgramAccount(programData solana.PublicKey) []byte {
	data := make([]byte, 36)
	binary.LittleEndian.PutUint32(data[:4], 2)
	copy(data[4:36], programData.Bytes())
	return data
}

func encodeProgramDataAccount(authority solana.PublicKey) []byte {
	data := make([]byte, 45)
	binary.LittleEndian.PutUint32(data[:4], 3)
	binary.LittleEndian.PutUint64(data[4:12], 1)
	data[12] = 1
	copy(data[13:45], authority.Bytes())
	return data
}

func testGlobalConfigEnv(t *testing.T, ds datastore.DataStore, chains ...cldf_solana.Chain) cldf.Environment {
	t.Helper()
	e := cldf.Environment{
		Logger:     logger.Test(t),
		DataStore:  ds,
		GetContext: context.Background,
	}
	if len(chains) > 0 {
		e.BlockChains = cldf_chain.NewBlockChainsFromSlice([]cldf_chain.BlockChain{chains[0]})
	}
	return e
}

func TestPrepareTokenPoolGlobalConfigInitSkipsExistingConfig(t *testing.T) {
	t.Parallel()
	tokenPool := solana.NewWallet().PublicKey()
	configPDA, err := TokenPoolGlobalConfigPDA(tokenPool)
	require.NoError(t, err)

	client := mockSolanaRPC(t, map[solana.PublicKey][]byte{
		configPDA: {1, 2, 3},
	})
	deployer := solana.NewWallet()
	chain := cldf_solana.Chain{Selector: 1, Client: client, DeployerKey: &deployer.PrivateKey}

	init, err := prepareTokenPoolGlobalConfigInit(
		testGlobalConfigEnv(t, nil),
		chain,
		tokenPool,
		shared.BurnMintTokenPool,
		solana.NewWallet().PublicKey(),
		solana.NewWallet().PublicKey(),
	)
	require.NoError(t, err)
	require.Nil(t, init, "existing global config must be a no-op")
}

func TestPrepareTokenPoolGlobalConfigInitDeployerAuthority(t *testing.T) {
	t.Parallel()
	tokenPool := solana.NewWallet().PublicKey()
	programData := solana.NewWallet().PublicKey()
	deployer := solana.NewWallet()
	router := solana.NewWallet().PublicKey()
	rmn := solana.NewWallet().PublicKey()

	client := mockSolanaRPC(t, map[solana.PublicKey][]byte{
		tokenPool:   encodeProgramAccount(programData),
		programData: encodeProgramDataAccount(deployer.PublicKey()),
	})
	chain := cldf_solana.Chain{Selector: 1, Client: client, DeployerKey: &deployer.PrivateKey}

	init, err := prepareTokenPoolGlobalConfigInit(
		testGlobalConfigEnv(t, nil),
		chain,
		tokenPool,
		shared.BurnMintTokenPool,
		router,
		rmn,
	)
	require.NoError(t, err)
	require.NotNil(t, init)
	require.False(t, init.UseMCMS)
	require.Equal(t, deployer.PublicKey(), init.Authority)
	require.Equal(t, tokenPool, init.Instruction.ProgramID())
	configPDA, err := TokenPoolGlobalConfigPDA(tokenPool)
	require.NoError(t, err)
	require.Equal(t, configPDA, init.ConfigPDA)
	var (
		foundConfig    bool
		foundAuthority bool
	)
	for _, account := range init.Instruction.Accounts() {
		if account.PublicKey.Equals(configPDA) {
			foundConfig = account.IsWritable && !account.IsSigner
		}
		if account.PublicKey.Equals(deployer.PublicKey()) {
			foundAuthority = account.IsSigner
		}
	}
	require.True(t, foundConfig, "config PDA must be a writable non-signer account")
	require.True(t, foundAuthority, "upgrade authority must be a signer")
}

func TestPrepareTokenPoolGlobalConfigInitTimelockAuthority(t *testing.T) {
	t.Parallel()
	const sel = uint64(124615329519749607)
	tokenPool := solana.NewWallet().PublicKey()
	programData := solana.NewWallet().PublicKey()
	timelockProgram := solana.NewWallet().PublicKey()
	seed := mcmsSolana.PDASeed{'t', 'l'}
	timelockSigner := solState.GetTimelockSignerPDA(timelockProgram, solState.PDASeed(seed))

	client := mockSolanaRPC(t, map[solana.PublicKey][]byte{
		tokenPool:   encodeProgramAccount(programData),
		programData: encodeProgramDataAccount(timelockSigner),
	})
	chain := cldf_solana.Chain{Selector: sel, Client: client, DeployerKey: &solana.NewWallet().PrivateKey}

	e := testGlobalConfigEnv(t, sealedDataStore(t,
		testRef(sel, mcmsSolana.ContractAddress(timelockProgram, seed), "RBACTimelock", "1.6.5", shared.DefaultMCMSQualifier),
	), chain)
	init, err := prepareTokenPoolGlobalConfigInit(
		e,
		chain,
		tokenPool,
		shared.LockReleaseTokenPool,
		solana.NewWallet().PublicKey(),
		solana.NewWallet().PublicKey(),
	)
	require.NoError(t, err)
	require.NotNil(t, init)
	require.True(t, init.UseMCMS)
	require.Equal(t, timelockSigner, init.Authority)
}

func TestEnsureTokenPoolGlobalConfigExistingIsNoop(t *testing.T) {
	t.Parallel()
	tokenPool := solana.NewWallet().PublicKey()
	configPDA, err := TokenPoolGlobalConfigPDA(tokenPool)
	require.NoError(t, err)
	client := mockSolanaRPC(t, map[solana.PublicKey][]byte{
		configPDA: {1, 2, 3},
	})
	deployer := solana.NewWallet()
	chain := cldf_solana.Chain{Selector: 1, Client: client, DeployerKey: &deployer.PrivateKey}

	// nil txns slice proves the existing-config path returns before touching MCMS state.
	err = ensureTokenPoolGlobalConfig(
		testGlobalConfigEnv(t, nil),
		chain,
		tokenPool,
		shared.BurnMintTokenPool,
		solana.NewWallet().PublicKey(),
		solana.NewWallet().PublicKey(),
		nil,
	)
	require.NoError(t, err)
}

func TestEnsureTokenPoolGlobalConfigDirectConfirmsInstruction(t *testing.T) {
	t.Parallel()
	tokenPool := solana.NewWallet().PublicKey()
	programData := solana.NewWallet().PublicKey()
	deployer := solana.NewWallet()
	client := mockSolanaRPC(t, map[solana.PublicKey][]byte{
		tokenPool:   encodeProgramAccount(programData),
		programData: encodeProgramDataAccount(deployer.PublicKey()),
	})
	confirmed := 0
	chain := cldf_solana.Chain{
		Selector:    1,
		Client:      client,
		DeployerKey: &deployer.PrivateKey,
		Confirm: func(instructions []solana.Instruction, _ ...solCommonUtil.TxModifier) error {
			confirmed++
			require.Len(t, instructions, 1)
			return nil
		},
	}

	err := ensureTokenPoolGlobalConfig(
		testGlobalConfigEnv(t, nil),
		chain,
		tokenPool,
		shared.BurnMintTokenPool,
		solana.NewWallet().PublicKey(),
		solana.NewWallet().PublicKey(),
		&[]mcmsTypes.Transaction{},
	)
	require.NoError(t, err)
	require.Equal(t, 1, confirmed)
}

func TestEnsureTokenPoolGlobalConfigAppendsMCMSTransaction(t *testing.T) {
	t.Parallel()
	const sel = uint64(124615329519749607)
	tokenPool := solana.NewWallet().PublicKey()
	programData := solana.NewWallet().PublicKey()
	timelockProgram := solana.NewWallet().PublicKey()
	seed := mcmsSolana.PDASeed{'t', 'l'}
	timelockSigner := solState.GetTimelockSignerPDA(timelockProgram, solState.PDASeed(seed))
	client := mockSolanaRPC(t, map[solana.PublicKey][]byte{
		tokenPool:   encodeProgramAccount(programData),
		programData: encodeProgramDataAccount(timelockSigner),
	})
	chain := cldf_solana.Chain{
		Selector:    sel,
		Client:      client,
		DeployerKey: &solana.NewWallet().PrivateKey,
		Confirm: func(_ []solana.Instruction, _ ...solCommonUtil.TxModifier) error {
			t.Error("MCMS transaction must not be confirmed directly")
			return nil
		},
	}
	e := testGlobalConfigEnv(t, sealedDataStore(t,
		testRef(sel, mcmsSolana.ContractAddress(timelockProgram, seed), "RBACTimelock", "1.6.5", shared.DefaultMCMSQualifier),
	), chain)

	var txns []mcmsTypes.Transaction
	err := ensureTokenPoolGlobalConfig(
		e,
		chain,
		tokenPool,
		shared.BurnMintTokenPool,
		solana.NewWallet().PublicKey(),
		solana.NewWallet().PublicKey(),
		&txns,
	)
	require.NoError(t, err)
	require.Len(t, txns, 1)
	require.Equal(t, tokenPool.String(), txns[0].To)
}

func TestPrepareTokenPoolGlobalConfigInitRejectsUnknownAuthority(t *testing.T) {
	t.Parallel()
	const sel = uint64(124615329519749607)
	tokenPool := solana.NewWallet().PublicKey()
	programData := solana.NewWallet().PublicKey()
	timelockProgram := solana.NewWallet().PublicKey()
	seed := mcmsSolana.PDASeed{'t', 'l'}
	unknownAuthority := solana.NewWallet().PublicKey()

	client := mockSolanaRPC(t, map[solana.PublicKey][]byte{
		tokenPool:   encodeProgramAccount(programData),
		programData: encodeProgramDataAccount(unknownAuthority),
	})
	chain := cldf_solana.Chain{Selector: sel, Client: client, DeployerKey: &solana.NewWallet().PrivateKey}
	e := testGlobalConfigEnv(t, sealedDataStore(t,
		testRef(sel, mcmsSolana.ContractAddress(timelockProgram, seed), "RBACTimelock", "1.6.5", shared.DefaultMCMSQualifier),
	), chain)

	_, err := prepareTokenPoolGlobalConfigInit(
		e,
		chain,
		tokenPool,
		shared.BurnMintTokenPool,
		solana.NewWallet().PublicKey(),
		solana.NewWallet().PublicKey(),
	)
	require.ErrorContains(t, err, "neither the deployer key nor the timelock signer")
}
