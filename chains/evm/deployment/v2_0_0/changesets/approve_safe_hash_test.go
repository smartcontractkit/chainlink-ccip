package changesets_test

import (
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-deployments-framework/chain/evm"
	"github.com/smartcontractkit/chainlink-deployments-framework/datastore"
	cldf_deployment "github.com/smartcontractkit/chainlink-deployments-framework/deployment"
	"github.com/smartcontractkit/chainlink-deployments-framework/engine/test/environment"
	mcms_types "github.com/smartcontractkit/mcms/types"

	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v1_0_0/operations/safe"
	"github.com/smartcontractkit/chainlink-ccip/chains/evm/deployment/v2_0_0/changesets"
	"github.com/smartcontractkit/chainlink-ccip/deployment/testhelpers"
	common_utils "github.com/smartcontractkit/chainlink-ccip/deployment/utils"
	cs_changesets "github.com/smartcontractkit/chainlink-ccip/deployment/utils/changesets"
)

const safeTestChainSel = uint64(5009297550715157269)

var (
	safeTestHash      = common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111")
	safeTestOtherHash = common.HexToHash("0x00000000000000000000000000000000000000000000000000000000000000aa")
	safeTestOutsider  = common.HexToAddress("0x000000000000000000000000000000000000beef")
)

const safeSetupABI = `[{"type":"function","name":"setup","inputs":[
	{"name":"_owners","type":"address[]"},{"name":"_threshold","type":"uint256"},
	{"name":"to","type":"address"},{"name":"data","type":"bytes"},
	{"name":"fallbackHandler","type":"address"},{"name":"paymentToken","type":"address"},
	{"name":"payment","type":"uint256"},{"name":"paymentReceiver","type":"address"}
],"outputs":[],"stateMutability":"nonpayable"}]`

func readSafeFixture(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	decoded, err := hexutil.Decode(strings.TrimSpace(string(raw)))
	require.NoError(t, err)

	return decoded
}

// deploySafeForTest deploys a Safe 1.4.1 proxy with the given owners and threshold.
//
// The fixtures are the canonical Safe 1.4.1 code. The SafeL2 runtime is the code at
// 0x29fcB43b46531BcA003ddC8FCB67FFE91900C762, with code hash
// 0xb1f926978a0f44a2c0ec8fe822418ae969bd8c3f18d61e5103100339894f81ff.
// The proxy creation code is SafeProxyFactory.proxyCreationCode() at 0x4e1DCf7AD4e460CfD30791CCC4F9c8a4f820ec67.
func deploySafeForTest(t *testing.T, chain evm.Chain, owners []common.Address, threshold int64) common.Address {
	t.Helper()

	runtime := readSafeFixture(t, "testdata/safe_l2_v1_4_1_runtime.hex")
	require.Equal(t,
		common.HexToHash("0xb1f926978a0f44a2c0ec8fe822418ae969bd8c3f18d61e5103100339894f81ff"),
		crypto.Keccak256Hash(runtime), "SafeL2 fixture must match the canonical code hash")

	// The fixture is runtime code, so a short constructor copies it to memory and returns it.
	size := len(runtime)
	require.LessOrEqual(t, size, 0xffff, "PUSH2 holds at most 2 bytes")
	initCode := append([]byte{
		0x61, byte(size >> 8), byte(size), // PUSH2 size, bounded by the check above
		0x80,       // DUP1
		0x60, 0x0c, // PUSH1 12, the length of this constructor
		0x60, 0x00, // PUSH1 0
		0x39,       // CODECOPY
		0x60, 0x00, // PUSH1 0
		0xf3, // RETURN
	}, runtime...)
	singleton, tx, _, err := bind.DeployContract(chain.DeployerKey, abi.ABI{}, initCode, chain.Client)
	require.NoError(t, err)
	_, err = chain.Confirm(tx)
	require.NoError(t, err)

	proxyCode := append(
		readSafeFixture(t, "testdata/safe_proxy_v1_4_1_creation.hex"),
		common.LeftPadBytes(singleton.Bytes(), 32)...)
	safeAddr, tx, _, err := bind.DeployContract(chain.DeployerKey, abi.ABI{}, proxyCode, chain.Client)
	require.NoError(t, err)
	_, err = chain.Confirm(tx)
	require.NoError(t, err)

	setupABI, err := abi.JSON(strings.NewReader(safeSetupABI))
	require.NoError(t, err)
	bound := bind.NewBoundContract(safeAddr, setupABI, chain.Client, chain.Client, chain.Client)
	tx, err = bound.Transact(chain.DeployerKey, "setup",
		owners, big.NewInt(threshold), common.Address{}, []byte{},
		common.Address{}, common.Address{}, big.NewInt(0), common.Address{})
	require.NoError(t, err)
	_, err = chain.Confirm(tx)
	require.NoError(t, err)

	return safeAddr
}

