package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/scholarship-test-fee-waiver-enrollment/internal/scholarship"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "register.json"))
	if err != nil {
		t.Fatalf("opening the store: %v", err)
	}
	return NewServer(store, os.DirFS(t.TempDir()))
}

func call(t *testing.T, s *Server, method, target string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encoding the request: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	request := httptest.NewRequest(method, target, reader)
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, request)
	out := map[string]any{}
	if strings.HasPrefix(recorder.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s returned something that is not JSON: %v\n%s", method, target, err, recorder.Body.String())
		}
	}
	return recorder, out
}

func validTest() map[string]any {
	return map[string]any{
		"name":          "Scholarship cum admission test",
		"heldOn":        "2026-11-15",
		"course":        "Class X foundation",
		"feeNote":       "",
		"fullFeeRupees": "38,500",
		"sections": []map[string]any{
			{"name": "Mathematics", "maxMarks": 100},
			{"name": "Science", "maxMarks": 100},
		},
		"bands": []map[string]any{
			{"label": "Band A", "fromRank": 1, "toRank": 10, "waiverPercent": "75"},
			{"label": "Band B", "fromRank": 11, "toRank": 25, "waiverPercent": "50"},
			{"label": "Band C", "fromRank": 26, "toRank": 100, "waiverPercent": "0"},
		},
		"tieBreakers": []map[string]any{{"key": "section-score", "section": "Mathematics"}},
		"residualTie": "share-best-rank",
	}
}

func putCandidate(t *testing.T, s *Server, name string, maths, science int) string {
	t.Helper()
	recorder, out := call(t, s, "PUT", "/api/candidate", map[string]any{
		"id": "", "rollNo": "", "name": name, "guardian": "", "contact": "", "grade": "IX",
		"bornOn": "", "absent": false, "handedInMinutes": 0, "note": "", "registeredOn": "",
		"marks": []map[string]any{
			{"section": "Mathematics", "marks": maths, "wrong": 0},
			{"section": "Science", "marks": science, "wrong": 0},
		},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("putting %s: %d %s", name, recorder.Code, recorder.Body.String())
	}
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("the candidate should come back with an identifier: %v", out)
	}
	return id
}

func TestStateIsUsableOnAnEmptyRegister(t *testing.T) {
	s := testServer(t)
	recorder, out := call(t, s, "GET", "/api/state", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/state: %d", recorder.Code)
	}
	for _, key := range []string{"today", "dataFile", "centre", "test", "ranking", "awards", "enrollments", "totals", "problems", "rounding", "tieRule"} {
		if _, ok := out[key]; !ok {
			t.Errorf("the state should carry %q", key)
		}
	}
	if out["rounding"] == "" {
		t.Errorf("the rounding rule should be stated to the interface, not only in the README")
	}
}

func TestPutTestRefusesABrokenBandSetWithAReason(t *testing.T) {
	s := testServer(t)
	cases := []struct {
		name        string
		mutate      func(map[string]any)
		mustMention string
	}{
		{"an overlap", func(body map[string]any) {
			body["bands"].([]map[string]any)[1]["fromRank"] = 10
		}, "overlap at rank 10"},
		{"a gap", func(body map[string]any) {
			body["bands"].([]map[string]any)[1]["fromRank"] = 12
		}, "fall between"},
		{"a band at rank 0", func(body map[string]any) {
			body["bands"].([]map[string]any)[0]["fromRank"] = 0
		}, "ranks start at 1"},
		{"a waiver over 100 per cent", func(body map[string]any) {
			body["bands"].([]map[string]any)[0]["waiverPercent"] = "150"
		}, "more than a full waiver"},
		{"a fee that is not a number", func(body map[string]any) {
			body["fullFeeRupees"] = "thirty-eight thousand"
		}, "not an amount"},
		{"a tie-breaker on a section that is not on the paper", func(body map[string]any) {
			body["tieBreakers"].([]map[string]any)[0]["section"] = "Reasoning"
		}, "not a section of this paper"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := validTest()
			c.mutate(body)
			recorder, out := call(t, s, "PUT", "/api/test", body)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected a refusal, got %d %s", recorder.Code, recorder.Body.String())
			}
			message, _ := out["error"].(string)
			if !strings.Contains(message, c.mustMention) {
				t.Fatalf("the refusal should mention %q, got %q", c.mustMention, message)
			}
		})
	}
}

