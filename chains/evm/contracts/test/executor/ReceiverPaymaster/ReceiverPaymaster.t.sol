// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {IOffRamp} from "../../../interfaces/IOffRamp.sol";

import {ReceiverPaymaster} from "../../../executor/ReceiverPaymaster.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {BaseTest} from "../../BaseTest.t.sol";

contract MockPaymasterOffRamp is IOffRamp {
  uint8 internal s_state;
  bool public sShouldRevert;
  bool public sBurnGas;
  uint256 public sExecuteCalls;
  uint32 public sLastGasLimitOverride;

  function setState(
    uint8 state
  ) external {
    s_state = state;
  }

  function setShouldRevert(
    bool shouldRevert
  ) external {
    sShouldRevert = shouldRevert;
  }

  function setBurnGas(
    bool burnGas
  ) external {
    sBurnGas = burnGas;
  }

  function getExecutionState(
    bytes32
  ) external view returns (uint8) {
    return s_state;
  }

  function execute(
    bytes calldata,
    address[] calldata,
    bytes[] calldata,
    uint32 gasLimitOverride
  ) external {
    sExecuteCalls++;
    sLastGasLimitOverride = gasLimitOverride;
    if (sBurnGas) {
      assembly {
        let ptr := mload(0x40)
        for {} gt(gas(), 10000) {} { mstore(ptr, gas()) }
      }
    }
    if (sShouldRevert) revert("mock revert");
    s_state = 2; // SUCCESS
  }
}

