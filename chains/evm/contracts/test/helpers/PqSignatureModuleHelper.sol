// SPDX-License-Identifier: BUSL-1.1
pragma solidity ^0.8.24;

/// @notice Test helper that generates XMSS/LMS-inspired Winternitz + Merkle key material and signatures for
/// `PqSignatureModule`. Mirrors the module's hashing exactly so generated proofs verify on-chain.
contract PqSignatureModuleHelper {
  uint256 internal constant N = 32;
  uint256 internal constant W = 16;
  uint256 internal constant LEN1 = 64;
  uint256 internal constant LEN2 = 3;
  uint256 internal constant LEN = LEN1 + LEN2;

  struct KeyMaterial {
    bytes32 root;
    bytes32[][] secrets; // secrets[leafIndex][chainIndex]
    bytes32[][] tree; // tree[level][nodeIndex]
  }

  /// @notice Generates a Merkle tree of Winternitz one-time public keys.
  /// @param seed Seed for deterministic key generation.
  /// @param treeHeight Height of the Merkle tree (2 ** treeHeight signatures).
  function keyGen(
    uint256 seed,
    uint256 treeHeight
  ) internal pure returns (KeyMaterial memory km) {
    uint256 numLeaves = 1 << treeHeight;
    km.secrets = new bytes32[][](numLeaves);
    km.tree = new bytes32[][](treeHeight + 1);
    km.tree[0] = new bytes32[](numLeaves);

    for (uint256 i; i < numLeaves; ++i) {
      bytes32[] memory sk = new bytes32[](LEN);
      bytes32[] memory pk = new bytes32[](LEN);
      for (uint256 j; j < LEN; ++j) {
        bytes32 secret = keccak256(abi.encodePacked("pq-sk", seed, uint32(i), uint16(j)));
        sk[j] = secret;
        pk[j] = _chain(secret, W - 1);
      }
      km.secrets[i] = sk;
      km.tree[0][i] = keccak256(abi.encodePacked(bytes1(0x00), uint32(i), _pack(pk)));
    }

    for (uint256 level = 1; level <= treeHeight; ++level) {
      uint256 count = numLeaves >> level;
      km.tree[level] = new bytes32[](count);
      for (uint256 i; i < count; ++i) {
        km.tree[level][i] =
          keccak256(abi.encodePacked(bytes1(0x01), km.tree[level - 1][2 * i], km.tree[level - 1][2 * i + 1]));
      }
    }

    km.root = km.tree[treeHeight][0];
  }

  /// @notice Produces a Winternitz signature over the digest for one leaf.
  function signature(
    bytes32[] memory secrets,
    bytes32 digest
  ) internal pure returns (bytes memory sig) {
    sig = new bytes(LEN * N);

    uint256 checksum;
    for (uint256 j; j < LEN1; ++j) {
      uint8 byteValue = uint8(digest[j >> 1]);
      uint8 digit = (j & 1 == 0) ? byteValue >> 4 : byteValue & 0x0F;
      checksum += W - 1 - digit;

      _writeWord(sig, j, _chain(secrets[j], digit));
    }

    for (uint256 j; j < LEN2; ++j) {
      uint8 digit = uint8((checksum >> (4 * (LEN2 - 1 - j))) & 0x0F);
      _writeWord(sig, LEN1 + j, _chain(secrets[LEN1 + j], digit));
    }
  }

  /// @notice Extracts the Merkle authentication path for a leaf.
  function authPath(
    bytes32[][] memory tree,
    uint256 leafIndex
  ) internal pure returns (bytes memory path) {
    uint256 height = tree.length - 1;
    path = new bytes(height * N);

    uint256 index = leafIndex;
    for (uint256 level; level < height; ++level) {
      _writeWord(path, level, tree[level][index ^ 1]);
      index >>= 1;
    }
  }

  function _pack(
    bytes32[] memory words
  ) internal pure returns (bytes memory packed) {
    packed = new bytes(words.length * N);
    for (uint256 i; i < words.length; ++i) {
      _writeWord(packed, i, words[i]);
    }
  }

  function _chain(
    bytes32 value,
    uint256 steps
  ) internal pure returns (bytes32 result) {
    result = value;
    assembly {
      for { let i := 0 } lt(i, steps) { i := add(i, 1) } {
        mstore(0x00, result)
        result := keccak256(0x00, 0x20)
      }
    }
  }

  function _writeWord(
    bytes memory data,
    uint256 index,
    bytes32 value
  ) internal pure {
    assembly {
      mstore(add(add(data, 32), mul(index, 32)), value)
    }
  }
}
