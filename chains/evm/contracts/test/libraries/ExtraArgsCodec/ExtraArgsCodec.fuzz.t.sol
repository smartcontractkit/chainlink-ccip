// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ExtraArgsCodec} from "../../../libraries/ExtraArgsCodec.sol";
import {FinalityCodec} from "../../../libraries/FinalityCodec.sol";
import {BaseTest} from "../../BaseTest.t.sol";
import {ExtraArgsCodecHelper} from "../../helpers/ExtraArgsCodecHelpers.sol";

// forge-config: default.allow_internal_expect_revert = true
contract ExtraArgsCodec_fuzz is BaseTest {
  ExtraArgsCodecHelper internal s_helper;

  function setUp() public override {
    super.setUp();
    s_helper = new ExtraArgsCodecHelper();
  }

  function _bytesOfLen(
    uint256 len
  ) internal pure returns (bytes memory b) {
    b = new bytes(len);
    for (uint256 i = 0; i < len; i++) {
      b[i] = bytes1(uint8(uint256(keccak256(abi.encode(i)))));
    }
  }

  /// @dev Round-trip with fuzzed gasLimit, finality depth, executor and CCV arrays.
  function testFuzz_V3_RoundTrip(
    uint32 gasLimit,
    uint32 depth,
    address executor,
    uint8 numCcv,
    uint16 executorArgsLen
  ) public view {
    depth = uint32(bound(depth, 1, 1000));
    numCcv = uint8(bound(numCcv, 0, 5));
    executorArgsLen = uint16(bound(executorArgsLen, 0, 500));

    ExtraArgsCodec.GenericExtraArgsV3 memory args = ExtraArgsCodec.GenericExtraArgsV3({
      gasLimit: gasLimit,
      requestedFinalityConfig: FinalityCodec._encodeBlockDepth(uint16(depth)),
      ccvs: new address[](numCcv),
      ccvArgs: new bytes[](numCcv),
      executor: executor,
      executorArgs: _bytesOfLen(executorArgsLen),
      tokenReceiver: "",
      tokenArgs: ""
    });
    for (uint256 i = 0; i < numCcv; i++) {
      args.ccvs[i] = address(uint160(uint256(keccak256(abi.encode(i, "ccv")))));
      args.ccvArgs[i] = _bytesOfLen(4);
    }

    bytes memory encoded = ExtraArgsCodec._encodeGenericExtraArgsV3(args);
    ExtraArgsCodec.GenericExtraArgsV3 memory decoded = s_helper._decodeGenericExtraArgsV3(encoded);

    assertEq(decoded.gasLimit, gasLimit, "gasLimit mismatch");
    assertEq(decoded.requestedFinalityConfig, args.requestedFinalityConfig, "finality mismatch");
    assertEq(decoded.executor, executor, "executor mismatch");
    assertEq(keccak256(decoded.executorArgs), keccak256(args.executorArgs), "executorArgs mismatch");
    assertEq(decoded.ccvs.length, numCcv, "ccvs length mismatch");
    assertEq(decoded.ccvArgs.length, numCcv, "ccvArgs length mismatch");
    for (uint256 i = 0; i < numCcv; i++) {
      assertEq(decoded.ccvs[i], args.ccvs[i], "ccv mismatch");
      assertEq(keccak256(decoded.ccvArgs[i]), keccak256(args.ccvArgs[i]), "ccvArg mismatch");
    }
  }

  /// @dev Boundary: CCV array lengths at the uint8.max edge (250..255) must encode/decode
  ///      cleanly. Fuzz-bounded to the edge range so the case stays out of gas snapshots
  ///      while still pinning the length-prefix encoding boundary.
  function testFuzz_V3_CcvArray_AtUint8MaxBoundary(
    uint8 numCcv
  ) public view {
    numCcv = uint8(bound(numCcv, 250, 255));
    uint256 n = numCcv;
    ExtraArgsCodec.GenericExtraArgsV3 memory args = ExtraArgsCodec.GenericExtraArgsV3({
      gasLimit: GAS_LIMIT,
      requestedFinalityConfig: FinalityCodec._encodeBlockDepth(1),
      ccvs: new address[](n),
      ccvArgs: new bytes[](n),
      executor: address(0),
      executorArgs: "",
      tokenReceiver: "",
      tokenArgs: ""
    });
    for (uint256 i = 0; i < n; i++) {
      args.ccvs[i] = address(uint160(uint256(keccak256(abi.encode(i)))));
      args.ccvArgs[i] = "";
    }
    bytes memory encoded = ExtraArgsCodec._encodeGenericExtraArgsV3(args);
    ExtraArgsCodec.GenericExtraArgsV3 memory decoded = s_helper._decodeGenericExtraArgsV3(encoded);
    assertEq(decoded.ccvs.length, n, "ccvs length mismatch");
    assertEq(decoded.ccvArgs.length, n, "ccvArgs length mismatch");
  }

  /// @dev Random bytes must not panic the V3 decoder (out-of-bounds / div0 / overflow).
  function testFuzz_V3_DecodeRandomBytes_NoPanic(
    bytes memory input
  ) public view {
    try s_helper._decodeGenericExtraArgsV3(input) returns (
      ExtraArgsCodec.GenericExtraArgsV3 memory
    ) {
    // clean decode
    }
    catch (bytes memory reason) {
      _assertNotPanic(reason);
    }
  }

  function _assertNotPanic(
    bytes memory reason
  ) internal pure {
    if (reason.length >= 4) {
      bytes4 sel;
      assembly {
        // Keep the selector left-aligned: shr(224, ...) would read back 0x00000000
        // because the revert selector sits in the high 4 bytes of the data word.
        sel := and(mload(add(reason, 32)), 0xffffffff00000000000000000000000000000000000000000000000000000000)
      }
      assertTrue(sel != 0x4e487b71, "V3 decoder panicked - potential codec bug");
    }
  }
}
