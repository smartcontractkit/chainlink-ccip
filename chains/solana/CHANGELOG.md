# Changelog - CCIP Solana Contracts

This document describes the changes introduced in the different versions of the **Chainlink CCIP Solana programs**, located in [`chains/solana/contracts/programs`](https://github.com/smartcontractkit/chainlink-ccip/tree/main/chains/solana/contracts/programs).

---

## [1.6.5]

- Commit [`5504392e106ef7c57d93792d28446795bb29e241`](https://github.com/smartcontractkit/chainlink-ccip/commit/5504392e106ef7c57d93792d28446795bb29e241)
- Git Tag: [solana-v1.6.5](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v1.6.5)

### Added

- Build support for sBPFv3: all Solana programs are rebuilt for sBPFv3 with `make build-contracts-sbfv3` / `make docker-build-contracts`, and release artifacts are produced with `solana-verify` 0.5.2 and ship `executable-hashes.txt` ([#2428](https://github.com/smartcontractkit/chainlink-ccip/pull/2428))

### Changed

- All programs bumped to `1.6.5` ([#2436](https://github.com/smartcontractkit/chainlink-ccip/pull/2436))
- [Deployment changesets] Verify sBPFv3 builds, support Agave fast finality and Alpenglow in tests, and respect loader v3 program upgrade requirements ([#2428](https://github.com/smartcontractkit/chainlink-ccip/pull/2428))

### Fixed

- [BaseTokenPool] Use saturating and checked arithmetic in the rate limiter to avoid overflow/underflow panics on refill and wait-time calculation, including zero and max rate values ([#2373](https://github.com/smartcontractkit/chainlink-ccip/pull/2373))

---

## [1.6.4]

- Commit [`c73892d4d33926195eee87b77013883e650a833c`](https://github.com/smartcontractkit/chainlink-ccip/commit/c73892d4d33926195eee87b77013883e650a833c)
- Git Tag: [solana-v1.6.4](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v1.6.4)

### Added

- [FeeQuoter] Support for Sui extra args (`SuiExtraArgsV1`) and Sui destination chains, including receiver object IDs and destination payload/account overhead validation ([#2239](https://github.com/smartcontractkit/chainlink-ccip/pull/2239))

### Changed

- [FeeQuoter] Updated Solana FeeQuoter to match EVM 1.6 fee calculation and payload validation, including expanded size accounting for SVM/Sui token transfers and extra args overhead ([#2279](https://github.com/smartcontractkit/chainlink-ccip/pull/2279))
- [FeeQuoter] Initialize the fee billing signer token account idempotently (`init_if_needed`) and treat system-owned config PDAs as uninitialized during safe deserialization
- All programs bumped to `1.6.4` ([#2253](https://github.com/smartcontractkit/chainlink-ccip/pull/2253))

---

## [1.6.3]

- Commit [`1f9fb0b2d9e57626d5bb2d5c64840415228be732`](https://github.com/smartcontractkit/chainlink-ccip/commit/1f9fb0b2d9e57626d5bb2d5c64840415228be732)
- Git Tag: [solana-v1.6.3](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v1.6.3)

### Added

- [RMNRemote] Add a `curser` role independent from the RMN owner, with `set_curser` and config migration `migrate_config_v2_to_v3` ([#2101](https://github.com/smartcontractkit/chainlink-ccip/pull/2101))
- Add 1.6.3 bindings and the changeset/operation/sequence to set the RMN curser ([#2102](https://github.com/smartcontractkit/chainlink-ccip/pull/2102))

### Changed

- [FeeQuoter] Validate the billing token config PDA before ignoring system-owned (uninitialized) accounts during price updates ([#2103](https://github.com/smartcontractkit/chainlink-ccip/pull/2103))
- [CCIPCommon] Validate parsed token account mints against the message token amount in Router and OffRamp
- All programs bumped to `1.6.3` ([#2113](https://github.com/smartcontractkit/chainlink-ccip/pull/2113))

---

## [1.6.2]

- Commit [`9546a59bd0a3cee4ddc8ae4042da533e62225b78`](https://github.com/smartcontractkit/chainlink-ccip/commit/9546a59bd0a3cee4ddc8ae4042da533e62225b78)
- Git Tag: [solana-v1.6.2](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v1.6.2)

### Added

- [BurnMintTokenPool] New `transfer_mint_authority_to_pda_signer` instruction to revert mint authority from a multisig back to the pool signer PDA during migration cleanup

### Changed

- [Offramp] Fix `all_messages_executed` overflow for 64-message commit reports by using wrapping arithmetic on the execution states formula
- [ExampleCcipSender] Remove `smalloc` global allocator requirement by boxing large account types (`InterfaceAccount`) to reduce stack usage
- [BurnMintTokenPool] Mark `AdminUpdateTokenPool.state` account as mutable
- [LockReleaseTokenPool] Mark `AdminUpdateTokenPool.state` account as mutable
- [CctpTokenPool] Mark `AdminUpdateTokenPool.state`, `TokenOfframp.chain_config`, and `TokenOnramp.chain_config` accounts as mutable

---

## [1.6.1]

- Commit [`cb23ec38649f9d23aabd0350e30d3d649ebc2174`](https://github.com/smartcontractkit/chainlink-ccip/commit/cb23ec38649f9d23aabd0350e30d3d649ebc2174)
- Git Tag: [solana-v1.6.1](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v1.6.1)

### Added

- [FeeQuoter] Support for other non-EVM families
- [RMNRemote] Support for backwards-compatible CPI Events without requiring additional accounts

---

## [1.6.0]

- Commit [`d9c8e1b0c5f`](https://github.com/smartcontractkit/chainlink-ccip/commit/d9c8e1b0c5f)
- Git Tag: [solana-v1.6.0](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v1.6.0)

### Changed

- [Token Pools] Allow setting rate limit with rate and capacity set to 0 [#1290](https://github.com/smartcontractkit/chainlink-ccip/pull/1290)

---

## [0.1.2]

- Commit [`b96a80a69ad2`](https://github.com/smartcontractkit/chainlink-ccip/commit/b96a80a69ad2)
- Git Tag: [solana-v0.1.2](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v0.1.2)

### Added

- [Token Pools] Modify Rate Limit Admin by the owner of the State PDA of the Token Pool.

---

## [0.1.1]

### Core Contracts & CCTP Token Pool

1. Commit [`7f8a0f403c3a`](https://github.com/smartcontractkit/chainlink-ccip/commit/7f8a0f403c3a)
1. Git Tag: [solana-v0.1.1-cctp](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v0.1.1-cctp)

#### Added

- **Offramp**:

    1. Buffer execution
    1. Dynamic calculation of accounts

- **Router**:

    1. Updated message routing to support the extended flow with new token pools.
    1. Support for tokens with extensions

- **CCTP Token Pool**:

    1. New **Token Pool for CCTP (Circle Cross-Chain Transfer Protocol)**.

### Lock and Release + Burn and Mint Token Pools

1. Commit: [`ee587a6c0562`](https://github.com/smartcontractkit/chainlink-ccip/commit/ee587a6c0562)
1. Git Tag: [solana-v0.1.1](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v0.1.1)

#### Added

1. Added **multisig support** when minting tokens. Tokens that have a multisig as mint authority now are able to be mint in the token pool.
1. Added a method to modify mint authority from the Signer PDA to the token multisig with validations
1. Introduced **self-served onboarding** a toggle for the global admin to configure if token pool self served is enabled or not.

---

## [0.1.0]

- Commit [`be8d09930aaa`](https://github.com/smartcontractkit/chainlink-ccip/commit/be8d09930aaa)
- Git Tag: [solana-v0.1.0](https://github.com/smartcontractkit/chainlink-ccip/releases/tag/solana-v0.1.0)

### Initial Release

This version represents the **first implementation of CCIP on Solana**.

### Added

- **Programs included** with the basic CCIP functionality on Solana:
  1. **Router**: orchestrates cross-chain message routing, includes the OnRamp (messages from Solana to any).
  1. **OffRamp**: manages receiving messages in Solana (any to Solana) and processes token price updates.
  1. **Fee Quoter**: message validation and fee calculations
  1. **Token Pools**: base contracts for token custody and transfers.
