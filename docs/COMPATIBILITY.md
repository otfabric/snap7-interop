# Compatibility notes

Upstream constraints and classified differences between the native Snap7 adapter
and the pure-Python adapter.

Do not encode unresolved assumptions into the fixture schema. Characterize
behavior first, then document it here and in fixture `requires` / capabilities.

Human-facing scope summary: [README.md](../README.md).

## Status

Both adapters consume the same compiled fixtures. Black-box equivalence is gated
by `make interop`. The canonical matrix (22 fixtures) passes on pinned
`linux/amd64` and `linux/arm64` images.

## Native Snap7

| Topic | Finding | Impact |
| --- | --- | --- |
| Pinned revision | `f6ff90317ca5d54250f4dcd29209689a74e26d82` (SCADACS/snap7) | Native Dockerfile + `versions.yaml` |
| License | LGPL-3.0-or-later | Dynamic link; notices in `THIRD_PARTY_NOTICES.md` and image `/usr/share/doc/snap7/` |
| Architectures | Upstream unix makefiles lack aarch64; in-tree `adapters/native/snap7/aarch64_linux.mk` | `linux/amd64` and `linux/arm64` images |
| Port 102 without root | `CAP_NET_BIND_SERVICE` via `setcap` / `cap_add` | Avoid permanent root |
| Area registration | `Srv_RegisterArea` keeps caller-owned buffers | Do not reallocate registered vectors |
| Access policy | RegisterArea ignores `access`; RO fixtures use ResourceLess RW callback | Rejected RO writes → item code `0x0A` → normalized `address-out-of-range` |
| Out-of-range | RegisterArea path → item code `0x05` | Normalized `address-out-of-range` |
| Concurrent clients | Supported | `concurrent-reads` |
| Timers / counters | **deferred** | Not in schema v1 |
| Identify / SZL / CPU state | Upstream-specific | **deferred** characterization |
| Multi-item jobs in read-only mode | ResourceLess callback mode crashes (SIGSEGV) after answering a Read Var job of 11 to 15 items or more, or a two-item read whose answer exceeds the PDU; RegisterArea mode does not | Fixtures with a read-only area have at most 10 items ([below](#characterisation-of-the-schema-11-operations)) |
| Word lengths in read-only mode | The ResourceLess callback refuses CHAR, INT and DINT items (`0x0A`) | `word-lengths` has no read-only area |
| Event codes | Implementation diagnostics only | Not part of interop pass/fail |

## Pure-Python (`python-snap7`)

| Topic | Finding | Impact |
| --- | --- | --- |
| Pinned release | `python-snap7==3.9.0` | `adapters/python/requirements.txt` |
| Server API | `InteropServer` subclass of `snap7.server.Server` | Aligns OOR / bit / RO with native Snap7 |
| Native library | Absent from wheel; build/test assert no `libsnap7` | Release-blocking if violated |
| Access policy | Stock `register_area(read_only=True)` (since 3.6.0) refuses with item `0x03`; the adapter does not use it and refuses with `0x0A` | Matches native ResourceLess surface |
| Out-of-range | Stock answers item `0x05` for reads, and since 3.9.0 refuses the whole write with `0x05` as well (3.8.0 truncated it); the adapter returns item `0x05` for both in its own handlers | Matches native RegisterArea |
| Bit writes | Stock writes one bit since 3.9.0 (3.8.0 overwrote the whole byte); the adapter writes one bit in its own handler | Matches native Snap7 |
| Multi-item Read Var / Write Var | 3.2.1 answered one item (4 bytes of DB1, or the first item written); 3.8.0 parses every item, and the adapter's single-item override answered `0x05` for them. Since v0.8.0 the adapter answers each item with the single-item rules (bit items by bit number, `0x05`, `0x0A`, `0x07` for missing data), padding all but the last to even length | `adapters/python/tests/test_multi_item.py`; fixtures `multi-item-read`, `multi-item-write`, `multi-item-read-only` |
| Data length of a write | Stock 3.8.0 read the REAL (`0x07`) length in bits and wrote 1 byte of 4; 3.9.0 reads the REAL, BIT and DINTEGER lengths in bytes. The adapter reads REAL and OCTET STRING lengths in bytes, DINTEGER (`0x06`) in bits, and refuses data that does not fill the item with `0x07`, as native Snap7 does | `adapters/python/tests/test_multi_item.py`; fixture `word-lengths` |
| Concurrent clients | Thread-per-client | `concurrent-reads` |
| Timers / counters | **deferred** | Not in schema v1 |
| Identify / SZL / CPU state | Upstream-specific | **deferred** |

## Capabilities

The capability tokens and which adapter has them: [CAPABILITIES.md](CAPABILITIES.md).

## Known differences (classified)

| Topic | Native | Python | Interop handling |
| --- | --- | --- | --- |
| Distinct `write-protected` (item `0x03`) | ResourceLess callback fails as not-available (`0x0A`) | Matches native with `0x0A` | Fixture `read-only-reject` expects `address-out-of-range`; follow-up read proves bytes unchanged. Our own `otfabric` image (not a reference) sends `0x03`, reported as `write-protected`: an intentional difference, listed in `tests/known-differences.tsv` ([below](#write-to-a-read-only-area-0x03-and-0x0a)) |
| Identify / SZL / CPU state | Upstream-specific | Upstream-specific | Deferred — not in fixture matrix |
| Timers / counters | Deferred | Deferred | Not in schema v1 until characterized |
| Block list | Answered | Answered, identical | Fixture `block-list`. The `otfabric` image refuses user data (`0x8104`): `unsupported`, listed in `tests/known-differences.tsv` |

## Characterisation of the schema 1.1 operations

Probed before writing the 1.1.0 fixtures: native Snap7 (SCADACS f6ff903),
python-snap7 3.9.0 behind the adapter, and the `otfabric` image (go-s7comm
v0.27.0), all with a 480-byte PDU and raw S7 PDUs. A fixture covers only what
both references agree on; the rest is recorded here.

**In the fixtures (the references agree)**

| Behaviour | native | python | otfabric |
| --- | --- | --- | --- |
| Multi-item Read Var: mixed areas, bits, odd lengths with a fill byte, per-item `0x05` and `0x0A` | yes | yes | yes |
| 20 items in one job | yes | yes | yes |
| Multi-item Write Var: items applied one by one, a refused item among accepted ones | yes | yes | yes |
| Multi-item write with read-only items | `0x0A` per item | `0x0A` per item | `0x03` per item (known difference) |
| Reads with CHAR, WORD, INT, DWORD, DINT, REAL items | same bytes | same bytes | same bytes |
| Writes with WORD and DWORD (`0x04`), INT (`0x05`), REAL (`0x07`, length in bytes) | accepted | accepted | accepted |
| Setup Communication asking for 480, 960, 2000 | 480 | 480 | 480 |
| Write of 452 bytes, read of 462 bytes (a full 480-byte PDU) | accepted | accepted | accepted |
| Block list | DB count, other types 0 | identical | `0x8104` (known difference) |

The data transport size of a read answer differs (native: `0x09` for CHAR,
`0x05` for INT and DINT, `0x07` for REAL; python: `0x04`); the probe decodes
each to the same bytes. Native's fill byte is not initialised (for example
`0xb7`); the probe ignores fill bytes.

**Not in the fixtures (the references differ, or a server fails)**

| Case | native | python | otfabric |
| --- | --- | --- | --- |
| Setup Communication asking for 240 or 100 | 480 | 240, 100 | 240, 100 |
| Read Var of 21 or 30 items | answers the first 20 (`0414`) | answers all | answers all |
| Read answer larger than the PDU (463 or 600 bytes, or 2 × 300) | answered (beyond the PDU) | answered (beyond the PDU) | `0x8500` |
| Write request of 453 bytes (one byte over the PDU) | accepted | accepted | connection closed |
| Multi-item read of 11 to 15 or more items, read-only mode | **crash** (SIGSEGV after the answer) | answered | answered |
| BIT read with count 2 | `0x05` | success | `0x05` |
| DINT write, data transport `0x06`, length in bytes | `0x07` (reads it as bits) | `0x07` since v0.9.0 | accepted (reads it as bytes, as Wireshark does) |
| Write data shorter than the item | `0x07` | `0x07` since v0.9.0 | `0x07` |
| Data transport size `0x00` | accepted | accepted | `0x8104` |
| Element count 0 | success | success | `0x05` |
| Unknown area code | `0x0A` | `0x05` | `0x0A` |
| Read transport size `0x00` | `0x05` | success | `0x06` |
| Syntax ID `0xB0` | ignored | ignored | `0x8104` |
| Byte read with the bit bits of the address set | `0x05` | success | `0x05` |
| Timers and counters | `0x0A` | `0x0A` | `0x0A` (no fixture can register them) |
| Unknown function `0x99` | no answer (timeout) | `0x8001`, ROSCTR 2 | `0x8104` |
| PLC stop | accepted | accepted | `0x8104` |
| SZL `0x0011`, `0x001C`, `0x0424`, `0x0131`, `0x0000` | refused (`d402`) | answered | `0x8104` |
| Read clock | answered (time-dependent) | answered (time-dependent) | `0x8104` |

The native crash is in Snap7's ResourceLess path, which the adapter uses only
for a fixture with a read-only area. Reported upstream as
[SCADACS/snap7#27](https://github.com/SCADACS/snap7/issues/27), tracked in [#46](https://github.com/otfabric/snap7-interop/issues/46).

### Write to a read-only area: `0x03` and `0x0A`

The `read-only-reject` fixture records what Snap7 and python-snap7 do, not
Siemens conformance. Both references answer a write to a read-only DB with item
code `0x0A`; our `otfabric` image answers `0x03`. That is an intentional
semantic difference, not a bug on either side.

| Source | `0x03` | `0x05` | `0x0A` |
|---|---|---|---|
| Siemens, STEP 7 V20, [Use of FETCH/WRITE (S7-300, S7-400)](https://docs.tia.siemens.cloud/r/en-us/v20/editing-devices-and-networks/configure-networks/communication-via-connections/connection-types-s7-300-s7-400-s7-1500/fetch/write-mode-s7-300-s7-400/use-of-fetch/write-s7-300-s7-400), diagnostic-buffer codes | Object access is not allowed | Invalid address (syntax ID, range, type, bit number) | The object does not exist, or the range limit was exceeded |
| Wireshark [packet-s7comm.c](https://github.com/wireshark/wireshark/blob/master/epan/dissectors/packet-s7comm.c), item return values | Accessing the object not allowed | Invalid address | Object does not exist |
| Apache PLC4X S7 model, [DataTransportErrorCode](https://github.com/apache/plc4x/blob/develop/plc4go/protocols/s7/readwrite/model/DataTransportErrorCode.go) | `ACCESS_DENIED` | `INVALID_ADDRESS` | `NOT_FOUND` |
| python-snap7 3.9.0 (the python adapter's pin) `S7_RETURN_CODES` (client) | Accessing the object not allowed | Invalid address | Object does not exist |
| Snap7 (SCADACS f6ff903) `s7_types.h` | not defined | `Code7AddressOutOfRange` | `Code7ResItemNotAvailable` |
| Recorded: CPU 1214C DC/DC/DC (S7-1200, firmware V4.2), DB write-protected, PUT/GET on ([capture](https://github.com/gijzelaerr/python-snap7/issues/976#issuecomment-6800464989)) | sent for a write to the write-protected DB | | |

- The Siemens table is published for the FETCH/WRITE diagnostic buffer, not
  explicitly for the S7comm Write Var item byte; its values and meanings agree
  with the other sources.
- Why the references send `0x0A`: Snap7 has no read-only areas. The native
  adapter refuses the write in its ResourceLess callback, and Snap7 turns any
  refused callback into `Code7ResItemNotAvailable` (`0x0A`). The python adapter
  copies that surface on purpose. python-snap7's own `Server` has read-only
  areas since 3.6.0 (`register_area(..., read_only=True)`) and refuses a write
  to one with `0x03`, citing the same S7-1214C capture; the adapter keeps
  `0x0A` so that the two references agree.
- `0x0A` also covers "range limit exceeded", so it is not wrong in every case.
  For a valid address in an existing, readable DB that is refused only because
  it is write-protected, `0x03` is the closer match.
- A CPU can also refuse the whole job at header level: error class/code
  `0x81/0x04` or `0x85` when PUT/GET is off, `0x83/0x04` on an S7-300
  ([PLC4X, 2026-08-16](https://www.mail-archive.com/commits@plc4x.apache.org/msg24099.html)).
  Connection-level access control is a different case from per-item write
  protection; the fixtures do not normalise one into the other.
- A real CPU sends `0x03`: a CPU 1214C DC/DC/DC (S7-1200, firmware V4.2) with
  DB 1 write-protected and PUT/GET enabled answers a python-snap7 write to
  DB1.DBB0 with item code `0x03` and no header error. The Wireshark capture was
  posted on [python-snap7#976](https://github.com/gijzelaerr/python-snap7/issues/976#issuecomment-6800464989);
  go-s7comm keeps it byte-identical in `testdata/captures/python-snap7/` and its
  `wire` and `server` tests pin it. So the `otfabric` image's `0x03` is what this
  CPU sends, and the references' `0x0A` is not. An S7-300, S7-400 or S7-1500
  answering this case is not recorded yet. The clarification questions to
  [python-snap7](https://github.com/gijzelaerr/python-snap7/issues/976),
  [Snap7 (SCADACS)](https://github.com/SCADACS/snap7/issues/26) and
  [Apache PLC4X](https://github.com/apache/plc4x/discussions/2850) are tracked in
  [otfabric/snap7-interop#19](https://github.com/otfabric/snap7-interop/issues/19).
