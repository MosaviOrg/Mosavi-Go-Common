package relayrpc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Golden fixture tests: every wire shape has a fixture file, and the same
// files are copied into the relay repo (testdata/relayrpc-fixtures) where the
// relay's LOCAL structs are asserted against them. Changing a fixture on one
// side without the other breaks that repo's CI — that is the contract lock.

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "fixtures", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

// roundTrip asserts the fixture unmarshals into v and that re-marshaling v
// yields the semantically identical JSON (field names, values, no lost or
// invented fields).
func roundTrip(t *testing.T, name string, v any) {
	t.Helper()
	raw := readFixture(t, name)
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: unmarshal into %T: %v", name, v, err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%s: re-marshal: %v", name, err)
	}
	var want, got any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("%s: fixture is not valid JSON: %v", name, err)
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%s: re-marshaled output invalid: %v", name, err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Errorf("%s: round trip mismatch\nfixture: %s\nremarshal: %s", name, raw, out)
	}
}

func TestFixtureOKResult(t *testing.T) {
	for _, name := range []string{"ok_result_success.json", "ok_result_duplicate.json", "ok_result_rejected.json"} {
		roundTrip(t, name, &OKResult{})
	}
	var dup OKResult
	if err := json.Unmarshal(readFixture(t, "ok_result_duplicate.json"), &dup); err != nil {
		t.Fatal(err)
	}
	// Duplicates stay ok:true with a non-empty reason — the gateway must NOT
	// treat them as failures (re-broadcast compensation path).
	if !dup.OK || dup.Reason == "" {
		t.Errorf("duplicate fixture must be ok:true with reason, got %+v", dup)
	}
}

func TestFixtureBatchResponse(t *testing.T) {
	roundTrip(t, "batch_response_success.json", &BatchResponse{})
	roundTrip(t, "batch_response_abort.json", &BatchResponse{})

	var abort BatchResponse
	if err := json.Unmarshal(readFixture(t, "batch_response_abort.json"), &abort); err != nil {
		t.Fatal(err)
	}
	// Discriminator rule: aborted=true means results is
	// EMPTY and the gateway replies a single abort-form OK false, no trailer.
	if !abort.Aborted || len(abort.Results) != 0 || abort.AbortReason == "" {
		t.Errorf("abort fixture must have aborted=true, empty results, reason; got %+v", abort)
	}

	var ok BatchResponse
	if err := json.Unmarshal(readFixture(t, "batch_response_success.json"), &ok); err != nil {
		t.Fatal(err)
	}
	if ok.Aborted || len(ok.Results) == 0 {
		t.Errorf("success fixture must have aborted=false and per-event results; got %+v", ok)
	}
}

func TestFixtureCountResponse(t *testing.T) {
	// Mutually exclusive discriminator: closed_reason → CLOSED; else notice →
	// NOTICE; else → COUNT (count=0 is a valid result, not "no result").
	cases := []struct {
		file   string
		closed bool
		notice bool
	}{
		{"count_response_count.json", false, false},
		{"count_response_closed.json", true, false},
		{"count_response_notice.json", false, true},
	}
	for _, c := range cases {
		roundTrip(t, c.file, &CountResponse{})
		var cr CountResponse
		if err := json.Unmarshal(readFixture(t, c.file), &cr); err != nil {
			t.Fatal(err)
		}
		if (cr.ClosedReason != "") != c.closed || (cr.Notice != "") != c.notice {
			t.Errorf("%s: discriminator mismatch: %+v", c.file, cr)
		}
	}
}

