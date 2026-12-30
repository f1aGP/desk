package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"desk/internal/agent"
	"desk/internal/reading"
)

func TestStudyRoundTrip(t *testing.T) {
	python := os.Getenv("DESK_PDF_PYTHON")
	if python == "" {
		python = "python3"
	}
	if exec.Command(python, "-c", "import pymupdf").Run() != nil {
		t.Skip("requires PyMuPDF")
	}
	dir := t.TempDir()
	pdf, err := exec.Command(python, "-c", `import pymupdf,sys
pdf=pymupdf.open()
for lines in [['Chapter 1 Processes','Some ordinary introductory text for students.','Wait until the event arrives.','Then the process may run again.'],['The scheduler decides which ready process runs next.','A blocked task returns to the ready queue.','Chapter 2 Files','The scheduler MUST NOT LEAK this text.']]:
    p=pdf.new_page()
    for i,txt in enumerate(lines):p.insert_text((72,100+i*70),txt,fontsize=20 if txt.startswith('Chapter') else 11)
sys.stdout.buffer.write(pdf.tobytes())`).Output()
	if err != nil {
		t.Fatal(err)
	}
	db := newTestDB(t)
	store := reading.NewStore(db)
	book, err := store.SavePDF(t.Context(), dir, "os", "a.pdf", bytes.NewReader(pdf))
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.SavePDF(t.Context(), dir, "os", "b.pdf", bytes.NewReader(pdf))
	if err != nil {
		t.Fatal(err)
	}
	outputs, inputs := make(chan string, 20), make(chan string, 20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in coachRequest
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Messages) < 2 {
			t.Error("wrong input")
			w.WriteHeader(400)
			return
		}
		body := in.Messages[len(in.Messages)-1].Content
		if strings.Contains(body, "public-only") {
			for _, m := range in.Messages {
				if strings.Contains(m.Content, "private-answer") || strings.Contains(m.Content, `"prior_learning"`) {
					t.Error("memory leaked through history")
				}
			}
		}
		if strings.Contains(body, "MUST NOT LEAK") || strings.Contains(body, "boxes") || strings.Contains(body, "rect") {
			t.Errorf("scope leak: %s", body)
		}
		inputs <- body
		select {
		case out := <-outputs:
			if len(in.Tools) == 0 {
				out = say(out)
			}
			fmt.Fprintf(w, `{"choices":[{"message":%s}]}`, out)
		default:
			t.Error("unexpected model request")
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	provider, err := agent.NewProvider(server.URL, "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(db, nil, dir)
	base := fmt.Sprintf("/api/subjects/os/materials/%d/study", book.ID)
	request := func(path string, body any, code int) string {
		t.Helper()
		method := "POST"
		if body == nil {
			method = "GET"
		}
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != code {
			t.Fatalf("%s: got %d want %d %s", path, res.Code, code, res.Body.String())
		}
		return res.Body.String()
	}
	request(base, map[string]any{"page": 1, "selection": "made up", "question": "why?"}, 422)
	created := request(base, map[string]any{"page": 1, "selection": "Wait until the event arrives.", "question": "Why can't it immediately resume?"}, 201)
	var c reading.StudyCard
	if json.Unmarshal([]byte(created), &c) != nil || c.Rect[2] <= 0 || c.Revision != 1 {
		t.Fatal(created)
	}
	path := fmt.Sprintf("%s/%d", base, c.ID)
	act := func(action string, rev int, extra map[string]any, want int) string {
		t.Helper()
		in := map[string]any{"action": action, "revision": rev}
		for k, v := range extra {
			in[k] = v
		}
		return request(path, in, want)
	}
	act("focus", 1, nil, 200)
	act("answer", 1, map[string]any{"choice": 1}, 422)
	act("quiz", 1, nil, 422)
	router = NewRouter(db, provider, dir)
	if !strings.Contains(request(base, nil, 200), "immediately resume") || len(inputs) != 0 {
		t.Fatal("lost saved question")
	}
	request(fmt.Sprintf("/api/subjects/os/materials/%d/study/%d", other.ID, c.ID), map[string]any{"action": "focus", "revision": 1}, 404)
	const exercise = `{"question":"The event arrives. What happens?","choices":["Run immediately","Rejoin the ready queue","Exit"],"correct":2,"basis":"Waiting for an event.[[1]]","explanation":"The event is only one condition."}`
	// The normal coach can request expansions, but can't supply its own scope.
	coach := strings.TrimSuffix(base, "/study") + "/pages/1/coach"
	// Even the same PDF uploaded twice has separate selection notes. The
	// checked multi-line anchor must survive reopening without a model call.
	outputs <- say("First wait, then resume.[[1]]")
	selected := map[string]any{"text": "What are the two steps?", "selection": "Wait until the event arrives. Then the process may run again."}
	var reply agent.PDFReply
	if raw := request(coach, selected, 200); json.Unmarshal([]byte(raw), &reply) != nil || reply.Thread == nil || len(reply.Thread.Rects) != 2 {
		t.Fatal(raw)
	}
	<-inputs
	router = NewRouter(db, provider, dir)
	threadPath := fmt.Sprintf("/threads/%d", reply.Thread.ID)
	if raw := request(strings.TrimSuffix(base, "/study")+threadPath, nil, 200); !strings.Contains(raw, "First wait") {
		t.Fatal(raw)
	}
	otherPDF := fmt.Sprintf("/api/subjects/os/materials/%d", other.ID)
	request(otherPDF+threadPath, nil, 422)
	selected["thread_id"] = reply.Thread.ID
	request(otherPDF+"/pages/1/coach", selected, 422)
	if len(inputs) != 0 {
		t.Fatal("unexpected model call on replay or cross-book follow-up")
	}
	outputs <- useTools(callTool("k", "search_book", `{"query":"stuck","related":["scheduler"],"task":"answer"}`))
	outputs <- say("Look at scheduling.[[1]]")
	if got := request(coach, map[string]string{"text": "Why would it be stuck?"}, 200); !strings.Contains(got, "关联检索") || !strings.Contains(got, `"page":2`) {
		t.Fatal(got)
	}
	<-inputs
	<-inputs
	// Unresolved conflicts and fabricated citations must not start a review
	// or change the saved revision. An inference cannot claim a source.
	for _, tc := range []struct {
		draft string
		code  int
	}{
		{"CONFLICT", 422},
		{strings.Replace(exercise, "[[1]]", "[[999]]", 1), 502},
		{strings.Replace(exercise, "one condition.", "one condition.[[1]]", 1), 502},
	} {
		outputs <- `["scheduler"]`
		outputs <- tc.draft
		act("quiz", 1, nil, tc.code)
		<-inputs
		<-inputs
	}
	for _, tc := range []struct{ draft, review, message string }{
		{"{}", "", "题目格式"},
		{strings.Replace(exercise, "[[1]]", "[[999]]", 1), "", "考点未能对应"},
		{exercise, "not a key", "复核结果"},
	} {
		outputs <- `["scheduler"]`
		outputs <- tc.draft
		if tc.review != "" {
			outputs <- tc.review
		}
		if got := act("quiz", 1, nil, 502); !strings.Contains(got, tc.message) {
			t.Fatal(got)
		}
		<-inputs
		<-inputs
		if tc.review != "" {
			<-inputs
		}
	}
	outputs <- `["scheduler"]`
	outputs <- exercise
	outputs <- "0"
	act("quiz", 1, nil, 422)
	<-inputs
	<-inputs
	<-inputs
	outputs <- `["scheduler","ready queue"]`
	outputs <- exercise
	outputs <- "2"
	quiz := act("quiz", 1, nil, 200)
	for _, raw := range []string{quiz, request(base, nil, 200)} {
		if strings.Contains(raw, "correct") || strings.Contains(raw, "feedback") || !strings.Contains(raw, "Run immediately") {
			t.Fatal("leaked key or lost quiz", raw)
		}
	}
	<-inputs
	if got := <-inputs; !strings.Contains(got, "scheduler decides") || !strings.Contains(got, "event arrives") {
		t.Fatal("missing rewritten query evidence", got)
	}
	if got := <-inputs; got != `{"choices":["Run immediately","Rejoin the ready queue","Exit"],"question":"The event arrives. What happens?"}` {
		t.Fatal("review should only see the standalone exercise", got)
	}
	router = NewRouter(db, provider, dir)
	result := act("answer", 2, map[string]any{"choice": 1}, 200)
	if !strings.Contains(result, `"result":"retry"`) || !strings.Contains(result, "only one condition.") || !strings.Contains(result, "教材考点 · Waiting for an event.〔1〕") || !strings.Contains(result, `"related":[`) {
		t.Fatal(result)
	}
	act("answer", 2, map[string]any{"choice": 2}, 422)
	otherPage := strings.TrimSuffix(base, "/study") + "/pages/2/coach"
	auto := map[string]any{"text": "How does the scheduler work?", "memory_id": 0}
	outputs <- say("no record")
	request(otherPage, auto, 200)
	if strings.Contains(<-inputs, "prior_learning") {
		t.Fatal("implicit consent")
	}
	act("remember", 3, map[string]any{"memory": " "}, 422)
	cue := map[string]any{"memory": "scheduler / waiting for an event"}
	if got := act("remember", 3, cue, 200); !strings.Contains(got, `"review"`) {
		t.Fatal(got)
	}
	act("remember", 3, cue, 422)
	router = NewRouter(db, provider, dir)
	request(otherPDF+"/pages/1/coach", map[string]any{"text": "compare", "memory_id": c.ID}, 422)
	request(coach, map[string]any{"text": "scheduler", "memory_id": 0, "selection": "Wait"}, 422)
	outputs <- say("private-answer")
	if got := request(otherPage, auto, 200); !strings.Contains(got, `"memory_ref"`) || !strings.Contains(got, `"page":1`) {
		t.Fatal(got)
	}
	if got := <-inputs; !strings.Contains(got, `"chosen":"Run immediately"`) || strings.Contains(got, "Wait until the event arrives.") {
		t.Fatal(got)
	}
	outputs <- say("regular")
	request(otherPage, map[string]any{"text": "public-only scheduler"}, 200)
	<-inputs
	outputs <- useTools(callTool("k", "search_book", `{"task":"answer","query":"scheduler"}`))
	outputs <- say("private-answer [[1]]")
	request(coach, map[string]any{"text": "Explain this", "memory_id": 0}, 200)
	if strings.Contains(<-inputs, "prior_learning") || !strings.Contains(<-inputs, "prior_learning") {
		t.Fatal("failed to recall from newly retrieved evidence")
	}
	outputs <- `["scheduler"]`
	outputs <- `Do not trust this [[999]]`
	act("explain", 4, nil, 502)
	<-inputs
	<-inputs
	outputs <- `["scheduler"]`
	outputs <- `You chose immediate execution, but waking up is not dispatch.[[1]]`
	act("explain", 4, nil, 200)
	<-inputs
	if got := <-inputs; !strings.Contains(got, `"choice":1`) || !strings.Contains(got, `"result":"retry"`) || !strings.Contains(got, "Run immediately") {
		t.Fatal("lost learner evidence", got)
	}
	outputs <- `["ready queue"]`
	outputs <- `{"question":"After a disk read finishes, what is required?","choices":["Dispatch","Stop","Delete"],"correct":1,"basis":"Waiting for an event.[[1]]","explanation":"Waiting ended."}`
	outputs <- "1"
	act("quiz", 5, nil, 200)
	<-inputs
	if got := <-inputs; !strings.Contains(got, `"result":"retry"`) || !strings.Contains(got, "not dispatch") {
		t.Fatal("retry forgot the mistake", got)
	}
	<-inputs
	if got := act("answer", 6, map[string]any{"choice": 1}, 200); !strings.Contains(got, `"result":"match"`) || !strings.Contains(got, `"streak":1`) {
		t.Fatal(got)
	}
	outputs <- say("transfer")
	request(otherPage, auto, 200)
	if got := <-inputs; !strings.Contains(got, `"result":"match"`) || strings.Contains(got, "Run immediately") {
		t.Fatal(got)
	}
	if got := act("dispute", 7, nil, 200); !strings.Contains(got, `"streak":0`) {
		t.Fatal(got)
	}
	outputs <- `["scheduler"]`
	outputs <- `What if another process is still running? [[1]]`
	act("teach_back", 8, map[string]any{"restatement": "Waiting ended so the CPU must be free"}, 200)
	<-inputs
	if got := <-inputs; !strings.Contains(got, "CPU must be free") || !strings.Contains(got, `"result":"disputed"`) {
		t.Fatal(got)
	}
	act("resolve", 9, nil, 200)
	act("quiz", 10, nil, 422)
	request(coach, map[string]any{"text": "compare", "memory_id": c.ID}, 422)
	act("reopen", 10, nil, 200)
	act("forget", 11, nil, 200)
	outputs <- say("regular")
	request(otherPage, auto, 200)
	if strings.Contains(<-inputs, "prior_learning") {
		t.Fatal("forgotten memory recalled")
	}
	act("remember", 12, cue, 200)
	t.Run("quiz note", func(t *testing.T) {
		created := request(base, map[string]any{"page": 1, "selection": "Wait until the event arrives.", "question": "Practice"}, 201)
		var saved reading.StudyCard
		if err := json.Unmarshal([]byte(created), &saved); err != nil {
			t.Fatal(err)
		}
		original := path
		path = fmt.Sprintf("%s/%d", base, saved.ID)
		defer func() { path = original }()
		act("quiz", 1, map[string]any{"count": 4}, 422)
		second := strings.ReplaceAll(strings.ReplaceAll(exercise, "What happens?", "What now?"), "only one condition", "second reason")
		third := strings.ReplaceAll(strings.ReplaceAll(exercise, "What happens?", "Which state?"), "only one condition", "third reason")
		outputs <- `["scheduler"]`
		outputs <- "[" + exercise + "," + second + "," + third + "]"
		outputs <- "[2,2,2]"
		generated := act("quiz", 1, map[string]any{"count": 3}, 200)
		<-inputs
		<-inputs
		if blind := <-inputs; strings.Contains(blind, "reason") || strings.Contains(blind, "correct") ||
			strings.Contains(blind, "anchor") || strings.Contains(blind, "related") || strings.Contains(blind, "Waiting for an event") ||
			!strings.Contains(blind, "Which state?") {
			t.Fatal(blind)
		}
		for _, raw := range []string{generated, request(base, nil, 200)} {
			if strings.Contains(raw, "second reason") || strings.Contains(raw, "third reason") || !strings.Contains(raw, `"number":3`) {
				t.Fatal(raw)
			}
		}
		if json.Unmarshal([]byte(generated), &saved) != nil || len(saved.More) != 2 || strings.Contains(generated, "correct") || strings.Contains(generated, "feedback") {
			t.Fatal(generated)
		}
		act("answer", 2, map[string]any{"number": 4, "choice": 1}, 422)
		answer := act("answer", 2, map[string]any{"number": 3, "choice": 1}, 200)
		if !strings.Contains(answer, "third reason") || strings.Contains(answer, "second reason") || !strings.Contains(answer, `"result":"retry"`) {
			t.Fatal(answer)
		}
		router = NewRouter(db, provider, dir)
		if got := request(base, nil, 200); !strings.Contains(got, "third reason") || strings.Contains(got, "second reason") {
			t.Fatal(got)
		}
		act("answer", 3, map[string]any{"number": 3, "choice": 2}, 422)
		act("answer", 3, map[string]any{"number": 1, "choice": 2}, 200)
		act("dispute", 4, map[string]any{"number": 3}, 200)
		raw := act("answer", 5, map[string]any{"number": 2, "choice": 0}, 200)
		var done reading.StudyCard
		if json.Unmarshal([]byte(raw), &done) != nil || done.Quiz != nil || len(done.Attempts) != 3 || done.Attempts[0].Result != "disputed" || done.Attempts[1].Result != "match" || done.Attempts[2].Result != "unsure" || len(done.Attempts[2].Feedback.Sources) != 1 {
			t.Fatal(raw)
		}
		// A new round can use a different setting. A question requiring a
		// missing diagram receives 0 and must never reach the student.
		outputs <- `["scheduler"]`
		missing := strings.Replace(exercise, "The event arrives. What happens?", "Which process runs in the diagram above?", 1)
		transfer := strings.Replace(exercise, "The event arrives. What happens?", "A printer wakes a waiting process while another process holds the CPU. What can it do?", 1)
		badKey := strings.Replace(exercise, "The event arrives. What happens?", "Another question?", 1)
		outputs <- "[" + missing + "," + transfer + "," + badKey + "]"
		outputs <- "[0,2,1]"
		retry := act("quiz", 6, map[string]any{"count": 3}, 200)
		<-inputs
		<-inputs
		<-inputs
		if strings.Contains(retry, "diagram above") || strings.Contains(retry, "Another question?") || !strings.Contains(retry, "A printer wakes") {
			t.Fatal(retry)
		}
		act("answer", 7, map[string]any{"number": 1, "choice": 2}, 200)
		// One bad citation or invalid field must not discard the good item.
		good := strings.ReplaceAll(strings.Replace(exercise, "The event arrives. What happens?", "What can a blocked worker do after I/O?", 1), `event.[[1]]"`, `event.","source_ids":[1]`)
		bad := strings.ReplaceAll(good, `[1]`, `[999]`)
		outputs <- `["scheduler"]`
		outputs <- "```JSON\n[" + bad + "," + good + `,{"choices":"wrong type"}]` + "\n```"
		outputs <- "[2]"
		got := act("quiz", 8, map[string]any{"count": 3}, 200)
		<-inputs
		<-inputs
		if blind := <-inputs; !strings.Contains(got, "blocked worker") || strings.Count(blind, `"choices"`) != 1 || strings.Contains(blind, "source_ids") {
			t.Fatal(got, blind)
		}
		act("delete", 9, nil, 204)
	})
	files, _ := filepath.Glob(filepath.Join(dir, "*.pdf"))
	later := time.Now().Add(time.Minute)
	for _, f := range files {
		if err := os.Chtimes(f, later, later); err != nil {
			t.Fatal(err)
		}
	}
	act("focus", 13, nil, 422)
	act("quiz", 13, nil, 422)
	request(coach, map[string]any{"text": "compare", "memory_id": c.ID}, 422)
	if !strings.Contains(request(base, nil, 200), `"stale":true`) {
		t.Fatal("stale anchor was not flagged")
	}
	act("delete", 13, nil, 204)
	if request(base, nil, 200) != `{"cards":[]}` || len(inputs) != 0 {
		t.Fatal("delete or non-model action failed")
	}
}
