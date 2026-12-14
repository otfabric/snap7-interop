package s7client

import (
	"encoding/binary"
	"fmt"
	"time"
)

// Item is one S7ANY item of a Read Var or Write Var job (schema 1.1.0).
type Item struct {
	AreaType string
	Number   int
	Offset   int    // byte offset
	Bit      int    // bit number, when IsBit
	IsBit    bool   // a single bit (transport BIT, count 1)
	Length   int    // bytes to read (read items)
	WordLen  string // "" or byte, char, word, int, dword, dint, real
	Data     []byte // bytes to write (write items); one byte 0/1 for a bit
}

// ItemResult is the answer to one item.
type ItemResult struct {
	Outcome Outcome
	Code    byte // item return code
	Data    []byte
}

// MaxItems is the item limit of a job: Snap7's MaxVars.
const MaxItems = 20

// wordLenCode returns the S7ANY transport size and element size of a word
// length.
func wordLenCode(w string) (code byte, size int, ok bool) {
	switch w {
	case "", "byte":
		return 0x02, 1, true
	case "char":
		return 0x03, 1, true
	case "word":
		return 0x04, 2, true
	case "int":
		return 0x05, 2, true
	case "dword":
		return 0x06, 4, true
	case "dint":
		return 0x07, 4, true
	case "real":
		return 0x08, 4, true
	}
	return 0, 0, false
}

// dataTransport returns the transport size of a write item's data and
// whether its length counts bytes (else bits): BIT 0x03, BYTE/WORD/DWORD
// 0x04 and INTEGER 0x05 in bits; DINTEGER 0x06, REAL 0x07 and OCTET STRING
// 0x09 in bytes.
func dataTransport(it Item) (code byte, inBytes bool) {
	switch {
	case it.IsBit:
		return 0x03, false
	case it.WordLen == "char":
		return 0x09, true
	case it.WordLen == "int":
		return 0x05, false
	case it.WordLen == "dint":
		return 0x06, true
	case it.WordLen == "real":
		return 0x07, true
	default:
		return 0x04, false
	}
}

// encodeItem returns the S7ANY specification of it.
func encodeItem(it Item, write bool) ([]byte, error) {
	area, ok := areaCode(it.AreaType)
	if !ok {
		return nil, fmt.Errorf("unsupported area type %q", it.AreaType)
	}
	if it.IsBit {
		if it.Bit < 0 || it.Bit > 7 {
			return nil, fmt.Errorf("bit out of range: %d", it.Bit)
		}
		return encodeAnyPointer(area, it.Number, it.Offset*8+it.Bit, 1, transportBit), nil
	}
	code, size, ok := wordLenCode(it.WordLen)
	if !ok {
		return nil, fmt.Errorf("unsupported word length %q", it.WordLen)
	}
	n := it.Length
	if write {
		n = len(it.Data)
	}
	if n <= 0 || n%size != 0 {
		return nil, fmt.Errorf("%d bytes is not a whole number of %q elements", n, it.WordLen)
	}
	return encodeAnyPointer(area, it.Number, it.Offset*8, n/size, code), nil
}

// ReadItems sends one Read Var job with every item and returns one result
// per item. The Outcome is that of the job: success when the server
// answered it with one item per item asked.
func (c *Conn) ReadItems(items []Item) ([]ItemResult, Outcome, error) {
	if len(items) == 0 || len(items) > MaxItems {
		return nil, OutcomeUnsupported, fmt.Errorf("%d items: a job has 1 to %d", len(items), MaxItems)
	}
	param := []byte{0x04, byte(len(items))}
	for _, it := range items {
		spec, err := encodeItem(it, false)
		if err != nil {
			return nil, OutcomeUnsupported, err
		}
		param = append(param, spec...)
	}
	data, outcome, err := c.job(param, nil, 0x04, len(items))
	if err != nil {
		return nil, outcome, err
	}
	results := make([]ItemResult, len(items))
	off := 0
	for i, it := range items {
		if off+4 > len(data) {
			return nil, OutcomeProtocolFailure, fmt.Errorf("item %d: missing data header", i)
		}
		code := data[off]
		if code != 0xFF {
			results[i] = ItemResult{Outcome: mapItemReturnCode(code), Code: code}
			off += 4
			continue
		}
		n := itemDataLen(data[off+1], int(binary.BigEndian.Uint16(data[off+2:off+4])))
		if off+4+n > len(data) {
			return nil, OutcomeProtocolFailure, fmt.Errorf("item %d: truncated data", i)
		}
		v := append([]byte(nil), data[off+4:off+4+n]...)
		if it.IsBit && len(v) > 0 {
			v = []byte{v[0] & 0x01}
		}
		results[i] = ItemResult{Outcome: OutcomeSuccess, Code: code, Data: v}
		off += 4 + n
		if i < len(items)-1 && n%2 == 1 {
			off++ // fill byte
		}
	}
	return results, OutcomeSuccess, nil
}

