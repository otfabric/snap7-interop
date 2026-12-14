package interop

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/otfabric/snap7-interop/internal/s7client"
)

// StepResult is the outcome of one expectation on one endpoint.
type StepResult struct {
	Index       int              `json:"index"`
	Operation   string           `json:"operation"`
	AreaType    string           `json:"areaType"`
	AreaNumber  int              `json:"areaNumber"`
	Offset      int              `json:"offset"`
	Length      int              `json:"length"`
	Outcome     s7client.Outcome `json:"outcome"`
	BytesHex    string           `json:"bytesHex,omitempty"`
	Error       string           `json:"error,omitempty"`
	WantOutcome s7client.Outcome `json:"wantOutcome"`
	WantHex     string           `json:"wantHex,omitempty"`
	Pass        bool             `json:"pass"`
	// Items are the answers to the items of a multi-read or multi-write.
	Items []ItemStep `json:"items,omitempty"`
}

// ItemStep is the answer to one item of a multi-item job.
type ItemStep struct {
	Outcome     s7client.Outcome `json:"outcome"`
	BytesHex    string           `json:"bytesHex,omitempty"`
	WantOutcome s7client.Outcome `json:"wantOutcome"`
	WantHex     string           `json:"wantHex,omitempty"`
	Pass        bool             `json:"pass"`
}

// EndpointResult is the full run against one server.
type EndpointResult struct {
	Name       string       `json:"name"`
	Addr       string       `json:"addr"`
	Steps      []StepResult `json:"steps"`
	Passed     bool         `json:"passed"`
	SkipReason string       `json:"skipReason,omitempty"`
}

// WaitReady dials until success or timeout.
func WaitReady(addr string, rack, slot int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		c, err := s7client.Dial(addr, rack, slot, 2*time.Second)
		if err == nil {
			_ = c.Close()
			return nil
		}
		last = err
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("not ready within %s: %w", timeout, last)
}

// RunEndpoint executes fixture expectations against one endpoint.
func RunEndpoint(name, addr string, fx *CompiledFixture, timeout time.Duration) EndpointResult {
	out := EndpointResult{Name: name, Addr: addr, Passed: true}
	missing := MissingCapabilities(fx.Requires, DefaultCapabilities)
	if len(missing) > 0 {
		out.Passed = true
		out.SkipReason = "skip-unsupported: missing " + fmt.Sprint(missing)
		return out
	}

	c, err := s7client.Dial(addr, fx.Rack, fx.Slot, timeout)
	if err != nil {
		out.Passed = false
		out.Steps = append(out.Steps, StepResult{
			Index:   -1,
			Outcome: s7client.OutcomeTransportFailure,
			Error:   err.Error(),
			Pass:    false,
		})
		return out
	}
	defer func() {
		if c != nil {
			_ = c.Close()
		}
	}()

	for i, exp := range fx.Expectations {
		var step StepResult
		switch {
		case exp.Operation == "reconnect":
			step = executeReconnect(&c, addr, fx, i, exp, timeout)
		case exp.Operation == "concurrent-read":
			step = executeConcurrentRead(addr, fx, i, exp, timeout)
		case exp.Operation == "negotiate":
			step = executeNegotiate(addr, fx, i, exp, timeout)
		case c == nil: // an earlier reconnect failed
			step = notConnected(i, exp)
		default:
			step = executeStep(c, i, exp)
		}
		out.Steps = append(out.Steps, step)
		if !step.Pass {
			out.Passed = false
		}
	}
	return out
}

func notConnected(index int, exp Expectation) StepResult {
	return StepResult{
		Index:       index,
		Operation:   exp.Operation,
		AreaType:    exp.AreaType,
		AreaNumber:  exp.AreaNum,
		Offset:      exp.Offset,
		Length:      exp.Length,
		Outcome:     s7client.OutcomeTransportFailure,
		Error:       "not connected",
		WantOutcome: exp.WantOutcome,
	}
}

