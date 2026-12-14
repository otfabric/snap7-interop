package s7client_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/otfabric/snap7-interop/internal/s7client"
	"github.com/otfabric/snap7-interop/internal/s7fake"
)

func itemsMemory() *s7fake.Memory {
	return s7fake.NewMemory(map[s7fake.Area][]byte{
		db1:                     {0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
		{Type: "markers"}:       {0b0010_0000, 0xF1},
		{Type: "db", Number: 2}: {0xA0, 0xA1},
	})
}

func TestReadItems(t *testing.T) {
	s := serve(t, itemsMemory().Reply)
	c := dial(t, s, time.Second)
	res, outcome, err := c.ReadItems([]s7client.Item{
		{AreaType: "db", Number: 1, Offset: 1, Length: 3},     // odd: fill byte follows
		{AreaType: "markers", Offset: 0, Bit: 5, IsBit: true}, // 1
		{AreaType: "db", Number: 9, Length: 2},                // no DB9
		{AreaType: "db", Number: 1, Offset: 10, Length: 4},    // past the end
		{AreaType: "db", Number: 1, Offset: 4, Length: 4, WordLen: "word"},
		{AreaType: "db", Number: 1, Offset: 8, Length: 4, WordLen: "real"},
	})
	if err != nil || outcome != s7client.OutcomeSuccess {
		t.Fatalf("ReadItems: %s, %v", outcome, err)
	}
	want := []struct {
		o s7client.Outcome
		d []byte
	}{
		{s7client.OutcomeSuccess, []byte{1, 2, 3}},
		{s7client.OutcomeSuccess, []byte{1}},
		{s7client.OutcomeAddressOutOfRange, nil},
		{s7client.OutcomeAddressOutOfRange, nil},
		{s7client.OutcomeSuccess, []byte{4, 5, 6, 7}},
		{s7client.OutcomeSuccess, []byte{8, 9, 10, 11}},
	}
	for i, w := range want {
		if res[i].Outcome != w.o || !bytes.Equal(res[i].Data, w.d) {
			t.Errorf("item %d: %s %x, want %s %x", i, res[i].Outcome, res[i].Data, w.o, w.d)
		}
	}
}

func TestWriteItems(t *testing.T) {
	m := itemsMemory()
	m.SetReadOnly(s7fake.Area{Type: "db", Number: 2})
	s := serve(t, m.Reply)
	c := dial(t, s, time.Second)
	res, outcome, err := c.WriteItems([]s7client.Item{
		{AreaType: "db", Number: 1, Offset: 0, Data: []byte{0xAA, 0xBB, 0xCC}}, // odd: fill byte
		{AreaType: "markers", Offset: 1, Bit: 1, IsBit: true, Data: []byte{0}},
		{AreaType: "db", Number: 2, Data: []byte{1}},
		{AreaType: "db", Number: 1, Offset: 4, WordLen: "int", Data: []byte{0x12, 0x34}},
		{AreaType: "db", Number: 1, Offset: 8, WordLen: "real", Data: []byte{0x3F, 0x80, 0, 0}},
		{AreaType: "markers", Offset: 0, Bit: 0, IsBit: true, Data: []byte{1}},
	})
	if err != nil || outcome != s7client.OutcomeSuccess {
		t.Fatalf("WriteItems: %s, %v", outcome, err)
	}
	codes := make([]byte, len(res))
	for i, r := range res {
		codes[i] = r.Code
	}
	if !bytes.Equal(codes, []byte{0xFF, 0xFF, 0x03, 0xFF, 0xFF, 0xFF}) {
		t.Fatalf("codes %x", codes)
	}
	if res[2].Outcome != s7client.OutcomeWriteProtected {
		t.Errorf("read-only item: %s", res[2].Outcome)
	}
	if got := m.Bytes(db1); !bytes.Equal(got, []byte{0xAA, 0xBB, 0xCC, 3, 0x12, 0x34, 6, 7, 0x3F, 0x80, 0, 0}) {
		t.Errorf("DB1 %x", got)
	}
	if got := m.Bytes(s7fake.Area{Type: "markers"}); !bytes.Equal(got, []byte{0b0010_0001, 0xF1 &^ 0b10}) {
		t.Errorf("markers %08b", got)
	}
}

func TestItemsArgumentChecks(t *testing.T) {
	s := serve(t, itemsMemory().Reply)
	c := dial(t, s, time.Second)
	many := make([]s7client.Item, s7client.MaxItems+1)
	for i := range many {
		many[i] = s7client.Item{AreaType: "db", Number: 1, Length: 1, Data: []byte{1}}
	}
	for name, items := range map[string][]s7client.Item{
		"none":         nil,
		"too many":     many,
		"area":         {{AreaType: "timers", Length: 1, Data: []byte{1}}},
		"word length":  {{AreaType: "db", Number: 1, Length: 2, WordLen: "lreal", Data: []byte{1, 2}}},
		"partial word": {{AreaType: "db", Number: 1, Length: 3, WordLen: "word", Data: []byte{1, 2, 3}}},
		"bit":          {{AreaType: "db", Number: 1, Bit: 8, IsBit: true, Data: []byte{1}}},
		"zero length":  {{AreaType: "db", Number: 1}},
	} {
		if _, outcome, err := c.ReadItems(items); err == nil || outcome != s7client.OutcomeUnsupported {
			t.Errorf("ReadItems %s: %s, %v", name, outcome, err)
		}
		if _, outcome, err := c.WriteItems(items); err == nil || outcome != s7client.OutcomeUnsupported {
			t.Errorf("WriteItems %s: %s, %v", name, outcome, err)
		}
	}
}

func TestItemsBadAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		data  []byte
		write bool
	}{
		"missing item header": {data: []byte{}},
		"truncated data":      {data: []byte{0xFF, 0x04, 0x00, 0x20, 1}},
		"too few codes":       {data: []byte{}, write: true},
	} {
		s := serve(t, jobReply(tc.data))
		c := dial(t, s, time.Second)
		items := []s7client.Item{{AreaType: "db", Number: 1, Length: 4, Data: []byte{1}}}
		var (
			outcome s7client.Outcome
			err     error
		)
		if tc.write {
			_, outcome, err = c.WriteItems(items)
		} else {
			_, outcome, err = c.ReadItems(items)
		}
		if err == nil || outcome != s7client.OutcomeProtocolFailure {
			t.Errorf("%s: %s, %v", name, outcome, err)
		}
	}
}

