package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"desk/internal/agent"
	"desk/internal/memory"
	"desk/internal/reading"
)

type coachRequest struct {
	Messages []struct {
		Role, Content string
		Calls         []agent.ToolCall `json:"tool_calls"`
		CallID        string           `json:"tool_call_id"`
	}
	Tools  []struct{ Function struct{ Name string } }
	Choice string `json:"tool_choice"`
}

func (r coachRequest) offers(name string) bool {
	for _, v := range r.Tools {
		if v.Function.Name == name {
			return true
		}
	}
	return false
}

func callTool(id, name, args string) string {
	return fmt.Sprintf(`{"id":%q,"type":"function","function":{"name":%q,"arguments":%q}}`, id, name, args)
}
func useTools(calls ...string) string { return `{"tool_calls":[` + strings.Join(calls, ",") + `]}` }
func say(text string) string          { return fmt.Sprintf(`{"content":%q}`, text) }

func TestPDFCoach(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("extraction stub uses /bin/sh")
	}
	db, dir := newTestDB(t), t.TempDir()
	book, err := reading.NewStore(db).SavePDF(t.Context(), dir, "network", "生物学.pdf", strings.NewReader("%PDF-1.7\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := memory.NewStore(db).SaveTurn(t.Context(), "network", "旧科目问题", "计算机网络", nil); err != nil {
		t.Fatal(err)
	}
	worker := filepath.Join(dir, "extract")
	const script = `#!/bin/sh
case "$4:$5:$6:$7:$8" in
  2:1:3:contents:) echo '[{"id":1,"page":2,"chapter":1,"text":"甲","boxes":[[0,0,0.1,0.1]]},{"id":2,"page":2,"chapter":2,"text":"乙","boxes":[[0,0.2,0.1,0.3]]},{"id":3,"page":3,"chapter":3,"text":"丙","boxes":[[0,0,0.1,0.1]]}]';;
  2::::) echo '[{"id":1,"text":"细胞","block":3,"markdown":"## 细胞","boxes":[[0,0,0.1,0.1],[0.1,0,0.2,0.1]]}]';;
  2:1:3::|2:1:5::) echo '[{"id":1,"page":7,"chapter":1,"text":"甲","boxes":[[0,0,0.1,0.1]]},{"id":2,"page":9,"chapter":2,"text":"乙","boxes":[[0,0,0.1,0.1]]},{"id":3,"page":11,"chapter":3,"text":"丙","boxes":[[0,0,0.1,0.1]]}'$(if [ "$6" = 5 ]; then echo ',{"id":4,"page":13,"chapter":4,"text":"丁","boxes":[[0,0,0.1,0.1]]},{"id":5,"page":16,"chapter":5,"text":"戊","boxes":[[0,0,0.1,0.1]]}'; fi)']';;
  7::::) echo '[{"id":1,"text":"甲","boxes":[[0,0,0.1,0.1]]}]';;
  9::::) echo '[{"id":1,"text":"乙","boxes":[[0,0,0.1,0.1]]},{"id":2,"text":"原文邻句","boxes":[]}]';;
  1:page_count:::) echo 90;;
  1:index:::) echo '[{"page":2,"top":0.4,"chapter":3,"section":2,"text":"3.2 小节"}]';;
  2:book:细胞::) echo '[{"id":1,"page":89,"chapter":7,"text":"细胞","boxes":[[0,0,0.1,0.1],[0.1,0,0.2,0.1]]}]';;
  2:5:5::) echo '[{"id":1,"page":60,"chapter":5,"text":"戊","boxes":[[0,0,0.1,0.1]]},{"id":2,"page":61,"chapter":5,"text":"己","boxes":[[0,0,0.1,0.1]]}]';;
  2:3:3::) echo '[{"id":1,"page":33,"chapter":3,"section":2,"text":"3.2 小节标题"},{"id":2,"page":34,"chapter":3,"text":"正文"}]';;
  2:3:5:section:)
    i=1; printf '['
    while [ "$i" -le 21 ]; do
      [ "$i" = 1 ] || printf ','
      printf '{"id":%d,"page":39,"chapter":3,"text":"甲","boxes":[[0,0.%02d,0.1,0.%02d]]}' "$i" "$i" "$((i+1))"
      i=$((i+1))
    done
    echo ']';;
  2:3:1:section:) echo '[{"id":1,"page":31,"chapter":3,"text":"甲","boxes":[[0,0,0.1,0.1]]},{"id":2,"page":33,"chapter":3,"text":"乙","boxes":[[0,0,0.1,0.1]]}]';;
  2:3:2:section:) echo '[{"id":1,"page":33,"chapter":3,"text":"甲","boxes":[[0,0,0.1,0.1]]},{"id":2,"page":34,"chapter":3,"text":"乙","boxes":[[0,0,0.1,0.1]]},{"id":3,"page":35,"chapter":3,"text":"丙","boxes":[[0,0,0.1,0.1]]},{"id":4,"page":36,"chapter":3,"text":"丁","boxes":[[0,0,0.1,0.1]]}]';;
  2:1:3:chapter:乙) echo '[{"id":1,"page":9,"chapter":2,"text":"乙","boxes":[[0,0,0.1,0.1]],"context":"原文邻句"}]';;
  *) echo '[]';;
esac
`
	if err := os.WriteFile(worker, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESK_PDF_PYTHON", worker)
	responses := make(chan string, 8)
	requests := make(chan coachRequest, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req coachRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) < 2 {
			t.Error("invalid prompt")
			http.Error(w, "bad request", 400)
			return
		}
		for _, m := range req.Messages {
			for _, private := range []string{"计算机网络", "旧科目问题", "boxes", "line_end", "\"rect\""} {
				if strings.Contains(m.Content, private) {
					t.Errorf("unexpected model input: %s", private)
				}
			}
		}
		if len(req.Tools) > 0 && req.Choice != "auto" {
			t.Error("tool choice must be autonomous")
		}
		requests <- req
		select {
		case message := <-responses:
			switch message {
			case "429":
				http.Error(w, "private upstream payload", 429)
			case "length":
				fmt.Fprint(w, `{"choices":[{"finish_reason":"length","message":{}}]}`)
			default:
				fmt.Fprintf(w, `{"choices":[{"message":%s}]}`, message)
			}
		default:
			t.Error("unexpected extra model call")
			http.Error(w, "too many", 500)
		}
	}))
	defer server.Close()
	provider, err := agent.NewProvider(server.URL, "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(db, provider, dir)
	var sent []coachRequest
	var lastBody string
	postQuestion := func(subject string, question agent.PDFQuestion, want int, script ...string) agent.PDFReply {
		t.Helper()
		for _, s := range script {
			responses <- s
		}
		path := fmt.Sprintf("/api/subjects/%s/materials/%d/pages/2/coach", subject, book.ID)
		body, _ := json.Marshal(question)
		req := httptest.NewRequest("POST", path, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		lastBody = rr.Body.String()
		var result agent.PDFReply
		if rr.Code != want || json.Unmarshal(rr.Body.Bytes(), &result) != nil || len(requests) != len(script) || len(responses) != 0 {
			t.Fatalf("%q: %d %s, calls %d want %d", question.Text, rr.Code, lastBody, len(requests), len(script))
		}
		sent = nil
		for len(requests) > 0 {
			sent = append(sent, <-requests)
		}
		return result
	}
	post := func(subject, text string, selection *string, want int, script ...string) agent.PDFReply {
		t.Helper()
		return postQuestion(subject, agent.PDFQuestion{Text: text, Selection: selection}, want, script...)
	}
	ask := func(text string, code int, script ...string) agent.PDFReply {
		t.Helper()
		return post("network", text, nil, code, script...)
	}
	tool := func(id, name string) string { return useTools(callTool(id, name, `{"task":"answer"}`)) }
	forInk := func(id, name string) string { return useTools(callTool(id, name, `{"task":"annotate"}`)) }
	forTeaching := func(id, name string) string { return useTools(callTool(id, name, `{"task":"annotate_and_explain"}`)) }
	draw := func(id, marks string) string { return useTools(callTool(id, "annotate_pdf", `{"marks":`+marks+`}`)) }
	last := func(n int) string { msgs := sent[n].Messages; return msgs[len(msgs)-1].Content }
	readPage := tool("p", "get_current_page")
	post("os", "圈出重点", nil, 404)
	ask("圈出前十章的重点", 422)
	ask("解释选段", 422)
	for _, v := range []string{"", "不存在"} {
		post("network", "圈画", &v, 422)
	}
	selection := "细"
	post("network", "圈出第二章的重点", &selection, 422)
	ask("在吗", 200, say("在。"))
	if strings.Contains(last(0), "细胞") || !strings.Contains(last(0), "生物学.pdf") || sent[0].offers("annotate_pdf") {
		t.Fatal("greeting preloaded the page or allowed writing")
	}
	ask("这一页讲什么？", 200, readPage, say("本页在讲细胞。[[1]]"))
	if !strings.Contains(last(1), `"markdown":"## 细胞"`) || !strings.Contains(last(1), `"block":3`) || strings.Contains(last(1), `"text":"细胞"`) || sent[0].offers("annotate_pdf") {
		t.Fatal("missing current page or write enabled before reading")
	}
	ask("继续，不要圈画", 200, say("接着讲。"))
	if len(sent[0].Messages) != 6 || !strings.Contains(sent[0].Messages[4].Content, "细胞") {
		t.Fatal("lost same-book history")
	}
	post("network", "解释选段", &selection, 200, say("选段释义"))
	if len(sent[0].Messages) != 2 || len(sent[0].Tools) != 1 || !sent[0].offers("annotate_pdf") || strings.Contains(last(0), "生物学.pdf") || strings.Contains(last(0), "细胞") || !strings.Contains(last(0), `"text":"细"`) {
		t.Fatal("selection was widened")
	}
	one := post("network", "/旁批 圈出选段", &selection, 200, draw("a", `[{"line_id":1,"quote":"细"}]`))
	if len(one.Batches) != 1 || one.Batches[0].Marks[0].LineEnd != .2 {
		t.Fatal("selection lost full-page layout")
	}
	post("network", "圈出选段", &selection, 502, readPage)
	ask("圈出第四章的重点", 422, tool("c", "read_chapter"))
	ask("请圈出目录前五章的重点", 422, tool("d", "read_toc"))
	toc := ask("/旁批 看一下目录前三章 圈画一下你认为重要的章节。。", 200, forInk("d", "read_toc"), useTools(callTool("a", "annotate_pdf", `{"marks":[{"line_id":1},{"line_id":2}]}`), callTool("b", "annotate_pdf", `{"marks":[{"line_id":3}]}`)))
	if len(toc.Batches) != 2 || toc.Batches[0].Page != 2 || toc.Batches[1].Page != 3 || len(toc.Batches[0].Marks) != 2 || toc.Batches[1].Marks[0].Quote != "丙" || sent[0].offers("read_chapter") || !sent[1].offers("annotate_pdf") {
		t.Fatalf("wrong contents: %+v", toc)
	}
	five := ask("/旁批 圈画一下你感觉的重点 前五章里的章节", 200, forInk("ch", "read_chapter"), draw("d", `[{"line_id":1,"quote":"甲"},{"line_id":2,"quote":"乙"},{"line_id":3,"quote":"丙"},{"line_id":4,"quote":"丁"},{"line_id":5,"quote":"戊"}]`))
	if len(five.Batches) != 5 || five.Batches[4].Page != 16 || five.Batches[0].Marks[0].Chapter != 1 {
		t.Fatal("wrong chapter range")
	}
	// The model chooses the read sequence and uses global, turn-local line IDs.
	search := useTools(callTool("k", "search_book", `{"query":"乙"}`))
	first := ask("明天考试，前三章先复习什么？", 200, tool("d", "read_toc"), tool("c", "read_chapter"), search, say("先看甲[[4]]，再看乙[[5]]。"))
	if len(first.Sources) != 2 || first.Sources[0].Page != 7 || first.Sources[1].Page != 9 || len(first.Batches) > 0 || !strings.Contains(last(3), "原文邻句") || !strings.Contains(last(3), `"reused":true`) || strings.Contains(last(3), `"text":"乙"`) {
		t.Fatal(first)
	}
	for i, id := range []string{"d", "c", "k"} {
		ms := sent[i+1].Messages
		n := len(ms)
		if ms[n-1].Role != "tool" || ms[n-1].CallID != id || ms[n-2].Role != "assistant" || len(ms[n-2].Calls) != 1 || ms[n-2].Calls[0].ID != id {
			t.Fatal("missing tool replay")
		}
	}
	router = NewRouter(db, provider, dir)
	second := ask("/旁批 把刚才的重点画出来", 200, forInk("r", "recall_sources"), draw("m", `[{"line_id":1},{"line_id":2,"note":"易混"}]`))
	if len(second.Batches) != 2 || second.Batches[1].Page != 9 || second.Batches[1].Marks[0].Quote != "乙" || !strings.Contains(last(1), `"index":2`) {
		t.Fatal(second)
	}
	router = NewRouter(db, provider, dir)
	annotation := useTools(callTool("i", "get_annotations", `{"index":2,"task":"answer"}`))
	ask("你刚才圈的第二个我没理解", 200, annotation, say("这个指乙。[[1]]"))
	if !strings.Contains(last(1), "易混") || !strings.Contains(last(1), "原文邻句") || strings.Contains(last(1), "甲") {
		t.Fatal("wrong annotated context")
	}
	// Declining a read-only write and rejecting invalid references must be atomic.
	for _, tc := range []struct {
		text, hint string
		steps      []string
	}{
		{"限流", "429", []string{"429"}}, {"圈画截断", "长度上限", []string{"length"}},
		{"/旁批 帮我圈画", "工具调用", []string{say("已完成"), say("已完成")}},
		{"不要圈画", "工具", []string{readPage, draw("x", `[{"line_id":1,"quote":"细胞"}]`)}},
		{"圈画伪造文字", "定位", []string{forInk("p", "get_current_page"), draw("x", `[{"line_id":1,"quote":"无此原文"}]`), draw("again", `[{"line_id":1,"quote":"仍无此原文"}]`)}},
		{"读一下", "工具", []string{useTools(callTool("a", "get_current_page", `{"material_id":4}`))}},
		{"只看本页", "工具", []string{tool("x", "read_chapter")}},
		{"只看前三章", "工具", []string{useTools(callTool("x", "read_chapter", `{"chapter":4}`))}},
		{"解释本页", "引用", []string{readPage, say("杜撰[[9]]"), say("杜撰[[9]]")}},
		{"解释本页", "工具", []string{tool("a", "propose_plan")}},
		{"复习前三章", "上限", []string{tool("a", "read_toc"), tool("b", "read_chapter"), search, tool("f", "read_chapter")}},
	} {
		ask(tc.text, 502, tc.steps...)
		if !strings.Contains(lastBody, tc.hint) || strings.Contains(lastBody, "private") {
			t.Fatalf("%s: %s", tc.text, lastBody)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pdf_ink WHERE material_id=?`, book.ID).Scan(&count); err != nil || count != 10 {
		t.Fatalf("saved %d: %v", count, err)
	}
	if _, err := db.Exec(`DELETE FROM pdf_ink WHERE id=?`, second.Batches[1].ID); err != nil {
		t.Fatal(err)
	}
	ask("刚才第二个讲什么？", 422, annotation)
	proposal := ask("把这个留在页边", 200, forInk("p", "get_current_page"), draw("a", `[{"line_id":1,"quote":"细胞","kind":"wave","color":"blue"}]`))
	if len(proposal.Batches) != 0 || len(proposal.Sources) != 1 || proposal.Confirm == "" {
		t.Fatal("ambiguous action needs a preview")
	}
	if src := proposal.Sources[0]; src.Kind != "wave" || src.Color != "blue" {
		t.Fatal("preview lost the verified pen style", src)
	}
	confirm := func(token string, want int) {
		t.Helper()
		path := fmt.Sprintf("/api/subjects/network/materials/%d/pages/2/coach", book.ID)
		req := httptest.NewRequest("POST", path, strings.NewReader(fmt.Sprintf(`{"confirm":%q}`, token)))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != want || len(requests) != 0 || want == 200 && !strings.Contains(rr.Body.String(), `"batches"`) {
			t.Fatal(rr.Code, rr.Body.String())
		}
	}
	confirm("invented", 422)
	confirm(proposal.Confirm, 200)
	confirm(proposal.Confirm, 422)
	// Without a section label, the model can choose a heading from its chapter
	// sample. Ordinary prose and arbitrary heading numbers cannot grant access.
	chapter := tool("ch", "read_chapter")
	expand := func(id int) string {
		return useTools(callTool("s", "read_section", fmt.Sprintf(`{"heading_id":%d}`, id)))
	}
	ask("第三章哪一节需要细读？", 502, chapter, expand(2))
	ask("第三章哪一节需要细读？", 502, expand(1))
	ask("第三章哪一节需要细读？", 502, useTools(callTool("ch", "read_chapter", `{}`), callTool("s", "read_section", `{"heading_id":1}`)))
	deep := ask("第三章哪一节需要细读？", 200, chapter, expand(1), say("注意条件[[3]]和结论[[6]]。"))
	if sent[0].offers("read_section") || !sent[1].offers("read_section") || len(deep.Sources) != 2 || deep.Sources[0].Page != 33 || deep.Sources[1].Page != 36 {
		t.Fatal("could not follow verified chapter heading", deep)
	}
	section := tool("s", "read_section")
	post("network", "圈画3.2节", &selection, 422)
	ask("3.2 圈画重点", 502, readPage)
	ask("3.2 圈画重点", 502, useTools(callTool("s", "read_section", `{"chapter":4}`)))
	ask("3.8 节讲什么？", 422, section)
	teachSection := forTeaching("s", "read_section")
	combined := ask("/旁批 3.2 圈画一些重点 重点内容解析一下", 200, teachSection, draw("m", `[{"line_id":4,"quote":"丁","explanation":"用于检验结论"},{"line_id":1,"quote":"甲","explanation":"先理解条件"},{"line_id":2,"quote":"乙","explanation":"对比概念"},{"line_id":3,"quote":"丙","explanation":"连接前后"}]`))
	if len(sent[0].Tools) != 1 || !sent[0].offers("read_section") || !strings.Contains(last(0), `"section":"3.2"`) || !strings.Contains(last(1), `"page":36`) || strings.Contains(last(1), "细胞") {
		t.Fatal("not scoped to subsection")
	}
	if len(combined.Batches) != 4 || combined.Batches[0].Page != 33 || combined.Batches[3].Page != 36 || !strings.Contains(combined.Answer, "3.2 节（第 33–36 页）") || !strings.Contains(combined.Answer, "4.「丁」（第 36 页）\n用于检验结论") || !strings.Contains(combined.Answer, "1.「甲」（第 33 页）\n先理解条件") {
		t.Fatalf("lost explanation or mark: %+v", combined)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_ref BEFORE INSERT ON pdf_references BEGIN SELECT RAISE(ABORT,'fail'); END;`); err != nil {
		t.Fatal(err)
	}
	ask("/旁批 圈出本页重点", 500, forInk("p", "get_current_page"), draw("a", `[{"line_id":1,"quote":"细胞"}]`))
	if err := db.QueryRow(`SELECT COUNT(*) FROM pdf_ink WHERE material_id=?`, book.ID).Scan(&count); err != nil || count != 14 {
		t.Fatal("unexpected partial commit", count, err)
	}
	if _, err := db.Exec(`DROP TRIGGER reject_ref`); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/subjects/network/materials/%d", book.ID)
	get := func(path string) string {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, base+path, nil))
		if rr.Code != 200 {
			t.Fatalf("%s: %d", path, rr.Code)
		}
		return rr.Body.String()
	}
	if !strings.Contains(get("/outline"), `"section":2`) {
		t.Fatal("missing outline")
	}
	if history := get("/coach/history"); !strings.Contains(history, `"batch_ids"`) || !strings.Contains(history, "先理解条件") || strings.Contains(history, "选段释义") || strings.Contains(history, "旧科目问题") {
		t.Fatal("wrong restored history", history)
	}
	ask("本节讲什么？", 200, section, say("注意条件"), say("注意条件[[1]]"))
	if !strings.Contains(last(0), `"section":"3.2"`) || !strings.Contains(last(2), "引用缺失") {
		t.Fatal("focus or corrective pass missing")
	}
	fixed := ask("/旁批 圈画3.2的重点并讲解", 200, teachSection, draw("bad", `[{"line_id":1,"quote":"甲"}]`), draw("fix", `[{"line_id":4,"quote":"丁","explanation":"核对条件"}]`))
	if len(fixed.Batches) != 1 || fixed.Batches[0].Page != 36 || len(fixed.Steps) != 4 || !strings.Contains(last(2), `"saved":false`) || !strings.Contains(last(2), "缺少逐条讲解") {
		t.Fatal("repair was not atomic", fixed)
	}
	bad := draw("bad", `[{"line_id":1,"quote":"甲","explanation":"有依据"},{"line_id":2,"quote":"无","explanation":"编造"}]`)
	ask("/旁批 3.2 圈画并讲解", 502, teachSection, bad, draw("bad2", `[{"line_id":4,"quote":"丁"}]`))
	if err := db.QueryRow(`SELECT COUNT(*) FROM pdf_ink WHERE material_id=?`, book.ID).Scan(&count); err != nil || count != 15 {
		t.Fatal("bad repair left marks", count)
	}
	post("network", "全书搜索细胞", &selection, 422)
	ask("找一下细胞", 502, tool("s", "get_outline"))
	for _, script := range []string{say("在这里[[1]]"), "429"} {
		responses <- useTools(callTool("find", "search_book", `{"query":"细胞","task":"answer"}`))
		responses <- script
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, base+"/pages/2/coach", strings.NewReader(`{"text":"细胞在哪？","book":true}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/x-ndjson")
		router.ServeHTTP(rr, req)
		start, next := <-requests, <-requests
		if !start.offers("get_outline") || start.offers("get_current_page") || !strings.Contains(next.Messages[len(next.Messages)-1].Content, `"page":89`) {
			t.Fatal("scope error")
		}
		if !rr.Flushed || !strings.Contains(rr.Body.String(), "全书检索 · P89") || strings.Contains(rr.Body.String(), "private") {
			t.Fatal("bad stream", rr.Body.String())
		}
		if script == "429" && !strings.Contains(rr.Body.String(), `"error"`) || script != "429" && !strings.Contains(rr.Body.String(), `"reply"`) {
			t.Fatal("missing terminal event", rr.Body.String())
		}
	}
	if !strings.Contains(get("/coach/history"), `"page":89`) {
		t.Fatal("lost verified link")
	}
	// Recoverable quote mismatches are explained in a bounded correction, not
	// silently replaced with a different quote from the same row.
	byID := ask("/旁批 3.2 圈画并讲解", 200, teachSection, bad, draw("exact", `[{"line_id":2,"explanation":"先看第二行"}]`))
	if len(byID.Batches) != 1 || byID.Batches[0].Marks[0].Quote != "乙" || !strings.Contains(last(2), "第 2 行唯一定位") || !strings.Contains(last(1), `"whole":true`) {
		t.Fatal("no verified default or repair detail", byID)
	}
	plain := ask("这一页讲什么", 200, readPage, say("这一行[[1]]"))
	if plain.MessageID == 0 || !strings.Contains(get("/coach/history"), fmt.Sprintf(`"message_id":%d`, plain.MessageID)) {
		t.Fatal("missing reply identity")
	}
	manual := func(id int64, indices string, want int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, base+"/ink/sources", strings.NewReader(fmt.Sprintf(`{"message_id":%d,"indices":%s}`, id, indices)))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != want || len(requests) != 0 {
			t.Fatalf("manual status %d: %s", rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	manual(plain.MessageID, `[1],"page":2`, 400)
	manual(plain.MessageID, `[1,1]`, 422)
	manual(plain.MessageID, `[1,2]`, 422)
	manual(plain.MessageID, `[1,2,3,4,5,6,7]`, 422)
	manual(plain.MessageID-1, `[1]`, 422)
	manual(plain.MessageID, `[1]`, 422) // already drawn via the confirmed proposal
	if _, err := db.Exec(`DELETE FROM pdf_ink WHERE page=2`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE messages SET subject='pdf:9999' WHERE id=?`, plain.MessageID); err != nil {
		t.Fatal(err)
	}
	manual(plain.MessageID, `[1]`, 422)
	if _, err := db.Exec(`UPDATE messages SET subject=? WHERE id=?`, fmt.Sprintf("pdf:%d", book.ID), plain.MessageID); err != nil {
		t.Fatal(err)
	}
	if result := manual(plain.MessageID, `[1]`, 200); !strings.Contains(result, `"quote":"细胞"`) || !strings.Contains(result, `"kind":"circle"`) {
		t.Fatal(result)
	}
	manual(plain.MessageID, `[1]`, 422)

	t.Run("chapter task is locked before evidence and approval is independent of wording", func(t *testing.T) {
		before := get("/coach/history")
		mark := draw("m", `[{"line_id":2,"note":"复习条件","explanation":"先核对前提"}]`)
		for _, text := range []string{"批注一下 第五章 的要点", "把第五章值得考前再看的地方留在书上，告诉我理由", "第五章要是由你来上课，会在哪几段落笔？请直接做给我看"} {
			result := ask(text, 200, forTeaching("ch", "read_chapter"), mark)
			if result.Confirm == "" || len(result.Batches) != 0 || len(result.Sources) != 1 || result.Sources[0].Page != 61 || !strings.Contains(result.Answer, "先核对前提") || strings.Contains(result.Answer, "已在") || !strings.Contains(last(0), `"chapters":[5,5]`) || sent[0].offers("annotate_pdf") || !sent[1].offers("annotate_pdf") {
				t.Fatal("expected verified proposal", result)
			}
		}
		if before != get("/coach/history") {
			t.Fatal("preview wrote history")
		}
		ask("第五章里提及的批注是什么意思？", 200, chapter, say("是这个概念。[[1]]"))
		if sent[1].offers("annotate_pdf") {
			t.Fatal("answer exposed write tool")
		}
		ask("第五章哪些值得背？", 502, chapter, mark)
		ask("第五章哪些值得背？", 502, chapter, forInk("change", "get_outline"))
		ask("第五章不要圈画", 502, forInk("a", "read_chapter"))
		ask("第五章留个记号", 502, forInk("ch", "read_chapter"), say("完成了[[1]]"), say("完成了[[1]]"))
		if !strings.Contains(last(2), "没有执行圈画") {
			t.Fatal("did not review omitted action")
		}
		// A whole invalid batch is rejected before even one evidence ID is allocated.
		badQuery := useTools(callTool("a", "read_chapter", `{"task":"annotate"}`), callTool("b", "search_book", `{"task":"annotate","query":""}`))
		fixed := ask("批注一下 第五章 的要点", 200, badQuery, forInk("retry", "read_chapter"), mark)
		if fixed.Confirm == "" || !strings.Contains(last(1), "query") || len(sent[1].Messages) < 4 || sent[1].offers("annotate_pdf") || !strings.Contains(last(2), `"id":1`) || strings.Contains(last(2), "reused") {
			t.Fatal(fixed)
		}
		confirm(fixed.Confirm, 200)
		if err := db.QueryRow(`SELECT COUNT(*) FROM pdf_ink WHERE page=61`).Scan(&count); err != nil || count != 1 {
			t.Fatal("wrong confirmed count", count, err)
		}
		invalid := func(id string) string {
			return useTools(callTool(id, "read_chapter", `{"task":"annotate","chapter":"五"}`))
		}
		ask("第五章做笔记", 502, invalid("bad"), invalid("again"))
		if !strings.Contains(lastBody, "整数") {
			t.Fatal("missing bounded failure reason", lastBody)
		}
		ask("第五章要点", 200, useTools(callTool("missing", "read_chapter", `{}`)), chapter, say("核对依据[[1]]。"))
		if !strings.Contains(last(1), "task") || sent[2].offers("annotate_pdf") {
			t.Fatal("missing task was not corrected safely")
		}
		ask("第五章做笔记", 502, invalid("bad"), forTeaching("ch", "read_chapter"), draw("failed", `[{"line_id":1}]`))
		ask("第五章做笔记", 502, useTools(callTool("a", "search_book", `{"query":""}`), callTool("b", "read_chapter", `{"task":"annotate","chapter":6}`)))
		ask("第五章做笔记", 502, forInk("ch", "read_chapter"), useTools(callTool("a", "annotate_pdf", `{"marks":[{"line_id":1}]}`), callTool("b", "search_book", `{"query":"术语"}`)))
		fixed = ask("批注一下 第五章 的要点", 200, invalid("bad"), forInk("ok", "read_chapter"), mark)
		if fixed.Confirm == "" || !strings.Contains(last(1), "整数") || strings.Contains(last(1), "五") {
			t.Fatal("unsafe or missing feedback", fixed)
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM pdf_ink WHERE page=61`).Scan(&count); err != nil || count != 1 {
			t.Fatal("partial commit", count, err)
		}
	})
	t.Run("unbound sixth mark never writes a partial batch without approval", func(t *testing.T) {
		const text = "我对3章5小节很感兴趣 可以批注一下重点吗"
		read := forInk("s", "read_section")
		const marks = `[{"line_id":1},{"line_id":3},{"line_id":7},{"line_id":15},{"line_id":21},{"line_id":39,"note":"不可展示"}]`
		bad := draw("first", marks)
		again := draw("again", marks)
		check := func(want int) {
			t.Helper()
			if err := db.QueryRow(`SELECT COUNT(*) FROM pdf_ink WHERE page=39`).Scan(&count); err != nil || count != want {
				t.Fatal("unexpected writes", count, err)
			}
		}
		for _, q := range []string{text, "/旁批 " + text} {
			result := ask(q, 200, read, bad, again)
			if !strings.Contains(last(0), `"section":"3.5"`) || len(sent[0].Tools) != 1 || !strings.Contains(last(2), "第 6 处") || !strings.Contains(last(2), "1–21") || result.Confirm == "" || len(result.Batches) != 0 || len(result.Sources) != 5 || !strings.Contains(result.Answer, "已排除") || strings.Contains(lastBody, "不可展示") {
				t.Fatal(result)
			}
			check(0)
			if strings.HasPrefix(q, "/旁批") {
				confirm(result.Confirm, 200)
			}
		}
		check(1)
		ask(text, 502, read, bad, draw("none", `[{"line_id":39}]`))
		ask(text, 502, read, bad, draw("wrong", `[{"line_id":3,"quote":"无"},{"line_id":39}]`))
		ask(text, 502, read, bad, draw("coords", `[{"line_id":1},{"line_id":39,"rect":[0,0,1,1]}]`))
		check(1)
		fixed := ask(text, 200, read, bad, draw("fixed", strings.Replace(marks, `39,"note":"不可展示"`, `20`, 1)))
		if len(fixed.Sources) != 6 || fixed.Confirm == "" || strings.Contains(fixed.Answer, "已排除") {
			t.Fatal(fixed)
		}
	})
	t.Run("bare section address does not depend on the verbs around it", func(t *testing.T) {
		const question = "我对3.1很感兴趣 方便批注一下要点吗"
		read := forInk("section", "read_section")
		mark := draw("mark", `[{"line_id":1,"note":"前提"},{"line_id":2,"note":"结论"}]`)
		for _, text := range []string{question, "3．1 我想在书里留下几句提醒"} {
			result := ask(text, 200, read, mark)
			if len(sent[0].Tools) != 1 || !sent[0].offers("read_section") || !strings.Contains(last(0), `"section":"3.1"`) || !strings.Contains(last(0), `"section_candidate":true`) || !sent[1].offers("annotate_pdf") || result.Confirm == "" || len(result.Sources) != 2 || result.Sources[0].Page != 31 || result.Sources[1].Page != 33 {
				t.Fatal("section was not bound to the student's address", result)
			}
		}
		result := ask("3.1 的平方是多少？", 200, say("9.61。"))
		if result.Answer != "9.61。" || len(result.Steps) != 0 {
			t.Fatal("forced a textbook read for arithmetic", result)
		}
		ask(question, 200, useTools(callTool("echo", "read_section", `{"task":"annotate","section":"3.1"}`)), read, mark)
		if !strings.Contains(last(1), "省略 section") || sent[1].offers("annotate_pdf") {
			t.Fatal("unexpected evidence during correction")
		}
		ask(question, 502, useTools(callTool("wrong", "read_section", `{"task":"annotate","section":"3.2"}`)))
		if !strings.Contains(lastBody, "3.1 节") {
			t.Fatal("missing bound scope in rejection")
		}
		ask(question, 502, readPage)
		ask("我对3.8很感兴趣", 422, read)
	})
	t.Run("deictic question uses verified focus without a section keyword", func(t *testing.T) {
		view := .6
		askFocus := func(code int, steps ...string) agent.PDFReply {
			return postQuestion("network", agent.PDFQuestion{Text: "这里为何会有这个结论？", View: &view}, code, steps...)
		}
		current := tool("focus", "read_current_section")
		result := askFocus(200, current, say("结合条件[[1]]和结论[[4]]。"))
		if !sent[0].offers("read_current_section") || !strings.Contains(last(0), `"reading_focus"`) || len(result.Sources) != 2 || result.Sources[1].Page != 36 {
			t.Fatal(result)
		}
		view = .1
		askFocus(502, current)
		if sent[0].offers("read_current_section") || strings.Contains(last(0), `"reading_focus"`) {
			t.Fatal("future heading leaked")
		}
	})
	t.Run("book pins and branch paths keep the original evidence and isolate siblings", func(t *testing.T) {
		pin := func(id int64, method string, status int, body ...string) string {
			t.Helper()
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(method, fmt.Sprintf("%s/pins/%d", base, id), strings.NewReader(strings.Join(body, "")))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(rr, req)
			if rr.Code != status || len(requests) != 0 {
				t.Fatalf("pin: %d %s", rr.Code, rr.Body.String())
			}
			return rr.Body.String()
		}
		pin(2, "PUT", 404) // unrelated conversation
		pin(ask("你好", 200, say("你好。")).MessageID, "PUT", 422)
		for range 2 {
			if body := pin(first.MessageID, "PUT", 200); !strings.Contains(body, `"page":7`) || !strings.Contains(body, `"selection":"甲"`) {
				t.Fatal(body)
			}
		}
		const drop = `{"page":3,"x":0.7,"y":0.4}`
		pin(first.MessageID, "PUT", 200, drop)
		pin(first.MessageID, "PUT", 422, `{"page":91,"x":0.7,"y":0.4}`)
		pin(first.MessageID, "PUT", 422, `{"page":3,"x":-1,"y":0.4}`)
		pin(first.MessageID, "PUT", 400, `{"page":3,"x":0.7,"y":0.4,"selection":"伪造"}`)
		threads := get("/threads")
		if !strings.Contains(threads, `"placement":`+drop) || !strings.Contains(threads, `"page":7,"selection":"甲"`) {
			t.Fatal(threads)
		}
		if strings.Count(threads, `"message_id"`) != 1 {
			t.Fatal("duplicate pin")
		}
		t.Run("combine only verified excerpts and attached notes", func(t *testing.T) {
			excerpt := agent.PDFAttachment{Page: 2, Selection: "胞"}
			bookmark := agent.PDFAttachment{MessageID: first.MessageID}
			note := agent.PDFAttachment{ThreadID: one.Thread.ID}
			q := agent.PDFQuestion{Text: "比较这几处", Attachments: []agent.PDFAttachment{excerpt, bookmark, note}}
			reply := postQuestion("network", q, 200, say("第一处[[1]]，书上问答[[2]]和选段[[4]]"))
			if reply.MessageID == 0 || reply.Thread != nil || len(reply.Sources) != 3 || reply.Sources[0].Quote != "胞" ||
				reply.Sources[1].Page != 7 || reply.Sources[2].Quote != "细" || len(sent[0].Messages) != 2 || len(sent[0].Tools) != 0 ||
				!strings.Contains(last(0), "先看甲") || !strings.Contains(last(0), one.Answer) ||
				strings.Contains(last(0), "细胞") || strings.Contains(last(0), "选段释义") || strings.Contains(last(0), "生物学.pdf") {
				t.Fatalf("wrong evidence or leaked history: %v %s", reply, last(0))
			}
			postQuestion("network", q, 502, readPage)
			q.Book = true
			postQuestion("network", q, 422)
			q.Book = false
			for _, invalid := range []agent.PDFAttachment{
				excerpt, {Page: 7, Selection: "不存在"}, {MessageID: 2}, {ThreadID: 9999}, {MessageID: first.MessageID, Page: 2},
			} {
				q.Attachments = []agent.PDFAttachment{excerpt, invalid}
				postQuestion("network", q, 422)
			}
		})
		branch := &agent.BranchQuestion{MessageID: first.MessageID, Focus: "伪造"}
		q := agent.PDFQuestion{Branch: branch, Text: "更具体呢？"}
		postQuestion("network", q, 422)
		branch.Focus = "甲"
		q.Book = true
		postQuestion("network", q, 422)
		q.Book = false
		postQuestion("network", q, 200, say("分支一，定义[[1]]"))
		if len(sent[0].Tools) != 0 || len(sent[0].Messages) != 4 || !strings.Contains(last(0), `"text":"乙"`) {
			t.Fatal("unexpected branch context", sent)
		}
		branch.Parent, branch.Focus = 1, "定义"
		postQuestion("network", q, 200, say("更深入[[2]]"))
		if len(sent[0].Messages) != 6 || !strings.Contains(sent[0].Messages[4].Content, "分支一") {
			t.Fatal("missing parent")
		}
		branch.Parent, branch.Focus = 0, "乙"
		result := postQuestion("network", q, 200, say("另一条路径[[2]]"))
		if len(sent[0].Messages) != 4 || len(result.Branches) != 3 || result.Branches[1].Parent != 1 || result.Branches[2].Sources[0].Page != 9 || !strings.Contains(pin(first.MessageID, "GET", 200), "更深入") {
			t.Fatal("branch replay", result)
		}
		branch.Parent = 4
		postQuestion("network", q, 422)
		pin(first.MessageID, "DELETE", 204)
		postQuestion("network", agent.PDFQuestion{Text: "问旧便签", Attachments: []agent.PDFAttachment{{MessageID: first.MessageID}}}, 422)
		if strings.Contains(get("/threads"), `"message_id"`) || !strings.Contains(pin(first.MessageID, "GET", 200), "另一条路径") {
			t.Fatal("unpin deleted chat or kept pin")
		}
	})
	t.Run("selection notes replay separately and recheck scope before follow-up", func(t *testing.T) {
		if one.Thread == nil || one.Thread.Count != 2 || one.Thread.Rects[0] != [4]float64{0, 0, .1, .1} || !strings.Contains(get("/threads"), `"title":"解释选段"`) {
			t.Fatal("missing or duplicate note", one.Thread)
		}
		path := fmt.Sprintf("/threads/%d", one.Thread.ID)
		follow := agent.PDFQuestion{ThreadID: one.Thread.ID, Text: "继续"}
		postQuestion("network", follow, 422)
		other := "胞"
		follow.Selection = &other
		postQuestion("network", follow, 422)
		follow.Selection = &selection
		for i := 0; i < 4; i++ {
			reply := postQuestion("network", follow, 200, say(fmt.Sprintf("补充%d[[1]]", i)))
			msgs := sent[0].Messages
			if len(msgs) != min(6+2*i, 10) || i == 0 && msgs[2].Content != "选段释义" || reply.Thread.Count != 3+i || reply.Thread.ID != one.Thread.ID {
				t.Fatal("wrong follow-up history", msgs, reply.Thread)
			}
		}
		var log struct{ Turns []reading.SelectionTurn }
		if err := json.Unmarshal([]byte(get(path)), &log); err != nil || len(log.Turns) != 6 || log.Turns[0].Answer != "选段释义" || log.Turns[5].Sources[0].Quote != "细" || strings.Contains(get("/coach/history"), "补充3") {
			t.Fatal("incomplete or leaked replay", err, log)
		}
		child := agent.PDFQuestion{Branch: &agent.BranchQuestion{TurnID: log.Turns[0].TurnID, Focus: "释义"}, Text: "再举例"}
		postQuestion("network", child, 200, say("只引用选段[[1]]"))
		if len(sent[0].Tools) != 0 || strings.Contains(last(0), "细胞") || !strings.Contains(get(path), "只引用选段") {
			t.Fatal("selection tree widened or not saved")
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodDelete, base+path, nil))
		if rr.Code != 204 || get("/threads") != `{"threads":[]}` || len(requests) != 0 {
			t.Fatal("delete failed")
		}
		postQuestion("network", follow, 422)
		postQuestion("network", child, 404)
	})
}
