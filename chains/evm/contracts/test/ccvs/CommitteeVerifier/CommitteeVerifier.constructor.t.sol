// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {CommitteeVerifier} from "../../../ccvs/CommitteeVerifier.sol";
import {CommitteeVerifierSetup} from "./CommitteeVerifierSetup.t.sol";

contract CommitteeVerifier_constructor is CommitteeVerifierSetup {
  function test_constructor() public {
    address expectedFeeAggregator = FEE_AGGREGATOR;
    address expectedAllowlistAdmin = ALLOWLIST_ADMIN;

    bytes32 combination = bytes32(VERSION_TAG_V2_0_0);
    bytes32[] memory allowedCombinations = new bytes32[](1);
    allowedCombinations[0] = combination;

    // Expect ConfigSet event for the deployment below.
    vm.expectEmit();
    emit CommitteeVerifier.ConfigSet(_createDynamicConfigArgs(expectedFeeAggregator, expectedAllowlistAdmin));

    CommitteeVerifier committeeVerifier = new CommitteeVerifier(
      _createDynamicConfigArgs(expectedFeeAggregator, expectedAllowlistAdmin),
      s_storageLocations,
      address(s_mockRMNRemote),
      VERSION_TAG_V2_0_0,
      allowedCombinations,
      combination
    );

    CommitteeVerifier.DynamicConfig memory dynamicConfig = committeeVerifier.getDynamicConfig();
    assertEq(dynamicConfig.feeAggregator, expectedFeeAggregator);
    assertEq(dynamicConfig.allowlistAdmin, expectedAllowlistAdmin);

    string[] memory storageLocations = committeeVerifier.getStorageLocations();
    assertEq(storageLocations.length, 1);
    assertEq(storageLocations[0], storageLocations[0]);

    assertEq(committeeVerifier.versionTag(), VERSION_TAG_V2_0_0);

    (bytes32[] memory combinations, bytes32 preferredCombination) = committeeVerifier.getAllowedCombinations();
    assertEq(combinations.length, 1);
    assertEq(combinations[0], combination);
    assertEq(preferredCombination, combination);
  }

  function test_constructor_NoAllowedCombinations() public {
    CommitteeVerifier committeeVerifier = new CommitteeVerifier(
      _createDynamicConfigArgs(FEE_AGGREGATOR, ALLOWLIST_ADMIN),
      s_storageLocations,
      address(s_mockRMNRemote),
      VERSION_TAG_V2_0_0,
      new bytes32[](0),
      bytes32(0)
    );

    (bytes32[] memory combinations, bytes32 preferredCombination) = committeeVerifier.getAllowedCombinations();
    assertEq(combinations.length, 0);
    assertEq(preferredCombination, bytes32(0));
  }

  function test_constructor_RevertWhen_PreferredNotAllowed() public {
    bytes32 combination = bytes32(VERSION_TAG_V2_0_0);

    vm.expectRevert(abi.encodeWithSelector(CommitteeVerifier.CombinationNotAllowed.selector, combination));
    new CommitteeVerifier(
      _createDynamicConfigArgs(FEE_AGGREGATOR, ALLOWLIST_ADMIN),
      s_storageLocations,
      address(s_mockRMNRemote),
      VERSION_TAG_V2_0_0,
      new bytes32[](0),
      combination
    );
  }
}
