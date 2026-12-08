// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {SlhDsaSignatureModule} from "../../../../ccvs/components/SlhDsaSignatureModule.sol";
import {BaseTest} from "../../../BaseTest.t.sol";
import {Ownable2Step} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2Step.sol";

contract SlhDsaSignatureModule_verifyMessage is BaseTest {
  bytes4 internal constant PROOF_TYPE = 0x534C4831; // "SLH1"
  bytes internal constant PUBLIC_KEY = hex"5131f01c1f6ab6a560ec373fbb23ca0d24f165da09f991129cb7fbefa591bfdc";
  bytes internal constant SIGNATURE = hex"deadbeefcafe"; // opaque; the assumed precompile is mocked

  SlhDsaSignatureModule internal s_module;

  function setUp() public override {
    super.setUp();

    s_module = new SlhDsaSignatureModule(PROOF_TYPE);

    SlhDsaSignatureModule.PublicKeyConfig[] memory configs = new SlhDsaSignatureModule.PublicKeyConfig[](1);
    configs[0] =
      SlhDsaSignatureModule.PublicKeyConfig({sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKey: PUBLIC_KEY});
    s_module.applyPublicKeyUpdates(configs);
  }

  function _message(
    bytes32 messageHash
  ) internal pure returns (bytes memory) {
    return abi.encodePacked(PROOF_TYPE, messageHash);
  }

  /// @dev EIP-8800 input: `publicKey ++ signature ++ message`.
  function _precompileInput(
    bytes32 messageHash
  ) internal pure returns (bytes memory) {
    return abi.encodePacked(PUBLIC_KEY, SIGNATURE, _message(messageHash));
  }

  function _mockPrecompile(
    bytes32 messageHash,
    uint256 result
  ) internal {
    vm.mockCall(s_module.SLH_DSA_SHA2_128S_PRECOMPILE(), _precompileInput(messageHash), abi.encode(result));
  }

  function test_verifyMessage_Valid() public {
    bytes32 messageHash = keccak256("message");
    _mockPrecompile(messageHash, 1);

    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, SIGNATURE);
  }

  function test_verifyMessage_RevertWhen_InvalidProof() public {
    bytes32 messageHash = keccak256("message");
    _mockPrecompile(messageHash, 0);

    vm.expectRevert(SlhDsaSignatureModule.InvalidProof.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, SIGNATURE);
  }

  function test_verifyMessage_RevertWhen_UnexpectedReturnWord() public {
    bytes32 messageHash = keccak256("message");
    _mockPrecompile(messageHash, 2);

    vm.expectRevert(SlhDsaSignatureModule.InvalidProof.selector);
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, SIGNATURE);
  }

  function test_verifyMessage_RevertWhen_SourceNotConfigured() public {
    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(SlhDsaSignatureModule.SourceNotConfigured.selector, DEST_CHAIN_SELECTOR));
    s_module.verifyMessage(DEST_CHAIN_SELECTOR, messageHash, PROOF_TYPE, SIGNATURE);
  }

  function test_getProofType() public view {
    assertEq(s_module.getProofType(), PROOF_TYPE);
  }

  // Config

  function test_applyPublicKeyUpdates_RemovesKey() public {
    SlhDsaSignatureModule.PublicKeyConfig[] memory configs = new SlhDsaSignatureModule.PublicKeyConfig[](1);
    configs[0] = SlhDsaSignatureModule.PublicKeyConfig({sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKey: ""});
    s_module.applyPublicKeyUpdates(configs);

    assertEq(s_module.getPublicKey(SOURCE_CHAIN_SELECTOR).length, 0);

    bytes32 messageHash = keccak256("message");
    vm.expectRevert(abi.encodeWithSelector(SlhDsaSignatureModule.SourceNotConfigured.selector, SOURCE_CHAIN_SELECTOR));
    s_module.verifyMessage(SOURCE_CHAIN_SELECTOR, messageHash, PROOF_TYPE, SIGNATURE);
  }

  function test_applyPublicKeyUpdates_RevertWhen_NotOwner() public {
    SlhDsaSignatureModule.PublicKeyConfig[] memory configs = new SlhDsaSignatureModule.PublicKeyConfig[](1);
    configs[0] =
      SlhDsaSignatureModule.PublicKeyConfig({sourceChainSelector: SOURCE_CHAIN_SELECTOR, publicKey: PUBLIC_KEY});

    vm.stopPrank();
    vm.prank(STRANGER);
    vm.expectRevert(abi.encodeWithSelector(Ownable2Step.OnlyCallableByOwner.selector));
    s_module.applyPublicKeyUpdates(configs);
  }
}