func executeReconnect(c **s7client.Conn, addr string, fx *CompiledFixture, index int, exp Expectation, timeout time.Duration) StepResult {
	step := StepResult{
		Index:       index,
		Operation:   exp.Operation,
		AreaType:    exp.AreaType,
		AreaNumber:  exp.AreaNum,
		WantOutcome: exp.WantOutcome,
	}
	if *c != nil {
		_ = (*c).Close()
		*c = nil
	}
	next, err := s7client.Dial(addr, fx.Rack, fx.Slot, timeout)
	if err != nil {
		step.Outcome = s7client.OutcomeTransportFailure
		step.Error = err.Error()
		step.Pass = false
		return step
	}
	*c = next
	step.Outcome = s7client.OutcomeSuccess
	step.Pass = exp.WantOutcome == s7client.OutcomeSuccess
	return step
}

func executeConcurrentRead(addr string, fx *CompiledFixture, index int, exp Expectation, timeout time.Duration) StepResult {
	step := StepResult{
		Index:       index,
		Operation:   exp.Operation,
		AreaType:    exp.AreaType,
		AreaNumber:  exp.AreaNum,
		Offset:      exp.Offset,
		Length:      exp.Length,
		WantOutcome: exp.WantOutcome,
	}
	if exp.HasBytes {
		step.WantHex = hex.EncodeToString(exp.WantBytes)
	}
	n := exp.Clients
	if n < 2 {
		n = 2
	}
	length := exp.Length
	if length == 0 && exp.HasBytes {
		length = len(exp.WantBytes)
	}

	type result struct {
		hex     string
		outcome s7client.Outcome
		err     string
	}
	results := make([]result, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			conn, err := s7client.Dial(addr, fx.Rack, fx.Slot, timeout)
			if err != nil {
				results[i] = result{outcome: s7client.OutcomeTransportFailure, err: err.Error()}
				return
			}
			defer func() { _ = conn.Close() }()
			data, outcome, err := conn.ReadArea(exp.AreaType, exp.AreaNum, exp.Offset, length)
			r := result{outcome: outcome}
			if err != nil {
				r.err = err.Error()
			}
			if data != nil {
				r.hex = hex.EncodeToString(data)
			}
			results[i] = r
		}(i)
	}
	wg.Wait()

	step.Outcome = results[0].outcome
	step.BytesHex = results[0].hex
	step.Error = results[0].err
	step.Pass = true
	for _, r := range results {
		if r.outcome != exp.WantOutcome {
			step.Pass = false
			step.Outcome = r.outcome
			step.Error = r.err
			break
		}
		if exp.HasBytes && r.hex != step.WantHex {
			step.Pass = false
			step.BytesHex = r.hex
			break
		}
		if r.hex != results[0].hex {
			step.Pass = false
			step.Error = "concurrent clients returned differing bytes"
			break
		}
	}
	return step
}

