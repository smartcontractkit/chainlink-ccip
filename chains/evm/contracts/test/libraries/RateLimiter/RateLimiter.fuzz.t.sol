// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

import {RateLimiter} from "../../../libraries/RateLimiter.sol";
import {RateLimiterHelper} from "../../helpers/RateLimiterHelper.sol";
import {Test} from "forge-std/Test.sol";

// forge-config: default.allow_internal_expect_revert = true
contract RateLimiter_fuzz is Test {
  /// @dev Randomized consume sequences with time advances. Uses the contract's own
  ///      _currentTokenBucketState() as the refill oracle, so the test does not
  ///      re-implement the refill formula. Checks the token-bucket invariants:
  ///      tokens <= capacity, refill monotonic, exact accounting, revert rollback.
  function testFuzz_ConsumeSequence_OracleAndInvariants(
    uint128 capacity_,
    uint128 rate_,
    uint8 numOps_
  ) public {
    uint128 capacity = uint128(bound(uint256(capacity_), 1, 1e30));
    uint128 rate = uint128(bound(uint256(rate_), 0, uint256(capacity)));
    uint8 numOps = uint8(bound(numOps_, 1, 40));

    RateLimiterHelper helper =
      new RateLimiterHelper(RateLimiter.Config({isEnabled: true, rate: rate, capacity: capacity}));

    for (uint256 i = 0; i < numOps; i++) {
      uint256 dt = uint256(keccak256(abi.encode(i, block.timestamp, "dt"))) % 6; // advance 0..5s
      vm.warp(block.timestamp + dt);

      RateLimiter.TokenBucket memory stored = helper.getRateLimiter();
      RateLimiter.TokenBucket memory preview = helper.currentTokenBucketState();

      // Hard invariants: stored and refilled tokens never exceed capacity; refill is monotonic.
      assertLe(uint256(stored.tokens), uint256(capacity), "stored tokens > capacity");
      assertLe(uint256(preview.tokens), uint256(capacity), "refilled tokens > capacity");
      assertLe(uint256(stored.tokens), uint256(preview.tokens), "refill decreased tokens");

      uint256 request = uint256(keccak256(abi.encode(i, block.timestamp, "req"))) % (uint256(capacity) + 1);

      if (request == 0) {
        // consume(0) is a documented no-op (early return in _consume).
        helper.consume(0, address(0));
        assertEq(uint256(helper.getRateLimiter().tokens), uint256(stored.tokens), "zero-consume changed tokens");
      } else if (request <= uint256(preview.tokens)) {
        helper.consume(request, address(0));
        RateLimiter.TokenBucket memory afterConsume = helper.getRateLimiter();
        assertEq(uint256(afterConsume.tokens), uint256(preview.tokens) - request, "unexpected tokens after consume");
        assertLe(uint256(afterConsume.tokens), uint256(capacity), "tokens > capacity after consume");
      } else {
        vm.expectRevert();
        helper.consume(request, address(0));
        // A revert must roll back all state (tokens and lastUpdated unchanged).
        assertEq(uint256(helper.getRateLimiter().tokens), uint256(stored.tokens), "revert changed stored tokens");
      }
    }
  }

  /// @dev Refill is monotonic non-decreasing and capped at capacity, even after huge time jumps.
  function testFuzz_RefillCappedAndMonotonic(
    uint128 capacity_,
    uint128 rate_,
    uint64 warpSeconds
  ) public {
    uint128 capacity = uint128(bound(uint256(capacity_), 1, 1e30));
    uint128 rate = uint128(bound(uint256(rate_), 0, uint256(capacity)));
    warpSeconds = uint64(bound(warpSeconds, 0, 1_000_000));

    RateLimiterHelper helper =
      new RateLimiterHelper(RateLimiter.Config({isEnabled: true, rate: rate, capacity: capacity}));

    helper.consume(capacity, address(0)); // drain fully
    uint256 tokensBefore = helper.currentTokenBucketState().tokens;
    vm.warp(block.timestamp + warpSeconds);
    uint256 tokensAfter = helper.currentTokenBucketState().tokens;
    assertGe(tokensAfter, tokensBefore, "refill is not monotonic");
    assertLe(tokensAfter, uint256(capacity), "refill exceeded capacity");
  }

  /// @dev Config change resets tokens to the new capacity (no overflow when shrinking capacity).
  function testFuzz_ConfigChange_ResetsToCapacity(
    uint128 cap1,
    uint128 cap2,
    uint128 rate
  ) public {
    uint128 c1 = uint128(bound(cap1, 1, 1e30));
    uint128 c2 = uint128(bound(cap2, 1, 1e30));
    uint128 r = uint128(bound(rate, 0, c1 < c2 ? c1 : c2));

    RateLimiterHelper helper = new RateLimiterHelper(RateLimiter.Config({isEnabled: true, rate: r, capacity: c1}));
    helper.consume(c1 / 2, address(0)); // partially drain
    helper.setTokenBucketConfig(RateLimiter.Config({isEnabled: true, rate: r, capacity: c2}));

    RateLimiter.TokenBucket memory b = helper.getRateLimiter();
    assertEq(uint256(b.tokens), uint256(c2), "tokens not reset to new capacity");
    assertEq(uint256(b.capacity), uint256(c2), "capacity not updated");
  }

  /// @dev Enabled config with rate > capacity must revert in _setTokenBucketConfig.
  function testFuzz_ConfigValidation_RateExceedsCapacity_Reverts(
    uint128 capacity_
  ) public {
    uint128 capacity = uint128(bound(capacity_, 1, 1e30));
    RateLimiterHelper helper =
      new RateLimiterHelper(RateLimiter.Config({isEnabled: true, rate: capacity, capacity: capacity}));
    vm.expectRevert();
    helper.setTokenBucketConfig(
      RateLimiter.Config({isEnabled: true, rate: uint128(uint256(capacity) + 1), capacity: capacity})
    );
  }

  /// @dev A disabled bucket (rate=0, capacity=0) is inert: consumes never revert, tokens stay 0.
  function testFuzz_DisabledBucket_Inert(
    uint128 request
  ) public {
    RateLimiterHelper helper = new RateLimiterHelper(RateLimiter.Config({isEnabled: false, rate: 0, capacity: 0}));
    request = uint128(bound(request, 0, 1e30));
    helper.consume(request, address(0)); // must not revert
    vm.warp(block.timestamp + 1000);
    helper.consume(request, address(0)); // must not revert
    assertEq(uint256(helper.getRateLimiter().tokens), 0, "disabled bucket tokens changed");
  }
}
