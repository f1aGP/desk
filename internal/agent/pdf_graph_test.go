package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"desk/internal/reading"
)

func TestStrictPDFTools(t *testing.T) {
	var specs []json.RawMessage
	for _, spec := range pdfReads {
		specs = append(specs, spec.initial, spec.followup)
	}
	s := pdfSession{remaining: 1000}
	s.register([]reading.InkLine{{Text: "正文"}, {Text: "标题", Section: 2}})
	specs = append(specs, s.writeTool(), s.answerTool(), s.expandHeading().followup)
	tools, err := strictPDFTools(specs)
	if err != nil {
		t.Fatal(err)
	}
	var check func(map[string]any)
	check = func(schema map[string]any) {
		for _, key := range []string{"minLength", "maxLength", "minItems", "maxItems"} {
			if _, ok := schema[key]; ok {
				t.Fatal("unsupported schema keyword", key)
			}
		}
		switch schema["type"] {
		case "object":
			props := schema["properties"].(map[string]any)
			required := schema["required"].([]string)
			if schema["additionalProperties"] != false || len(props) != len(required) {
				t.Fatal("object not closed")
			}
			for k, field := range props {
				if !slices.Contains(required, k) {
					t.Fatal("optional strict field", k)
				}
				check(field.(map[string]any))
			}
		case "array":
			check(schema["items"].(map[string]any))
		}
	}
	for _, tool := range tools {
		fn := tool["function"].(map[string]any)
		if fn["strict"] != true {
			t.Fatal("missing strict")
		}
		check(fn["parameters"].(map[string]any))
	}
	if !strings.Contains(string(s.expandHeading().followup), `"enum":[2]`) {
		t.Fatal("ordinary rows exposed as headings")
	}
	if !strings.Contains(string(s.writeTool()), `"maxItems":6`) {
		t.Fatal("mutated ordinary provider schema")
	}
}

func TestStrictDefaultsDoNotExpandScope(t *testing.T) {
	s := pdfSession{strict: true, task: answerTask, access: pdfAccess{scope: reading.ChapterRange{First: 3, Last: 5}}}
	for name, args := range map[string]string{"read_chapter": `{"chapter":0}`, "search_book": `{"query":"术语","related":[]}`, "get_annotations": `{"index":0}`} {
		r, err := s.parseRead(name, args)
		if err != nil || r.scope != s.access.scope || r.index != 0 || len(r.related) > 0 {
			t.Fatal(name, r, err)
		}
	}
	if _, err := s.parseRead("read_chapter", `{"chapter":6}`); !errors.Is(err, ErrInvalidTool) {
		t.Fatal("accepted outside grant", err)
	}
	if _, err := s.parseRead("get_current_page", `{"chapter":0}`); !errors.Is(err, ErrInvalidTool) {
		t.Fatal("unexpected field accepted", err)
	}
	s.strict = false
	if _, err := s.parseRead("read_chapter", `{"chapter":0}`); !errors.Is(err, ErrInvalidTool) {
		t.Fatal("changed ordinary validation", err)
	}
}

func TestStrictDeliveryBoundary(t *testing.T) {
	s := pdfSession{strict: true, remaining: 1000, task: teachTask, access: pdfAccess{scope: reading.ChapterRange{First: 3, Last: 5}}, used: map[string]bool{"get_outline": true}}
	s.register([]reading.InkLine{{Text: "标题", Section: 1, Page: 7}})
	if !s.mayRead("read_section") || s.options(false).requireTool {
		t.Fatal("index alone ended retrieval")
	}
	s.used["read_chapter/3"] = true
	if s.readyToDeliver() {
		t.Fatal("one chapter is not range coverage")
	}
	s.used["read_chapter/range"] = true
	opts := s.options(false)
	if !opts.requireTool || len(opts.tools) != 1 || !strings.Contains(string(opts.tools[0]), `"annotate_pdf"`) || s.mayRead("read_section") {
		t.Fatal("did not close retrieval")
	}
	s.task = answerTask
	if !s.mayRead("read_section") {
		t.Fatal("cannot continue investigating a question")
	}
	s.used["read_section"] = true
	opts = s.options(false)
	if !opts.requireTool || len(opts.tools) != 1 || !strings.Contains(string(opts.tools[0]), `"answer_pdf"`) {
		t.Fatal("unbounded reads or writes after finishing section")
	}
}