func executeStep(c *s7client.Conn, index int, exp Expectation) StepResult {
	step := StepResult{
		Index:       index,
		Operation:   exp.Operation,
		AreaType:    exp.AreaType,
		AreaNumber:  exp.AreaNum,
		Offset:      exp.Offset,
		Length:      exp.Length,
		WantOutcome: exp.WantOutcome,
	}
	if exp.HasBytes {
		step.WantHex = hex.EncodeToString(exp.WantBytes)
	}

	if exp.WordLen != "" && !exp.HasBit {
		switch exp.Operation {
		case "read", "final-state", "write", "rejected-read", "rejected-write":
			return executeTyped(c, step, exp)
		}
	}
	switch exp.Operation {
	case "multi-read", "multi-write":
		return executeMulti(c, step, exp)
	case "list-blocks":
		return executeListBlocks(c, step, exp)
	case "read", "final-state":
		length := exp.Length
		if length == 0 && exp.HasBytes {
			length = len(exp.WantBytes)
		}
		var (
			data    []byte
			outcome s7client.Outcome
			err     error
		)
		if exp.HasBit {
			data, outcome, err = c.ReadBit(exp.AreaType, exp.AreaNum, exp.Offset, exp.Bit)
		} else {
			data, outcome, err = c.ReadArea(exp.AreaType, exp.AreaNum, exp.Offset, length)
		}
		step.Outcome = outcome
		if err != nil {
			step.Error = err.Error()
		}
		if data != nil {
			step.BytesHex = hex.EncodeToString(data)
		}
		step.Pass = outcome == exp.WantOutcome
		if exp.HasBytes && outcome == s7client.OutcomeSuccess {
			step.Pass = step.Pass && step.BytesHex == step.WantHex
		}
	case "write":
		var (
			outcome s7client.Outcome
			err     error
		)
		if exp.HasBit {
			set := len(exp.Data) > 0 && exp.Data[0] != 0
			outcome, err = c.WriteBit(exp.AreaType, exp.AreaNum, exp.Offset, exp.Bit, set)
		} else {
			outcome, err = c.WriteArea(exp.AreaType, exp.AreaNum, exp.Offset, exp.Data)
		}
		step.Outcome = outcome
		if err != nil {
			step.Error = err.Error()
		}
		step.Pass = outcome == exp.WantOutcome
	case "rejected-read":
		var (
			outcome s7client.Outcome
			err     error
		)
		if exp.HasBit {
			_, outcome, err = c.ReadBit(exp.AreaType, exp.AreaNum, exp.Offset, exp.Bit)
		} else {
			_, outcome, err = c.ReadArea(exp.AreaType, exp.AreaNum, exp.Offset, exp.Length)
		}
		step.Outcome = outcome
		if err != nil {
			step.Error = err.Error()
		}
		step.Pass = outcome == exp.WantOutcome && outcome != s7client.OutcomeSuccess
	case "rejected-write":
		var (
			outcome s7client.Outcome
			err     error
		)
		if exp.HasBit {
			set := len(exp.Data) > 0 && exp.Data[0] != 0
			outcome, err = c.WriteBit(exp.AreaType, exp.AreaNum, exp.Offset, exp.Bit, set)
		} else {
			outcome, err = c.WriteArea(exp.AreaType, exp.AreaNum, exp.Offset, exp.Data)
		}
		step.Outcome = outcome
		if err != nil {
			step.Error = err.Error()
		}
		step.Pass = outcome == exp.WantOutcome && outcome != s7client.OutcomeSuccess
	default:
		step.Outcome = s7client.OutcomeUnsupported
		step.Error = "unsupported operation " + exp.Operation
		step.Pass = exp.WantOutcome == s7client.OutcomeUnsupported
	}
	return step
}

// executeTyped runs a read or write of one item with a word length, as a
// job of one item.
func executeTyped(c *s7client.Conn, step StepResult, exp Expectation) StepResult {
	it := s7client.Item{AreaType: exp.AreaType, Number: exp.AreaNum, Offset: exp.Offset, Length: exp.Length, WordLen: exp.WordLen, Data: exp.Data}
	if it.Length == 0 && exp.HasBytes {
		it.Length = len(exp.WantBytes)
	}
	write := exp.Operation == "write" || exp.Operation == "rejected-write"
	var (
		res     []s7client.ItemResult
		outcome s7client.Outcome
		err     error
	)
	if write {
		res, outcome, err = c.WriteItems([]s7client.Item{it})
	} else {
		res, outcome, err = c.ReadItems([]s7client.Item{it})
	}
	if err != nil {
		step.Outcome, step.Error = outcome, err.Error()
		return step
	}
	step.Outcome = res[0].Outcome
	if res[0].Data != nil {
		step.BytesHex = hex.EncodeToString(res[0].Data)
	}
	step.Pass = step.Outcome == exp.WantOutcome
	if exp.HasBytes && step.Outcome == s7client.OutcomeSuccess {
		step.Pass = step.Pass && step.BytesHex == step.WantHex
	}
	if strings.HasPrefix(exp.Operation, "rejected-") {
		step.Pass = step.Pass && step.Outcome != s7client.OutcomeSuccess
	}
	return step
}

