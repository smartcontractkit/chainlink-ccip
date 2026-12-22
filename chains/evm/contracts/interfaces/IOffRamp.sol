// SPDX-License-Identifier: MIT
pragma solidity ^0.8.0;

interface IOffRamp {
  /// @notice Returns the current execution state of a message.
  function getExecutionState(
    bytes32 messageId
  ) external view returns (uint8);

  /// @notice Executes a message from a source chain.
  function execute(
    bytes calldata encodedMessage,
    address[] calldata ccvs,
    bytes[] calldata verifierResults,
    uint32 gasLimitOverride
  ) external;
}