contract ReceiverPaymasterTest is BaseTest {
  uint256 internal constant DEFAULT_MAX_GAS_PRICE_WEI = 100 gwei;
  uint32 internal constant MESSAGE_EXECUTION_GAS_LIMIT = 200_000;
  uint256 internal constant INITIAL_DEPOSIT_WEI = 1 ether;

  address internal s_executor;
  address internal s_receiver;

  MockPaymasterOffRamp internal s_offRamp;
  ReceiverPaymaster internal s_paymaster;
  bytes internal s_encodedMessage;
  bytes32 internal s_messageId;
  address[] internal s_ccvs;
  bytes[] internal s_verifierResults;

  function setUp() public virtual override {
    super.setUp();

    s_executor = makeAddr("executor");
    s_receiver = makeAddr("receiver");

    s_offRamp = new MockPaymasterOffRamp();
    s_paymaster = new ReceiverPaymaster(IOffRamp(address(s_offRamp)), DEFAULT_MAX_GAS_PRICE_WEI);

    address[] memory executorsToAdd = new address[](1);
    executorsToAdd[0] = s_executor;
    s_paymaster.applyAllowedExecutorUpdates(new address[](0), executorsToAdd);
    vm.stopPrank();

    MessageV1Codec.MessageV1 memory message = MessageV1Codec.MessageV1({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR,
      destChainSelector: DEST_CHAIN_SELECTOR,
      messageNumber: 1,
      executionGasLimit: MESSAGE_EXECUTION_GAS_LIMIT,
      ccipReceiveGasLimit: 0,
      finality: bytes4(0),
      ccvAndExecutorHash: bytes32(0),
      onRampAddress: abi.encode(address(1)),
      offRampAddress: abi.encodePacked(address(s_offRamp)),
      sender: abi.encode(address(2)),
      receiver: abi.encodePacked(s_receiver),
      destBlob: "",
      tokenTransfer: new MessageV1Codec.TokenTransferV1[](0),
      data: ""
    });
    s_encodedMessage = MessageV1Codec._encodeMessageV1(message);
    s_messageId = keccak256(s_encodedMessage);

    s_ccvs = new address[](0);
    s_verifierResults = new bytes[](0);

    vm.deal(s_receiver, 10 ether);
    vm.prank(s_receiver);
    s_paymaster.deposit{value: INITIAL_DEPOSIT_WEI}();
  }

  function _execute() internal {
    vm.prank(s_executor);
    s_paymaster.execute(s_encodedMessage, s_ccvs, s_verifierResults, 0);
  }

  function test_execute_PaysExecutorFromReceiverBalance() public {
    uint256 executorBalanceBefore = s_executor.balance;
    uint256 receiverBalanceBefore = s_paymaster.getReceiverBalance(s_receiver);

    _execute();

    uint256 executorPaid = s_executor.balance - executorBalanceBefore;
    uint256 receiverBalanceAfter = s_paymaster.getReceiverBalance(s_receiver);

    assertEq(s_offRamp.sExecuteCalls(), 1);
    assertGt(s_offRamp.sLastGasLimitOverride(), 1_000_000);
    assertGt(executorPaid, 0);
    assertLt(receiverBalanceAfter, receiverBalanceBefore);
    assertEq(receiverBalanceBefore - receiverBalanceAfter, executorPaid);
    assertEq(address(s_paymaster).balance, receiverBalanceAfter);
    assertTrue(s_paymaster.isAttemptPaid(s_messageId));
  }

  function test_execute_SecondAttemptReverts() public {
    _execute();
    uint256 receiverBalanceAfterFirst = s_paymaster.getReceiverBalance(s_receiver);
    uint256 executorBalanceAfterFirst = s_executor.balance;

    vm.expectRevert(abi.encodeWithSelector(ReceiverPaymaster.MessageAlreadyPaid.selector, s_messageId));
    _execute();

    assertEq(s_paymaster.getReceiverBalance(s_receiver), receiverBalanceAfterFirst);
    assertEq(s_executor.balance, executorBalanceAfterFirst);
  }

  function test_execute_RevertWhen_UnauthorizedExecutor() public {
    vm.prank(STRANGER);
    vm.expectRevert(abi.encodeWithSelector(ReceiverPaymaster.UnauthorizedExecutor.selector, STRANGER));
    s_paymaster.execute(s_encodedMessage, s_ccvs, s_verifierResults, 0);
  }

  function test_execute_PaysExecutorEvenWhenOffRampReverts() public {
    s_offRamp.setShouldRevert(true);
    uint256 executorBalanceBefore = s_executor.balance;

    _execute();

    assertGt(s_executor.balance, executorBalanceBefore);
    assertTrue(s_paymaster.isAttemptPaid(s_messageId));
  }

  function test_execute_PaysExecutorWhenOffRampBurnsAllForwardedGasAndReverts() public {
    s_offRamp.setShouldRevert(true);
    s_offRamp.setBurnGas(true);
    uint256 executorBalanceBefore = s_executor.balance;
    uint256 receiverBalanceBefore = s_paymaster.getReceiverBalance(s_receiver);

    vm.prank(s_executor);
    s_paymaster.execute{gas: 2_000_000}(s_encodedMessage, s_ccvs, s_verifierResults, 0);

    assertGt(s_executor.balance, executorBalanceBefore);
    assertLt(s_paymaster.getReceiverBalance(s_receiver), receiverBalanceBefore);
    assertEq(
      address(s_paymaster).balance,
      s_paymaster.getReceiverBalance(s_receiver) + s_paymaster.getPendingExecutorFees(s_executor)
    );
  }

  function test_execute_RevertWhen_GasPriceTooHigh() public {
    vm.prank(s_receiver);
    s_paymaster.setMaxGasPrice(1);

    vm.expectRevert(abi.encodeWithSelector(ReceiverPaymaster.GasPriceTooHigh.selector, tx.gasprice, 1));
    _execute();
  }

  function test_execute_RevertWhen_InsufficientBalanceAndDoesNotMarkPaid() public {
    vm.prank(s_receiver);
    s_paymaster.withdraw(INITIAL_DEPOSIT_WEI);

    vm.expectRevert();
    _execute();
    assertFalse(s_paymaster.isAttemptPaid(s_messageId));
  }

  function test_execute_RevertWhen_MessageAlreadyExecuted() public {
    s_offRamp.setState(2); // SUCCESS
    uint256 receiverBalanceBefore = s_paymaster.getReceiverBalance(s_receiver);

    vm.expectRevert(abi.encodeWithSelector(ReceiverPaymaster.MessageAlreadyExecuted.selector, s_messageId));
    _execute();

    assertEq(s_paymaster.getReceiverBalance(s_receiver), receiverBalanceBefore);
  }

  function test_canExecute_ReflectsPayability() public view {
    (bool canPay, uint256 maxFeeWei) =
      s_paymaster.canExecute(s_encodedMessage, s_ccvs, s_verifierResults, 0, tx.gasprice);
    assertTrue(canPay);
    assertGt(maxFeeWei, 0);
  }

  function test_withdraw_OnlyAllowsReceiverToWithdrawOwnBalance() public {
    vm.prank(STRANGER);
    vm.expectRevert(
      abi.encodeWithSelector(ReceiverPaymaster.InsufficientReceiverBalanceForWithdrawal.selector, STRANGER, 0, 1)
    );
    s_paymaster.withdraw(1);

    uint256 receiverEthBefore = s_receiver.balance;
    vm.prank(s_receiver);
    s_paymaster.withdraw(INITIAL_DEPOSIT_WEI);

    assertEq(s_paymaster.getReceiverBalance(s_receiver), 0);
    assertEq(s_receiver.balance, receiverEthBefore + INITIAL_DEPOSIT_WEI);
  }

  function test_depositFor_CreditsReceiver() public {
    address otherReceiver = makeAddr("otherReceiver");
    vm.deal(STRANGER, 1 ether);
    vm.prank(STRANGER);
    s_paymaster.depositFor{value: 0.5 ether}(otherReceiver);

    assertEq(s_paymaster.getReceiverBalance(otherReceiver), 0.5 ether);
  }
}
