// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {SlhDsaSignatureModule} from "../../../../ccvs/components/SlhDsaSignatureModule.sol";
import {BaseTest} from "../../../BaseTest.t.sol";
import {Ownable2Step} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2Step.sol";

contract SlhDsaSignatureModule_verifyMessage is BaseTest {
  bytes4 internal constant PROOF_TYPE = 0x534C4831; // "SLH1"
  address internal constant PRECOMPILE = address(0x15);
  uint256 internal constant SIGNATURE_BYTES = 7856;
  uint8 internal constant THRESHOLD = 2;

  bytes32 internal constant KEY_0 = 0x5131f01c1f6ab6a560ec373fbb23ca0d24f165da09f991129cb7fbefa591bfdc;
  bytes32 internal constant KEY_1 = 0x1111111111111111111111111111111111111111111111111111111111111111;
  bytes32 internal constant KEY_2 = 0x2222222222222222222222222222222222222222222222222222222222222222;

  SlhDsaSignatureModule internal s_module;

  function setUp() public override {
    super.setUp();

    s_module = new SlhDsaSignatureModule(PRECOMPILE, PROOF_TYPE);

    bytes32[] memory keys = new bytes32[](3);
    keys[0] = KEY_0;
    keys[1] = KEY_1;
    keys[2] = KEY_2;

    SlhDsaSignatureModule.SignerConfigArgs[] memory configs = new SlhDsaSignatureModule.SignerConfigArgs[](1);
    configs[0] = SlhDsaSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKeys: keys, threshold: THRESHOLD
    });
    s_module.applySignerConfigUpdates(configs);
  }

  function _message(
    bytes32 messageHash
  ) internal pure returns (bytes memory) {
    return abi.encodePacked(PROOF_TYPE, messageHash);
  }

  /// @dev An opaque SLH-DSA-SHA2-128s-sized signature; the assumed precompile is mocked.
  function _signature() internal pure returns (bytes memory) {
    return new bytes(SIGNATURE_BYTES);
  }

  /// @dev Proof segment: `[count:2][signature_0]...[signature_{count-1}]`.
  function _proof(
    uint256 count
  ) internal pure returns (bytes memory proof) {
    proof = abi.encodePacked(uint16(count));
    for (uint256 i; i < count; ++i) {
      proof = bytes.concat(proof, _signature());
    }
  }

  function _mockVerify(
    bytes32 key,
    bytes32 messageHash,
    uint256 result
  ) internal {
    vm.mockCall(PRECOMPILE, abi.encodePacked(key, _signature(), _message(messageHash)), abi.encode(result));
  }

  function test_verifyMessage_ThresholdMet() public {
    bytes32 messageHash = keccak256("message");
    _mockVerify(KEY_0, messageHash, 1);
    _mockVerify(KEY_1, messageHash, 1);

    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, _proof(2));
  }

  function test_verifyMessage_MoreThanThreshold() public {
    bytes32 messageHash = keccak256("message");
    _mockVerify(KEY_0, messageHash, 1);
    _mockVerify(KEY_1, messageHash, 1);

    // Three signatures provided; only the first `threshold` are verified.
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, _proof(3));
  }

  function test_getProofType() public view {
    assertEq(s_module.getProofType(), PROOF_TYPE);
  }

  function test_getPrecompile() public view {
    assertEq(s_module.getPrecompile(), PRECOMPILE);
  }

  // Reverts

  function test_verifyMessage_RevertWhen_InvalidProof() public {
    bytes32 messageHash = keccak256("message");
    _mockVerify(KEY_0, messageHash, 1);
    _mockVerify(KEY_1, messageHash, 0);

    vm.expectRevert(SlhDsaSignatureModule.InvalidProof.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, _proof(2));
  }

  function test_verifyMessage_RevertWhen_BelowThreshold() public {
    bytes32 messageHash = keccak256("message");

    vm.expectRevert(SlhDsaSignatureModule.WrongNumberOfSignatures.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, _proof(1));
  }

  function test_verifyMessage_RevertWhen_InvalidSignatureLength() public {
    bytes32 messageHash = keccak256("message");

    // A signature one byte too long: without an exact-length check this would shift the message.
    bytes memory proof = abi.encodePacked(uint16(2), _signature(), _signature(), hex"00");

    vm.expectRevert(SlhDsaSignatureModule.InvalidVerifierResults.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, proof);
  }

  function test_verifyMessage_RevertWhen_SourceNotConfigured() public {
    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(SlhDsaSignatureModule.SourceNotConfigured.selector, DEST_CHAIN_SELECTOR));
    s_module.verifyMessage(DEST_CHAIN_SELECTOR, messageHash, PROOF_TYPE, _proof(2));
  }

  function test_verifyMessage_RevertWhen_WrongProofType() public {
    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(SlhDsaSignatureModule.InvalidProofType.selector, bytes4(0xDEADBEEF)));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, bytes4(0xDEADBEEF), _proof(2));
  }

  // Config

  function test_applySignerConfigUpdates_RemovesConfig() public {
    SlhDsaSignatureModule.SignerConfigArgs[] memory configs = new SlhDsaSignatureModule.SignerConfigArgs[](1);
    configs[0] = SlhDsaSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKeys: new bytes32[](0), threshold: 0
    });
    s_module.applySignerConfigUpdates(configs);

    (bytes32[] memory publicKeys, uint8 threshold) = s_module.getSignerConfig(SOURCE_CHAIN_SELECTOR);
    assertEq(publicKeys.length, 0);
    assertEq(threshold, 0);

    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(SlhDsaSignatureModule.SourceNotConfigured.selector, SOURCE_CHAIN_SELECTOR));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, _proof(2));
  }

  function test_applySignerConfigUpdates_RevertWhen_DuplicateKeys() public {
    bytes32[] memory keys = new bytes32[](2);
    keys[0] = KEY_0;
    keys[1] = KEY_0;

    SlhDsaSignatureModule.SignerConfigArgs[] memory configs = new SlhDsaSignatureModule.SignerConfigArgs[](1);
    configs[0] = SlhDsaSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKeys: keys, threshold: 2
    });

    vm.expectRevert(SlhDsaSignatureModule.InvalidSignerConfig.selector);
    s_module.applySignerConfigUpdates(configs);
  }

  function test_applySignerConfigUpdates_RevertWhen_ThresholdExceedsSigners() public {
    bytes32[] memory keys = new bytes32[](1);
    keys[0] = KEY_0;

    SlhDsaSignatureModule.SignerConfigArgs[] memory configs = new SlhDsaSignatureModule.SignerConfigArgs[](1);
    configs[0] = SlhDsaSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKeys: keys, threshold: 2
    });

    vm.expectRevert(SlhDsaSignatureModule.InvalidSignerConfig.selector);
    s_module.applySignerConfigUpdates(configs);
  }

  function test_applySignerConfigUpdates_RevertWhen_NotOwner() public {
    SlhDsaSignatureModule.SignerConfigArgs[] memory configs = new SlhDsaSignatureModule.SignerConfigArgs[](1);
    configs[0] = SlhDsaSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKeys: new bytes32[](1), threshold: 1
    });

    vm.stopPrank();
    vm.prank(STRANGER);
    vm.expectRevert(abi.encodeWithSelector(Ownable2Step.OnlyCallableByOwner.selector));
    s_module.applySignerConfigUpdates(configs);
  }
}
