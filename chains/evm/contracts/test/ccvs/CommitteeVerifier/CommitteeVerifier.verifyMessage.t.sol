// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
import {BaseVerifier} from "../../../ccvs/components/BaseVerifier.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {CommitteeVerifierSetup} from "./CommitteeVerifierSetup.t.sol";

contract CommitteeVerifier_verifyMessage is CommitteeVerifierSetup {
  function test_verifyMessage_ExtractsSignatureLengthCorrectly() public view {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    (bytes32 r, bytes32 s) = _signWithV27(PRIVATE_KEY_0, keccak256(bytes.concat(s_versionTag, messageHash)));
    bytes memory verifierResults = abi.encodePacked(s_versionTag, uint16(64), r, s);

    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_ForwardCompatibilityWithExtraData() public view {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Extra data can be added to the verifierResults without it affecting the signature validation.
    bytes memory extraFutureData = hex"0123456789012345678901234567890123456789012345678901234567890123";

    (bytes32 r, bytes32 s) = _signWithV27(PRIVATE_KEY_0, keccak256(bytes.concat(s_versionTag, messageHash)));
    bytes memory verifierResults = abi.encodePacked(s_versionTag, uint16(64), r, s, extraFutureData);

    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  // Reverts

  function test_verifyMessage_RevertWhen_InvalidVerifierResults_MissingSignatureLength() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Registered proof type, but only 5 bytes total: too short to contain the signature length.
    bytes memory verifierResults = abi.encodePacked(s_versionTag, hex"05");

    // Should revert with InvalidVerifierResults when verifierResults is too short to contain the signature length.
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_ProofTypeTooShort() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Fewer than 4 bytes cannot carry a proof-type signal.
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, hex"010203");
  }

  function test_verifyMessage_RevertWhen_InvalidVerifierResults_SignatureLengthExceedsVerifierResults() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Set signature length to 100 but only provide 2 bytes of actual signature data.
    bytes memory verifierResults = abi.encodePacked(s_versionTag, uint16(100), hex"ab");

    // Should revert with InvalidVerifierResults when signature length exceeds available data.
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidVerifierResults.selector));
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  function test_verifyMessage_RevertWhen_UnknownProofType() public {
    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // Has expected length, but the leading proof type (0x01020304) is not registered.
    bytes memory verifierResults = hex"010203040506";

    // Should revert with UnsupportedProofType when the proof type is not registered.
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.UnsupportedProofType.selector, bytes4(0x01020304)));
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