// A header error, or an answer for another function or item count, fails
// the job.
func TestItemsJobRefused(t *testing.T) {
	m := s7fake.NewMemory(nil)
	for name, answer := range map[string][]byte{
		"header error": {0x02, 0xF0, 0x80, 0x32, 0x03, 0, 0, 0, 1, 0, 2, 0, 0, 0x81, 0x04, 0x04, 0x01},
		"item count":   {0x02, 0xF0, 0x80, 0x32, 0x03, 0, 0, 0, 1, 0, 2, 0, 0, 0, 0, 0x04, 0x02},
	} {
		answer := answer
		s := serve(t, func(p []byte) []byte {
			if p[1] != 0xE0 && p[13] != 0xF0 {
				return answer
			}
			return m.Reply(p)
		})
		c := dial(t, s, time.Second)
		if _, outcome, err := c.ReadItems([]s7client.Item{{AreaType: "db", Number: 1, Length: 1}}); err == nil || outcome != s7client.OutcomeProtocolFailure {
			t.Errorf("%s: %s, %v", name, outcome, err)
		}
	}
	s := serve(t, nil)
	_ = s.Close()
	c := dial(t, serve(t, m.Reply), time.Second)
	_ = c.Close()
	if _, outcome, _ := c.ReadItems([]s7client.Item{{AreaType: "db", Number: 1, Length: 1}}); outcome != s7client.OutcomeTransportFailure {
		t.Errorf("closed: %s", outcome)
	}
}

func TestDialPDU(t *testing.T) {
	s := serve(t, nil)
	for _, tc := range []struct{ ask, want int }{{240, 240}, {480, 480}, {960, 480}} {
		c, granted, err := s7client.DialPDU(s.Addr(), 0, 2, tc.ask, time.Second)
		if err != nil || granted != tc.want {
			t.Fatalf("ask %d: granted %d, %v", tc.ask, granted, err)
		}
		_ = c.Close()
	}
	if _, _, err := s7client.DialPDU("127.0.0.1:1", 0, 2, 480, 200*time.Millisecond); err == nil {
		t.Error("DialPDU to a closed port succeeded")
	}
	m := s7fake.NewMemory(nil)
	refused := serve(t, func(p []byte) []byte {
		if p[1] == 0xE0 {
			return m.Reply(p)
		}
		return []byte{0x02, 0xF0, 0x80, 0x32, 0x03, 0, 0, 0, 1, 0, 8, 0, 0, 0x81, 0x04, 0xF0, 0, 0, 1, 0, 1, 1, 0xE0}
	})
	if _, _, err := s7client.DialPDU(refused.Addr(), 0, 2, 480, time.Second); err == nil {
		t.Error("a refused setup succeeded")
	}
}

// blockAnswer is a user data answer to list blocks: ROSCTR 7, the
// parameter param and the data data.
func blockAnswer(param, data []byte) []byte {
	out := []byte{0x02, 0xF0, 0x80, 0x32, 0x07, 0, 0, 0, 1, 0, byte(len(param)), byte(len(data) >> 8), byte(len(data))}
	return append(append(out, param...), data...)
}