// executeMulti runs a multi-read or multi-write as one job. The step passes
// when every item does; its outcome is success then, else the outcome of
// the first item that differs from its expectation (or the job's failure).
// BytesHex and WantHex sum up every item, so that two servers compare item
// by item.
func executeMulti(c *s7client.Conn, step StepResult, exp Expectation) StepResult {
	items := make([]s7client.Item, len(exp.Items))
	for i, it := range exp.Items {
		items[i] = it.Item
		if items[i].Length == 0 && !it.IsBit && it.HasBytes {
			items[i].Length = len(it.WantBytes)
		}
	}
	var (
		res     []s7client.ItemResult
		outcome s7client.Outcome
		err     error
	)
	if exp.Operation == "multi-write" {
		res, outcome, err = c.WriteItems(items)
	} else {
		res, outcome, err = c.ReadItems(items)
	}
	want := make([]string, len(exp.Items))
	for i, it := range exp.Items {
		want[i] = itemSummary(it.WantOutcome, it.WantBytes, it.HasBytes)
	}
	step.WantHex = strings.Join(want, ";")
	if err != nil {
		step.Outcome, step.Error = outcome, err.Error()
		return step
	}
	got := make([]string, len(res))
	step.Outcome = s7client.OutcomeSuccess
	step.Pass = true
	for i, r := range res {
		w := exp.Items[i]
		is := ItemStep{Outcome: r.Outcome, WantOutcome: w.WantOutcome}
		if r.Data != nil {
			is.BytesHex = hex.EncodeToString(r.Data)
		}
		if w.HasBytes {
			is.WantHex = hex.EncodeToString(w.WantBytes)
		}
		is.Pass = r.Outcome == w.WantOutcome && (!w.HasBytes || r.Outcome != s7client.OutcomeSuccess || is.BytesHex == is.WantHex)
		got[i] = itemSummary(r.Outcome, r.Data, r.Outcome == s7client.OutcomeSuccess && r.Data != nil)
		if !is.Pass && step.Pass {
			step.Pass = false
			step.Outcome = r.Outcome
			step.Error = fmt.Sprintf("item %d: %s %s, want %s %s", i, r.Outcome, is.BytesHex, w.WantOutcome, is.WantHex)
		}
		step.Items = append(step.Items, is)
	}
	step.BytesHex = strings.Join(got, ";")
	return step
}

func itemSummary(o s7client.Outcome, data []byte, withData bool) string {
	if withData {
		return string(o) + ":" + hex.EncodeToString(data)
	}
	return string(o)
}

// executeNegotiate opens a session of its own that asks for exp.PDUSize and
// checks the PDU size granted.
func executeNegotiate(addr string, fx *CompiledFixture, index int, exp Expectation, timeout time.Duration) StepResult {
	step := StepResult{Index: index, Operation: exp.Operation, Length: exp.PDUSize, WantOutcome: exp.WantOutcome,
		WantHex: fmt.Sprintf("pdu=%d", exp.NegotiatedPDU)}
	c, granted, err := s7client.DialPDU(addr, fx.Rack, fx.Slot, exp.PDUSize, timeout)
	if err != nil {
		step.Outcome, step.Error = s7client.OutcomeTransportFailure, err.Error()
		if strings.HasPrefix(err.Error(), string(s7client.OutcomeProtocolFailure)) {
			step.Outcome = s7client.OutcomeProtocolFailure
		}
		return step
	}
	_ = c.Close()
	step.Outcome = s7client.OutcomeSuccess
	step.BytesHex = fmt.Sprintf("pdu=%d", granted)
	step.Pass = exp.WantOutcome == s7client.OutcomeSuccess && granted == exp.NegotiatedPDU
	return step
}

// executeListBlocks asks for the block list and compares the counts of the
// block types the expectation lists.
func executeListBlocks(c *s7client.Conn, step StepResult, exp Expectation) StepResult {
	types := make([]string, 0, len(exp.BlockCounts))
	for t := range exp.BlockCounts {
		types = append(types, t)
	}
	sort.Strings(types)
	want := make([]string, len(types))
	for i, t := range types {
		want[i] = fmt.Sprintf("%s=%d", t, exp.BlockCounts[t])
	}
	step.WantHex = strings.Join(want, ",")
	counts, outcome, err := c.ListBlocks()
	step.Outcome = outcome
	if err != nil {
		step.Error = err.Error()
		step.Pass = outcome == exp.WantOutcome && outcome != s7client.OutcomeSuccess
		return step
	}
	got := make([]string, len(types))
	for i, t := range types {
		n, ok := counts[t]
		if !ok {
			got[i] = t + "=missing" // never a zero for a type the server did not list
			continue
		}
		got[i] = fmt.Sprintf("%s=%d", t, n)
	}
	step.BytesHex = strings.Join(got, ",")
	step.Pass = outcome == exp.WantOutcome && step.BytesHex == step.WantHex
	return step
}
