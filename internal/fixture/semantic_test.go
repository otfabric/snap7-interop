package fixture

import (
	"math"
	"strings"
	"testing"
)

func intp(n int) *int { return &n }

func hasCode(diags []Diagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}

// The schema rejects most of these first. The semantic checks stand on their
// own, for callers that decode a fixture without it.
func TestSemanticValidate(t *testing.T) {
	ok := func() SourceFixture {
		return SourceFixture{ID: "ok", Areas: []Area{{Type: "db", Number: intp(1), Size: 1}}}
	}
	tests := []struct {
		name   string
		mutate func(*SourceFixture)
		code   string
	}{
		{"id", func(s *SourceFixture) { s.ID = "Bad_ID" }, CodeIDFormat},
		{"duplicate", func(s *SourceFixture) { s.Areas = append(s.Areas, s.Areas[0]) }, CodeDuplicateArea},
		{"no number", func(s *SourceFixture) { s.Areas[0].Number = nil }, CodeMissingDBNumber},
		{"number 0", func(s *SourceFixture) { s.Areas[0].Number = intp(0) }, CodeInvalidDBNumber},
		{"number too large", func(s *SourceFixture) { s.Areas[0].Number = intp(65536) }, CodeInvalidDBNumber},
		{"number on markers", func(s *SourceFixture) { s.Areas[0].Type = "markers" }, CodeDBNumberOnNonDB},
		{"size 0", func(s *SourceFixture) { s.Areas[0].Size = 0 }, CodeAllocationLimit},
		{"size too large", func(s *SourceFixture) { s.Areas[0].Size = MaxAreaBytes + 1 }, CodeAllocationLimit},
		{"too many areas", func(s *SourceFixture) { s.Areas = make([]Area, MaxAreas+1) }, CodeAllocationLimit},
		{"too many expectations", func(s *SourceFixture) { s.Expectations = make([]Expectation, MaxExpectations+1) }, CodeAllocationLimit},
		{"negative offset", func(s *SourceFixture) {
			s.Areas[0].Values = []ValuePatch{{Offset: -1, DataType: "uint8", Value: float64(1)}}
		}, CodeBounds},
	}
	if diags := semanticValidate(ok()); len(diags) != 0 {
		t.Fatalf("valid fixture: %+v", diags)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := ok()
			tt.mutate(&s)
			if diags := semanticValidate(s); !hasCode(diags, tt.code) {
				t.Fatalf("want %s, got %+v", tt.code, diags)
			}
		})
	}
}

func TestBulkLength(t *testing.T) {
	tests := []struct {
		name string
		init BulkInitializer
		want int
		code string
	}{
		{"hex", BulkInitializer{Hex: "0102"}, 2, ""},
		{"base64", BulkInitializer{Base64: "AQI="}, 2, ""},
		{"bytes", BulkInitializer{Bytes: []int{1, 2, 3}}, 3, ""},
		{"none", BulkInitializer{}, 0, CodeBulkInitializer},
		{"two", BulkInitializer{Hex: "00", Bytes: []int{1}}, 0, CodeBulkInitializer},
		{"odd hex", BulkInitializer{Hex: "012"}, 0, CodeHexLength},
		{"bad hex", BulkInitializer{Hex: "zz"}, 0, CodeHexLength},
		{"bad base64", BulkInitializer{Base64: "@"}, 0, CodeBulkInitializer},
		{"byte too large", BulkInitializer{Bytes: []int{256}}, 0, CodeBulkInitializer},
		{"negative byte", BulkInitializer{Bytes: []int{-1}}, 0, CodeBulkInitializer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, d := bulkLength(&tt.init, "/p")
			if tt.code == "" {
				if d != nil || got != tt.want {
					t.Fatalf("%d, %+v", got, d)
				}
				return
			}
			if d == nil || d.Code != tt.code {
				t.Fatalf("diagnostic %+v, want %s", d, tt.code)
			}
		})
	}
}

func TestValidateAreaContentCodes(t *testing.T) {
	area := func(p ValuePatch) Area { return Area{Size: 8, Values: []ValuePatch{p}} }
	tests := []struct {
		name string
		area Area
		code string
	}{
		{"unknown data type", area(ValuePatch{DataType: "int128"}), CodeTypeEncoding},
		{"bad initializer", Area{Size: 8, Initial: &BulkInitializer{}}, CodeBulkInitializer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diags := validateAreaContent(tt.area, "/a"); !hasCode(diags, tt.code) {
				t.Fatalf("want %s, got %+v", tt.code, diags)
			}
		})
	}
	if err := validateTypedValue(ValuePatch{DataType: "int128"}); err == nil {
		t.Fatal("unknown data type accepted")
	}
}

