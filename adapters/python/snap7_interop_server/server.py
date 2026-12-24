"""Interop-tuned python-snap7 Server subclass.

This adapter answers Read Var and Write Var itself, single-item and multi-item
jobs alike, so that the surfaces the fixtures gate match native Snap7: item
codes, bit items, data lengths, and `0x0A` for a write to a read-only area.
Stock python-snap7 up to 3.8.0 truncated out-of-range writes and overwrote the
whole byte on a bit write; 3.9.0 no longer does.
"""

from __future__ import annotations

import logging
import struct
import time
from typing import Any

from snap7.datatypes import S7Area, S7WordLen
from snap7.s7protocol import S7Function, S7PDUType
from snap7.server import Server
from snap7.type import SrvArea, SrvEvent

logger = logging.getLogger(__name__)

# Item return codes (data section), matching Snap7 / Siemens.
_RC_SUCCESS = 0xFF
_RC_OUT_OF_RANGE = 0x05
_RC_NOT_AVAILABLE = 0x0A
_RC_DATA_TYPE = 0x07

# Transport sizes of a data item whose length is in bytes, as native Snap7
# reads them: REAL and OCTET STRING. The others (BIT, BYTE/WORD/DWORD,
# INTEGER, and DINTEGER, which Wireshark counts in bytes) count bits.
_BYTE_LENGTH_TRANSPORTS = (0x07, 0x09)
# Element size in bytes of an S7ANY word length.
_ELEMENT_SIZE = {0x02: 1, 0x03: 1, 0x04: 2, 0x05: 2, 0x06: 4, 0x07: 4, 0x08: 4, 0x1C: 2, 0x1D: 2}
_ITEM_SPEC_LEN = 12

_SRV_TO_S7 = {
    SrvArea.PE: S7Area.PE,
    SrvArea.PA: S7Area.PA,
    SrvArea.MK: S7Area.MK,
    SrvArea.DB: S7Area.DB,
    SrvArea.CT: S7Area.CT,
    SrvArea.TM: S7Area.TM,
}


