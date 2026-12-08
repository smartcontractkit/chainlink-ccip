// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import {IERC165} from "@openzeppelin/contracts@5.3.0/utils/introspection/IERC165.sol";

/// @notice A pluggable proof-verification module.
/// @dev A module is agnostic to the verifier that hosts it: it only knows how to validate one specific proof
/// structure (e.g. an ECDSA signature quorum, a ZK proof, a light-client update). The hosting verifier routes
/// `verifierResults` to the correct module based on the proof-type signal carried in the leading bytes.
interface IVerifierModule is IERC165 {
  /// @notice Verifies the proof contained in `verifierResults` for the given message.
  /// @param sourceChainSelector The source chain selector of the message being verified.
  /// @param messageHash The hash of the message being verified.
  /// @param verifierResults The proof-specific data. Its leading bytes carry the proof-type signal used by the
  /// hosting verifier to route the call.
  function verifyMessage(
    uint64 sourceChainSelector,
    bytes32 messageHash,
    bytes calldata verifierResults
  ) external view;
}
