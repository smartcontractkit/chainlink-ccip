// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {MessageV1CodecSetup} from "./MessageV1CodecSetup.t.sol";

/// @title MessageV1Codec fuzz tests
/// @notice Round-trip correctness, re-encode stability and random-byte robustness
///         (no-panic). Complements the unit-seeded tests in this directory, which
///         only cover fixed fixtures.
contract MessageV1Codec_fuzz is MessageV1CodecSetup {
  /// @dev encode -> decode must return a deep-equal message. Fuzzes the scalar
  ///      message fields plus the token amount.
  function testFuzz_RoundTripMessage(
    uint64 messageNumber,
    uint64 sourceSelector,
    uint64 destSelector,
    uint256 amount
  ) public view {
    MessageV1Codec.MessageV1 memory messageV1 = _createBasicMessage();
    messageV1.messageNumber = messageNumber;
    messageV1.sourceChainSelector = sourceSelector;
    messageV1.destChainSelector = destSelector;
    messageV1.tokenTransfer = new MessageV1Codec.TokenTransferV1[](1);
    messageV1.tokenTransfer[0] = _createBasicTokenTransfer();
    messageV1.tokenTransfer[0].amount = amount;

    bytes memory encoded = s_helper.encodeMessageV1(messageV1);
    MessageV1Codec.MessageV1 memory decoded = s_helper.decodeMessageV1(encoded);

    // Explicit assertions on the fuzzed fields (belt & braces on top of deep-equal).
    assertEq(decoded.messageNumber, messageNumber, "messageNumber mismatch");
    assertEq(decoded.sourceChainSelector, sourceSelector, "sourceChainSelector mismatch");
    assertEq(decoded.destChainSelector, destSelector, "destChainSelector mismatch");
    assertEq(decoded.tokenTransfer.length, 1, "tokenTransfer length mismatch");
    assertEq(decoded.tokenTransfer[0].amount, amount, "token amount mismatch");
    _assertMessageEqual(messageV1, decoded);
  }

  /// @dev Re-encoding a decoded message must be byte-identical (canonical form stability).
  function testFuzz_ReEncodeStability(
    uint256 amount
  ) public view {
    MessageV1Codec.MessageV1 memory messageV1 = _createBasicMessage();
    messageV1.tokenTransfer = new MessageV1Codec.TokenTransferV1[](1);
    messageV1.tokenTransfer[0] = _createBasicTokenTransfer();
    messageV1.tokenTransfer[0].amount = amount;

    bytes memory enc1 = s_helper.encodeMessageV1(messageV1);
    MessageV1Codec.MessageV1 memory decoded = s_helper.decodeMessageV1(enc1);
    bytes memory enc2 = s_helper.encodeMessageV1(decoded);
    assertEq(keccak256(enc1), keccak256(enc2), "re-encode not byte-identical");
  }

  /// @dev The v1 protocol allows exactly 0 or 1 token transfers
  ///      (MAX_NUMBER_OF_TOKENS = 1, see ENCODING_INVARIANTS.md INV-MSG-4).
  ///      Both legal shapes must round-trip exactly.
  function testFuzz_RoundTripTokenTransferCount(
    uint8 numTokens,
    uint256 amount0,
    uint256 amount1
  ) public view {
    numTokens = uint8(bound(numTokens, 0, 1));
    MessageV1Codec.MessageV1 memory messageV1 = _createBasicMessage();
    messageV1.tokenTransfer = new MessageV1Codec.TokenTransferV1[](numTokens);
    for (uint256 i = 0; i < numTokens; i++) {
      messageV1.tokenTransfer[i] = _createBasicTokenTransfer();
      messageV1.tokenTransfer[i].amount = i == 0 ? amount0 : amount1;
    }

    bytes memory encoded = s_helper.encodeMessageV1(messageV1);
    MessageV1Codec.MessageV1 memory decoded = s_helper.decodeMessageV1(encoded);
    _assertMessageEqual(messageV1, decoded);
  }

  /// @dev Random bytes: decode must succeed (returning a valid message) or revert with a
  ///      clean custom error - never a Panic (out-of-bounds / div-by-zero / arithmetic
  ///      overflow). This is the classic codec-robustness invariant.
  function testFuzz_DecodeRandomBytes_NoPanic(
    bytes memory input
  ) public view {
    try s_helper.decodeMessageV1(input) returns (
      MessageV1Codec.MessageV1 memory
    ) {
    // Decoded cleanly; presence of a clean return is the pass condition.
    }
    catch (bytes memory reason) {
      _assertNotPanic(reason);
    }
  }

  function _selector(
    bytes memory reason
  ) internal pure returns (bytes4) {
    bytes4 sel;
    assembly {
      // Keep the selector left-aligned: the canonical bytes4 form is the
      // upper 4 bytes of the first data word. shr(224, ...) would
      // right-align it and read back as 0x00000000.
      sel := and(mload(add(reason, 32)), 0xffffffff00000000000000000000000000000000000000000000000000000000)
    }
    return sel;
  }

  /// @dev Negative control: the encoder must REJECT >1 token transfers with the
  ///      documented custom error InvalidDataLength(ENCODE_TOKEN_TRANSFER_ARRAY_LENGTH),
  ///      never silently dropping tokens[1..] and never panicking.
  function testFuzz_EncodeRejectsTooManyTokenTransfers(
    uint8 numTokens
  ) public view {
    numTokens = uint8(bound(numTokens, 2, 8));
    MessageV1Codec.MessageV1 memory messageV1 = _createBasicMessage();
    messageV1.tokenTransfer = new MessageV1Codec.TokenTransferV1[](numTokens);
    for (uint256 i = 0; i < numTokens; i++) {
      messageV1.tokenTransfer[i] = _createBasicTokenTransfer();
    }

    try s_helper.encodeMessageV1(messageV1) {
      revert("encoder accepted > MAX_NUMBER_OF_TOKENS transfers");
    } catch (bytes memory reason) {
      _assertNotPanic(reason);
      assertEq(_selector(reason), MessageV1Codec.InvalidDataLength.selector, "expected InvalidDataLength custom error");
    }
  }

  function _assertNotPanic(
    bytes memory reason
  ) internal pure {
    if (reason.length >= 4) {
      assertTrue(_selector(reason) != 0x4e487b71, "codec panicked (Panic selector) - potential codec bug");
    }
  }
}
