// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ERC20BurnBox} from "../../../pools/ERC20BurnBox.sol";
import {ERC20LockBox} from "../../../pools/ERC20LockBox.sol";
import {BaseERC20} from "../../../tokens/BaseERC20.sol";
import {CrossChainToken} from "../../../tokens/CrossChainToken.sol";
import {ERC20BurnBoxSetup} from "./ERC20BurnBoxSetup.t.sol";
import {AuthorizedCallers} from "@chainlink/contracts/src/v0.8/shared/access/AuthorizedCallers.sol";
import {IAccessControl} from "@openzeppelin/contracts@5.3.0/access/IAccessControl.sol";

/// @notice Burn-specific withdraw tests. The validation reverts shared with ERC20LockBox are covered by
/// the ERC20LockBox suite; this box reuses the same `_validateDepositWithdraw`.
contract ERC20BurnBox_withdraw is ERC20BurnBoxSetup {
  uint64 internal constant CHAIN_A = 111;

  function testFuzz_withdraw_Mints(
    uint256 amount
  ) public {
    amount = bound(amount, 1, INITIAL_BALANCE);

    uint256 recipientBalanceBefore = s_token.balanceOf(s_recipient);
    uint256 totalSupplyBefore = s_token.totalSupply();

    vm.startPrank(s_allowedCaller);

    vm.expectEmit();
    emit ERC20LockBox.Withdrawal(address(s_token), s_recipient, amount);

    s_burnBox.withdraw(address(s_token), 0, amount, s_recipient);

    // The withdrawal mints the tokens to the recipient and grows the total supply.
    assertEq(s_token.balanceOf(s_recipient), recipientBalanceBefore + amount);
    assertEq(s_token.totalSupply(), totalSupplyBefore + amount);
    // The box never custodies the token.
    assertEq(s_token.balanceOf(address(s_burnBox)), 0);
  }

  function test_withdraw_MultipleWithdrawals_Mints() public {
    uint256 amount1 = 1000e18;
    uint256 amount2 = 2000e18;

    uint256 totalSupplyBefore = s_token.totalSupply();

    vm.startPrank(s_allowedCaller);

    vm.expectEmit();
    emit ERC20LockBox.Withdrawal(address(s_token), s_recipient, amount1);
    s_burnBox.withdraw(address(s_token), 0, amount1, s_recipient);

    vm.expectEmit();
    emit ERC20LockBox.Withdrawal(address(s_token), s_recipient, amount2);
    s_burnBox.withdraw(address(s_token), 0, amount2, s_recipient);

    assertEq(s_token.balanceOf(s_recipient), amount1 + amount2);
    assertEq(s_token.totalSupply(), totalSupplyBefore + amount1 + amount2);
  }

  function test_withdraw_EventEmission() public {
    uint256 amount = 1000e18;

    vm.startPrank(s_allowedCaller);

    vm.expectEmit();
    emit ERC20LockBox.Withdrawal(address(s_token), s_recipient, amount);

    s_burnBox.withdraw(address(s_token), 0, amount, s_recipient);
  }

  function test_withdraw_ToDifferentRecipients() public {
    uint256 amount = 1000e18;
    address recipient1 = makeAddr("recipient1");
    address recipient2 = makeAddr("recipient2");

    vm.startPrank(s_allowedCaller);

    vm.expectEmit();
    emit ERC20LockBox.Withdrawal(address(s_token), recipient1, amount);
    s_burnBox.withdraw(address(s_token), 0, amount, recipient1);

    vm.expectEmit();
    emit ERC20LockBox.Withdrawal(address(s_token), recipient2, amount);
    s_burnBox.withdraw(address(s_token), 0, amount, recipient2);

    // Verify both recipients received minted tokens
    assertEq(s_token.balanceOf(recipient1), amount);
    assertEq(s_token.balanceOf(recipient2), amount);
  }

  // ================================================================
  // │                        Revert Tests                          │
  // ================================================================

  function test_withdraw_RevertWhen_RecipientCannotBeZeroAddress() public {
    uint256 amount = 1000e18;

    vm.startPrank(s_allowedCaller);
    vm.expectRevert(ERC20LockBox.RecipientCannotBeZeroAddress.selector);

    s_burnBox.withdraw(address(s_token), 0, amount, address(0));
  }

  function test_withdraw_RevertWhen_LockBoxIsNotMinter() public {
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
    // The box is authorized as a caller but is never granted the minter role on the token.
    ERC20BurnBox box = new ERC20BurnBox(address(token));
    address[] memory callers = new address[](1);
    callers[0] = s_allowedCaller;
    box.applyAuthorizedCallerUpdates(
      AuthorizedCallers.AuthorizedCallerArgs({addedCallers: callers, removedCallers: new address[](0)})
    );

    uint64[] memory chainSelectorsToAdd = new uint64[](1);
    chainSelectorsToAdd[0] = 0;
    box.applyChainSelectorUpdates(new uint64[](0), chainSelectorsToAdd);

    vm.startPrank(s_allowedCaller);
    vm.expectRevert(
      abi.encodeWithSelector(
        IAccessControl.AccessControlUnauthorizedAccount.selector, address(box), token.MINTER_ROLE()
      )
    );
    box.withdraw(address(token), 0, amount, s_recipient);
  }

  function test_withdraw_RevertWhen_ChainSelectorNotAllowed() public {
    uint256 amount = 1000e18;

    vm.startPrank(s_allowedCaller);
    vm.expectRevert(abi.encodeWithSelector(ERC20LockBox.ChainSelectorNotAllowed.selector, CHAIN_A));
    s_burnBox.withdraw(address(s_token), CHAIN_A, amount, s_recipient);
  }
}