// WriteItems sends one Write Var job with every item and returns one result
// per item.
func (c *Conn) WriteItems(items []Item) ([]ItemResult, Outcome, error) {
	if len(items) == 0 || len(items) > MaxItems {
		return nil, OutcomeUnsupported, fmt.Errorf("%d items: a job has 1 to %d", len(items), MaxItems)
	}
	param := []byte{0x05, byte(len(items))}
	var payload []byte
	for i, it := range items {
		spec, err := encodeItem(it, true)
		if err != nil {
			return nil, OutcomeUnsupported, err
		}
		param = append(param, spec...)
		code, inBytes := dataTransport(it)
		v := it.Data
		length := len(v) * 8
		switch {
		case it.IsBit:
			v, length = []byte{0}, 1
			if len(it.Data) > 0 && it.Data[0] != 0 {
				v[0] = 1
			}
		case inBytes:
			length = len(v)
		}
		payload = append(payload, 0x00, code, byte(length>>8), byte(length))
		payload = append(payload, v...)
		if i < len(items)-1 && len(v)%2 == 1 {
			payload = append(payload, 0x00) // fill byte
		}
	}
	data, outcome, err := c.job(param, payload, 0x05, len(items))
	if err != nil {
		return nil, outcome, err
	}
	if len(data) < len(items) {
		return nil, OutcomeProtocolFailure, fmt.Errorf("%d item codes for %d items", len(data), len(items))
	}
	results := make([]ItemResult, len(items))
	for i := range items {
		code := data[i]
		o := OutcomeSuccess
		if code != 0xFF {
			o = mapItemReturnCode(code)
		}
		results[i] = ItemResult{Outcome: o, Code: code}
	}
	return results, OutcomeSuccess, nil
}

// itemDataLen returns the bytes of a data item from its transport size and
// length field: BIT, BYTE/WORD/DWORD and INTEGER count bits, the others
// bytes.
func itemDataLen(transport byte, length int) int {
	switch transport {
	case 0x03, 0x04, 0x05:
		return (length + 7) / 8
	default:
		return length
	}
}

// job sends a Read Var or Write Var job and returns the data part of the
// answer, after checking its header and its function and item count.
func (c *Conn) job(param, data []byte, function byte, items int) ([]byte, Outcome, error) {
	req := append(s7Header(0x01, c.nextRef(), len(param), len(data)), param...)
	req = append(req, data...)
	_ = c.conn.SetDeadline(time.Now().Add(c.timeout))
	if err := writeCOTPData(c.conn, req); err != nil {
		return nil, OutcomeTransportFailure, err
	}
	resp, err := readCOTPData(c.conn)
	if err != nil {
		return nil, OutcomeTransportFailure, err
	}
	hdrLen, paramLen, dataLen, err := parseS7Lengths(resp)
	if err != nil {
		return nil, OutcomeProtocolFailure, err
	}
	if hdrLen == 12 && (resp[10] != 0 || resp[11] != 0) {
		return nil, OutcomeProtocolFailure, fmt.Errorf("error class 0x%02x code 0x%02x", resp[10], resp[11])
	}
	p := resp[hdrLen : hdrLen+paramLen]
	if len(p) < 2 || p[0] != function || int(p[1]) != items {
		return nil, OutcomeProtocolFailure, fmt.Errorf("answer parameter %x to a job of %d items", p, items)
	}
	return resp[hdrLen+paramLen : hdrLen+paramLen+dataLen], OutcomeSuccess, nil
}

