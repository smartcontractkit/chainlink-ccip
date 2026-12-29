// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

/// forge-config: default.allow_internal_expect_revert = true

import {ICrossChainVerifierResolver} from "../../../interfaces/ICrossChainVerifierResolver.sol";
import {ICrossChainVerifierV1} from "../../../interfaces/ICrossChainVerifierV1.sol";
import {IOffRamp} from "../../../interfaces/IOffRamp.sol";

import {ReceiverPaymaster} from "../../../executor/ReceiverPaymaster.sol";
import {FinalityCodec} from "../../../libraries/FinalityCodec.sol";
import {Internal} from "../../../libraries/Internal.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {BaseTest} from "../../BaseTest.t.sol";
import {RouterFixture} from "../../RouterFixture.t.sol";
import {OffRampSetup} from "../../offRamp/OffRamp/OffRampSetup.t.sol";

contract ReceiverPaymasterOffRampTest is OffRampSetup, RouterFixture {
  address internal s_executor;
  address internal s_receiver;
  ReceiverPaymaster internal s_paymaster;
  bytes internal s_encodedMessage;
  bytes32 internal s_messageId;
  address[] internal s_ccvs;
  bytes[] internal s_verifierResults;

  function _setUpRouters() internal override(BaseTest, RouterFixture) {
    RouterFixture._setUpRouters();
  }

  function setUp() public virtual override(BaseTest, OffRampSetup) {
    super.setUp();

    s_executor = makeAddr("executor");
    s_receiver = makeAddr("receiver");
    s_paymaster = new ReceiverPaymaster(IOffRamp(address(s_offRamp)), 100 gwei);

    address[] memory executorsToAdd = new address[](1);
    executorsToAdd[0] = s_executor;
    s_paymaster.applyAllowedExecutorUpdates(new address[](0), executorsToAdd);
    vm.stopPrank();

    MessageV1Codec.MessageV1 memory message = MessageV1Codec.MessageV1({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR,
      destChainSelector: DEST_CHAIN_SELECTOR,
      messageNumber: 1,
      executionGasLimit: 400_000,
      ccipReceiveGasLimit: 0,
      finality: FinalityCodec.WAIT_FOR_FINALITY_FLAG,
      ccvAndExecutorHash: bytes32(0),
      onRampAddress: s_onRamp,
      offRampAddress: abi.encodePacked(address(s_offRamp)),
      sender: abi.encodePacked(makeAddr("sender")),
      receiver: abi.encodePacked(s_receiver),
      destBlob: "",
      tokenTransfer: new MessageV1Codec.TokenTransferV1[](0),
      data: ""
    });
    s_encodedMessage = MessageV1Codec._encodeMessageV1(message);
    s_messageId = keccak256(s_encodedMessage);
    s_ccvs = _arrayOf(s_defaultCCV);
    s_verifierResults = new bytes[](1);
    s_verifierResults[0] = abi.encode("mock verifier results");

    vm.mockCall(
      s_defaultCCV,
      abi.encodeWithSelector(
        ICrossChainVerifierResolver.getInboundImplementation.selector, abi.encode("mock verifier results")
      ),
      abi.encode(s_defaultCCV)
    );
    vm.mockCall(
      s_defaultCCV,
      abi.encodeCall(ICrossChainVerifierV1.verifyMessage, (message, s_messageId, abi.encode("mock verifier results"))),
      abi.encode(true)
    );

    vm.deal(s_receiver, 10 ether);
    vm.prank(s_receiver);
    s_paymaster.deposit{value: 1 ether}();
  }

  function test_execute_ThroughRealOffRamp() public {
    uint256 executorBalanceBefore = s_executor.balance;
    uint256 receiverBalanceBefore = s_paymaster.getReceiverBalance(s_receiver);

    vm.prank(s_executor);
    s_paymaster.execute(s_encodedMessage, s_ccvs, s_verifierResults, 0);

    assertEq(uint256(s_offRamp.getExecutionState(s_messageId)), uint256(Internal.MessageExecutionState.SUCCESS));
    assertGt(s_executor.balance, executorBalanceBefore);
    assertLt(s_paymaster.getReceiverBalance(s_receiver), receiverBalanceBefore);
    assertTrue(s_paymaster.isAttemptPaid(s_messageId));
  }
}