// setupSafeWithTimelock deploys a CLLCCIP MCMS instance and a Safe whose owners are the deployer and the timelock.
// The deployer is an owner so that the test proves the approval still goes through the timelock.
func setupSafeWithTimelock(t *testing.T) (e *cldf_deployment.Environment, timelockAddr, safeAddr common.Address) {
	t.Helper()
	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{safeTestChainSel}))
	require.NoError(t, err)
	chain := e.BlockChains.EVMChains()[safeTestChainSel]

	timelockAddr, mcmsAddrs := deployMCMSInstanceForTest(
		t, e.OperationsBundle, chain, chain.DeployerKey.From, common_utils.CLLQualifier)
	ds := datastore.NewMemoryDataStore()
	for _, addr := range mcmsAddrs {
		require.NoError(t, ds.Addresses().Add(addr))
	}
	e.DataStore = ds.Seal()

	safeAddr = deploySafeForTest(t, chain, []common.Address{chain.DeployerKey.From, timelockAddr}, 2)

	return e, timelockAddr, safeAddr
}

func readSafeApproval(
	t *testing.T,
	e *cldf_deployment.Environment,
	safeAddr, owner common.Address,
	hash common.Hash,
) int64 {
	t.Helper()
	chain := e.BlockChains.EVMChains()[safeTestChainSel]
	c, err := safe.NewSafeContract(safeAddr, chain.Client)
	require.NoError(t, err)
	approved, err := c.ApprovedHashes(&bind.CallOpts{Context: t.Context()}, owner, hash)
	require.NoError(t, err)

	return approved.Int64()
}

func approveSafeHashInput(
	safeAddr common.Address,
	hashes ...common.Hash,
) cs_changesets.WithMCMS[changesets.ApproveSafeHashCfg] {
	cfg := changesets.ApproveSafeHashCfg{}
	for _, hash := range hashes {
		cfg.Input = append(cfg.Input, changesets.SafeHashApproval{
			ChainSelector: safeTestChainSel,
			SafeAddress:   safeAddr,
			SafeTxHash:    hash,
		})
	}
	mcmsInput := mcmsConfig()
	mcmsInput.Description = "Approve Safe transaction hashes"

	return cs_changesets.WithMCMS[changesets.ApproveSafeHashCfg]{MCMS: mcmsInput, Cfg: cfg}
}

func approvalLine(safeAddr common.Address, hash common.Hash) string {
	return fmt.Sprintf("Chain %d: Safe %s approveHash(%s)", safeTestChainSel, safeAddr.Hex(), hash.Hex())
}