// applyPatch runs on validated fixtures; these are the guards behind that.
func TestApplyPatchErrors(t *testing.T) {
	bit := 0
	tests := []struct {
		name  string
		patch ValuePatch
		want  string
	}{
		{"unknown type", ValuePatch{DataType: "int128"}, "unsupported dataType"},
		{"out of bounds", ValuePatch{Offset: 8, DataType: "uint8"}, "out of bounds"},
		{"negative offset", ValuePatch{Offset: -1, DataType: "uint8"}, "out of bounds"},
		{"bool value", ValuePatch{DataType: "bool", Bit: &bit, Value: 1}, "bool value type"},
		{"bool bit", ValuePatch{DataType: "bool", Value: true}, "bool requires bit"},
		{"int8", ValuePatch{DataType: "int8", Value: true}, "expected integer"},
		{"uint8", ValuePatch{DataType: "uint8", Value: true}, "expected integer"},
		{"int16", ValuePatch{DataType: "int16", Value: true}, "expected integer"},
		{"uint16", ValuePatch{DataType: "uint16", Value: true}, "expected integer"},
		{"int32", ValuePatch{DataType: "int32", Value: true}, "expected integer"},
		{"uint32", ValuePatch{DataType: "uint32", Value: true}, "expected unsigned"},
		{"int64", ValuePatch{DataType: "int64", Value: true}, "expected integer"},
		{"uint64", ValuePatch{DataType: "uint64", Value: true}, "expected unsigned"},
		{"float32", ValuePatch{DataType: "float32", Value: "x"}, "float32 value type"},
		{"float64", ValuePatch{DataType: "float64", Value: "x"}, "float64 value type"},
		{"bytes", ValuePatch{DataType: "bytes", Length: 1, Value: "x"}, "bytes value type"},
		{"bytes element", ValuePatch{DataType: "bytes", Length: 1, Value: []any{true}}, "expected integer"},
		{"ascii", ValuePatch{DataType: "ascii", Length: 1, Value: 1}, "ascii value type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := applyPatch(make([]byte, 8), tt.patch); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMaterializeAreaErrors(t *testing.T) {
	if _, err := materializeArea(Area{Size: 1, Initial: &BulkInitializer{}}); err == nil || !strings.Contains(err.Error(), "empty bulk") {
		t.Fatalf("err %v", err)
	}
	if _, err := materializeArea(Area{Size: 1, Initial: &BulkInitializer{Hex: "0000"}}); err == nil || !strings.Contains(err.Error(), "exceeds area size") {
		t.Fatalf("err %v", err)
	}
	if _, err := materializeArea(Area{Size: 1, Values: []ValuePatch{{DataType: "x"}}}); err == nil || !strings.Contains(err.Error(), "values[0]") {
		t.Fatalf("err %v", err)
	}
}

func TestNormalizeExpectations(t *testing.T) {
	got, err := normalizeExpectations([]byte(`{}`))
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("absent: %v, %v", got, err)
	}
	for name, in := range map[string]string{
		"not JSON":      `{`,
		"not an array":  `{"expectations":1}`,
		"not an object": `{"expectations":[1]}`,
	} {
		if _, err := normalizeExpectations([]byte(in)); err == nil {
			t.Fatalf("%s: want an error", name)
		}
	}
}

func TestEncodeCanonical(t *testing.T) {
	tests := []struct {
		in   any
		want string
	}{
		{map[string]any{"b": 1.0, "a": []any{nil, true, "x"}}, `{"a":[null,true,"x"],"b":1}`},
		{1.5, `1.5`},
		{1e16, `10000000000000000`},
	}
	for _, tt := range tests {
		got, err := encodeCanonical(tt.in)
		if err != nil || string(got) != tt.want {
			t.Fatalf("%v: %s, %v", tt.in, got, err)
		}
	}
	if _, err := encodeCanonical(math.Inf(1)); err == nil {
		t.Fatal("infinity accepted")
	}
	if _, err := encodeCanonical(map[string]any{"a": math.Inf(1)}); err == nil {
		t.Fatal("infinity in a map accepted")
	}
	if _, err := encodeCanonical([]any{math.Inf(1)}); err == nil {
		t.Fatal("infinity in an array accepted")
	}
	if _, err := marshalCanonical(struct{}{}); err != nil {
		t.Fatal(err)
	}
}

func TestToJSONValuePanicsOnUnencodable(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("want a panic")
		}
	}()
	toJSONValue(make(chan int))
}

