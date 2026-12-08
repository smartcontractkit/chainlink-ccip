// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
import {BaseVerifier} from "../../../ccvs/components/BaseVerifier.sol";
import {ECDSASignatureModule} from "../../../ccvs/components/ECDSASignatureModule.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {CommitteeVerifierSetup} from "./CommitteeVerifierSetup.t.sol";

contract CommitteeVerifier_verifyMessage is CommitteeVerifierSetup {
  /// @dev Builds the framed verifierResults for the single-scheme ECDSA combination:
  ///      `[versionTag:4][combination:32][segmentLength:4][segment]`.
  function _verifierResults(
    bytes memory signatures
  ) internal view returns (bytes memory) {
    bytes memory segment = abi.encodePacked(uint16(signatures.length), signatures);
    return abi.encodePacked(s_versionTag, s_combination, uint32(segment.length), segment);
  }

  function _signedResults(
    bytes32 messageHash
  ) internal view returns (bytes memory) {
    (bytes32 r, bytes32 s) = _signWithV27(PRIVATE_KEY_0, keccak256(bytes.concat(s_versionTag, messageHash)));
    return _verifierResults(abi.encodePacked(r, s));
  }

  function test_verifyMessage_SingleScheme() public view {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    s_committeeVerifier.verifyMessage(message, messageHash, _signedResults(messageHash));
  }

  function test_verifyMessage_ForwardCompatibilityWithExtraData() public view {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Trailing data after the combination's segments is ignored.
    bytes memory verifierResults =
      bytes.concat(_signedResults(messageHash), hex"0123456789012345678901234567890123456789012345678901234567890123");

    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  // Reverts

  function test_verifyMessage_RevertWhen_VerifierResultsTooShort() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, hex"0102");
  }

  function test_verifyMessage_RevertWhen_InvalidVerifierVersion() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    bytes4 badVersion = 0xDEADBEEF;
    bytes memory verifierResults = abi.encodePacked(badVersion, s_combination, uint32(0));

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidVerifierVersion.selector, badVersion));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_CombinationNotAllowed() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    bytes32 badCombination = bytes32(bytes4(0xDEADBEEF));
    bytes memory verifierResults = abi.encodePacked(s_versionTag, badCombination, uint32(0));

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.CombinationNotAllowed.selector, badCombination));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_SegmentLengthExceedsResults() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Claim a 100-byte segment but provide none.
    bytes memory verifierResults = abi.encodePacked(s_versionTag, s_combination, uint32(100));

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_EmptySegment() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Combination is allowed but its segment is empty; the ECDSA module rejects it.
    bytes memory verifierResults = abi.encodePacked(s_versionTag, s_combination, uint32(0));

    vm.expectRevert(abi.encodeWithSelector(ECDSASignatureModule.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_SignatureLengthExceedsSegment() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Segment claims 100 signature bytes but only provides 1.
    bytes memory segment = abi.encodePacked(uint16(100), hex"ab");
    bytes memory verifierResults = abi.encodePacked(s_versionTag, s_combination, uint32(segment.length), segment);

    vm.expectRevert(abi.encodeWithSelector(ECDSASignatureModule.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_SchemeHasNoModule() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Allow a combination whose scheme has no registered module.
    bytes4 orphanScheme = 0xAABBCCDD;
    bytes32 orphanCombination = bytes32(orphanScheme);
    CommitteeVerifier.VerifierCombinationArgs[] memory combinationArgs =
      new CommitteeVerifier.VerifierCombinationArgs[](1);
    combinationArgs[0] = CommitteeVerifier.VerifierCombinationArgs({combination: orphanCombination, allowed: true});
    s_committeeVerifier.applyVerifierCombinationUpdates(combinationArgs);

    bytes memory verifierResults = abi.encodePacked(s_versionTag, orphanCombination, uint32(0));

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.UnsupportedProofType.selector, orphanScheme));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_CursedByRMN() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // verifyMessage checks curse status using message.sourceChainSelector.
    _setMockRMNChainCurse(message.sourceChainSelector, true);

    vm.expectRevert(abi.encodeWithSelector(BaseVerifier.CursedByRMN.selector, message.sourceChainSelector));
    s_committeeVerifier.verifyMessage(message, messageHash, "");
  }
}
