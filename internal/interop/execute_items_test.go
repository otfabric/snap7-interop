package interop_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/otfabric/snap7-interop/internal/interop"
	"github.com/otfabric/snap7-interop/internal/s7client"
	"github.com/otfabric/snap7-interop/internal/s7fake"
)

func item(area string, num, off, length int, want s7client.Outcome, wantBytes ...byte) interop.ItemExpectation {
	return interop.ItemExpectation{
		Item:        s7client.Item{AreaType: area, Number: num, Offset: off, Length: length},
		WantOutcome: want, WantBytes: wantBytes, HasBytes: len(wantBytes) > 0,
	}
}

// The schema 1.1.0 operations pass against a server that answers as
// expected, and report the first item that differs otherwise.
func TestRunEndpoint_schema11Operations(t *testing.T) {
	ok, oor := s7client.OutcomeSuccess, s7client.OutcomeAddressOutOfRange
	m := s7fake.NewMemory(map[s7fake.Area][]byte{db1: {1, 2, 3, 4}, {Type: "markers"}: {0b100}})
	s := server(t, m)
	bitItem := item("markers", 0, 0, 0, ok, 1)
	bitItem.IsBit, bitItem.Bit = true, 2
	write := item("db", 1, 2, 0, ok)
	write.Data = []byte{9, 9}
	fx := &interop.CompiledFixture{Slot: 2, Expectations: []interop.Expectation{
		{Operation: "multi-read", WantOutcome: ok, Items: []interop.ItemExpectation{item("db", 1, 0, 3, ok, 1, 2, 3), bitItem, item("db", 9, 0, 1, oor)}},
		{Operation: "multi-write", WantOutcome: ok, Items: []interop.ItemExpectation{write, item("db", 1, 4, 0, oor)}},
		{Operation: "read", AreaType: "db", AreaNum: 1, Length: 4, WordLen: "word", WantOutcome: ok, WantBytes: []byte{1, 2, 9, 9}, HasBytes: true},
		{Operation: "write", AreaType: "db", AreaNum: 1, Offset: 0, WordLen: "int", Data: []byte{7, 7}, WantOutcome: ok},
		{Operation: "rejected-read", AreaType: "db", AreaNum: 1, Offset: 2, Length: 4, WordLen: "word", WantOutcome: oor},
		{Operation: "negotiate", PDUSize: 960, NegotiatedPDU: 480, WantOutcome: ok},
		{Operation: "list-blocks", BlockCounts: map[string]int{"DB": 1, "OB": 0}, WantOutcome: ok},
	}}
	fx.Expectations[1].Items[1].Data = []byte{1, 2}
	got := interop.RunEndpoint("native", s.Addr(), fx, time.Second)
	for i, step := range got.Steps {
		if !step.Pass {
			t.Errorf("step %d %s: %+v", i, step.Operation, step)
		}
	}
	if !got.Passed {
		t.Fatal("endpoint did not pass")
	}
	if g := got.Steps[0].BytesHex; g != "success:010203;success:01;address-out-of-range" {
		t.Errorf("multi-read summary %q", g)
	}
	if g := got.Steps[5].BytesHex; g != "pdu=480" {
		t.Errorf("negotiate %q", g)
	}
	if g := got.Steps[6].BytesHex; g != "DB=1,OB=0" {
		t.Errorf("list-blocks %q", g)
	}

	// Each operation fails when the server answers otherwise.
	bad := &interop.CompiledFixture{Slot: 2, Expectations: []interop.Expectation{
		{Operation: "multi-read", WantOutcome: ok, Items: []interop.ItemExpectation{item("db", 1, 0, 1, ok, 0xEE), item("db", 9, 0, 1, ok, 1)}},
		{Operation: "multi-read", WantOutcome: ok, Items: []interop.ItemExpectation{item("timers", 0, 0, 1, ok, 1)}},
		{Operation: "read", AreaType: "db", AreaNum: 1, Length: 3, WordLen: "word", WantOutcome: ok},
		{Operation: "negotiate", PDUSize: 960, NegotiatedPDU: 960, WantOutcome: ok},
		{Operation: "list-blocks", BlockCounts: map[string]int{"DB": 2}, WantOutcome: ok},
	}}
	got = interop.RunEndpoint("native", s.Addr(), bad, time.Second)
	for i, step := range got.Steps {
		if step.Pass {
			t.Errorf("bad step %d %s passed: %+v", i, step.Operation, step)
		}
	}
	if st := got.Steps[0]; st.Outcome != ok || !strings.Contains(st.Error, "item 0") || len(st.Items) != 2 {
		t.Errorf("first differing item: %+v", st)
	}
	if st := got.Steps[1]; st.Outcome != s7client.OutcomeUnsupported {
		t.Errorf("unsupported item: %+v", st)
	}

	// A server that is gone: negotiate reports a transport failure.
	_ = s.Close()
	got = interop.RunEndpoint("native", s.Addr(), &interop.CompiledFixture{Slot: 2, Expectations: []interop.Expectation{
		{Operation: "negotiate", PDUSize: 480, NegotiatedPDU: 480, WantOutcome: ok},
	}}, 200*time.Millisecond)
	if len(got.Steps) == 0 || got.Steps[0].Outcome != s7client.OutcomeTransportFailure {
		t.Errorf("negotiate against a closed server: %+v", got)
	}
}

