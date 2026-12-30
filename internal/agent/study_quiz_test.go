package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"desk/internal/reading"
)

func TestQuizFeedbackAcrossLines(t *testing.T) {
	var rows []reading.InkLine
	for i, text := range []string{"通常，1", "字节由8比特组成。", "本章其他段落"} {
		y := 0.1 * float64(i+1)
		row := reading.InkLine{Text: text, Page: 60}
		for range text {
			row.Boxes = append(row.Boxes, [4]float64{.1, y, .3, y + .01})
		}
		rows = append(rows, row)
	}
	s := pdfSession{remaining: 5200}
	s.register(rows)
	q := quizDraft{Basis: "字节与比特的换算", SourceIDs: []int{1, 2}, Explanation: "两个字节占16比特。"}
	result, err := q.feedback(s.lines, rows[:2])
	if err != nil || len(result.Sources) != 2 || result.Sources[1].Quote != rows[1].Text || !strings.Contains(result.Text, "〔1〕〔2〕") {
		t.Fatal(result, err)
	}
	for _, ids := range [][]int{nil, {3}, {1, 0}, {1, 4}} {
		q.SourceIDs = ids
		if _, err := q.feedback(s.lines, rows[:2]); err != ErrQuizSource {
			t.Fatalf("unexpected source %v: %v", ids, err)
		}
	}
}

func TestReviewRequiresUniqueAnswer(t *testing.T) {
	keys, err := reviewedKeys(json.RawMessage(`[
		{"a":"no","b":"yes","c":"yes"},
		{"a":"unclear","b":"yes","c":"no"},
		{"a":"no","b":"no","c":"no"},
		{"a":"no","b":"yes","c":"no"}
	]`))
	if err != nil || keys != "[0,0,0,2]" {
		t.Fatal(keys, err)
	}
	if _, err := reviewedKeys(json.RawMessage(`[{"a":"yes","b":"no"}]`)); err != ErrQuizReview {
		t.Fatal("missing verdict accepted")
	}
}

func TestQuizStrictRecovery(t *testing.T) {
	t.Setenv("DESK_PDF_STRICT", "1")
	for _, tc := range []struct {
		name, first, second string
		calls, accepted     int
		want                error
	}{
		{"ambiguous", "[0,0,0]", "[1,1,1]", 4, 3, nil},
		{"different", "[2,2,2]", "[1,1,1]", 4, 3, nil},
		{"partial", "[0,1,2]", "", 2, 1, nil},
		{"twice", "[2,2,2]", "[3,3,3]", 4, 0, errMismatch},
		{"unclear twice", "[0,0,0]", "[0,0,0]", 4, 0, errAmbiguous},
		{"conflict", "", "", 1, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				n := calls.Add(1)
				var in struct {
					Tools []struct {
						Function struct {
							Name   string
							Strict bool
						}
					}
					Choice   string `json:"tool_choice"`
					Messages []modelMessage
				}
				if json.NewDecoder(req.Body).Decode(&in) != nil || len(in.Tools) != 1 || !in.Tools[0].Function.Strict || in.Choice != "required" || len(in.Messages) != 2 || n > 4 {
					t.Error("unexpected request")
					w.WriteHeader(400)
					return
				}
				name := in.Tools[0].Function.Name
				var args string
				if n%2 == 1 {
					if name != "submit_quiz" || !strings.Contains(in.Messages[1].Content, "anchor") {
						t.Error("missing evidence")
					}
					if n == 3 && !strings.Contains(in.Messages[0].Content, "重新出一组题") {
						t.Error("no correction")
					}
					var drafts []map[string]any
					for i := 1; i <= 3; i++ {
						v := int(n) + i
						drafts = append(drafts, map[string]any{"question": fmt.Sprintf("模16下，%d的加法逆元是多少？", v), "choices": []string{fmt.Sprint(16 - v), "0", "1"}, "correct": 1, "basis": "教材考点", "source_ids": []int{1}, "explanation": "补数之和为16。"})
					}
					data, _ := json.Marshal(drafts)
					args = `{"status":"OK","questions":` + string(data) + `}`
					if tc.name == "conflict" {
						args = `{"status":"CONFLICT","questions":[]}`
					}
				} else {
					if name != "submit_answers" || strings.Contains(in.Messages[1].Content, "anchor") || strings.Contains(in.Messages[1].Content, "correct") || strings.Contains(in.Messages[1].Content, "explanation") {
						t.Error("review saw hidden data")
					}
					keys := tc.first
					if n == 4 {
						keys = tc.second
					}
					var indices []int
					if err := json.Unmarshal([]byte(keys), &indices); err != nil {
						t.Error(err)
					}
					var checks []map[string]string
					for _, k := range indices {
						check := map[string]string{"a": "no", "b": "no", "c": "no"}
						if k > 0 {
							check[string("abc"[k-1])] = "yes"
						}
						checks = append(checks, check)
					}
					data, _ := json.Marshal(checks)
					args = `{"answers":` + string(data) + `}`
				}
				fmt.Fprintf(w, `{"choices":[{"message":{"tool_calls":[{"type":"function","function":{"name":%q,"arguments":%q}}]}}]}`, name, args)
			}))
			defer server.Close()
			p, err := NewProvider("https://api.deepseek.com", "", "test")
			if err != nil {
				t.Fatal(err)
			}
			p.endpoint, p.strictEndpoint = server.URL, server.URL
			r := Runtime{provider: p}
			card := reading.StudyCard{Revision: 7}
			s := pdfSession{remaining: 400}
			selected := []reading.InkLine{{Page: 71, Text: "补数", Boxes: [][4]float64{{.1, .1, .2, .2}, {.2, .1, .3, .2}}}}
			input := map[string]any{"anchor": s.register(selected)}
			err = r.generateQuiz(t.Context(), &card, &s, selected, nil, input, 3)
			if tc.name == "conflict" {
				if err == nil || !strings.Contains(err.Error(), "暂不出题") {
					t.Fatal("conflict lost")
				}
			} else if err != tc.want {
				t.Fatal(err)
			}
			if int(calls.Load()) != tc.calls || len(card.PendingQuizzes()) != tc.accepted || len(card.Attempts) != 0 {
				t.Fatalf("calls=%d pending=%d", calls.Load(), len(card.PendingQuizzes()))
			}
			if tc.accepted > 0 && (card.Quiz.Number != 1 || card.Quiz.Round != 7) {
				t.Fatal("wrong round")
			}
			if tc.calls == 4 && tc.accepted > 0 && !strings.Contains(card.Quiz.Question, "4的") {
				t.Fatal("rejected draft escaped")
			}
		})
	}
}