class InteropServer(Server):
    """Server with Snap7-aligned OOR, bit, and read-only behavior."""

    def __init__(self, log: bool = True) -> None:
        super().__init__(log=log)
        # (S7Area, db_number) -> "read-only" | "read-write"
        self.area_access: dict[tuple[S7Area, int], str] = {}

    def register_area_with_access(
        self, area: SrvArea, index: int, data: bytearray, access: str
    ) -> int:
        rc = self.register_area(area, index, data)
        if rc == 0:
            s7_area = _SRV_TO_S7[area]
            self.area_access[(s7_area, index)] = access
        return rc

    def _read_from_memory_area(
        self, area: S7Area, db_number: int, start: int, count: int
    ) -> tuple[int, bytearray]:
        """Return the item return code and the data, as python-snap7 3.2 does."""
        area_key = (area, db_number)
        if area_key not in self.memory_areas:
            return _RC_NOT_AVAILABLE, bytearray()
        with self.area_locks[area_key]:
            area_data = self.memory_areas[area_key]
            if start < 0 or count < 0 or start + count > len(area_data):
                return _RC_OUT_OF_RANGE, bytearray()
            return _RC_SUCCESS, bytearray(area_data[start : start + count])

    def _write_to_memory_area(
        self, area: S7Area, db_number: int, start: int, write_data: bytearray
    ) -> bool:
        area_key = (area, db_number)
        if area_key not in self.memory_areas:
            return False
        if self.area_access.get(area_key, "read-write") == "read-only":
            return False
        with self.area_locks[area_key]:
            area_data = self.memory_areas[area_key]
            if start < 0 or start + len(write_data) > len(area_data):
                return False
            area_data[start : start + len(write_data)] = write_data
            return True

    def _handle_read_area(self, request: dict[str, Any], client_address: tuple[str, int]) -> bytes:
        if _item_count(request) > 1:
            return self._handle_multi_read(request)
        try:
            addr_info = self._parse_read_address(request)
            if not addr_info:
                return self._item_error_read_response(request, _RC_OUT_OF_RANGE)

            area, db_number, start, count = addr_info
            params = request.get("parameters") or {}
            addr_spec = params.get("address_spec") or {}
            word_len = addr_spec.get("word_len", S7WordLen.BYTE)

            if word_len == S7WordLen.BIT:
                return self._handle_bit_read(request, area, db_number, addr_spec)

            code, read_data = self._read_from_memory_area(area, db_number, start, count)
            if code != _RC_SUCCESS:
                return self._item_error_read_response(request, code)

            data_len = 4 + len(read_data)
            header = struct.pack(
                ">BBHHHHBB",
                0x32,
                S7PDUType.ACK_DATA,
                0x0000,
                request["sequence"],
                0x0002,
                data_len,
                0x00,
                0x00,
            )
            parameters = struct.pack(">BB", S7Function.READ_AREA, 0x01)
            data_section = struct.pack(">BBH", _RC_SUCCESS, 0x04, len(read_data) * 8) + read_data
            if self.read_callback:
                event = SrvEvent()
                event.EvtTime = int(time.time())
                event.EvtSender = 0
                event.EvtCode = 0x00004000
                event.EvtRetCode = 0
                event.EvtParam1 = 1
                event.EvtParam2 = 0
                event.EvtParam3 = len(read_data)
                event.EvtParam4 = 0
                try:
                    self.read_callback(event)
                except Exception as exc:  # noqa: BLE001
                    logger.error("Error in read callback: %s", exc)
            return header + parameters + data_section
        except Exception as exc:  # noqa: BLE001
            logger.error("Error handling read request: %s", exc)
            return self._build_error_response(request, 0x8000)

    def _handle_bit_read(
        self,
        request: dict[str, Any],
        area: S7Area,
        db_number: int,
        addr_spec: dict[str, Any],
    ) -> bytes:
        # Address in Any-pointer is bit offset for BIT transport.
        bit_addr = int(addr_spec.get("start", 0)) * 8  # start already byte-converted upstream
        # Re-parse raw bit address from request parameters.
        raw = request.get("raw_parameters") or b""
        if len(raw) >= 14:
            address = struct.unpack(">I", b"\x00" + raw[11:14])[0]
            bit_addr = address
        byte_off = bit_addr // 8
        bit_idx = bit_addr & 0x07
        area_key = (area, db_number)
        if area_key not in self.memory_areas:
            return self._item_error_read_response(request, _RC_NOT_AVAILABLE)
        with self.area_locks[area_key]:
            data = self.memory_areas[area_key]
            if byte_off >= len(data):
                return self._item_error_read_response(request, _RC_OUT_OF_RANGE)
            bit_val = 1 if (data[byte_off] >> bit_idx) & 1 else 0
        payload = bytes([bit_val])
        header = struct.pack(
            ">BBHHHHBB",
            0x32,
            S7PDUType.ACK_DATA,
            0x0000,
            request["sequence"],
            0x0002,
            4 + len(payload),
            0x00,
            0x00,
        )
        parameters = struct.pack(">BB", S7Function.READ_AREA, 0x01)
        data_section = struct.pack(">BBH", _RC_SUCCESS, 0x03, 1) + payload
        return header + parameters + data_section

    def _handle_write_area(self, request: dict[str, Any], client_address: tuple[str, int]) -> bytes:
        if _item_count(request) > 1:
            return self._handle_multi_write(request)
        try:
            addr_info = self._parse_write_address(request)
            if not addr_info:
                return self._item_error_write_response(request, _RC_OUT_OF_RANGE)

            area, db_number, start, count, write_data = addr_info
            params = request.get("parameters") or {}
            addr_spec = params.get("address_spec") or {}
            word_len = addr_spec.get("word_len", S7WordLen.BYTE)
            area_key = (area, db_number)

            if area_key not in self.memory_areas:
                return self._item_error_write_response(request, _RC_NOT_AVAILABLE)

            if self.area_access.get(area_key, "read-write") == "read-only":
                # Match Snap7 ResourceLess reject surface (0x0A).
                return self._item_error_write_response(request, _RC_NOT_AVAILABLE)

            if word_len == S7WordLen.BIT:
                return self._handle_bit_write(request, area, db_number, write_data)

            # The data must hold the item's elements, as native Snap7 checks.
            want = int(addr_spec.get("count", 0)) * _ELEMENT_SIZE.get(int(word_len), 1)
            if len(write_data) != want:
                return self._item_error_write_response(request, _RC_DATA_TYPE)

            if start < 0 or start + len(write_data) > len(self.memory_areas[area_key]):
                return self._item_error_write_response(request, _RC_OUT_OF_RANGE)

            if not self._write_to_memory_area(area, db_number, start, write_data):
                return self._item_error_write_response(request, _RC_OUT_OF_RANGE)

            return self._item_success_write_response(request)
        except Exception as exc:  # noqa: BLE001
            logger.error("Error handling write request: %s", exc)
            return self._build_error_response(request, 0x8000)

    def _handle_bit_write(
        self,
        request: dict[str, Any],
        area: S7Area,
        db_number: int,
        write_data: bytearray,
    ) -> bytes:
        raw = request.get("raw_parameters") or b""
        if len(raw) < 14:
            return self._item_error_write_response(request, _RC_OUT_OF_RANGE)
        bit_addr = struct.unpack(">I", b"\x00" + raw[11:14])[0]
        byte_off = bit_addr // 8
        bit_idx = bit_addr & 0x07
        area_key = (area, db_number)
        with self.area_locks[area_key]:
            data = self.memory_areas[area_key]
            if byte_off >= len(data):
                return self._item_error_write_response(request, _RC_OUT_OF_RANGE)
            set_bit = bool(write_data) and (write_data[0] & 0x01) != 0
            if set_bit:
                data[byte_off] = data[byte_off] | (1 << bit_idx)
            else:
                data[byte_off] = data[byte_off] & ~(1 << bit_idx)
        return self._item_success_write_response(request)

    def _handle_multi_read(self, request: dict[str, Any]) -> bytes:
        """Answer each item of a multi-item Read Var job as a single item is.

        Items are decoded from the raw parameters, so a bit item keeps its bit
        number. Every item's data but the last is padded to even length.
        """
        try:
            specs = _raw_item_specs(request)
            parts = bytearray()
            for i, spec in enumerate(specs):
                code, transport, payload = self._read_item(spec)
                if code != _RC_SUCCESS:
                    parts += struct.pack(">BBH", code, 0x00, 0x0000)
                    continue
                length = 1 if transport == 0x03 else len(payload) * 8
                parts += struct.pack(">BBH", _RC_SUCCESS, transport, length) + payload
                if i < len(specs) - 1 and len(payload) % 2:
                    parts.append(0x00)
            return _ack(request, S7Function.READ_AREA, len(specs), bytes(parts))
        except Exception as exc:  # noqa: BLE001
            logger.error("Error handling multi-item read request: %s", exc)
            return self._build_error_response(request, 0x8000)

    def _read_item(self, spec: _ItemSpec) -> tuple[int, int, bytes]:
        """Return the item return code, the transport size and the data."""
        area_key = (spec.area, spec.db_number)
        if area_key not in self.memory_areas:
            return _RC_NOT_AVAILABLE, 0x00, b""
        if spec.word_len == S7WordLen.BIT:
            with self.area_locks[area_key]:
                data = self.memory_areas[area_key]
                if spec.bit_address // 8 >= len(data):
                    return _RC_OUT_OF_RANGE, 0x00, b""
                bit = (data[spec.bit_address // 8] >> (spec.bit_address & 0x07)) & 1
            return _RC_SUCCESS, 0x03, bytes([bit])
        code, data = self._read_from_memory_area(
            spec.area, spec.db_number, spec.start, spec.byte_count
        )
        return code, 0x04, bytes(data)

    def _handle_multi_write(self, request: dict[str, Any]) -> bytes:
        """Answer each item of a multi-item Write Var job as a single item is.

        Each item's data is cut from the raw data section (every item's data
        but the last is padded to even length); an item whose data is missing
        gets 0x07. Items are applied one by one, as native Snap7 does.
        """
        try:
            specs = _raw_item_specs(request)
            section: bytes = request.get("raw_data") or b""
            codes = bytearray()
            offset = 0
            for i, spec in enumerate(specs):
                if offset + 4 > len(section):
                    codes.append(_RC_DATA_TYPE)
                    continue
                transport = section[offset + 1]
                length = struct.unpack(">H", section[offset + 2 : offset + 4])[0]
                nbytes = length if transport in _BYTE_LENGTH_TRANSPORTS else (length + 7) // 8
                data = bytearray(section[offset + 4 : offset + 4 + nbytes])
                offset += 4 + nbytes
                if i < len(specs) - 1 and nbytes % 2:
                    offset += 1
                if len(data) != nbytes or (
                    spec.word_len != S7WordLen.BIT and nbytes != spec.byte_count
                ):
                    codes.append(_RC_DATA_TYPE)
                    continue
                codes.append(self._write_item(spec, data))
            return _ack(request, S7Function.WRITE_AREA, len(specs), bytes(codes))
        except Exception as exc:  # noqa: BLE001
            logger.error("Error handling multi-item write request: %s", exc)
            return self._build_error_response(request, 0x8000)

    def _write_item(self, spec: _ItemSpec, data: bytearray) -> int:
        """Write one item; return its item return code."""
        area_key = (spec.area, spec.db_number)
        if area_key not in self.memory_areas:
            return _RC_NOT_AVAILABLE
        if self.area_access.get(area_key, "read-write") == "read-only":
            return _RC_NOT_AVAILABLE
        with self.area_locks[area_key]:
            area_data = self.memory_areas[area_key]
            if spec.word_len == S7WordLen.BIT:
                byte_off, bit_idx = spec.bit_address // 8, spec.bit_address & 0x07
                if byte_off >= len(area_data):
                    return _RC_OUT_OF_RANGE
                if data and data[0] & 0x01:
                    area_data[byte_off] |= 1 << bit_idx
                else:
                    area_data[byte_off] &= ~(1 << bit_idx) & 0xFF
                return _RC_SUCCESS
            if spec.start + len(data) > len(area_data):
                return _RC_OUT_OF_RANGE
            area_data[spec.start : spec.start + len(data)] = data
            return _RC_SUCCESS

    def _item_success_write_response(self, request: dict[str, Any]) -> bytes:
        header = struct.pack(
            ">BBHHHHBB",
            0x32,
            S7PDUType.ACK_DATA,
            0x0000,
            request["sequence"],
            0x0002,
            0x0001,
            0x00,
            0x00,
        )
        parameters = struct.pack(">BB", S7Function.WRITE_AREA, 0x01)
        return header + parameters + bytes([_RC_SUCCESS])

    def _item_error_write_response(self, request: dict[str, Any], code: int) -> bytes:
        header = struct.pack(
            ">BBHHHHBB",
            0x32,
            S7PDUType.ACK_DATA,
            0x0000,
            request["sequence"],
            0x0002,
            0x0001,
            0x00,
            0x00,
        )
        parameters = struct.pack(">BB", S7Function.WRITE_AREA, 0x01)
        return header + parameters + bytes([code & 0xFF])

    def _item_error_read_response(self, request: dict[str, Any], code: int) -> bytes:
        header = struct.pack(
            ">BBHHHHBB",
            0x32,
            S7PDUType.ACK_DATA,
            0x0000,
            request["sequence"],
            0x0002,
            0x0004,
            0x00,
            0x00,
        )
        parameters = struct.pack(">BB", S7Function.READ_AREA, 0x01)
        data_section = struct.pack(">BBH", code & 0xFF, 0x00, 0x0004)
        return header + parameters + data_section

    def _parse_data_section(self, data_section: bytes) -> dict[str, Any]:
        """Parse write/read data; fix bit-length flooring in upstream (1 bit → 0 bytes)."""
        if len(data_section) == 1:
            return {
                "return_code": data_section[0],
                "transport_size": 0,
                "data_length": 0,
                "data": b"",
            }
        if len(data_section) >= 4:
            return_code = data_section[0]
            transport_size = data_section[1]
            data_length = struct.unpack(">H", data_section[2:4])[0]
            if transport_size in (0x00, *_BYTE_LENGTH_TRANSPORTS):
                actual_data = data_section[4 : 4 + data_length]
            else:
                nbytes = (data_length + 7) // 8
                actual_data = data_section[4 : 4 + nbytes]
            return {
                "return_code": return_code,
                "transport_size": transport_size,
                "data_length": data_length,
                "data": actual_data,
            }
        return {"raw_data": data_section}


class _ItemSpec:
    """One S7ANY item of a Read Var or Write Var job, from the raw parameters."""

    __slots__ = ("area", "db_number", "word_len", "count", "bit_address")

    def __init__(self, raw: bytes) -> None:
        _, _, _, word_len, count, db_number, area, addr = struct.unpack(">BBBBHHB3s", raw)
        self.area = S7Area(area)
        self.db_number: int = db_number
        self.word_len: int = word_len
        self.count: int = count
        self.bit_address: int = int.from_bytes(addr, "big")

    @property
    def start(self) -> int:
        """The item's first byte (timers and counters: two bytes per element)."""
        if self.word_len in (S7WordLen.TIMER, S7WordLen.COUNTER):
            return self.bit_address * 2
        return self.bit_address // 8

    @property
    def byte_count(self) -> int:
        """The item's length in bytes."""
        if self.word_len in (S7WordLen.TIMER, S7WordLen.COUNTER, S7WordLen.WORD, S7WordLen.INT):
            return self.count * 2
        if self.word_len in (S7WordLen.DWORD, S7WordLen.DINT, S7WordLen.REAL):
            return self.count * 4
        return self.count


def _item_count(request: dict[str, Any]) -> int:
    raw = request.get("raw_parameters") or b""
    return raw[1] if len(raw) >= 2 else 1


def _raw_item_specs(request: dict[str, Any]) -> list[_ItemSpec]:
    raw: bytes = request.get("raw_parameters") or b""
    n = _item_count(request)
    if len(raw) < 2 + n * _ITEM_SPEC_LEN:
        raise ValueError(f"{n} items need {2 + n * _ITEM_SPEC_LEN} parameter bytes, got {len(raw)}")
    return [_ItemSpec(raw[2 + i * _ITEM_SPEC_LEN : 2 + (i + 1) * _ITEM_SPEC_LEN]) for i in range(n)]


def _ack(request: dict[str, Any], function: int, items: int, data: bytes) -> bytes:
    header = struct.pack(
        ">BBHHHHBB",
        0x32,
        S7PDUType.ACK_DATA,
        0x0000,
        request["sequence"],
        0x0002,
        len(data),
        0x00,
        0x00,
    )
    return header + struct.pack(">BB", function, items) + data
