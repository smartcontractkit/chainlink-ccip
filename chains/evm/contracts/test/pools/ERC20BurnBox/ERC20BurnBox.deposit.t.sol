// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ERC20BurnBox} from "../../../pools/ERC20BurnBox.sol";
import {ERC20LockBox} from "../../../pools/ERC20LockBox.sol";
import {BaseERC20} from "../../../tokens/BaseERC20.sol";
import {CrossChainToken} from "../../../tokens/CrossChainToken.sol";
import {ERC20BurnBoxSetup} from "./ERC20BurnBoxSetup.t.sol";
import {AuthorizedCallers} from "@chainlink/contracts/src/v0.8/shared/access/AuthorizedCallers.sol";
import {IAccessControl} from "@openzeppelin/contracts@5.3.0/access/IAccessControl.sol";

/// @notice Burn-specific deposit tests. The validation reverts shared with ERC20LockBox are covered by
/// the ERC20LockBox suite; this box reuses the same `_validateDepositWithdraw`.
contract ERC20BurnBox_deposit is ERC20BurnBoxSetup {
  uint64 internal constant CHAIN_A = 111;

  function testFuzz_deposit_Burns(
    uint256 amount
  ) public {
    amount = bound(amount, 1, INITIAL_BALANCE);

    uint256 callerBalanceBefore = s_token.balanceOf(s_allowedCaller);
    uint256 totalSupplyBefore = s_token.totalSupply();

    vm.startPrank(s_allowedCaller);
    s_token.approve(address(s_burnBox), amount);

    vm.expectEmit();
    emit ERC20LockBox.Deposit(address(s_token), s_allowedCaller, amount);

    s_burnBox.deposit(address(s_token), 0, amount);

    vm.stopPrank();

    // The deposit is burned: the caller loses the tokens and the total supply shrinks.
    assertEq(s_token.balanceOf(s_allowedCaller), callerBalanceBefore - amount);
    assertEq(s_token.totalSupply(), totalSupplyBefore - amount);
    // The box never custodies the token.
    assertEq(s_token.balanceOf(address(s_burnBox)), 0);
  }

  function test_deposit_MultipleDeposits_Burns() public {
    uint256 amount1 = 1000e18;
    uint256 amount2 = 2000e18;

    uint256 totalSupplyBefore = s_token.totalSupply();

    vm.startPrank(s_allowedCaller);
    s_token.approve(address(s_burnBox), amount1 + amount2);

    vm.expectEmit();
    emit ERC20LockBox.Deposit(address(s_token), s_allowedCaller, amount1);
    s_burnBox.deposit(address(s_token), 0, amount1);

    vm.expectEmit();
    emit ERC20LockBox.Deposit(address(s_token), s_allowedCaller, amount2);
    s_burnBox.deposit(address(s_token), 0, amount2);

    vm.stopPrank();

    assertEq(s_token.totalSupply(), totalSupplyBefore - amount1 - amount2);
    assertEq(s_token.balanceOf(address(s_burnBox)), 0);
  }

  function test_deposit_FromDifferentCallers() public {
    uint256 amount = 1000e18;
    address caller1 = makeAddr("caller1");
    address caller2 = makeAddr("caller2");

    CrossChainToken(address(s_token)).mint(caller1, amount);
    CrossChainToken(address(s_token)).mint(caller2, amount);

    address[] memory callers = new address[](2);
    callers[0] = caller1;
    callers[1] = caller2;
    s_burnBox.applyAuthorizedCallerUpdates(
      AuthorizedCallers.AuthorizedCallerArgs({addedCallers: callers, removedCallers: new address[](0)})
    );

    uint256 totalSupplyBefore = s_token.totalSupply();

    vm.startPrank(caller1);
    s_token.approve(address(s_burnBox), amount);
    vm.expectEmit();
    emit ERC20LockBox.Deposit(address(s_token), caller1, amount);
    s_burnBox.deposit(address(s_token), 0, amount);
    vm.stopPrank();

    vm.startPrank(caller2);
    s_token.approve(address(s_burnBox), amount);
    vm.expectEmit();
    emit ERC20LockBox.Deposit(address(s_token), caller2, amount);
    s_burnBox.deposit(address(s_token), 0, amount);
    vm.stopPrank();

    // Both deposits are burned.
    assertEq(s_token.totalSupply(), totalSupplyBefore - amount * 2);
    assertEq(s_token.balanceOf(caller1), 0);
    assertEq(s_token.balanceOf(caller2), 0);
  }

  // Reverts
  function test_deposit_RevertWhen_LockBoxIsNotBurner() public {
    uint256 amount = 1000e18;
    CrossChainToken token = new CrossChainToken(
      BaseERC20.ConstructorParams({
        name: "LINK",
        symbol: "LNK",
        decimals: 18,
        maxSupply: 0,
        preMint: 0,
        preMintRecipient: address(0),
        ccipAdmin: OWNER
      }),
      OWNER,
      OWNER
    );
    // The box is authorized as a caller but is never granted the burner role on the token.
    ERC20BurnBox box = new ERC20BurnBox(address(token));
    address[] memory callers = new address[](1);
    callers[0] = s_allowedCaller;
    box.applyAuthorizedCallerUpdates(
      AuthorizedCallers.AuthorizedCallerArgs({addedCallers: callers, removedCallers: new address[](0)})
    );

    uint64[] memory chainSelectorsToAdd = new uint64[](1);
    chainSelectorsToAdd[0] = 0;
    box.applyChainSelectorUpdates(new uint64[](0), chainSelectorsToAdd);

    deal(address(token), s_allowedCaller, amount);

    vm.startPrank(s_allowedCaller);
    token.approve(address(box), amount);

    vm.expectRevert(
      abi.encodeWithSelector(
        IAccessControl.AccessControlUnauthorizedAccount.selector, address(box), token.BURNER_ROLE()
      )
    );
    box.deposit(address(token), 0, amount);
  }

  function test_deposit_RevertWhen_ChainSelectorNotAllowed() public {
    uint256 amount = 1000e18;

    vm.startPrank(s_allowedCaller);
    s_token.approve(address(s_burnBox), amount);
    vm.expectRevert(abi.encodeWithSelector(ERC20LockBox.ChainSelectorNotAllowed.selector, CHAIN_A));
    s_burnBox.deposit(address(s_token), CHAIN_A, amount);
  }
}
