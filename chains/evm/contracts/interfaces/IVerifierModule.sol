// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

import {IERC165} from "@openzeppelin/contracts@5.3.0/utils/introspection/IERC165.sol";

/// @notice A pluggable proof-verification module.
/// @dev A module is agnostic to the verifier that hosts it: it only knows how to validate one specific proof
/// structure (e.g. an ECDSA signature quorum, a hash-based post-quantum scheme). The hosting verifier selects the
/// module by proof type and forwards only that module's segment of the verifierResults.
interface IVerifierModule is IERC165 {
  /// @notice Verifies the proof contained in `verifierResults` for the given message.
  /// @param sourceChainSelector The source chain selector of the message being verified.
  /// @param messageHash The hash of the message being verified.
  /// @param proofType The proof type the hosting verifier selected. The module must reject any proof type other than
  /// the one it was configured with.
  /// @param verifierResults The proof-specific segment, forwarded by the hosting verifier.
  function verifyMessage(
    uint64 sourceChainSelector,
    bytes32 messageHash,
    bytes4 proofType,
    bytes calldata verifierResults
  ) external view;
}