// blockEntries is the data of a list blocks answer with the entries e.
func blockEntries(e ...byte) []byte {
	return append([]byte{0xFF, 0x09, byte(len(e) >> 8), byte(len(e))}, e...)
}

var (
	blockParam = []byte{0x00, 0x01, 0x12, 0x08, 0x12, 0x83, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00}
	// The seven types as Snap7 lists them, with DB 3.
	sevenTypes = []byte{0x30, 0x38, 0, 0, 0x30, 0x45, 0, 0, 0x30, 0x43, 0, 0, 0x30, 0x41, 0, 3, 0x30, 0x42, 0, 0, 0x30, 0x44, 0, 0, 0x30, 0x46, 0, 0}
)

func withByte(b []byte, i int, v byte) []byte {
	out := append([]byte(nil), b...)
	out[i] = v
	return out
}

func TestListBlocks(t *testing.T) {
	s := serve(t, itemsMemory().Reply)
	c := dial(t, s, time.Second)
	counts, outcome, err := c.ListBlocks()
	if err != nil || outcome != s7client.OutcomeSuccess || len(counts) != 7 || counts["DB"] != 2 || counts["OB"] != 0 {
		t.Fatalf("ListBlocks: %v, %s, %v", counts, outcome, err)
	}
	m := s7fake.NewMemory(nil)
	ok, proto, unsup := s7client.OutcomeSuccess, s7client.OutcomeProtocolFailure, s7client.OutcomeUnsupported
	for name, tc := range map[string]struct {
		answer []byte
		want   s7client.Outcome
	}{
		"seven types":       {blockAnswer(blockParam, blockEntries(sevenTypes...)), ok},
		"refused":           {blockAnswer(withByte(withByte(blockParam, 10, 0x81), 11, 0x04), []byte{0x0A, 0, 0, 0}), unsup},
		"header error":      {[]byte{0x02, 0xF0, 0x80, 0x32, 0x03, 0, 0, 0, 1, 0, 0, 0, 0, 0x81, 0x04}, unsup},
		"bad PDU":           {[]byte{0x02, 0xF0, 0x80, 0x33}, proto},
		"not user data":     {[]byte{0x02, 0xF0, 0x80, 0x32, 0x03, 0, 0, 0, 1, 0, 2, 0, 0, 0, 0, 0x04, 0x00}, proto},
		"short parameter":   {blockAnswer(blockParam[:8], blockEntries(sevenTypes...)), proto},
		"head":              {blockAnswer(withByte(blockParam, 2, 0x13), blockEntries(sevenTypes...)), proto},
		"a request":         {blockAnswer(withByte(blockParam, 5, 0x43), blockEntries(sevenTypes...)), proto},
		"other group":       {blockAnswer(withByte(blockParam, 5, 0x84), blockEntries(sevenTypes...)), proto},
		"other subfunction": {blockAnswer(withByte(blockParam, 6, 0x02), blockEntries(sevenTypes...)), proto},
		"method":            {blockAnswer(withByte(blockParam, 4, 0x11), blockEntries(sevenTypes...)), proto},
		"no data":           {blockAnswer(blockParam, []byte{0x0A, 0, 0, 0}), proto},
		"DB alone":          {blockAnswer(blockParam, blockEntries(0x30, 0x41, 0, 3)), proto},
		"six types":         {blockAnswer(blockParam, blockEntries(sevenTypes[:24]...)), proto},
		"length overrun":    {blockAnswer(blockParam, blockEntries(sevenTypes...)[:30]), proto},
		"trailing bytes":    {blockAnswer(blockParam, append(blockEntries(sevenTypes...), 0)), proto},
		"unknown type":      {blockAnswer(blockParam, blockEntries(withByte(sevenTypes, 1, 0x99)...)), proto},
		"entry marker":      {blockAnswer(blockParam, blockEntries(withByte(sevenTypes, 0, 0x31)...)), proto},
		"duplicate type":    {blockAnswer(blockParam, blockEntries(withByte(sevenTypes, 5, 0x38)...)), proto},
	} {
		answer := tc.answer
		srv := serve(t, func(p []byte) []byte {
			if p[1] != 0xE0 && p[13] != 0xF0 {
				return answer
			}
			return m.Reply(p)
		})
		c := dial(t, srv, time.Second)
		counts, outcome, err := c.ListBlocks()
		if outcome != tc.want || (tc.want == ok) != (err == nil) {
			t.Errorf("%s: %v, %s, %v", name, counts, outcome, err)
		}
		if tc.want == ok && (len(counts) != 7 || counts["DB"] != 3) {
			t.Errorf("%s: %v", name, counts)
		}
	}
	_ = c.Close()
	if _, outcome, _ := c.ListBlocks(); outcome != s7client.OutcomeTransportFailure {
		t.Errorf("closed: %s", outcome)
	}
}
