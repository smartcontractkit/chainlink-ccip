// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

import {IVerifierModule} from "../../interfaces/IVerifierModule.sol";

import {IERC165} from "@openzeppelin/contracts@5.3.0/utils/introspection/IERC165.sol";

/// @notice Test module that reverts with the arguments it was called with, allowing callers to assert routing.
contract MockVerifierModule is IVerifierModule {
  error MockModuleCalled(uint64 sourceChainSelector, bytes32 messageHash, bytes4 proofType, bytes verifierResults);

  function verifyMessage(
    uint64 sourceChainSelector,
    bytes32 messageHash,
    bytes4 proofType,
    bytes calldata verifierResults
  ) external pure {
    revert MockModuleCalled(sourceChainSelector, messageHash, proofType, verifierResults);
  }

  function supportsInterface(
    bytes4 interfaceId
  ) external pure returns (bool) {
    return interfaceId == type(IVerifierModule).interfaceId || interfaceId == type(IERC165).interfaceId;
  }
}
