// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {Pool} from "../../../libraries/Pool.sol";
import {ERC20BurnBox} from "../../../pools/ERC20BurnBox.sol";
import {SiloedLockReleaseTokenPool} from "../../../pools/SiloedLockReleaseTokenPool.sol";
import {TokenPool} from "../../../pools/TokenPool.sol";
import {BaseERC20} from "../../../tokens/BaseERC20.sol";
import {CrossChainToken} from "../../../tokens/CrossChainToken.sol";
import {BaseTest} from "../../BaseTest.t.sol";
import {AuthorizedCallers} from "@chainlink/contracts/src/v0.8/shared/access/AuthorizedCallers.sol";

/// @notice Verifies that a SiloedLockReleaseTokenPool can be pointed at an ERC20BurnBox and run on
/// the burn/mint mechanism without any change to the pool itself.
contract ERC20BurnBox_siloedLockReleaseTokenPool is BaseTest {
  uint256 internal constant AMOUNT = 10e18;

  CrossChainToken internal s_token;
  ERC20BurnBox internal s_burnBox;
  SiloedLockReleaseTokenPool internal s_pool;

  address internal s_allowedOnRamp = address(123);
  address internal s_allowedOffRamp = address(234);
  address internal s_remotePoolAddress = address(2736782345);

  function setUp() public override {
    super.setUp();

    s_token = new CrossChainToken(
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

    s_burnBox = new ERC20BurnBox(address(s_token));
    s_token.grantMintAndBurnRoles(address(s_burnBox));
    // Grant OWNER the minter role so tests can seed pool liquidity.
    s_token.grantRole(s_token.MINTER_ROLE(), OWNER);

    s_pool = new SiloedLockReleaseTokenPool(
      s_token, DEFAULT_TOKEN_DECIMALS, address(0), address(s_mockRMNRemote), address(s_sourceRouter)
    );

    // Authorize the pool in the box and map the burn box to the remote chain.
    address[] memory callers = new address[](1);
    callers[0] = address(s_pool);
    s_burnBox.applyAuthorizedCallerUpdates(
      AuthorizedCallers.AuthorizedCallerArgs({addedCallers: callers, removedCallers: new address[](0)})
    );

    uint64[] memory chainSelectorsToAdd = new uint64[](1);
    chainSelectorsToAdd[0] = DEST_CHAIN_SELECTOR;
    s_burnBox.applyChainSelectorUpdates(new uint64[](0), chainSelectorsToAdd);

    SiloedLockReleaseTokenPool.LockBoxConfig[] memory lockBoxes = new SiloedLockReleaseTokenPool.LockBoxConfig[](1);
    lockBoxes[0] =
      SiloedLockReleaseTokenPool.LockBoxConfig({remoteChainSelector: DEST_CHAIN_SELECTOR, lockBox: address(s_burnBox)});
    s_pool.configureLockBoxes(lockBoxes);

    bytes[] memory remotePoolAddresses = new bytes[](1);
    remotePoolAddresses[0] = abi.encode(s_remotePoolAddress);

    TokenPool.ChainUpdate[] memory chainUpdates = new TokenPool.ChainUpdate[](1);
    chainUpdates[0] = TokenPool.ChainUpdate({
      remoteChainSelector: DEST_CHAIN_SELECTOR,
      remotePoolAddresses: remotePoolAddresses,
      remoteTokenAddress: abi.encode(address(2)),
      outboundRateLimiterConfig: _getOutboundRateLimiterConfig(),
      inboundRateLimiterConfig: _getInboundRateLimiterConfig()
    });
    s_pool.applyChainUpdates(new uint64[](0), chainUpdates);

    _setMockRouterOnRamp(address(s_sourceRouter), DEST_CHAIN_SELECTOR, s_allowedOnRamp);
    _setMockRouterOffRamp(address(s_sourceRouter), DEST_CHAIN_SELECTOR, s_allowedOffRamp, true);
  }

  function test_lockOrBurn_BurnsThroughLockBox() public {
    // The router transfers the tokens to the pool before lockOrBurn.
    s_token.mint(address(s_pool), AMOUNT);
    uint256 totalSupplyBefore = s_token.totalSupply();

    vm.startPrank(s_allowedOnRamp);
    s_pool.lockOrBurn(
      Pool.LockOrBurnInV1({
        originalSender: STRANGER,
        receiver: bytes(""),
        amount: AMOUNT,
        remoteChainSelector: DEST_CHAIN_SELECTOR,
        localToken: address(s_token)
      })
    );

    // The silo pool's lockOrBurn burned the tokens through the box.
    assertEq(s_token.balanceOf(address(s_pool)), 0);
    assertEq(s_token.balanceOf(address(s_burnBox)), 0);
    assertEq(s_token.totalSupply(), totalSupplyBefore - AMOUNT);
  }

  function test_releaseOrMint_MintsThroughLockBox() public {
    address receiver = makeAddr("receiver");
    uint256 totalSupplyBefore = s_token.totalSupply();

    vm.startPrank(s_allowedOffRamp);
    s_pool.releaseOrMint(
      Pool.ReleaseOrMintInV1({
        originalSender: bytes(""),
        receiver: receiver,
        sourceDenominatedAmount: AMOUNT,
        localToken: address(s_token),
        remoteChainSelector: DEST_CHAIN_SELECTOR,
        sourcePoolAddress: abi.encode(s_remotePoolAddress),
        sourcePoolData: "",
        offchainTokenData: ""
      })
    );

    // The silo pool's releaseOrMint minted the tokens through the box.
    assertEq(s_token.balanceOf(receiver), AMOUNT);
    assertEq(s_token.balanceOf(address(s_burnBox)), 0);
    assertEq(s_token.totalSupply(), totalSupplyBefore + AMOUNT);
  }
}
