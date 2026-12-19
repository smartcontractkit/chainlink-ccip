// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ILockBox} from "../interfaces/ILockBox.sol";
import {ITypeAndVersion} from "@chainlink/contracts/src/v0.8/shared/interfaces/ITypeAndVersion.sol";

import {AuthorizedCallers} from "@chainlink/contracts/src/v0.8/shared/access/AuthorizedCallers.sol";

import {IERC20} from "@openzeppelin/contracts@5.3.0/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts@5.3.0/token/ERC20/utils/SafeERC20.sol";
import {EnumerableSet} from "@openzeppelin/contracts@5.3.0/utils/structs/EnumerableSet.sol";

/// @title ERC20 Lock Box
/// @notice Per-token lockbox that holds ERC20 liquidity so pools can be upgraded without migrating funds.
/// @dev This implementation supports only a single token to be deposited in the lockbox. Only the owner can manage the
/// allowlist; allowed callers can deposit/withdraw.
contract ERC20LockBox is ITypeAndVersion, ILockBox, AuthorizedCallers {
  using SafeERC20 for IERC20;
  using EnumerableSet for EnumerableSet.UintSet;

  function typeAndVersion() external pure virtual override returns (string memory) {
    return "ERC20LockBox 2.2.0";
  }

  error ChainSelectorAlreadyAllowed(uint64 remoteChainSelector);
  error ChainSelectorNotAllowed(uint64 remoteChainSelector);
  error InsufficientBalance(uint256 requested, uint256 available);
  error TokenAmountCannotBeZero();
  error RecipientCannotBeZeroAddress();
  error UnsupportedToken(address token);

  event ChainSelectorAdded(uint64 indexed chainSelector);
  event ChainSelectorRemoved(uint64 indexed chainSelector);
  event Deposit(address indexed token, address indexed depositor, uint256 amount);
  event Withdrawal(address indexed token, address indexed recipient, uint256 amount);

  /// @notice The token supported by this lockbox.
  IERC20 internal immutable i_token;

  /// @notice Remote chain selectors allowed to deposit into and withdraw from this lockbox.
  EnumerableSet.UintSet internal s_allowedChainSelectors;

  constructor(
    address token
  ) AuthorizedCallers(new address[](0)) {
    if (token == address(0)) {
      revert ZeroAddressNotAllowed();
    }

    i_token = IERC20(token);
  }

  /// @notice Deposits tokens into this contract. This eases the process of migrating tokens
  /// from a legacy token pool to a new one, since only the allowedCaller needs to be changed. Without it, the tokens
  /// would need to be manually withdrawn and re-deposited into the new token pool from a legacy pool, which is a
  /// time-consuming and error-prone process.
  /// @inheritdoc ILockBox
  function deposit(
    address token,
    uint64 remoteChainSelector,
    uint256 amount
  ) external virtual {
    _validateDepositWithdraw(token, remoteChainSelector, amount);

    IERC20(token).safeTransferFrom(msg.sender, address(this), amount);

    emit Deposit(token, msg.sender, amount);
  }

  /// @inheritdoc ILockBox
  function withdraw(
    address token,
    uint64 remoteChainSelector,
    uint256 amount,
    address recipient
  ) external virtual {
    _validateDepositWithdraw(token, remoteChainSelector, amount);

    if (recipient == address(0)) {
      revert RecipientCannotBeZeroAddress();
    }

    uint256 balance = IERC20(token).balanceOf(address(this));

    // If amount is max uint256, withdraw the entire balance.
    if (amount == type(uint256).max) {
      amount = balance;
    }
    if (amount > balance) {
      revert InsufficientBalance(amount, balance);
    }

    IERC20(token).safeTransfer(recipient, amount);

    emit Withdrawal(token, recipient, amount);
  }

  /// @notice Validates the deposit and withdraw functions.
  /// @param token The token being deposited/withdrawn.
  /// @param remoteChainSelector The chain selector of the remote chain.
  /// @param amount The amount of tokens to deposit or withdraw.
  function _validateDepositWithdraw(
    address token,
    uint64 remoteChainSelector,
    uint256 amount
  ) internal view virtual {
    if (amount == 0) {
      revert TokenAmountCannotBeZero();
    }
    if (token != address(i_token)) {
      revert UnsupportedToken(token);
    }
    if (!s_allowedChainSelectors.contains(remoteChainSelector)) {
      revert ChainSelectorNotAllowed(remoteChainSelector);
    }
    _validateCaller();
  }

  /// @notice Updates the remote chain selectors that are allowed to deposit into and withdraw from this lockbox.
  /// @dev Only callable by the owner. Removing a selector that is not currently allowed, or adding a selector that is
  /// already allowed, reverts.
  /// @param chainSelectorsToRemove The remote chain selectors to disallow.
  /// @param chainSelectorsToAdd The remote chain selectors to allow.
  function applyChainSelectorUpdates(
    uint64[] calldata chainSelectorsToRemove,
    uint64[] calldata chainSelectorsToAdd
  ) external onlyOwner {
    for (uint256 i = 0; i < chainSelectorsToRemove.length; ++i) {
      uint64 chainSelectorToRemove = chainSelectorsToRemove[i];
      if (!s_allowedChainSelectors.remove(chainSelectorToRemove)) {
        revert ChainSelectorNotAllowed(chainSelectorToRemove);
      }
      emit ChainSelectorRemoved(chainSelectorToRemove);
    }

    for (uint256 i = 0; i < chainSelectorsToAdd.length; ++i) {
      uint64 chainSelectorToAdd = chainSelectorsToAdd[i];
      if (!s_allowedChainSelectors.add(chainSelectorToAdd)) {
        revert ChainSelectorAlreadyAllowed(chainSelectorToAdd);
      }
      emit ChainSelectorAdded(chainSelectorToAdd);
    }
  }

  /// @notice Returns all remote chain selectors allowed to deposit into and withdraw from this lockbox.
  /// @return chainSelectors The allowed remote chain selectors.
  function getAllowedChainSelectors() external view returns (uint64[] memory chainSelectors) {
    uint256[] memory uint256ChainSelectors = s_allowedChainSelectors.values();
    chainSelectors = new uint64[](uint256ChainSelectors.length);
    for (uint256 i = 0; i < uint256ChainSelectors.length; ++i) {
      chainSelectors[i] = uint64(uint256ChainSelectors[i]);
    }
    return chainSelectors;
  }

  /// @notice Returns whether a remote chain selector is allowed to deposit into and withdraw from this lockbox.
  /// @param remoteChainSelector The remote chain selector.
  /// @return allowed True if the chain selector is allowed.
  function isChainSelectorAllowed(
    uint64 remoteChainSelector
  ) public view returns (bool) {
    return s_allowedChainSelectors.contains(remoteChainSelector);
  }

  /// @notice Returns the token held by this lockbox.
  /// @return token The IERC20 token address.
  function getToken() external view returns (IERC20) {
    return i_token;
  }

  /// @notice Returns whether the lockbox supports a token.
  /// @param token The ERC20 token.
  /// @return supported True if the token is supported.
  function isTokenSupported(
    address token
  ) external view returns (bool) {
    return address(i_token) == token;
  }
}
