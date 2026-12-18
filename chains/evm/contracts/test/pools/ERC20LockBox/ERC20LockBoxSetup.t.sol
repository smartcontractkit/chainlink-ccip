// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {ERC20LockBox} from "../../../pools/ERC20LockBox.sol";
import {BaseERC20} from "../../../tokens/BaseERC20.sol";
import {CrossChainToken} from "../../../tokens/CrossChainToken.sol";
import {BaseTest} from "../../BaseTest.t.sol";
import {AuthorizedCallers} from "@chainlink/contracts/src/v0.8/shared/access/AuthorizedCallers.sol";

import {IERC20} from "@openzeppelin/contracts@5.3.0/token/ERC20/IERC20.sol";

/// @notice Shared setup for lockbox tests. Variants (e.g. ERC20BurnBox) override `_deployLockBox`.
contract ERC20LockBoxSetup is BaseTest {
  uint256 internal constant INITIAL_BALANCE = type(uint128).max;

  IERC20 internal s_token;
  ERC20LockBox internal s_erc20LockBox;
  address internal s_allowedCaller = makeAddr("allowed_caller");
  address internal s_recipient = makeAddr("recipient");

  function setUp() public virtual override {
    super.setUp();
    s_token = IERC20(
      address(
        new CrossChainToken(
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
        )
      )
    );

    // Mint real supply so burn-based lockboxes have a total supply to draw down.
    CrossChainToken(address(s_token)).grantRole(CrossChainToken(address(s_token)).MINTER_ROLE(), OWNER);
    CrossChainToken(address(s_token)).mint(OWNER, INITIAL_BALANCE);
    CrossChainToken(address(s_token)).mint(s_allowedCaller, INITIAL_BALANCE);

    // Deploy the lock box under test and configure the allowed caller.
    s_erc20LockBox = _deployLockBox(address(s_token));

    address[] memory callers = new address[](1);
    callers[0] = s_allowedCaller;
    s_erc20LockBox.applyAuthorizedCallerUpdates(
      AuthorizedCallers.AuthorizedCallerArgs({addedCallers: callers, removedCallers: new address[](0)})
    );

    // Allow the remote chain selector the tests deposit/withdraw with.
    uint64[] memory chainSelectorsToAdd = new uint64[](1);
    chainSelectorsToAdd[0] = 0;
    s_erc20LockBox.applyChainSelectorUpdates(new uint64[](0), chainSelectorsToAdd);
  }

  /// @notice Deploys the lock box under test. Overridden by variants with a different mechanism.
  function _deployLockBox(
    address token
  ) internal virtual returns (ERC20LockBox) {
    return new ERC20LockBox(token);
  }

  function _depositTokens(
    uint256 amount
  ) internal {
    vm.startPrank(s_allowedCaller);
    s_token.approve(address(s_erc20LockBox), amount);
    s_erc20LockBox.deposit(address(s_token), 0, amount);
    vm.stopPrank();
  }
}
