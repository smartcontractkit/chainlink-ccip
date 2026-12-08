// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
import {IVerifierModule} from "../../../interfaces/IVerifierModule.sol";
import {MessageV1Codec} from "../../../libraries/MessageV1Codec.sol";
import {MockVerifierModule} from "../../mocks/MockVerifierModule.sol";
import {CommitteeVerifierSetup} from "./CommitteeVerifierSetup.t.sol";
import {Ownable2Step} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2Step.sol";

contract CommitteeVerifier_applyVerifierModuleUpdates is CommitteeVerifierSetup {
  bytes4 internal constant MOCK_PROOF_TYPE = 0xAABBCCDD;
  bytes4 internal constant HIGH_PROOF_TYPE = 0xFFFFFFFF;
  bytes4 internal constant UNKNOWN_PROOF_TYPE = 0x01020304;

  function _registerMockModule(
    bytes4 proofType
  ) internal returns (MockVerifierModule mock) {
    mock = new MockVerifierModule();

    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: proofType, module: IVerifierModule(address(mock))});
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function _removeModule(
    bytes4 proofType
  ) internal {
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: proofType, module: IVerifierModule(address(0))});
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function _setCombination(
    bytes32 combination,
    bool allowed
  ) internal {
    CommitteeVerifier.VerifierCombinationArgs[] memory args = new CommitteeVerifier.VerifierCombinationArgs[](1);
    args[0] = CommitteeVerifier.VerifierCombinationArgs({combination: combination, allowed: allowed});
    s_committeeVerifier.applyVerifierCombinationUpdates(args);
  }

  /// @dev Packs scheme ids in order into a combination, left-aligned. Callers must pass ascending ids.
  function _pack(
    bytes4[] memory schemes
  ) internal pure returns (bytes32 combination) {
    for (uint256 i; i < schemes.length; ++i) {
      combination |= bytes32(schemes[i]) >> (i * 32);
    }
  }

  // Registry

  function test_getAllVerifierModules_ReturnsModules() public view {
    assertEq(s_committeeVerifier.getVerifierModule(VERSION_TAG_V2_0_0), address(s_ecdsaModule));

    CommitteeVerifier.VerifierModuleArgs[] memory modules = s_committeeVerifier.getAllVerifierModules();

    assertEq(modules.length, 1);
    assertEq(modules[0].proofType, VERSION_TAG_V2_0_0);
  }

  function test_getAllowedCombinations_ReturnsCombinationsAndPreferred() public view {
    (bytes32[] memory combinations, bytes32 preferredCombination) = s_committeeVerifier.getAllowedCombinations();

    assertEq(combinations.length, 1);
    assertEq(combinations[0], s_combination);
    assertEq(preferredCombination, s_combination);
  }

  function test_applyVerifierModuleUpdates_AddsAndRemovesModule() public {
    MockVerifierModule mock = _registerMockModule(MOCK_PROOF_TYPE);

    assertEq(s_committeeVerifier.getVerifierModule(MOCK_PROOF_TYPE), address(mock));
    CommitteeVerifier.VerifierModuleArgs[] memory modules = s_committeeVerifier.getAllVerifierModules();
    assertEq(modules.length, 2);

    _removeModule(MOCK_PROOF_TYPE);

    assertEq(s_committeeVerifier.getVerifierModule(MOCK_PROOF_TYPE), address(0));
    modules = s_committeeVerifier.getAllVerifierModules();
    assertEq(modules.length, 1);
  }

  // Combinations

  function test_applyVerifierCombinationUpdates_AddsAndRemoves() public {
    bytes4[] memory schemes = new bytes4[](1);
    schemes[0] = MOCK_PROOF_TYPE;
    bytes32 combination = _pack(schemes);

    _setCombination(combination, true);
    assertTrue(s_committeeVerifier.isCombinationAllowed(combination));
    (bytes32[] memory combinations,) = s_committeeVerifier.getAllowedCombinations();
    assertEq(combinations.length, 2);

    _setCombination(combination, false);
    assertFalse(s_committeeVerifier.isCombinationAllowed(combination));
    (combinations,) = s_committeeVerifier.getAllowedCombinations();
    assertEq(combinations.length, 1);
  }

  function test_applyVerifierCombinationUpdates_AddsMultiSchemeCombination() public {
    bytes4[] memory schemes = new bytes4[](2);
    schemes[0] = VERSION_TAG_V2_0_0;
    schemes[1] = HIGH_PROOF_TYPE;
    bytes32 combination = _pack(schemes);

    _setCombination(combination, true);

    assertTrue(s_committeeVerifier.isCombinationAllowed(combination));
  }

  function test_setPreferredCombination_UpdatesAndEmits() public {
    bytes4[] memory schemes = new bytes4[](1);
    schemes[0] = MOCK_PROOF_TYPE;
    bytes32 combination = _pack(schemes);
    _setCombination(combination, true);

    vm.expectEmit();
    emit CommitteeVerifier.PreferredCombinationSet(combination);
    s_committeeVerifier.setPreferredCombination(combination);

    (, bytes32 preferredCombination) = s_committeeVerifier.getAllowedCombinations();
    assertEq(preferredCombination, combination);
  }

  // Multi-protocol routing

  function test_verifyMessage_RoutesAcrossSchemesInOrder() public {
    _registerMockModule(HIGH_PROOF_TYPE);

    bytes4[] memory schemes = new bytes4[](2);
    schemes[0] = VERSION_TAG_V2_0_0;
    schemes[1] = HIGH_PROOF_TYPE;
    bytes32 combination = _pack(schemes);
    _setCombination(combination, true);

    (MessageV1Codec.MessageV1 memory message,) = _generateBasicMessageV1();
    bytes32 messageHash = _generateMessageHash(message);

    // ECDSA segment: a valid single signature.
    (bytes32 r, bytes32 s) = _signWithV27(PRIVATE_KEY_0, keccak256(bytes.concat(s_versionTag, messageHash)));
    bytes memory ecdsaSegment = abi.encodePacked(uint16(64), r, s);
    // Mock segment: arbitrary bytes; the mock reverts with the args it received.
    bytes memory mockSegment = hex"deadbeef";

    bytes memory verifierResults = abi.encodePacked(
      s_versionTag, combination, uint32(ecdsaSegment.length), ecdsaSegment, uint32(mockSegment.length), mockSegment
    );

    // The ECDSA segment is verified first, then the mock module receives only its own segment and proof type.
    vm.expectRevert(
      abi.encodeWithSelector(
        MockVerifierModule.MockModuleCalled.selector,
        message.sourceChainSelector,
        messageHash,
        HIGH_PROOF_TYPE,
        mockSegment
      )
    );
    s_committeeVerifier.verifyMessage(message, messageHash, verifierResults);
  }

  // Reverts

  function test_applyVerifierModuleUpdates_RevertWhen_NotOwner() public {
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: MOCK_PROOF_TYPE, module: IVerifierModule(address(0x1))});

    vm.stopPrank();
    vm.prank(makeAddr("notOwner"));
    vm.expectRevert(abi.encodeWithSelector(Ownable2Step.OnlyCallableByOwner.selector));
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function test_applyVerifierModuleUpdates_RevertWhen_ZeroProofType() public {
    CommitteeVerifier.VerifierModuleArgs[] memory args = new CommitteeVerifier.VerifierModuleArgs[](1);
    args[0] = CommitteeVerifier.VerifierModuleArgs({proofType: bytes4(0), module: IVerifierModule(address(0x1))});

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidProofType.selector, bytes4(0)));
    s_committeeVerifier.applyVerifierModuleUpdates(args);
  }

  function test_applyVerifierModuleUpdates_RevertWhen_ProofTypeInUse() public {
    // The ECDSA proof type is referenced by the allowed single-scheme combination.
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.CannotRemoveProofTypeInUse.selector, VERSION_TAG_V2_0_0));
    _removeModule(VERSION_TAG_V2_0_0);
  }

  function test_applyVerifierCombinationUpdates_RevertWhen_NotOwner() public {
    bytes4[] memory schemes = new bytes4[](1);
    schemes[0] = MOCK_PROOF_TYPE;
    bytes32 combination = _pack(schemes);

    CommitteeVerifier.VerifierCombinationArgs[] memory args = new CommitteeVerifier.VerifierCombinationArgs[](1);
    args[0] = CommitteeVerifier.VerifierCombinationArgs({combination: combination, allowed: true});

    vm.stopPrank();
    vm.prank(makeAddr("notOwner"));
    vm.expectRevert(abi.encodeWithSelector(Ownable2Step.OnlyCallableByOwner.selector));
    s_committeeVerifier.applyVerifierCombinationUpdates(args);
  }

  function test_applyVerifierCombinationUpdates_RevertWhen_EmptyCombination() public {
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidCombination.selector, bytes32(0)));
    _setCombination(bytes32(0), true);
  }

  function test_applyVerifierCombinationUpdates_RevertWhen_DuplicateScheme() public {
    bytes4[] memory schemes = new bytes4[](2);
    schemes[0] = MOCK_PROOF_TYPE;
    schemes[1] = MOCK_PROOF_TYPE;
    bytes32 combination = _pack(schemes);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidCombination.selector, combination));
    _setCombination(combination, true);
  }

  function test_applyVerifierCombinationUpdates_RevertWhen_OutOfOrder() public {
    bytes4[] memory schemes = new bytes4[](2);
    schemes[0] = HIGH_PROOF_TYPE;
    schemes[1] = MOCK_PROOF_TYPE;
    bytes32 combination = _pack(schemes);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.InvalidCombination.selector, combination));
    _setCombination(combination, true);
  }

  function test_applyVerifierCombinationUpdates_RevertWhen_RemovingPreferred() public {
    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.CannotRemovePreferredCombination.selector, s_combination));
    _setCombination(s_combination, false);
  }

  function test_setPreferredCombination_RevertWhen_NotAllowed() public {
    bytes4[] memory schemes = new bytes4[](1);
    schemes[0] = UNKNOWN_PROOF_TYPE;
    bytes32 combination = _pack(schemes);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.CombinationNotAllowed.selector, combination));
    s_committeeVerifier.setPreferredCombination(combination);
  }
}