// DialPDU connects as Dial does, asking for pduSize in Setup Communication,
// and returns the PDU size the server granted.
func DialPDU(addr string, rack, slot, pduSize int, timeout time.Duration) (*Conn, int, error) {
	c, err := dial(addr, rack, slot, timeout)
	if err != nil {
		return nil, 0, err
	}
	granted, err := c.setupCommGranted(pduSize)
	if err != nil {
		_ = c.conn.Close()
		return nil, 0, err
	}
	return c, granted, nil
}

// BlockTypes are the block types of the block list, by their code.
var BlockTypes = map[byte]string{0x38: "OB", 0x41: "DB", 0x42: "SDB", 0x43: "FC", 0x44: "SFC", 0x45: "FB", 0x46: "SFB"}

// ListBlocks asks for the block list (user data, block functions, list
// blocks) and returns the count of each block type. The answer must be the
// answer to list blocks and list each of the seven block types once (as
// Snap7, python-snap7 and the recorded CPUs do), or it is a protocol
// failure. A server that does not serve it answers with an error in the
// user data parameter or the header: unsupported.
func (c *Conn) ListBlocks() (map[string]int, Outcome, error) {
	param := []byte{0x00, 0x01, 0x12, 0x04, 0x11, 0x43, 0x01, 0x00}
	data := []byte{0x0A, 0x00, 0x00, 0x00}
	req := append(s7Header(0x07, c.nextRef(), len(param), len(data)), param...)
	req = append(req, data...)
	_ = c.conn.SetDeadline(time.Now().Add(c.timeout))
	if err := writeCOTPData(c.conn, req); err != nil {
		return nil, OutcomeTransportFailure, err
	}
	resp, err := readCOTPData(c.conn)
	if err != nil {
		return nil, OutcomeTransportFailure, err
	}
	hdrLen, paramLen, dataLen, err := parseS7Lengths(resp)
	if err != nil {
		return nil, OutcomeProtocolFailure, err
	}
	if hdrLen == 12 && (resp[10] != 0 || resp[11] != 0) {
		return nil, OutcomeUnsupported, fmt.Errorf("list blocks refused: error class 0x%02x code 0x%02x", resp[10], resp[11])
	}
	p := resp[hdrLen : hdrLen+paramLen]
	d := resp[hdrLen+paramLen : hdrLen+paramLen+dataLen]
	// A user data answer: head 00 01 12, parameter length 8, method 0x12,
	// type response (0x8_) of group block functions (3), subfunction list
	// blocks (1), then sequence, data unit reference, last data unit and the
	// error code.
	if resp[1] != 0x07 || len(p) != 12 || p[0] != 0x00 || p[1] != 0x01 || p[2] != 0x12 || p[3] != 0x08 ||
		p[4] != 0x12 || p[5] != 0x83 || p[6] != 0x01 {
		return nil, OutcomeProtocolFailure, fmt.Errorf("list blocks: not an answer to list blocks: ROSCTR 0x%02x parameter %x", resp[1], p)
	}
	if p[10] != 0 || p[11] != 0 {
		return nil, OutcomeUnsupported, fmt.Errorf("list blocks refused: error 0x%02x%02x", p[10], p[11])
	}
	if len(d) < 4 || d[0] != 0xFF {
		return nil, OutcomeProtocolFailure, fmt.Errorf("list blocks: data %x", d)
	}
	n := int(binary.BigEndian.Uint16(d[2:4]))
	if 4+n != len(d) || n != 4*len(BlockTypes) {
		return nil, OutcomeProtocolFailure, fmt.Errorf("list blocks: %d bytes of entries in %d, want one entry per block type (%d)", n, len(d)-4, 4*len(BlockTypes))
	}
	counts := map[string]int{}
	for off := 4; off < 4+n; off += 4 {
		name, ok := BlockTypes[d[off+1]]
		if d[off] != 0x30 || !ok {
			return nil, OutcomeProtocolFailure, fmt.Errorf("list blocks: entry %x", d[off:off+4])
		}
		if _, dup := counts[name]; dup {
			return nil, OutcomeProtocolFailure, fmt.Errorf("list blocks: %s listed twice", name)
		}
		counts[name] = int(binary.BigEndian.Uint16(d[off+2 : off+4]))
	}
	return counts, OutcomeSuccess, nil
}
