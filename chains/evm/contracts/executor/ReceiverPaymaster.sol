// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {IOffRamp} from "../interfaces/IOffRamp.sol";

import {Internal} from "../libraries/Internal.sol";
import {MessageV1Codec} from "../libraries/MessageV1Codec.sol";

import {Ownable2StepMsgSender} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2StepMsgSender.sol";
import {ITypeAndVersion} from "@chainlink/contracts/src/v0.8/shared/interfaces/ITypeAndVersion.sol";
import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @title ReceiverPaymaster
/// @notice Destination-chain paymaster that lets an allowlisted executor execute a CCIP message through the normal
/// OffRamp `execute` interface while charging the destination execution gas to the receiver's prepaid native balance.
/// @dev The paymaster grants the receiver call effectively all remaining transaction gas (up to the 2^24 transaction gas
/// cap) so senders do not need to estimate destination receiver gas on source. At most one honest attempt per message
/// ID is sponsored. The paymaster reserves the full worst-case 2^24 transaction gas cost from the receiver before
/// calling the OffRamp, meters actual gas used, refunds the unused reservation, and pays the executor even if the
/// OffRamp call reverts after execution is attempted.
/// @dev Constants in this contract are calibrated against current gas costs. Revalidate them after gas repricing
/// forks (for example Glamsterdam proposals such as EIP-8037/EIP-8038) before deploying.
contract ReceiverPaymaster is ITypeAndVersion, Ownable2StepMsgSender {
  using EnumerableSet for EnumerableSet.AddressSet;

  error CalldataTooLarge(uint256 length, uint32 maxLength);
  error GasPriceTooHigh(uint256 gasPriceWei, uint256 maxGasPriceWei);
  error InsufficientGasForExecution(uint256 gasLeft, uint256 requiredGas);
  error InsufficientReceiverBalance(address receiver, uint256 balanceWei, uint256 requiredWei);
  error InsufficientReceiverBalanceForWithdrawal(address receiver, uint256 balanceWei, uint256 amountWei);
  error InvalidGasLimitOverride(uint32 messageGasLimit, uint32 gasLimitOverride);
  error InvalidMessageExecutionGasLimit(uint32 executionGasLimit, uint32 ccipReceiveGasLimit);
  error InvalidReceiver(bytes receiver);
  error InvalidVerifierResultsLength(uint256 ccvsLength, uint256 verifierResultsLength);
  error MessageAlreadyExecuted(bytes32 messageId);
  error MessageAlreadyPaid(bytes32 messageId);
  error NoPendingFees();
  error ReentrancyGuardReentrantCall();
  error UnauthorizedExecutor(address executor);
  error WithdrawalFailed(address receiver, uint256 amountWei);
  error ZeroAddressNotAllowed();
  error ZeroAmountNotAllowed();

  event AllowedExecutorAdded(address indexed executor);
  event AllowedExecutorRemoved(address indexed executor);
  event ExecutionAttempted(
    bytes32 indexed messageId,
    address indexed receiver,
    address indexed executor,
    bool executionSucceeded,
    uint256 chargeGas,
    uint256 feePaidWei
  );
  event ExecutorFeePaid(address indexed executor, uint256 amountWei);
  event ExecutorFeePending(address indexed executor, uint256 amountWei);
  event ExecutorFeeWithdrawn(address indexed executor, address indexed to, uint256 amountWei);
  event ReceiverDeposited(address indexed receiver, address indexed depositor, uint256 amountWei);
  event ReceiverMaxGasPriceSet(address indexed receiver, uint256 maxGasPriceWei);
  event ReceiverWithdrawal(address indexed receiver, address indexed to, uint256 amountWei);

  /// @notice EIP-7825 transaction gas limit cap (2^24). Execute transactions are expected to use this gas limit.
  /// @dev On EIP-8037 chains (Glamsterdam), keeping `tx.gas <= 2^24` keeps the state gas reservoir at zero, so state
  /// charges draw from `gas_left` and remain visible to `gasleft()`. With `tx.gas > 2^24`, excess gas moves into the
  /// state gas reservoir, state charges can bypass `gasleft()`, and refills can increase `gasleft()`.
  uint256 public constant MAX_EXECUTE_TX_GAS = 1 << 24;
  /// @notice Maximum size of calldata accepted by `execute`, bounding calldata-driven gas charges.
  uint32 public constant MAX_CALLDATA_BYTES = 32_768;
  /// @notice Safety gas kept back from the dynamic receiver gas override for OffRamp/CCV overhead variance.
  uint256 internal constant OFF_RAMP_GAS_SAFETY_BUFFER = 100_000;
  /// @notice Gas reserved for paymaster accounting and payout after calling the OffRamp.
  uint256 internal constant POST_CALL_GAS_RESERVE = 200_000;
  /// @notice Minimum gas that must remain after the OffRamp call to settle accounting and pay the executor.
  uint256 internal constant MIN_POST_CALL_GAS = 120_000;
  /// @notice Gas added to the metered charge to cover the payout and final accounting after metering.
  uint256 internal constant PAYOUT_GAS_OVERHEAD = 100_000;
  /// @notice Gas cap for pushing the executor payout. If it fails, funds are credited for pull withdrawal.
  uint256 internal constant PAYMENT_CALL_GAS_LIMIT = 30_000;

  string public constant override typeAndVersion = "ReceiverPaymaster 1.0.0";

  /// @notice The destination OffRamp that messages are executed through.
  IOffRamp public immutable i_offRamp;
  /// @notice Default maximum effective gas price a receiver is willing to pay, in wei per gas.
  uint256 public immutable i_defaultMaxGasPriceWei;

  /// @notice Reentrancy guard for value-moving entry points.
  bool private s_reentrancyGuardEntered;

  /// @notice Prepaid native balances held on behalf of receivers, in wei.
  mapping(address receiver => uint256 balanceWei) internal s_receiverBalances;
  /// @notice Optional receiver-specific maximum gas price overrides. Zero means use the default.
  mapping(address receiver => uint256 maxGasPriceWei) internal s_receiverMaxGasPriceWei;
  /// @notice Tracks whether a message has already consumed its sponsored attempt.
  mapping(bytes32 messageId => bool paid) internal s_paidAttempts;
  /// @notice Executor fees that could not be pushed and are available for pull withdrawal, in wei.
  mapping(address executor => uint256 pendingWei) internal s_pendingExecutorFees;

  /// @notice Allowlisted executor callers.
  EnumerableSet.AddressSet internal s_allowedExecutors;

  struct ExecutionParams {
    address receiver;
    bytes32 messageId;
    uint256 intrinsicGas;
    uint256 gasPrice;
    uint256 offRampGasBudget;
    uint32 offRampGasLimitOverride;
    uint256 reserveWei;
  }

  constructor(
    IOffRamp offRamp,
    uint256 defaultMaxGasPriceWei
  ) {
    if (address(offRamp) == address(0)) revert ZeroAddressNotAllowed();
    if (defaultMaxGasPriceWei == 0) revert ZeroAmountNotAllowed();

    i_offRamp = offRamp;
    i_defaultMaxGasPriceWei = defaultMaxGasPriceWei;
  }

  // ================================================================
  // │                         Execution                            │
  // ================================================================

  /// @notice Executes a message through the OffRamp, paying the executor from the receiver's prepaid balance.
  /// @param encodedMessage The encoded CCIP message being executed.
  /// @param ccvs The CCVs that attested to the message.
  /// @param verifierResults CCV-specific verification results.
  /// @param gasLimitOverride Optional destination callback gas lower-bound check. The paymaster automatically grants
  /// the maximum safe receiver gas limit; a non-zero value below the message's configured callback limit is rejected.
  /// @dev Same interface as `OffRamp.execute`. Reverts are caught after the OffRamp call so the executor is still paid
  /// for the attempted execution. Preconditions revert before the OffRamp call without charging the receiver.
  function execute(
    bytes calldata encodedMessage,
    address[] calldata ccvs,
    bytes[] calldata verifierResults,
    uint32 gasLimitOverride
  ) external {
    uint256 gasStart = gasleft();
    _nonReentrantEnter();

    if (!s_allowedExecutors.contains(msg.sender)) revert UnauthorizedExecutor(msg.sender);
    if (msg.data.length > MAX_CALLDATA_BYTES) revert CalldataTooLarge(msg.data.length, MAX_CALLDATA_BYTES);

    ExecutionParams memory params = _prepareExecution(encodedMessage, ccvs, verifierResults, gasLimitOverride);

    if (gasleft() < params.offRampGasBudget + MIN_POST_CALL_GAS) {
      revert InsufficientGasForExecution(gasleft(), params.offRampGasBudget + MIN_POST_CALL_GAS);
    }

    bool executionSucceeded =
      _callOffRamp(encodedMessage, ccvs, verifierResults, params.offRampGasLimitOverride, params.offRampGasBudget);

    // Meter and settle the actual charge. The OffRamp revert is deliberately swallowed so the executor payment below
    // still persists. Any excess reservation is returned to the receiver. Use a safe subtraction because EIP-8037
    // state gas refills can increase `gasleft()` during execution.
    uint256 elapsedGas = gasStart > gasleft() ? gasStart - gasleft() : 0;
    uint256 chargeGas = elapsedGas + params.intrinsicGas + PAYOUT_GAS_OVERHEAD;
    if (chargeGas > MAX_EXECUTE_TX_GAS) chargeGas = MAX_EXECUTE_TX_GAS;

    uint256 chargeWei = chargeGas * params.gasPrice;
    if (chargeWei > params.reserveWei) chargeWei = params.reserveWei;

    uint256 refundWei = params.reserveWei - chargeWei;
    if (refundWei != 0) {
      s_receiverBalances[params.receiver] += refundWei;
    }

    _payExecutor(msg.sender, chargeWei);

    s_reentrancyGuardEntered = false;

    emit ExecutionAttempted(params.messageId, params.receiver, msg.sender, executionSucceeded, chargeGas, chargeWei);
  }

  /// @notice Returns whether an executor would currently be able to pay for executing the message.
  /// @dev Intended as an offchain pre-check so honest executors avoid submitting transactions that would revert before
  /// the sponsored execution starts. Assumes the execute transaction uses the 2^24 gas cap.
  function canExecute(
    bytes calldata encodedMessage,
    address[] calldata ccvs,
    bytes[] calldata verifierResults,
    uint32 gasLimitOverride,
    uint256 gasPrice
  ) external view returns (bool canPay, uint256 maxFeeWei) {
    MessageV1Codec.MessageV1 memory message = MessageV1Codec._decodeMessageV1(encodedMessage);
    if (message.receiver.length != 20) return (false, 0);
    address receiver = address(bytes20(message.receiver));
    if (receiver == address(0)) return (false, 0);

    bytes32 messageId = keccak256(encodedMessage);
    if (s_paidAttempts[messageId]) return (false, 0);
    if (i_offRamp.getExecutionState(messageId) == uint8(Internal.MessageExecutionState.SUCCESS)) {
      return (false, 0);
    }
    if (ccvs.length != verifierResults.length) return (false, 0);
    if (gasLimitOverride != 0 && gasLimitOverride < message.ccipReceiveGasLimit) return (false, 0);
    if (message.executionGasLimit < message.ccipReceiveGasLimit) return (false, 0);
    if (gasPrice > _getMaxGasPrice(receiver)) return (false, 0);

    maxFeeWei = MAX_EXECUTE_TX_GAS * gasPrice;
    return (s_receiverBalances[receiver] >= maxFeeWei, maxFeeWei);
  }

  // ================================================================
  // │                          Balances                            │
  // ================================================================

  /// @notice Deposits native funds for the caller as a receiver. Deposited funds can only be withdrawn by the receiver.
  function deposit() external payable {
    _depositFor(msg.sender, msg.value);
  }

  /// @notice Deposits native funds for a receiver. Anyone may top up a receiver's balance.
  /// @param receiver The receiver whose balance is credited.
  function depositFor(
    address receiver
  ) external payable {
    _depositFor(receiver, msg.value);
  }

  /// @notice Withdraws native funds from the caller's own receiver balance.
  /// @param amountWei The amount to withdraw, in wei.
  function withdraw(
    uint256 amountWei
  ) external {
    _nonReentrantEnter();

    uint256 balanceWei = s_receiverBalances[msg.sender];
    if (balanceWei < amountWei) {
      revert InsufficientReceiverBalanceForWithdrawal(msg.sender, balanceWei, amountWei);
    }

    s_receiverBalances[msg.sender] = balanceWei - amountWei;

    (bool success,) = payable(msg.sender).call{value: amountWei}("");
    if (!success) revert WithdrawalFailed(msg.sender, amountWei);

    _nonReentrantExit();

    emit ReceiverWithdrawal(msg.sender, msg.sender, amountWei);
  }

  /// @notice Sets the maximum effective gas price the caller is willing to pay for its executions.
  /// @param maxGasPriceWei The maximum gas price in wei. Zero resets to the paymaster default.
  function setMaxGasPrice(
    uint256 maxGasPriceWei
  ) external {
    s_receiverMaxGasPriceWei[msg.sender] = maxGasPriceWei;
    emit ReceiverMaxGasPriceSet(msg.sender, maxGasPriceWei);
  }

  /// @notice Returns the receiver's effective maximum gas price, falling back to the paymaster default.
  /// @param receiver The receiver address.
  /// @return maxGasPriceWei The maximum gas price in wei.
  function getMaxGasPrice(
    address receiver
  ) external view returns (uint256 maxGasPriceWei) {
    return _getMaxGasPrice(receiver);
  }

  /// @notice Returns a receiver's prepaid balance.
  /// @param receiver The receiver address.
  /// @return balanceWei The balance in wei.
  function getReceiverBalance(
    address receiver
  ) external view returns (uint256 balanceWei) {
    return s_receiverBalances[receiver];
  }

  /// @notice Returns whether a message has consumed its sponsored attempt.
  /// @param messageId The CCIP message ID.
  /// @return paid Whether the message has already been paid for.
  function isAttemptPaid(
    bytes32 messageId
  ) external view returns (bool) {
    return s_paidAttempts[messageId];
  }

  // ================================================================
  // │                     Executor Fees                            │
  // ================================================================

  /// @notice Withdraws fees that could not be pushed to the caller as an executor.
  function withdrawExecutorFees() external {
    _nonReentrantEnter();

    uint256 pendingWei = s_pendingExecutorFees[msg.sender];
    if (pendingWei == 0) revert NoPendingFees();

    s_pendingExecutorFees[msg.sender] = 0;

    (bool success,) = payable(msg.sender).call{value: pendingWei}("");
    if (!success) revert WithdrawalFailed(msg.sender, pendingWei);

    _nonReentrantExit();

    emit ExecutorFeeWithdrawn(msg.sender, msg.sender, pendingWei);
  }

  /// @notice Returns the fees pending pull withdrawal for an executor.
  /// @param executor The executor address.
  /// @return pendingWei The pending amount in wei.
  function getPendingExecutorFees(
    address executor
  ) external view returns (uint256 pendingWei) {
    return s_pendingExecutorFees[executor];
  }

  /// @notice Updates the allowlisted executor callers.
  /// @param executorsToRemove Executors to remove from the allowlist.
  /// @param executorsToAdd Executors to add to the allowlist.
  function applyAllowedExecutorUpdates(
    address[] calldata executorsToRemove,
    address[] calldata executorsToAdd
  ) external onlyOwner {
    for (uint256 i = 0; i < executorsToRemove.length; ++i) {
      if (s_allowedExecutors.remove(executorsToRemove[i])) {
        emit AllowedExecutorRemoved(executorsToRemove[i]);
      }
    }

    for (uint256 i = 0; i < executorsToAdd.length; ++i) {
      address executor = executorsToAdd[i];
      if (executor == address(0)) revert ZeroAddressNotAllowed();
      if (s_allowedExecutors.add(executor)) {
        emit AllowedExecutorAdded(executor);
      }
    }
  }

  /// @notice Returns the allowlisted executor callers.
  /// @return executors The allowlisted executor addresses.
  function getAllowedExecutors() external view returns (address[] memory) {
    return s_allowedExecutors.values();
  }

  // ================================================================
  // │                       Internal Helpers                       │
  // ================================================================

  function _prepareExecution(
    bytes calldata encodedMessage,
    address[] calldata ccvs,
    bytes[] calldata verifierResults,
    uint32 gasLimitOverride
  ) internal returns (ExecutionParams memory params) {
    MessageV1Codec.MessageV1 memory message = MessageV1Codec._decodeMessageV1(encodedMessage);
    if (message.receiver.length != 20) revert InvalidReceiver(message.receiver);
    params.receiver = address(bytes20(message.receiver));
    if (params.receiver == address(0)) revert InvalidReceiver(message.receiver);

    params.messageId = keccak256(encodedMessage);
    if (s_paidAttempts[params.messageId]) revert MessageAlreadyPaid(params.messageId);
    if (i_offRamp.getExecutionState(params.messageId) == uint8(Internal.MessageExecutionState.SUCCESS)) {
      revert MessageAlreadyExecuted(params.messageId);
    }
    if (ccvs.length != verifierResults.length) {
      revert InvalidVerifierResultsLength(ccvs.length, verifierResults.length);
    }
    if (gasLimitOverride != 0 && gasLimitOverride < message.ccipReceiveGasLimit) {
      revert InvalidGasLimitOverride(message.ccipReceiveGasLimit, gasLimitOverride);
    }
    if (message.executionGasLimit < message.ccipReceiveGasLimit) {
      revert InvalidMessageExecutionGasLimit(message.executionGasLimit, message.ccipReceiveGasLimit);
    }

    params.intrinsicGas = _getIntrinsicGas();
    params.gasPrice = tx.gasprice;

    uint256 maxGasPrice = _getMaxGasPrice(params.receiver);
    if (params.gasPrice > maxGasPrice) revert GasPriceTooHigh(params.gasPrice, maxGasPrice);

    params.reserveWei = MAX_EXECUTE_TX_GAS * params.gasPrice;
    uint256 receiverBalance = s_receiverBalances[params.receiver];
    if (receiverBalance < params.reserveWei) {
      revert InsufficientReceiverBalance(params.receiver, receiverBalance, params.reserveWei);
    }

    // Reserve the full worst-case transaction gas cost and consume the one sponsored attempt before any external call.
    // This prevents a receiver callback from withdrawing reserved funds or re-entering to claim another attempt.
    s_receiverBalances[params.receiver] = receiverBalance - params.reserveWei;
    s_paidAttempts[params.messageId] = true;

    uint256 availableGas = gasleft();
    if (availableGas <= POST_CALL_GAS_RESERVE) {
      revert InsufficientGasForExecution(availableGas, POST_CALL_GAS_RESERVE + 1);
    }
    params.offRampGasBudget = availableGas - POST_CALL_GAS_RESERVE;

    uint256 nonCallbackGas = uint256(message.executionGasLimit) - uint256(message.ccipReceiveGasLimit);
    uint256 minRequiredGas = nonCallbackGas + message.ccipReceiveGasLimit + OFF_RAMP_GAS_SAFETY_BUFFER;
    if (params.offRampGasBudget < minRequiredGas) {
      revert InsufficientGasForExecution(params.offRampGasBudget, minRequiredGas);
    }

    uint256 maxCallbackGas = params.offRampGasBudget - nonCallbackGas - OFF_RAMP_GAS_SAFETY_BUFFER;
    if (maxCallbackGas > MAX_EXECUTE_TX_GAS) maxCallbackGas = MAX_EXECUTE_TX_GAS;
    if (maxCallbackGas < message.ccipReceiveGasLimit) {
      revert InsufficientGasForExecution(maxCallbackGas, message.ccipReceiveGasLimit);
    }
    params.offRampGasLimitOverride = uint32(maxCallbackGas);
  }

  function _callOffRamp(
    bytes calldata encodedMessage,
    address[] calldata ccvs,
    bytes[] calldata verifierResults,
    uint32 gasLimitOverride,
    uint256 gasLimit
  ) internal returns (bool success) {
    (success,) = address(i_offRamp).call{gas: gasLimit}(
      abi.encodeCall(IOffRamp.execute, (encodedMessage, ccvs, verifierResults, gasLimitOverride))
    );
  }

  function _depositFor(
    address receiver,
    uint256 amountWei
  ) internal {
    if (receiver == address(0)) revert ZeroAddressNotAllowed();
    if (amountWei == 0) revert ZeroAmountNotAllowed();

    s_receiverBalances[receiver] += amountWei;
    emit ReceiverDeposited(receiver, msg.sender, amountWei);
  }

  function _getIntrinsicGas() internal pure returns (uint256 intrinsicGas) {
    // Accounting for the transaction base cost plus calldata gas. Counting zero and non-zero bytes separately ensures
    // the receiver is not overcharged for zero padding while still reimbursing real calldata cost.
    // Note: EIP-2780 may change the intrinsic gas schedule; revisit this constant when deploying on such forks.
    intrinsicGas = 21_000;
    uint256 dataLength = msg.data.length;
    for (uint256 i = 0; i < dataLength; ++i) {
      intrinsicGas += msg.data[i] == bytes1(0) ? 4 : 16;
    }
  }

  function _getMaxGasPrice(
    address receiver
  ) internal view returns (uint256 maxGasPriceWei) {
    maxGasPriceWei = s_receiverMaxGasPriceWei[receiver];
    if (maxGasPriceWei == 0) {
      maxGasPriceWei = i_defaultMaxGasPriceWei;
    }
  }

  function _payExecutor(
    address executor,
    uint256 amountWei
  ) internal {
    if (amountWei == 0) return;

    (bool success,) = payable(executor).call{value: amountWei, gas: PAYMENT_CALL_GAS_LIMIT}("");
    if (success) {
      emit ExecutorFeePaid(executor, amountWei);
    } else {
      s_pendingExecutorFees[executor] += amountWei;
      emit ExecutorFeePending(executor, amountWei);
    }
  }

  function _nonReentrantEnter() internal {
    if (s_reentrancyGuardEntered) revert ReentrancyGuardReentrantCall();
    s_reentrancyGuardEntered = true;
  }

  function _nonReentrantExit() internal {
    s_reentrancyGuardEntered = false;
  }
}