// A server that refuses the block list is unsupported, which a fixture may
// expect.
func TestRunEndpoint_listBlocksRefused(t *testing.T) {
	m := s7fake.NewMemory(map[s7fake.Area][]byte{db1: {1}})
	s, err := s7fake.Serve(func(p []byte) []byte {
		if len(p) > 4 && p[4] == 0x07 {
			return []byte{0x02, 0xF0, 0x80, 0x32, 0x07, 0, 0, 0, 1, 0, 12, 0, 4, 0, 1, 0x12, 8, 0x12, 0x83, 1, 0, 0, 0, 0x81, 0x04, 0x0A, 0, 0, 0}
		}
		return m.Reply(p)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	got := interop.RunEndpoint("otfabric", s.Addr(), &interop.CompiledFixture{Slot: 2, Expectations: []interop.Expectation{
		{Operation: "list-blocks", BlockCounts: map[string]int{"DB": 1}, WantOutcome: s7client.OutcomeUnsupported},
	}}, time.Second)
	if !got.Passed || got.Steps[0].Outcome != s7client.OutcomeUnsupported {
		t.Fatalf("%+v", got)
	}
}

func TestLoadCompiledFixture_schema11(t *testing.T) {
	doc := `{"fixture":{"id":"x"},"server":{"rack":0,"slot":2},"requires":["operation.multi-item"],
	"expectations":[
	 {"operation":"multi-read","items":[{"area":{"type":"db","number":1},"offset":0,"length":2,"wordLen":"word","result":{"hex":"0102"}},
	   {"area":{"type":"markers"},"offset":1,"bit":3,"result":"address-out-of-range"}]},
	 {"operation":"multi-write","items":[{"area":{"type":"db","number":1},"offset":0,"data":{"hex":"0a"},"result":"accepted"}]},
	 {"operation":"negotiate","pduSize":960,"negotiatedPduSize":480},
	 {"operation":"list-blocks","blockCounts":{"DB":2}},
	 {"operation":"read","area":{"type":"db","number":1},"offset":0,"length":4,"wordLen":"real","result":{"hex":"3f800000"}}]}`
	path := filepath.Join(t.TempDir(), "x.compiled.json")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	fx, err := interop.LoadCompiledFixture(path)
	if err != nil {
		t.Fatal(err)
	}
	e := fx.Expectations
	if len(e[0].Items) != 2 || e[0].Items[0].WordLen != "word" || !e[0].Items[0].HasBytes || !e[0].Items[1].IsBit ||
		e[0].Items[1].Bit != 3 || e[0].Items[1].WantOutcome != s7client.OutcomeAddressOutOfRange || e[0].WantOutcome != s7client.OutcomeSuccess {
		t.Errorf("multi-read: %+v", e[0])
	}
	if string(e[1].Items[0].Data) != "\x0a" || e[1].Items[0].WantOutcome != s7client.OutcomeSuccess {
		t.Errorf("multi-write: %+v", e[1])
	}
	if e[2].PDUSize != 960 || e[2].NegotiatedPDU != 480 || e[3].BlockCounts["DB"] != 2 || e[4].WordLen != "real" {
		t.Errorf("negotiate, list-blocks, typed read: %+v %+v %+v", e[2], e[3], e[4])
	}

	for name, bad := range map[string]string{
		"item not an object": `{"expectations":[{"operation":"multi-read","items":[1]}]}`,
		"item result":        `{"expectations":[{"operation":"multi-read","items":[{"area":{"type":"db"},"result":1}]}]}`,
		"item data":          `{"expectations":[{"operation":"multi-write","items":[{"area":{"type":"db"},"data":{"base64":"AA=="},"result":"accepted"}]}]}`,
		"item payload":       `{"expectations":[{"operation":"multi-read","items":[{"area":{"type":"db"},"result":{"hex":"zz"}}]}]}`,
	} {
		p := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := interop.LoadCompiledFixture(p); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// Regression: an answer listing only DB was accepted, and the runner took the
// types it did not list as 0, so that a fixture expecting zeros passed.
func TestRunEndpoint_listBlocksIncomplete(t *testing.T) {
	m := s7fake.NewMemory(map[s7fake.Area][]byte{db1: {1}})
	s, err := s7fake.Serve(func(p []byte) []byte {
		if len(p) > 4 && p[4] == 0x07 {
			return []byte{0x02, 0xF0, 0x80, 0x32, 0x07, 0, 0, 0, 1, 0, 12, 0, 8,
				0, 1, 0x12, 8, 0x12, 0x83, 1, 0, 0, 0, 0, 0, 0xFF, 9, 0, 4, 0x30, 0x41, 0, 3}
		}
		return m.Reply(p)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	got := interop.RunEndpoint("native", s.Addr(), &interop.CompiledFixture{Slot: 2, Expectations: []interop.Expectation{
		{Operation: "list-blocks", BlockCounts: map[string]int{"DB": 3, "OB": 0, "FC": 0}, WantOutcome: s7client.OutcomeSuccess},
	}}, time.Second)
	if got.Passed || got.Steps[0].Outcome != s7client.OutcomeProtocolFailure {
		t.Fatalf("%+v", got)
	}
}