func TestStrictAnswerDiagnostics(t *testing.T) {
	s := pdfSession{lines: make([]reading.InkLine, 16)}
	for i := range s.lines {
		s.lines[i].Target = "原文"
	}
	s.task, s.strict, s.access.selected, s.access.readOnly = answerTask, true, true, true
	if opts := s.options(false); !opts.requireTool || len(opts.tools) != 1 || !strings.Contains(string(opts.tools[0]), "answer_pdf") {
		t.Fatal("branch tools not restricted to answer_pdf")
	}
	if text, err := s.structuredAnswer(`{"parts":[{"markdown":"","line_ids":[]},{"markdown":"讲解","line_ids":[1]}]}`); err != nil || text != "讲解[[1]]" {
		t.Fatal(text, err)
	}
	for raw, want := range map[string]string{
		`{"parts":[{"markdown":"回答[[1]]","line_ids":[1]}]}`:                                 "markdown",
		`{"parts":[{"markdown":"回答","line_ids":[]}]}`:                                       "至少",
		`{"parts":[{"markdown":"回答","line_ids":[17]}]}`:                                     "不可定位",
		`{"parts":[{"markdown":"回答","line_ids":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]}]}`: "引用过多",
	} {
		_, err := s.structuredAnswer(raw)
		if !errors.Is(err, ErrInvalidSource) || !strings.Contains(err.Error(), want) {
			t.Fatal(err)
		}
	}
}

func TestStrictPDFGraph(t *testing.T) {
	t.Setenv("DESK_PDF_STRICT", "1")
	provider, err := NewProvider("https://api.deepseek.com", "", "test")
	if err != nil || provider.strictEndpoint != "https://api.deepseek.com/beta/chat/completions" {
		t.Fatal(err)
	}
	other, err := NewProvider("https://example.com/v1", "", "test")
	if err != nil || other.StrictPDF() {
		t.Fatal("redirected custom provider")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct {
				Function struct {
					Name   string
					Strict bool
				}
			}
			Choice   string `json:"tool_choice"`
			Messages []modelMessage
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.URL.Path != "/beta/chat/completions" || body.Choice != "required" || len(body.Tools) != 1 || !body.Tools[0].Function.Strict || body.Tools[0].Function.Name != "answer_pdf" {
			t.Error("unexpected request or exposed write tool")
			w.WriteHeader(400)
			return
		}
		id := 99
		if len(body.Messages) == 4 {
			last := body.Messages[3]
			if last.Role != "tool" || last.ToolCallID != "c99" || !strings.Contains(last.Content, "answer_pdf") || !strings.Contains(last.Content, "不可定位") || body.Messages[0].Content != answerDeliveryPrompt {
				t.Error("incorrect repair replay")
			}
			id = 1
		}
		args := fmt.Sprintf(`{"parts":[{"markdown":"只差处理器。","line_ids":[%d]}]}`, id)
		fmt.Fprintf(w, `{"choices":[{"message":{"tool_calls":[{"id":"c%d","type":"function","function":{"name":"answer_pdf","arguments":%q}}]}}]}`, id, args)
	}))
	defer server.Close()
	provider.endpoint = server.URL + "/chat/completions"
	provider.strictEndpoint = server.URL + "/beta/chat/completions"
	r := Runtime{provider: provider}
	for _, page := range []int{11, 42} {
		s := pdfSession{remaining: 500, task: answerTask, access: pdfAccess{section: 1}, used: map[string]bool{"read_section": true}}
		s.register([]reading.InkLine{{Text: "甲", Page: page, Boxes: [][4]float64{{0, 0, .1, .1}}}})
		err := r.runPDF(t.Context(), &s, []modelMessage{{Role: "system"}, {Role: "user", Content: "请解释"}})
		if err != nil || !s.repaired || len(s.reply.Sources) != 1 || s.reply.Sources[0].Page != page || s.reply.Answer != "只差处理器。〔1〕" || len(s.reply.Batches) > 0 {
			t.Fatal("incorrect graph result", s.reply, err)
		}
	}
	t.Setenv("DESK_PDF_STRICT", "0")
	disabled, err := NewProvider("https://api.deepseek.com", "", "test")
	if err != nil || disabled.StrictPDF() {
		t.Fatal("could not opt out")
	}
}
