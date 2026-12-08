# PegIn claim recovery

Use this runbook when a log line names it, or when a peg-in claim stays `submitting` or `retryable_failure` for much longer than `MINING_WAIT_TIMEOUT` plus one BTC block.

## How the LPS keeps claims

The LPS stores one document per deposit in the MongoDB collection `peginClaims`, keyed by `rsk_address` and `deposit_txid`. Its `state` is one of:

- `submitting`: stored before the claim transaction is sent. `tx_hash` is set once the send returns a hash.
- `claimed`: this LP holds the claim on chain.
- `race_lost`: the peg-in can't be claimed by this LP anymore.
- `retryable_failure`: the claim will be tried again, always after a dry run.

The deposit watcher passes every unspent deposit of a watched address to the claim step once per new BTC block, also when a claim is already stored.

## Automatic repair

| Stored claim | When the LPS checks it again | What it does |
| --- | --- | --- |
| `submitting` | `MINING_WAIT_TIMEOUT` (default 300 seconds) after its last update | Reads the claim from the contract. |
| `claimed` | `MINING_WAIT_TIMEOUT` after its last update, while the deposit has at most the bridge's required confirmations minus 2 | Reads the claim from the contract. While this LP still holds it, only `call_success` changes, when the contract shows a different payment result. |
| No stored claim, and the dry run, the gas estimate or the mined transaction says the peg-in was already processed | At once | Reads the claim from the contract. |

Once a `claimed` claim's deposit has the bridge's required confirmations minus 1, the claim check no longer reads it, so it never works on a claim the resolve step may be settling.

Reading the claim from the contract calls `getPegInClaim(pegInId)` on the PegIn contract:

| Contract answer | Stored state |
| --- | --- |
| This LP is the claimer and `requestBlock` is not 0 | `claimed`, with `call_success` from the contract and, as `tx_hash`, the transaction whose `PegInRequested` event for this `pegInId` and this LP is in block `requestBlock`. The resolve step reads this hash. |
| Another LP is the claimer and `requestBlock` is not 0 | `race_lost` |
| `requestBlock` is 0 and a claimer is set: the peg-in was settled before any LP claimed it, and the claimer is whoever resolved it | `race_lost` |
| No claimer, and the stored claim transaction is still pending | Nothing changes. The LPS checks again on the next BTC block. |
| No claimer, and no stored claim transaction is pending | `retryable_failure`. The LPS claims the deposit again only after a dry run passes. |

### What to look for in the logs