func TestApproveSafeHash_ProposalApprovesThroughTimelock(t *testing.T) {
	e, timelockAddr, safeAddr := setupSafeWithTimelock(t)
	cs := changesets.ApproveSafeHash(cs_changesets.GetRegistry())
	chain := e.BlockChains.EVMChains()[safeTestChainSel]

	in := approveSafeHashInput(safeAddr, safeTestHash)
	require.NoError(t, cs.VerifyPreconditions(*e, in))
	out, err := cs.Apply(*e, in)
	require.NoError(t, err)
	require.Len(t, out.MCMSTimelockProposals, 1)

	proposal := out.MCMSTimelockProposals[0]
	require.Equal(t, timelockAddr.Hex(), proposal.TimelockAddresses[mcms_types.ChainSelector(safeTestChainSel)])
	require.Equal(t, "Approve Safe transaction hashes\n"+approvalLine(safeAddr, safeTestHash), proposal.Description)
	require.Len(t, proposal.Operations, 1)
	txs := proposal.Operations[0].Transactions
	require.Len(t, txs, 1)
	require.Equal(t, safeAddr.Hex(), txs[0].To)
	require.Equal(t, string(safe.ContractType), txs[0].ContractType)
	require.Equal(t, append(hexutil.MustDecode("0xd4d9bdcd"), safeTestHash.Bytes()...), txs[0].Data)

	// The deployer is a Safe owner too, but the changeset must not approve with the deployer key.
	require.Zero(t, readSafeApproval(t, e, safeAddr, chain.DeployerKey.From, safeTestHash))
	require.Zero(t, readSafeApproval(t, e, safeAddr, timelockAddr, safeTestHash))

	testhelpers.ProcessTimelockProposals(t, *e, out.MCMSTimelockProposals, false)

	require.Equal(t, int64(1), readSafeApproval(t, e, safeAddr, timelockAddr, safeTestHash))
	require.Zero(t, readSafeApproval(t, e, safeAddr, chain.DeployerKey.From, safeTestHash))
}

func TestApproveSafeHash_RerunProposesOnlyMissingApprovals(t *testing.T) {
	e, timelockAddr, safeAddr := setupSafeWithTimelock(t)
	cs := changesets.ApproveSafeHash(cs_changesets.GetRegistry())

	out, err := cs.Apply(*e, approveSafeHashInput(safeAddr, safeTestHash))
	require.NoError(t, err)
	testhelpers.ProcessTimelockProposals(t, *e, out.MCMSTimelockProposals, false)

	both := approveSafeHashInput(safeAddr, safeTestHash, safeTestOtherHash)
	out, err = cs.Apply(*e, both)
	require.NoError(t, err)
	require.Len(t, out.MCMSTimelockProposals, 1)
	proposal := out.MCMSTimelockProposals[0]
	require.Equal(t, "Approve Safe transaction hashes\n"+approvalLine(safeAddr, safeTestOtherHash), proposal.Description)
	require.Len(t, proposal.Operations, 1)
	require.Len(t, proposal.Operations[0].Transactions, 1)
	testhelpers.ProcessTimelockProposals(t, *e, out.MCMSTimelockProposals, false)
	require.Equal(t, int64(1), readSafeApproval(t, e, safeAddr, timelockAddr, safeTestOtherHash))

	out, err = cs.Apply(*e, both)
	require.NoError(t, err)
	require.Empty(t, out.MCMSTimelockProposals)
}

func TestApproveSafeHash_TwoSafesOneChainShareOneBatch(t *testing.T) {
	e, timelockAddr, safeAddr := setupSafeWithTimelock(t)
	chain := e.BlockChains.EVMChains()[safeTestChainSel]
	otherSafe := deploySafeForTest(t, chain, []common.Address{timelockAddr}, 1)
	cs := changesets.ApproveSafeHash(cs_changesets.GetRegistry())

	in := approveSafeHashInput(safeAddr, safeTestHash)
	in.Cfg.Input = append(in.Cfg.Input, changesets.SafeHashApproval{
		ChainSelector: safeTestChainSel,
		SafeAddress:   otherSafe,
		SafeTxHash:    safeTestHash,
	})
	out, err := cs.Apply(*e, in)
	require.NoError(t, err)
	require.Len(t, out.MCMSTimelockProposals, 1)
	require.Len(t, out.MCMSTimelockProposals[0].Operations, 1)
	txs := out.MCMSTimelockProposals[0].Operations[0].Transactions
	require.Len(t, txs, 2)
	require.Equal(t, safeAddr.Hex(), txs[0].To)
	require.Equal(t, otherSafe.Hex(), txs[1].To)

	testhelpers.ProcessTimelockProposals(t, *e, out.MCMSTimelockProposals, false)
	require.Equal(t, int64(1), readSafeApproval(t, e, safeAddr, timelockAddr, safeTestHash))
	require.Equal(t, int64(1), readSafeApproval(t, e, otherSafe, timelockAddr, safeTestHash))
}

