# Native bank module

XPLA uses the Cosmos SDK bank keeper and module directly. The bank store,
module name, genesis format, query routes and message routes remain unchanged.
This change does not add, remove or rename a store.

The custom `x/bank` module and its ERC20/CW20 virtual-denom bridge are removed.
Bank transfers, balance queries, supply queries, send-enabled policies and
precompile funds now use stored Cosmos bank coins exclusively.

Denoms beginning with `xerc20:` or `xcw20:` no longer resolve to contracts.
If syntactically valid under the SDK's denom rules, these strings are ordinary
bank denoms: their balances and supply come from the bank store. Without stored
coins, queries return zero and transfers fail for insufficient funds.

ERC20 contracts remain usable through EVM transactions and contract queries.
CW20 contracts remain usable through Wasm execute and smart-query messages.
The bank, Wasm and ICS20 precompiles continue to support native Cosmos bank
coins, including IBC vouchers.

The shared EVM StateDB context and Wasm messenger decorator used only by the
removed bridge are also removed. Native Wasm cache rollback, EVM failed-action
gas settlement, exact account identity and native balance-event reconciliation
remain in place.
