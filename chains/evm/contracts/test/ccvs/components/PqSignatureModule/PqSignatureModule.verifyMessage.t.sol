// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {PqSignatureModule} from "../../../../ccvs/components/PqSignatureModule.sol";
import {BaseTest} from "../../../BaseTest.t.sol";
import {PqSignatureModuleHelper} from "../../../helpers/PqSignatureModuleHelper.sol";
import {Ownable2Step} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2Step.sol";

contract PqSignatureModule_verifyMessage is BaseTest, PqSignatureModuleHelper {
  bytes4 internal constant PROOF_TYPE = 0x504F5354; // "POST"
  bytes4 internal constant VERSION = 0x00000001;
  bytes4 internal constant OTHER_VERSION = 0x00000002;
  uint256 internal constant TREE_HEIGHT = 4;
  uint256 internal constant SIGNER_COUNT = 3;
  uint8 internal constant THRESHOLD = 2;
  /// @dev Offset of the first Winternitz signature: header (proofType 4 + version 4 + count 2) + signerIndex 1 + leafIndex 4.
  uint256 internal constant WOTS_SIGNATURE_OFFSET = 15;

  PqSignatureModule internal s_module;
  KeyMaterial[] internal s_keyMaterials;

  function setUp() public override {
    super.setUp();

    s_module = new PqSignatureModule(TREE_HEIGHT, VERSION);

    bytes32[] memory roots = new bytes32[](SIGNER_COUNT);
    for (uint256 i; i < SIGNER_COUNT; ++i) {
      KeyMaterial memory km = keyGen(0x1234 + i, TREE_HEIGHT);
      s_keyMaterials.push(km);
      roots[i] = km.root;
    }

    PqSignatureModule.SignerConfigArgs[] memory configs = new PqSignatureModule.SignerConfigArgs[](1);
    configs[0] = PqSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, roots: roots, threshold: THRESHOLD
    });
    s_module.applySignerConfigUpdates(configs);
  }

  /// @dev Builds one signer's self-contained signature block. Each signer signs independently; only the digest is shared.
  function _signature(
    uint8 signerIndex,
    KeyMaterial storage km,
    uint32 leafIndex,
    bytes32 digest
  ) internal view returns (bytes memory) {
    return
      abi.encodePacked(signerIndex, leafIndex, signature(km.secrets[leafIndex], digest), authPath(km.tree, leafIndex));
  }

  function _proof(
    bytes32 messageHash,
    uint8[] memory signerIndices,
    uint32[] memory leafIndices
  ) internal view returns (bytes memory body) {
    bytes32 digest = keccak256(bytes.concat(PROOF_TYPE, VERSION, messageHash));
    for (uint256 i; i < signerIndices.length; ++i) {
      body = bytes.concat(body, _signature(signerIndices[i], s_keyMaterials[signerIndices[i]], leafIndices[i], digest));
    }
    return abi.encodePacked(PROOF_TYPE, VERSION, uint16(signerIndices.length), body);
  }

  function _pair(
    uint8 a,
    uint8 b
  ) internal pure returns (uint8[] memory indices) {
    indices = new uint8[](2);
    indices[0] = a;
    indices[1] = b;
  }

  function _leaves(
    uint32 a,
    uint32 b
  ) internal pure returns (uint32[] memory leaves) {
    leaves = new uint32[](2);
    leaves[0] = a;
    leaves[1] = b;
  }

  function test_verifyMessage_ThresholdMet() public view {
    bytes32 messageHash = keccak256("message");
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, _proof(messageHash, _pair(0, 1), _leaves(1, 2)));
  }

  function test_verifyMessage_DifferentSignerSubsets() public view {
    bytes32 messageHash = keccak256("message");
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, _proof(messageHash, _pair(1, 2), _leaves(3, 4)));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, _proof(messageHash, _pair(0, 2), _leaves(5, 6)));
  }

  function test_verifyMessage_MoreThanThreshold() public view {
    bytes32 messageHash = keccak256("message");

    uint8[] memory indices = new uint8[](3);
    indices[0] = 0;
    indices[1] = 1;
    indices[2] = 2;
    uint32[] memory leaves = new uint32[](3);
    leaves[0] = 7;
    leaves[1] = 8;
    leaves[2] = 9;

    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, _proof(messageHash, indices, leaves));
  }

  function test_getVersion() public view {
    assertEq(s_module.getVersion(), VERSION);
  }

  // Reverts

  function test_verifyMessage_RevertWhen_SourceNotConfigured() public {
    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(PqSignatureModule.SourceNotConfigured.selector, DEST_CHAIN_SELECTOR));
    s_module.verifyMessage(DEST_CHAIN_SELECTOR, messageHash, _proof(messageHash, _pair(0, 1), _leaves(0, 0)));
  }

  function test_verifyMessage_RevertWhen_WrongVersion() public {
    bytes32 messageHash = keccak256("message");
    bytes memory proof = _proof(messageHash, _pair(0, 1), _leaves(1, 2));
    // Overwrite the version field (bytes [4:8]) with a different revision.
    proof[7] = bytes1(uint8(0x02));

    vm.expectRevert(abi.encodeWithSelector(PqSignatureModule.InvalidVersion.selector, OTHER_VERSION));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, proof);
  }

  function test_verifyMessage_RevertWhen_BelowThreshold() public {
    bytes32 messageHash = keccak256("message");

    uint8[] memory indices = new uint8[](1);
    indices[0] = 0;
    uint32[] memory leaves = new uint32[](1);
    leaves[0] = 1;

    vm.expectRevert(PqSignatureModule.WrongNumberOfSignatures.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, _proof(messageHash, indices, leaves));
  }

  function test_verifyMessage_RevertWhen_DuplicateSigner() public {
    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(PqSignatureModule.DuplicateSigner.selector, 1));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, _proof(messageHash, _pair(1, 1), _leaves(1, 2)));
  }

  function test_verifyMessage_RevertWhen_InvalidSigner() public {
    bytes32 messageHash = keccak256("message");
    bytes32 digest = keccak256(bytes.concat(PROOF_TYPE, VERSION, messageHash));

    // Tag a valid signature with an out-of-range signer index; pad with a valid one to satisfy the threshold.
    bytes memory body =
      bytes.concat(_signature(3, s_keyMaterials[0], 1, digest), _signature(0, s_keyMaterials[0], 2, digest));
    bytes memory proof = abi.encodePacked(PROOF_TYPE, VERSION, uint16(2), body);

    vm.expectRevert(abi.encodeWithSelector(PqSignatureModule.InvalidSigner.selector, 3));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, proof);
  }

  function test_verifyMessage_RevertWhen_TamperedSignature() public {
    bytes32 messageHash = keccak256("message");
    bytes memory proof = _proof(messageHash, _pair(0, 1), _leaves(1, 2));

    // Flip a byte inside the first signer's Winternitz signature.
    uint256 offset = WOTS_SIGNATURE_OFFSET + 5;
    proof[offset] = bytes1(uint8(proof[offset]) ^ 0xFF);

    vm.expectRevert(PqSignatureModule.InvalidProof.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, proof);
  }

  function test_verifyMessage_RevertWhen_WrongMessage() public {
    bytes32 messageHash = keccak256("message");
    bytes memory proof = _proof(messageHash, _pair(0, 1), _leaves(1, 2));

    vm.expectRevert(PqSignatureModule.InvalidProof.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, keccak256("tampered"), proof);
  }

  function test_verifyMessage_RevertWhen_InvalidVerifierResults() public {
    vm.expectRevert(PqSignatureModule.InvalidVerifierResults.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, keccak256("message"), hex"0102");
  }

  // Config

  function test_applySignerConfigUpdates_RemovesConfig() public {
    PqSignatureModule.SignerConfigArgs[] memory configs = new PqSignatureModule.SignerConfigArgs[](1);
    configs[0] = PqSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, roots: new bytes32[](0), threshold: 0
    });
    s_module.applySignerConfigUpdates(configs);

    (bytes32[] memory roots, uint8 threshold) = s_module.getSignerConfig(SOURCE_CHAIN_SELECTOR);
    assertEq(roots.length, 0);
    assertEq(threshold, 0);

    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(PqSignatureModule.SourceNotConfigured.selector, SOURCE_CHAIN_SELECTOR));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, _proof(messageHash, _pair(0, 1), _leaves(1, 2)));
  }

  function test_applySignerConfigUpdates_RevertWhen_NotOwner() public {
    PqSignatureModule.SignerConfigArgs[] memory configs = new PqSignatureModule.SignerConfigArgs[](1);
    configs[0] = PqSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, roots: new bytes32[](1), threshold: 1
    });

    vm.stopPrank();
    vm.prank(STRANGER);
    vm.expectRevert(abi.encodeWithSelector(Ownable2Step.OnlyCallableByOwner.selector));
    s_module.applySignerConfigUpdates(configs);
  }

  function test_applySignerConfigUpdates_RevertWhen_ThresholdZero() public {
    PqSignatureModule.SignerConfigArgs[] memory configs = new PqSignatureModule.SignerConfigArgs[](1);
    configs[0] = PqSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, roots: new bytes32[](1), threshold: 0
    });

    vm.expectRevert(PqSignatureModule.InvalidSignerConfig.selector);
    s_module.applySignerConfigUpdates(configs);
  }

  function test_applySignerConfigUpdates_RevertWhen_ThresholdExceedsSigners() public {
    PqSignatureModule.SignerConfigArgs[] memory configs = new PqSignatureModule.SignerConfigArgs[](1);
    configs[0] = PqSignatureModule.SignerConfigArgs({
      sourceChainSelector: SOURCE_CHAIN_SELECTOR, roots: new bytes32[](1), threshold: 2
    });

    vm.expectRevert(PqSignatureModule.InvalidSignerConfig.selector);
    s_module.applySignerConfigUpdates(configs);
  }

  function test_constructor_RevertWhen_InvalidTreeHeight() public {
    vm.expectRevert(PqSignatureModule.InvalidTreeHeight.selector);
    new PqSignatureModule(0, VERSION);
  }

  function test_constructor_RevertWhen_ZeroVersion() public {
    vm.expectRevert(abi.encodeWithSelector(PqSignatureModule.InvalidVersion.selector, bytes4(0)));
    new PqSignatureModule(TREE_HEIGHT, bytes4(0));
  }
}
