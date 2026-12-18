// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {IBurnMintERC20} from "../interfaces/IBurnMintERC20.sol";
import {ILockBox} from "../interfaces/ILockBox.sol";
import {ERC20LockBox} from "./ERC20LockBox.sol";

/// @title ERC20 Burn Box
/// @notice Lockbox variant that burns liquidity on deposit and mints it back on withdrawal.
/// @dev Reuses ERC20LockBox's token, allowlist and validation logic; only the deposit/withdraw mechanism
/// differs. Because it still conforms to ILockBox, a SiloedLockReleaseTokenPool (or LockReleaseTokenPool)
/// can be pointed at it without any change, letting each silo use whatever liquidity mechanism it wants.
/// @dev The supported token must grant this contract the minter and burner roles.
contract ERC20BurnBox is ERC20LockBox {
  function typeAndVersion() external pure override returns (string memory) {
    return "ERC20BurnBox 2.0.0";
  }

  constructor(
    address token
  ) ERC20LockBox(token) {}

  /// @notice Burns `amount` of the token from the caller.
  /// @dev The caller must approve this contract, and this contract must hold the burner role. Unlike
  /// ERC20LockBox, no token is custodied.
  /// @inheritdoc ILockBox
  function deposit(
    address token,
    uint64 remoteChainSelector,
    uint256 amount
  ) external override {
    _validateDepositWithdraw(token, remoteChainSelector, amount);

    IBurnMintERC20(token).burnFrom(msg.sender, amount);

    emit Deposit(token, msg.sender, amount);
  }

  /// @notice Mints `amount` of the token to the recipient.
  /// @dev This contract must hold the minter role. There is no custodied balance to drain, so the
  /// `type(uint256).max` sentinel supported by ERC20LockBox is not meaningful here.
  /// @inheritdoc ILockBox
  function withdraw(
    address token,
    uint64 remoteChainSelector,
    uint256 amount,
    address recipient
  ) external override {
    _validateDepositWithdraw(token, remoteChainSelector, amount);

    if (recipient == address(0)) {
      revert RecipientCannotBeZeroAddress();
    }

    IBurnMintERC20(token).mint(recipient, amount);

    emit Withdrawal(token, recipient, amount);
  }
}
