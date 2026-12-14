# Capabilities

A fixture's `requires` lists capability tokens (`fixtures/schema/fixture.schema.json`).
interop-probe runs every server with the same set, printed by `make capabilities`
(`internal/interop/capabilities.go`); a fixture that requires a token outside it is
reported as `skip-unsupported`, never as a pass. The images have no
`print-capabilities` command: this contract is server-only
([CONTAINER_CONTRACT.md](CONTAINER_CONTRACT.md)).

| Capability | native | python | otfabric | Notes |
| --- | --- | --- | --- | --- |
| `area.db` | yes | yes | yes |  |
| `area.markers` | yes | yes | yes |  |
| `area.inputs` | yes | yes | yes |  |
| `area.outputs` | yes | yes | yes |  |
| `operation.read` | yes | yes | yes |  |
| `operation.write` | yes | yes | yes |  |
| `operation.bit` | yes | yes | yes |  |
| `operation.concurrent-read` | yes | yes | yes |  |
| `operation.reconnect` | yes | yes | yes | Client reconnect; server memory preserved |
| `operation.multi-item` | yes | yes | yes | Read Var and Write Var jobs of up to 20 items (Snap7's MaxVars), one outcome per item |
| `operation.word-length` | yes | yes | yes | S7ANY items with the word lengths CHAR, WORD, INT, DWORD, DINT and REAL; the data transport sizes of the answers differ, the bytes do not |
| `operation.pdu-negotiation` | yes | yes | yes | Setup Communication asking for 480 bytes or more is granted 480 |
| `operation.block-list` | yes | yes | no | User data, block functions, list blocks. otfabric does not serve the block functions: `unsupported`, a known difference (tests/known-differences.tsv) |
| `access.read-only-enforce` | yes | yes | yes | Reject normalised as `address-out-of-range` for native and python (item `0x0A`); otfabric sends `0x03`, `write-protected`, an intentional difference (tests/known-differences.tsv, [COMPATIBILITY.md](COMPATIBILITY.md#write-to-a-read-only-area-0x03-and-0x0a)) |

otfabric is our own go-s7comm server (`own/go-s7comm`), not a reference. The
deferred areas and services (timers, counters, SZL, block upload) have no token: see
[COMPATIBILITY.md](COMPATIBILITY.md).