func TestFixtureRequests(t *testing.T) {
	roundTrip(t, "count_request.json", &FiltersRequest{})
	roundTrip(t, "req_accept_request.json", &FiltersRequest{})
	roundTrip(t, "query_request.json", &FiltersRequest{})
	roundTrip(t, "req_accept_response_accept.json", &ReqAcceptResponse{})
	roundTrip(t, "req_accept_response_reject.json", &ReqAcceptResponse{})
	roundTrip(t, "req_accept_response_rewritten.json", &ReqAcceptResponse{})
	roundTrip(t, "req_accept_response_rewritten_all_dropped.json", &ReqAcceptResponse{})

	// Events bodies are raw pass-through (single object / array of objects).
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(readFixture(t, "events_request.json"), &obj); err != nil {
		t.Fatalf("events_request must be a single event object: %v", err)
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(readFixture(t, "batch_request.json"), &arr); err != nil || len(arr) == 0 {
		t.Fatalf("batch_request must be a non-empty event array: %v", err)
	}
}

func TestFixtureQueryResponse(t *testing.T) {
	roundTrip(t, "query_response_ok.json", &QueryResponse{})

	var ok QueryResponse
	if err := json.Unmarshal(readFixture(t, "query_response_ok.json"), &ok); err != nil {
		t.Fatal(err)
	}
	if ok.Code != 0 || ok.FailedFilters != 0 || len(ok.Data) != 1 {
		t.Errorf("query ok fixture parsed wrong: %+v", ok)
	}

	var ff QueryResponse
	if err := json.Unmarshal(readFixture(t, "query_response_failed_filters.json"), &ff); err != nil {
		t.Fatal(err)
	}
	// failed_filters is the additive extension: code stays 0 but the response
	// must be treated as a history failure.
	if ff.Code != 0 || ff.FailedFilters != 1 {
		t.Errorf("failed_filters fixture parsed wrong: %+v", ff)
	}

	// omitempty: a zero FailedFilters must not appear on the wire, so old
	// consumers never see the field.
	out, _ := json.Marshal(QueryResponse{Code: 0, Msg: "x", Data: []json.RawMessage{}})
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if _, present := m["failed_filters"]; present {
		t.Errorf("failed_filters must be omitted when zero: %s", out)
	}
}

func TestPathAndHeaderConstants(t *testing.T) {
	if PathEvents != "/internal/v1/events" || PathEventsBatch != "/internal/v1/events/batch" ||
		PathCount != "/internal/v1/count" || PathReqAccept != "/internal/v1/req-accept" || PathQuery != "/query" {
		t.Error("path constants drifted from the contract")
	}
	if HeaderPubkey != "Pubkey" || HeaderRealIP != "X-Real-Ip" || HeaderTraceID != "Trace-Id" || HeaderSecret != "X-Internal-Secret" {
		t.Error("header constants drifted from the contract")
	}
}

// rewritten / filters are additive. The rewritten fixtures
// carry them; the accept / reject fixtures (and a marshaled response without
// them) keep the pre-rewrite shape byte for byte.
func TestReqAcceptResponseRewritten(t *testing.T) {
	var rw ReqAcceptResponse
	if err := json.Unmarshal(readFixture(t, "req_accept_response_rewritten.json"), &rw); err != nil {
		t.Fatal(err)
	}
	if !rw.Accepted || !rw.Rewritten || len(rw.Filters) != 1 {
		t.Fatalf("rewritten fixture parsed wrong: %+v", rw)
	}
	// the filter is passed through raw, so limit:0 survives for the consumer
	var f map[string]json.RawMessage
	if err := json.Unmarshal(rw.Filters[0], &f); err != nil {
		t.Fatal(err)
	}
	if string(f["limit"]) != "0" || string(f["#p"]) == "" {
		t.Errorf("raw filter lost fields: %s", rw.Filters[0])
	}

	var dropped ReqAcceptResponse
	if err := json.Unmarshal(readFixture(t, "req_accept_response_rewritten_all_dropped.json"), &dropped); err != nil {
		t.Fatal(err)
	}
	if !dropped.Accepted || !dropped.Rewritten || len(dropped.Filters) != 0 {
		t.Fatalf("all-dropped fixture must be rewritten=true with no filters: %+v", dropped)
	}

	for _, name := range []string{"req_accept_response_accept.json", "req_accept_response_reject.json"} {
		var old ReqAcceptResponse
		if err := json.Unmarshal(readFixture(t, name), &old); err != nil {
			t.Fatal(err)
		}
		if old.Rewritten || old.Filters != nil {
			t.Errorf("%s: pre-rewrite response must not carry rewrite fields: %+v", name, old)
		}
	}

	// omitempty: without a rewrite the marshaled shape is exactly the old one
	cases := []struct {
		in   ReqAcceptResponse
		want string
	}{
		{ReqAcceptResponse{Accepted: true}, `{"accepted":true,"reason":""}`},
		{ReqAcceptResponse{Accepted: false, Reason: "blocked: x"}, `{"accepted":false,"reason":"blocked: x"}`},
		{ReqAcceptResponse{Accepted: true, Filters: []json.RawMessage{}}, `{"accepted":true,"reason":""}`},
		{ReqAcceptResponse{Accepted: true, Rewritten: true}, `{"accepted":true,"reason":"","rewritten":true}`},
		{ReqAcceptResponse{Accepted: true, Rewritten: true, Filters: []json.RawMessage{json.RawMessage(`{"kinds":[1],"limit":0}`)}},
			`{"accepted":true,"reason":"","rewritten":true,"filters":[{"kinds":[1],"limit":0}]}`},
	}
	for _, c := range cases {
		b, err := json.Marshal(c.in)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("marshal %+v = %s, want %s", c.in, b, c.want)
		}
	}

	// an old-shape struct (pre-rewrite consumer) still decodes the new
	// responses: unknown fields are ignored
	var legacy struct {
		Accepted bool   `json:"accepted"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(readFixture(t, "req_accept_response_rewritten.json"), &legacy); err != nil || !legacy.Accepted {
		t.Fatalf("legacy consumer cannot decode the rewritten response: %v %+v", err, legacy)
	}
}