| Log line | Meaning |
| --- | --- |
| `PegIn deposit X for Y is stored as claimed, but the contract no longer shows this liquidity provider as its claimer (claim transaction Z); a reorg may have removed the claim` | A reorg removed the claim. The next line says what was stored. |
| `PegIn deposit X for Y is claimed by this liquidity provider on chain in transaction Z, pegInId W; stored as claimed` | The result of a claim was lost and is now stored. No action needed. |
| `PegIn claim of deposit X for Y now stores the user payment result read from the contract: success Z` | The stored payment result was wrong, usually because the claim event couldn't be read. It is fixed now. No action needed. |
| `PegIn deposit X for Y was claimed by another liquidity provider` | No action needed. |
| `PegIn deposit X for Y was settled before any liquidity provider claimed it` | No action needed. This LP fronted nothing for it. |
| `Nobody has claimed PegIn deposit X for Y on chain, but its claim transaction Z is still pending, so it is not sent again; if it stays pending, see docs/PegIn-Claim-Recovery.md` | The LPS waits for its own transaction. If the line repeats for many blocks, see [An earlier claim transaction is still pending](#an-earlier-claim-transaction-is-still-pending). |
| `Nobody has claimed PegIn deposit X for Y on chain, so it will be claimed again once a dry run passes (earlier claim transaction: Z)` | The earlier transaction is gone from the node, so the LPS sends a new claim. No action needed. |
| `Error claiming PegIn deposit X for Y: ... the stored PegIn claim could not be checked on chain, see docs/PegIn-Claim-Recovery.md: ...` | A deposit, contract or `PegInRequested` event read failed. The LPS tries again on the next BTC block. See [Reads keep failing](#reads-keep-failing) if it repeats. |

## Cases the LPS can't fix by itself

### Reads keep failing

The claim stays in its state while the reads fail.

1. Check that `RSK_ENDPOINT` and the BTC node answer and are in sync.
2. Check that `PEGIN_CONTRACT_ADDRESS` is the PegIn contract of the network, and that the deployed contract has `getPegInClaim`. For example, with Foundry:

   ```bash
   cast call <PEGIN_CONTRACT_ADDRESS> "getPegInClaim(bytes32)(address,bool,uint256,uint256,uint256,uint256)" 0x<peg_in_id> --rpc-url <RSK_ENDPOINT>
   ```

3. If the same read fails on a healthy node, record the deposit, the `peg_in_id` and the error, then escalate.

### An earlier claim transaction is still pending

The LPS doesn't send a new claim while its earlier claim transaction is pending: a new one would have a higher nonce and couldn't be mined first. If the earlier one stays pending, for example with a gas price below what the network now accepts, the deposit stays unclaimed, and every later transaction of the LP account waits behind it.

1. Compare the LP account's nonces. A `pending` count above the `latest` count means transactions are waiting:

   ```bash
   curl -s -X POST -H 'Content-Type: application/json' --data '{"jsonrpc":"2.0","id":1,"method":"eth_getTransactionCount","params":["<LP RSK address>","latest"]}' <RSK_ENDPOINT>
   curl -s -X POST -H 'Content-Type: application/json' --data '{"jsonrpc":"2.0","id":1,"method":"eth_getTransactionCount","params":["<LP RSK address>","pending"]}' <RSK_ENDPOINT>
   ```

2. Replace the stuck transaction with one that has the same nonce and a higher gas price, or cancel it with a zero-value transfer from the LP account to itself with that nonce.
3. Once the stored transaction is no longer pending, the LPS reads the contract on the next BTC block. If the transaction was cancelled, it sends a new claim after a dry run. If the replacement claimed the peg-in, a `submitting` claim is stored as `claimed` with the replacement's hash, and no further action is needed.
4. If the claim was already `claimed` (a reorg put its transaction back in the mempool) and the replacement claimed the peg-in again, the LPS keeps the old `tx_hash`, but the resolve step reads it. Stop the LPS, back up MongoDB, set `tx_hash` to the replacement's hash, and start the LPS:

   ```javascript
   db.peginClaims.updateOne({ rsk_address: "<rsk_address>", deposit_txid: "<deposit_txid>" }, { $set: { tx_hash: "<replacement transaction hash>", updated_at: new Date() } })
   ```

### A stuck claim whose deposit is no longer listed

The LPS checks a claim again only while its deposit is an unspent output of a watched address. If the deposit was spent first, for example because the peg-in was settled and the federation moved the funds, the claim keeps its state.

1. Find old claims that never reached a final state:

   ```javascript
   db.peginClaims.find({ state: { $in: ["submitting", "retryable_failure"] }, updated_at: { $lt: new Date(Date.now() - 24 * 3600 * 1000) } })
   ```

2. For each one, read the claim from the contract with the `cast call` command above, using its `peg_in_id`.
3. Stop the LPS, back up MongoDB, and set the fields from the [contract answer table](#automatic-repair). For a claim this LP holds, take `call_success` from the second value `cast call` prints, and `tx_hash` from the `PegInRequested` event in the block that `cast call` prints last (`requestBlock`). The resolve step reads this hash, and the stored one may belong to a transaction that reverted:

   ```bash
   cast logs --from-block <requestBlock> --to-block <requestBlock> --address <PEGIN_CONTRACT_ADDRESS> --rpc-url <RSK_ENDPOINT> --json | jq -r '.[] | select(.topics[1] == "0x<peg_in_id>") | .transactionHash'
   ```

   ```javascript
   db.peginClaims.updateOne({ rsk_address: "<rsk_address>", deposit_txid: "<deposit_txid>" }, { $set: { state: "claimed", call_success: <true or false from the contract>, tx_hash: "<transaction hash from cast logs>", updated_at: new Date() } })
   ```

   For a peg-in another LP claimed, or one settled before any LP claimed it:

   ```javascript
   db.peginClaims.updateOne({ rsk_address: "<rsk_address>", deposit_txid: "<deposit_txid>" }, { $set: { state: "race_lost", call_success: false, updated_at: new Date() } })
   ```

4. Start the LPS.

A `claimed` claim whose transaction a reorg removed after its deposit reached the bridge's required confirmations minus 1 is not checked again either. Such a deep reorg is not expected on Rootstock. If it happens, the resolve step settles the peg-in as unclaimed, the user gets the deposit, and this LP fronted nothing for it.