// The same immutability guarantee, end to end over HTTP: enrol, edit the
// bands, read the enrolment back and find the agreed fee untouched.
func TestAgreedFeeSurvivesABandEditOverTheAPI(t *testing.T) {
	s := testServer(t)
	if recorder, _ := call(t, s, "PUT", "/api/test", validTest()); recorder.Code != http.StatusOK {
		t.Fatalf("configuring the test: %d %s", recorder.Code, recorder.Body.String())
	}
	for i := 0; i < 6; i++ {
		putCandidate(t, s, "Leader", 100, 99-i)
	}
	target := putCandidate(t, s, "Asha Kumari", 93, 0)

	recorder, enrolled := call(t, s, "POST", "/api/enroll", map[string]any{
		"candidateId": target, "enrolledOn": scholarship.Today().String(), "course": "Class X foundation",
		"by": "front desk", "supersedes": 0, "reason": "",
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("enrolling: %d %s", recorder.Code, recorder.Body.String())
	}
	enrollment := enrolled["enrollment"].(map[string]any)
	award := enrollment["award"].(map[string]any)
	fee := award["fee"].(map[string]any)
	if fee["payablePaise"].(float64) != 962500 {
		t.Fatalf("the locked fee should be ₹9,625, got %v", fee["payablePaise"])
	}

	narrowed := validTest()
	narrowed["bands"].([]map[string]any)[0]["toRank"] = 3
	narrowed["bands"].([]map[string]any)[1]["fromRank"] = 4
	if recorder, _ := call(t, s, "PUT", "/api/test", narrowed); recorder.Code != http.StatusOK {
		t.Fatalf("editing the bands: %d %s", recorder.Code, recorder.Body.String())
	}

	_, state := call(t, s, "GET", "/api/state", nil)
	enrollments := state["enrollments"].([]any)
	if len(enrollments) != 1 {
		t.Fatalf("one enrolment expected, got %d", len(enrollments))
	}
	view := enrollments[0].(map[string]any)
	if view["agreedFeePaise"].(float64) != 962500 {
		t.Fatalf("the agreed fee moved to %v after a band edit", view["agreedFeePaise"])
	}
	if len(view["divergence"].([]any)) == 0 {
		t.Errorf("the centre should be told its edit no longer matches this enrolment")
	}
}

func TestEnrollIsRefusedWhenNoBandMatches(t *testing.T) {
	s := testServer(t)
	body := validTest()
	body["bands"] = []map[string]any{{"label": "Top three", "fromRank": 1, "toRank": 3, "waiverPercent": "100"}}
	if recorder, _ := call(t, s, "PUT", "/api/test", body); recorder.Code != http.StatusOK {
		t.Fatalf("configuring: %d %s", recorder.Code, recorder.Body.String())
	}
	for i := 0; i < 3; i++ {
		putCandidate(t, s, "Leader", 100, 99-i)
	}
	fourth := putCandidate(t, s, "Fourth", 50, 0)

	recorder, out := call(t, s, "POST", "/api/enroll", map[string]any{
		"candidateId": fourth, "enrolledOn": scholarship.Today().String(), "course": "", "by": "", "supersedes": 0, "reason": "",
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected a refusal, got %d %s", recorder.Code, recorder.Body.String())
	}
	if message, _ := out["error"].(string); !strings.Contains(message, "no configured rank band") {
		t.Fatalf("the refusal should say why, got %q", message)
	}
}

// The explanation a family gets, over the API: the reasoning for today's
// award, and beside it the fee that was actually locked.
func TestExplainCarriesBothTheCurrentAndTheLockedDecision(t *testing.T) {
	s := testServer(t)
	if recorder, _ := call(t, s, "PUT", "/api/test", validTest()); recorder.Code != http.StatusOK {
		t.Fatalf("configuring: %d", recorder.Code)
	}
	target := putCandidate(t, s, "Asha Kumari", 93, 0)
	if recorder, _ := call(t, s, "POST", "/api/enroll", map[string]any{
		"candidateId": target, "enrolledOn": scholarship.Today().String(), "course": "", "by": "", "supersedes": 0, "reason": "",
	}); recorder.Code != http.StatusOK {
		t.Fatalf("enrolling: %d", recorder.Code)
	}

	recorder, out := call(t, s, "GET", "/api/explain?candidateId="+target, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("explaining: %d %s", recorder.Code, recorder.Body.String())
	}
	text, _ := out["text"].(string)
	for _, want := range []string{"Scored 93 out of 200", "rank 1 of 1", "Band A", "9,625.00"} {
		if !strings.Contains(text, want) {
			t.Errorf("the explanation should say %q; it reads:\n%s", want, text)
		}
	}
	if _, ok := out["locked"]; !ok {
		t.Errorf("an enrolled candidate's explanation should carry the locked fee as well")
	}
	// Names stay out unless the centre has turned them on.
	if name, _ := out["name"].(string); name != "" {
		t.Errorf("names should not be in the explanation until the centre turns them on, got %q", name)
	}

	if recorder, _ := call(t, s, "PUT", "/api/centre", map[string]any{
		"name": "A coaching centre", "branch": "", "rollPrefix": "SCH", "publishNames": true,
	}); recorder.Code != http.StatusOK {
		t.Fatalf("setting the centre: %d", recorder.Code)
	}
	_, withName := call(t, s, "GET", "/api/explain?candidateId="+target, nil)
	if name, _ := withName["name"].(string); name != "Asha Kumari" {
		t.Errorf("with names turned on the explanation should carry one, got %q", name)
	}
}

func TestMeritCSVExportsOverHTTP(t *testing.T) {
	s := testServer(t)
	if recorder, _ := call(t, s, "PUT", "/api/test", validTest()); recorder.Code != http.StatusOK {
		t.Fatalf("configuring: %d", recorder.Code)
	}
	putCandidate(t, s, "Asha Kumari", 93, 0)

	request := httptest.NewRequest("GET", "/api/merit.csv", nil)
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("exporting: %d", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Disposition"); !strings.Contains(got, "merit-list.csv") {
		t.Errorf("the download should have a fixed, anonymous file name, got %q", got)
	}
	if strings.Contains(recorder.Body.String(), "Asha") {
		t.Errorf("the default export must not carry names")
	}

	named := httptest.NewRecorder()
	s.ServeHTTP(named, httptest.NewRequest("GET", "/api/merit.csv?names=1", nil))
	if !strings.Contains(named.Body.String(), "Asha Kumari") {
		t.Errorf("the explicit export should carry names")
	}
}

func TestPaymentTakesRupeesAsTypedAndRefusesNonsense(t *testing.T) {
	s := testServer(t)
	if recorder, _ := call(t, s, "PUT", "/api/test", validTest()); recorder.Code != http.StatusOK {
		t.Fatalf("configuring: %d", recorder.Code)
	}
	target := putCandidate(t, s, "Asha Kumari", 93, 0)
	recorder, enrolled := call(t, s, "POST", "/api/enroll", map[string]any{
		"candidateId": target, "enrolledOn": scholarship.Today().String(), "course": "", "by": "", "supersedes": 0, "reason": "",
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("enrolling: %d", recorder.Code)
	}
	id := enrolled["enrollment"].(map[string]any)["enrollmentId"].(string)

	if recorder, _ := call(t, s, "POST", "/api/payment", map[string]any{
		"enrollmentId": id, "amountRupees": "5,000.50", "paidOn": scholarship.Today().String(),
		"method": "UPI", "receiptNo": "R-1", "by": "front desk", "supersedes": 0, "reason": "",
	}); recorder.Code != http.StatusOK {
		t.Fatalf("recording a payment: %d %s", recorder.Code, recorder.Body.String())
	}

	_, state := call(t, s, "GET", "/api/state", nil)
	totals := state["totals"].(map[string]any)
	if totals["collectedPaise"].(float64) != 500050 {
		t.Errorf("₹5,000.50 should be 500050 paise, got %v", totals["collectedPaise"])
	}

	recorder, out := call(t, s, "POST", "/api/payment", map[string]any{
		"enrollmentId": id, "amountRupees": "5000.555", "paidOn": scholarship.Today().String(),
		"method": "", "receiptNo": "", "by": "", "supersedes": 0, "reason": "",
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("a third decimal place should be refused, got %d", recorder.Code)
	}
	if message, _ := out["error"].(string); !strings.Contains(message, "two decimal places") {
		t.Errorf("the refusal should explain, got %q", message)
	}
}

func TestUnknownFieldsInARequestAreRefused(t *testing.T) {
	s := testServer(t)
	body := validTest()
	body["waiverSlabs"] = "a field this tool does not have"
	recorder, _ := call(t, s, "PUT", "/api/test", body)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("a request with a field the tool does not know should be refused, got %d", recorder.Code)
	}
}
