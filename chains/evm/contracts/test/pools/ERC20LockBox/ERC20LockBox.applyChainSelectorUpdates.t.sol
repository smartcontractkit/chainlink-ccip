// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ERC20LockBox} from "../../../pools/ERC20LockBox.sol";
import {ERC20LockBoxSetup} from "./ERC20LockBoxSetup.t.sol";
import {Ownable2Step} from "@chainlink/contracts/src/v0.8/shared/access/Ownable2Step.sol";

contract ERC20LockBox_applyChainSelectorUpdates is ERC20LockBoxSetup {
  uint64 internal constant CHAIN_A = 111;
  uint64 internal constant CHAIN_B = 222;

  function test_applyChainSelectorUpdates_Add() public {
    uint64[] memory chainSelectorsToAdd = new uint64[](2);
    chainSelectorsToAdd[0] = CHAIN_A;
    chainSelectorsToAdd[1] = CHAIN_B;

    vm.expectEmit();
    emit ERC20LockBox.ChainSelectorAdded(CHAIN_A);
    vm.expectEmit();
    emit ERC20LockBox.ChainSelectorAdded(CHAIN_B);

    s_erc20LockBox.applyChainSelectorUpdates(new uint64[](0), chainSelectorsToAdd);

    // The setup already allowed selector 0.
    uint64[] memory allowedChainSelectors = s_erc20LockBox.getAllowedChainSelectors();
    assertEq(allowedChainSelectors.length, 3);
    assertTrue(s_erc20LockBox.isChainSelectorAllowed(0));
    assertTrue(s_erc20LockBox.isChainSelectorAllowed(CHAIN_A));
    assertTrue(s_erc20LockBox.isChainSelectorAllowed(CHAIN_B));
  }

  function test_applyChainSelectorUpdates_Remove() public {
    uint64[] memory chainSelectorsToRemove = new uint64[](1);
    chainSelectorsToRemove[0] = 0;

    vm.expectEmit();
    emit ERC20LockBox.ChainSelectorRemoved(0);

    s_erc20LockBox.applyChainSelectorUpdates(chainSelectorsToRemove, new uint64[](0));

    assertEq(s_erc20LockBox.getAllowedChainSelectors().length, 0);
    assertFalse(s_erc20LockBox.isChainSelectorAllowed(0));
  }

  // Reverts
  function test_applyChainSelectorUpdates_RevertWhen_AddingExistingChainSelector() public {
    uint64[] memory chainSelectorsToAdd = new uint64[](1);
    chainSelectorsToAdd[0] = 0;

    vm.expectRevert(abi.encodeWithSelector(ERC20LockBox.ChainSelectorAlreadyAllowed.selector, 0));
    s_erc20LockBox.applyChainSelectorUpdates(new uint64[](0), chainSelectorsToAdd);
  }

  function test_applyChainSelectorUpdates_RevertWhen_RemovingNonExistentChainSelector() public {
    uint64[] memory chainSelectorsToRemove = new uint64[](1);
    chainSelectorsToRemove[0] = CHAIN_A;

    vm.expectRevert(abi.encodeWithSelector(ERC20LockBox.ChainSelectorNotAllowed.selector, CHAIN_A));
    s_erc20LockBox.applyChainSelectorUpdates(chainSelectorsToRemove, new uint64[](0));
  }

  function test_applyChainSelectorUpdates_RevertWhen_OnlyCallableByOwner() public {
    uint64[] memory chainSelectorsToAdd = new uint64[](1);
    chainSelectorsToAdd[0] = CHAIN_A;

    vm.startPrank(STRANGER);
    vm.expectRevert(Ownable2Step.OnlyCallableByOwner.selector);
    s_erc20LockBox.applyChainSelectorUpdates(new uint64[](0), chainSelectorsToAdd);
  }
}