// The expectation checks of schema 1.1.0: each rule is reported alone, and a
// fixture that follows them reports nothing.
func TestValidateExpectation(t *testing.T) {
	db1 := AreaRef{Type: "db", Number: intp(1)}
	hex := func(h string) *BytePayload { return &BytePayload{Hex: h} }
	good := []Expectation{
		{Operation: "multi-read", Items: []JobItem{{Area: db1, Length: intp(4), WordLen: "word", Result: map[string]any{"hex": "00"}}, {Area: db1, Bit: intp(1), Result: "success"}}},
		{Operation: "multi-write", Items: []JobItem{{Area: db1, Data: hex("0102"), WordLen: "int", Result: "accepted"}}},
		{Operation: "read", Area: &db1, Length: intp(4), WordLen: "real"},
		{Operation: "negotiate", PDUSize: intp(960), NegotiatedPDUSize: intp(480)},
		{Operation: "list-blocks", BlockCounts: map[string]int{"DB": 1}},
	}
	src := SourceFixture{ID: "ok", SchemaVersion: "1.1.0", Areas: []Area{{Type: "db", Number: intp(1), Size: 8}}, Expectations: good}
	if diags := semanticValidate(src); len(diags) != 0 {
		t.Fatalf("valid fixture: %+v", diags)
	}
	many := make([]JobItem, MaxJobItems+1)
	for i := range many {
		many[i] = JobItem{Area: db1, Length: intp(1), Result: "success"}
	}
	for name, tc := range map[string]struct {
		version string
		exp     Expectation
		path    string
	}{
		"1.0.0 uses multi-read":  {"1.0.0", good[0], "/expectations/0"},
		"1.0.0 uses wordLen":     {"1.0.0", Expectation{Operation: "read", Area: &db1, Length: intp(2), WordLen: "word"}, "/expectations/0"},
		"too many items":         {"1.1.0", Expectation{Operation: "multi-read", Items: many}, "/expectations/0/items"},
		"read item with data":    {"1.1.0", Expectation{Operation: "multi-read", Items: []JobItem{{Area: db1, Length: intp(1), Data: hex("01"), Result: "success"}}}, "/expectations/0/items/0/data"},
		"read item length+bit":   {"1.1.0", Expectation{Operation: "multi-read", Items: []JobItem{{Area: db1, Length: intp(1), Bit: intp(0), Result: "success"}}}, "/expectations/0/items/0"},
		"write item no data":     {"1.1.0", Expectation{Operation: "multi-write", Items: []JobItem{{Area: db1, Result: "accepted"}}}, "/expectations/0/items/0/data"},
		"write item length":      {"1.1.0", Expectation{Operation: "multi-write", Items: []JobItem{{Area: db1, Length: intp(1), Data: hex("01"), Result: "accepted"}}}, "/expectations/0/items/0/length"},
		"write item bytes":       {"1.1.0", Expectation{Operation: "multi-write", Items: []JobItem{{Area: db1, Data: hex("01"), Result: map[string]any{"hex": "01"}}}}, "/expectations/0/items/0/result"},
		"item db without number": {"1.1.0", Expectation{Operation: "multi-read", Items: []JobItem{{Area: AreaRef{Type: "db"}, Length: intp(1), Result: "success"}}}, "/expectations/0/items/0/area/number"},
		"partial element":        {"1.1.0", Expectation{Operation: "read", Area: &db1, Length: intp(3), WordLen: "word"}, "/expectations/0/length"},
		"partial element data":   {"1.1.0", Expectation{Operation: "write", Area: &db1, Data: hex("010203"), WordLen: "dword"}, "/expectations/0/data"},
		"bit with word length":   {"1.1.0", Expectation{Operation: "read", Area: &db1, Bit: intp(1), WordLen: "word"}, "/expectations/0/wordLen"},
		"grant above ask":        {"1.1.0", Expectation{Operation: "negotiate", PDUSize: intp(480), NegotiatedPDUSize: intp(960)}, "/expectations/0/negotiatedPduSize"},
	} {
		t.Run(name, func(t *testing.T) {
			s := src
			s.SchemaVersion = tc.version
			s.Expectations = []Expectation{tc.exp}
			diags := semanticValidate(s)
			found := false
			for _, d := range diags {
				if d.Code == CodeExpectation && d.Path == tc.path {
					found = true
				}
			}
			if !found {
				t.Fatalf("want %s at %s, got %+v", CodeExpectation, tc.path, diags)
			}
		})
	}
	if WordLenSize("lreal") != 0 {
		t.Error("an unknown word length has a size")
	}
	checkWordLen("lreal", intp(3), nil, nil, "/x", func(string, string, ...any) { t.Error("unknown word length checked") })
}