func TestApproveSafeHash_ApplyRejectsSafeWithoutTimelockOwner(t *testing.T) {
	e, _, _ := setupSafeWithTimelock(t)
	chain := e.BlockChains.EVMChains()[safeTestChainSel]
	safeAddr := deploySafeForTest(t, chain, []common.Address{chain.DeployerKey.From, safeTestOutsider}, 2)

	cs := changesets.ApproveSafeHash(cs_changesets.GetRegistry())
	_, err := cs.Apply(*e, approveSafeHashInput(safeAddr, safeTestHash))
	require.ErrorContains(t, err, "is not an owner of Safe")
}

func TestApproveSafeHash_ApplyRejectsAddressWithoutCode(t *testing.T) {
	e, _, _ := setupSafeWithTimelock(t)

	cs := changesets.ApproveSafeHash(cs_changesets.GetRegistry())
	_, err := cs.Apply(*e, approveSafeHashInput(safeTestOutsider, safeTestHash))
	require.ErrorContains(t, err, "failed to read owners of Safe")
}

func TestApproveSafeHash_ApplyRejectsMissingTimelock(t *testing.T) {
	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{safeTestChainSel}))
	require.NoError(t, err)
	chain := e.BlockChains.EVMChains()[safeTestChainSel]
	safeAddr := deploySafeForTest(t, chain, []common.Address{chain.DeployerKey.From}, 1)

	cs := changesets.ApproveSafeHash(cs_changesets.GetRegistry())
	_, err = cs.Apply(*e, approveSafeHashInput(safeAddr, safeTestHash))
	require.ErrorContains(t, err, "no timelock found for chain")
}

func TestApproveSafeHash_Verify(t *testing.T) {
	e, err := environment.New(t.Context(), environment.WithEVMSimulated(t, []uint64{safeTestChainSel}))
	require.NoError(t, err)
	safeAddr := common.HexToAddress("0x00000000000000000000000000000000000000aa")
	cs := changesets.ApproveSafeHash(cs_changesets.GetRegistry())

	withEntries := func(entries ...changesets.SafeHashApproval) cs_changesets.WithMCMS[changesets.ApproveSafeHashCfg] {
		return cs_changesets.WithMCMS[changesets.ApproveSafeHashCfg]{
			MCMS: mcmsConfig(),
			Cfg:  changesets.ApproveSafeHashCfg{Input: entries},
		}
	}
	valid := changesets.SafeHashApproval{ChainSelector: safeTestChainSel, SafeAddress: safeAddr, SafeTxHash: safeTestHash}
	withAction := func(action mcms_types.TimelockAction) cs_changesets.WithMCMS[changesets.ApproveSafeHashCfg] {
		in := withEntries(valid)
		in.MCMS.TimelockAction = action

		return in
	}

	tests := []struct {
		name string
		in   cs_changesets.WithMCMS[changesets.ApproveSafeHashCfg]
		want string
	}{
		{name: "valid", in: withEntries(valid)},
		{name: "empty input", in: withEntries(), want: "at least one entry is required"},
		{
			name: "chain not in environment",
			in:   withEntries(changesets.SafeHashApproval{ChainSelector: 1, SafeAddress: safeAddr, SafeTxHash: safeTestHash}),
			want: "chain selector 1 not found in environment EVM chains",
		},
		{
			name: "zero Safe address",
			in:   withEntries(changesets.SafeHashApproval{ChainSelector: safeTestChainSel, SafeTxHash: safeTestHash}),
			want: "zero Safe address",
		},
		{
			name: "zero hash",
			in:   withEntries(changesets.SafeHashApproval{ChainSelector: safeTestChainSel, SafeAddress: safeAddr}),
			want: "zero Safe transaction hash",
		},
		{name: "duplicate entry", in: withEntries(valid, valid), want: "duplicate entry"},
		{name: "cancel action", in: withAction(mcms_types.TimelockActionCancel), want: "cancel is not supported"},
		{name: "bypass action", in: withAction(mcms_types.TimelockActionBypass)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := cs.VerifyPreconditions(*e, tc.in)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
}
