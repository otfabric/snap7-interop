"""Multi-item Read Var and Write Var jobs through the adapter.

python-snap7 3.2.1 answered a multi-item job as a single item (4 bytes of DB1,
or the first item written); 3.8.0 parses the items but the adapter's single-item
override answered 0x05 for them all. The adapter now answers every item as it
answers a single one, with native Snap7's item codes.
"""

from __future__ import annotations

import struct

from snap7.type import SrvArea

from snap7_interop_server.server import InteropServer

DB, MK = 0x84, 0x83
BIT, BYTE, WORD = 0x01, 0x02, 0x04


def item(area: int, db: int, start_bit: int, count: int, word_len: int = BYTE) -> bytes:
    """One S7ANY item."""
    return struct.pack(
        ">BBBBHHB", 0x12, 0x0A, 0x10, word_len, count, db, area
    ) + start_bit.to_bytes(3, "big")


def job(function: int, items: list[bytes], data: bytes = b"") -> bytes:
    params = bytes([function, len(items)]) + b"".join(items)
    return struct.pack(">BBHHHH", 0x32, 0x01, 0, 7, len(params), len(data)) + params + data


def data_item(payload: bytes, transport: int = 0x04, last: bool = False) -> bytes:
    length = len(payload) if transport in (0x03, 0x09) else len(payload) * 8
    out = struct.pack(">BBH", 0x00, transport, length) + payload
    if not last and len(payload) % 2:
        out += b"\x00"
    return out


def server() -> InteropServer:
    srv = InteropServer(log=False)
    srv.register_area_with_access(SrvArea.DB, 1, bytearray(range(16)), "read-write")
    srv.register_area_with_access(SrvArea.DB, 2, bytearray(8), "read-only")
    srv.register_area_with_access(SrvArea.MK, 0, bytearray([0b0000_0100]), "read-write")
    return srv


def answer(srv: InteropServer, pdu: bytes) -> tuple[bytes, bytes]:
    req = srv._parse_request(pdu)
    handler = srv._handle_read_area if pdu[10] == 0x04 else srv._handle_write_area
    resp = handler(req, ("127.0.0.1", 1))
    assert resp[0] == 0x32 and resp[1] == 0x03
    assert resp[10:12] == b"\x00\x00", "no header error"
    data_len = struct.unpack(">H", resp[8:10])[0]
    return resp[12:14], resp[14 : 14 + data_len]


def test_multi_item_read() -> None:
    srv = server()
    params, data = answer(
        srv,
        job(
            0x04,
            [
                item(DB, 1, 2 * 8, 3),  # bytes 2..4: odd, padded
                item(MK, 0, 2, 1, BIT),  # M0.2 = 1
                item(DB, 1, 14 * 8, 4),  # past the end of DB1
                item(DB, 9, 0, 1),  # no DB9
                item(DB, 1, 0, 1, WORD),  # one word: bytes 0..1, last
            ],
        ),
    )
    assert params == b"\x04\x05"
    assert data == (
        b"\xff\x04\x00\x18"
        + b"\x02\x03\x04"
        + b"\x00"
        + b"\xff\x03\x00\x01"
        + b"\x01"
        + b"\x00"
        + b"\x05\x00\x00\x00"
        + b"\x0a\x00\x00\x00"
        + b"\xff\x04\x00\x10"
        + b"\x00\x01"
    )


def test_multi_item_write() -> None:
    srv = server()
    params, codes = answer(
        srv,
        job(
            0x05,
            [
                item(DB, 1, 0, 3),
                item(MK, 0, 3, 1, BIT),
                item(DB, 2, 0, 2),
                item(DB, 1, 15 * 8, 2),
                item(DB, 1, 10 * 8, 2),
            ],
            data_item(b"\xaa\xbb\xcc")
            + data_item(b"\x01", transport=0x03)
            + data_item(b"\x11\x22")
            + data_item(b"\x33\x44")
            + data_item(b"\x55\x66", last=True),
        ),
    )
    assert params == b"\x05\x05"
    assert codes == b"\xff\xff\x0a\x05\xff"
    db1 = srv.memory_areas[(srv_area(SrvArea.DB), 1)]
    assert bytes(db1[0:3]) == b"\xaa\xbb\xcc"
    assert bytes(db1[10:12]) == b"\x55\x66"
    assert db1[15] == 15, "an out-of-range item writes nothing"
    assert bytes(srv.memory_areas[(srv_area(SrvArea.DB), 2)]) == bytes(8), (
        "a read-only area is not written"
    )
    assert srv.memory_areas[(srv_area(SrvArea.MK), 0)][0] == 0b0000_1100, "only M0.3 is set"


def test_multi_item_write_with_missing_data() -> None:
    srv = server()
    _, codes = answer(
        srv, job(0x05, [item(DB, 1, 0, 2), item(DB, 1, 4, 2)], data_item(b"\x01\x02", last=True))
    )
    assert codes == b"\xff\x07"


def srv_area(area: SrvArea):  # type: ignore[no-untyped-def]
    from snap7_interop_server.server import _SRV_TO_S7

    return _SRV_TO_S7[area]


REAL, DINT = 0x08, 0x07


def test_single_real_write_counts_bytes() -> None:
    """A REAL item's data length (transport 0x07) is in bytes, as native Snap7 reads it."""
    srv = server()
    _, codes = answer(
        srv,
        job(0x05, [item(DB, 1, 4 * 8, 1, REAL)], data_item(b"\x3f\x80\x00\x00", 0x07, last=True)),
    )
    assert codes == b"\xff"
    assert bytes(srv.memory_areas[(srv_area(SrvArea.DB), 1)][4:8]) == b"\x3f\x80\x00\x00"


def test_single_write_with_short_data_is_refused() -> None:
    """Data shorter than the item gets 0x07 and writes nothing, as native Snap7 answers."""
    srv = server()
    _, codes = answer(srv, job(0x05, [item(DB, 1, 0, 4)], data_item(b"\xaa\xbb", last=True)))
    assert codes == b"\x07"
    assert bytes(srv.memory_areas[(srv_area(SrvArea.DB), 1)][0:2]) == b"\x00\x01"


def test_dint_data_length_counts_bits_like_native() -> None:
    """Native Snap7 reads a DINTEGER (0x06) data length in bits: 4 is a mismatch (0x07)."""
    srv = server()
    _, codes = answer(
        srv, job(0x05, [item(DB, 1, 8 * 8, 1, DINT)], b"\x00\x06\x00\x04\x01\x02\x03\x04")
    )
    assert codes == b"\x07"
    assert bytes(srv.memory_areas[(srv_area(SrvArea.DB), 1)][8:12]) == bytes(range(8, 12))
