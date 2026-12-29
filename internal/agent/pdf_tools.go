package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
	"desk/internal/reading"
)

func pdfTool(name, description, parameters string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"function","function":{"name":%q,"description":%q,"parameters":%s}}`, name, description, parameters))
}

const noArgs = `{"type":"object","properties":{},"additionalProperties":false}`
const referenceArgs = `{"type":"object","properties":{"index":{"type":"integer","minimum":1,"maximum":15,"description":"省略读最近一组，指定序号则只读该条及邻文"}},"additionalProperties":false}`

var pdfReads = map[string]*readSpec{
	"get_current_page":     readTool("get_current_page", "读取当前 PDF 物理页的可定位文字。", noArgs),
	"get_outline":          readTool("get_outline", "看授权范围内的正文标题索引和页码，含可继续细读的小节；不是印刷目录。", noArgs),
	"read_current_section": readTool("read_current_section", "按已核实的阅读焦点跨页读当前小节，不能指定编号。", noArgs),
	"read_section":         readTool("read_section", "按学生指定的小节编号定位起止标题，跨页读取该节正文。不受当前页限制。", noArgs),
	"read_toc":             readTool("read_toc", "查本书印刷目录中的标题；只返回授权章范围，没有指定时最多前五章。", noArgs),
	"read_chapter":         readTool("read_chapter", "读取范围内的标题与正文摘句。默认读取已指定范围；未指定时只读当前章。", `{"type":"object","properties":{"chapter":{"type":"integer","description":"可选，仅在学生明确指定的范围内聚焦其中一章"}},"additionalProperties":false}`),
	"search_book":          readTool("search_book", "按原词检索。若学生用口语描述，填 related 追加 1–3 个可能的教材术语，按相关度找段落；只在授权范围内检索。", `{"type":"object","required":["query"],"properties":{"query":{"type":"string","maxLength":80},"related":{"type":"array","minItems":1,"maxItems":3,"items":{"type":"string","minLength":2,"maxLength":32}}},"additionalProperties":false}`),
	"get_annotations":      readTool("get_annotations", "查本教材最近一组已保存的 AI 笔迹，按上次回信的显示顺序。", referenceArgs),
	"recall_sources":       readTool("recall_sources", "取出并重新核对本教材上次讲解引用的原句，按要点顺序。", referenceArgs),
}

var singleChapter = readTool("read_chapter", "读取程序已定位的这一章的标题和代表性正文。无需传章号或页码。", noArgs)

func (s *pdfSession) expandHeading() *readSpec {
	var ids []int
	for _, line := range s.lines {
		if line.Section > 0 {
			ids = append(ids, line.ID)
		}
	}
	choices, _ := json.Marshal(ids)
	return readTool("read_section", "细读本轮已找到的某个小节，按标题行 id 跨页提取。", fmt.Sprintf(`{"type":"object","required":["heading_id"],"properties":{"heading_id":{"type":"integer","enum":%s,"description":"本轮带 section 的标题行 id，不是小节编号或页码"}},"additionalProperties":false}`, choices))
}

func (s *pdfSession) writeTool() json.RawMessage {
	// Give the model concrete choices for short passages, without repeating
	// hundreds of IDs for long sections. Go still validates every submitted ID.
	ids := fmt.Sprintf(`"minimum":1,"maximum":%d`, len(s.lines))
	if n := len(s.lines); n > 0 && n <= 80 {
		choices := make([]int, n)
		for i := range choices {
			choices[i] = i + 1
		}
		data, _ := json.Marshal(choices)
		ids += `,"enum":` + string(data)
	}
	return pdfTool("annotate_pdf", fmt.Sprintf("只圈画已核对的原文，最多 %d 处，可少选。直接选行号，不要重抄句子。", s.markLimit()), fmt.Sprintf(`{
  "type":"object","required":["marks"],"additionalProperties":false,"properties":{"marks":{"type":"array","maxItems":%d,"items":{
    "type":"object","required":["line_id","explanation"],"additionalProperties":false,"properties":{
      "line_id":{"type":"integer",%s,"description":"只能选本轮原文 id，不是页码、block 或批注序号。"},"quote":{"type":"string","maxLength":60,"description":"默认不填。仅当需要精确圈一个短语时，提供该行中唯一的逐字原文。"},"note":{"type":"string","maxLength":32},
      "explanation":{"type":"string","maxLength":400,"description":"聊天里对这条原文的讲解，说明为什么重要、如何理解。不要写页码、编号或操作结果。只要求画不解释时可留空。"},
      "kind":{"type":"string","enum":["circle","underline","wave","highlight"]},
      "color":{"type":"string","enum":["red","blue","violet","black","gold"]}
    }}}}}`, s.markLimit(), ids))
}

// Every turn has a private evidence registry. Tool argument schemas deliberately
// have no path, subject, material, SQL, page range or coordinates.
type pdfSession struct {
	doc       *reading.Document
	page      int
	access    pdfAccess
	task      pdfTask
	teaching  string
	skipped   int // Unbound rows omitted from a confirmation-only preview.
	focus     reading.Heading
	memories  []reading.StudyCard
	lines     []reading.InkLine
	seen      map[lineKey]int
	used      map[string]bool
	remaining int
	reply     PDFReply
	progress  func(string)
	repaired  bool
	strict    bool
}

type evidence struct {
	ID       int    `json:"id"`
	Page     int    `json:"page"`
	Chapter  int    `json:"chapter,omitempty"`
	Section  int    `json:"section,omitempty"`
	Block    int    `json:"block,omitempty"`
	Text     string `json:"text,omitempty"`
	Markdown string `json:"markdown,omitempty"`
	Reused   bool   `json:"reused,omitempty"`
	Whole    bool   `json:"whole,omitempty"`
	Target   string `json:"target,omitempty"`
	Index    int    `json:"index,omitempty"`
	Note     string `json:"note,omitempty"`
	Context  string `json:"context,omitempty"`
}

// Reuse only the same physical span. Equal text in two columns is not a
// duplicate. Recalled ordinals and verified section capabilities stay distinct.
type lineKey struct {
	page, ordinal int
	text          string
	first, last   [4]float64
}

func (s *pdfSession) register(lines []reading.InkLine) []evidence {
	if s.seen == nil {
		s.seen = make(map[lineKey]int)
	}
	var result []evidence
	for _, l := range lines {
		var key lineKey
		if n := len(l.Boxes); n > 0 {
			key = lineKey{l.Page, l.Ordinal, l.Text, l.Boxes[0], l.Boxes[n-1]}
		}
		e := evidence{Page: l.Page, Block: l.Block, Chapter: l.Chapter, Section: l.Section, Index: l.Ordinal, Note: l.Note, Context: l.Context}
		if id := s.seen[key]; id > 0 && (l.Section == 0 || s.lines[id-1].Section == l.Section) {
			e.ID, e.Reused = id, true
			if s.lines[id-1].Chapter == 0 {
				s.lines[id-1].Chapter = l.Chapter
			}
			if s.lines[id-1].Context == e.Context {
				e.Context = ""
			}
		} else if l.Markdown != "" {
			e.Markdown = l.Markdown
		} else {
			e.Text = l.Text
		}
		cost := utf8.RuneCountInString(e.Text + e.Markdown + e.Context + e.Note)
		if cost > s.remaining || !e.Reused && len(s.lines) >= 400 {
			break
		}
		s.remaining -= cost
		if !e.Reused {
			l.ID, l.Target = len(s.lines)+1, sourceQuote(l)
			e.ID, e.Target = l.ID, l.Target
			if e.Target != "" && e.Target == strings.TrimSpace(l.Text) {
				e.Whole, e.Target = true, ""
			}
			s.lines = append(s.lines, l)
			if len(l.Boxes) > 0 {
				s.seen[key] = l.ID
			}
		}
		result = append(result, e)
	}
	return result
}

// Once a strict run has read a whole section, or collected the requested
// chapter sample for marking, commit to delivery rather than circling back
// through the index. A chapter subset or title-only lookup is not coverage.
func (s *pdfSession) readyToDeliver() bool {
	if !s.strict || len(s.lines) == 0 {
		return false
	}
	return s.used["read_section"] || s.used["read_current_section"] ||
		s.wantsInk() && s.access.scope.First > 0 && (s.used["read_chapter"] || s.used["read_chapter/range"])
}

func (s *pdfSession) mayRead(name string) bool {
	if s.readyToDeliver() || s.access.selected || s.remaining <= 0 || len(s.lines) >= 400 || s.access.scope.Contents && name != "read_toc" {
		return false
	}
	if s.access.section > 0 {
		return name == "read_section" && !s.used[name]
	}
	if name == "read_current_section" {
		return s.focus.Section > 0 && !s.used[name] && !s.access.book && !s.access.pageOnly && s.access.scope.First == 0
	}
	if name == "read_section" {
		for _, line := range s.lines {
			if line.Section > 0 {
				return !s.used[name]
			}
		}
		return false
	}
	if name == "get_outline" && !s.access.book && s.access.scope.First == 0 {
		return false
	}
	if s.access.book && name != "search_book" && name != "get_outline" {
		return false
	}
	if s.access.pageOnly && name != "get_current_page" {
		return false
	}
	if s.access.scope.First > 0 && (name == "get_current_page" || name == "recall_sources" || name == "get_annotations") {
		return false
	}
	return pdfReads[name] != nil && !s.used[name]
}

func (s *pdfSession) options(last bool) completionOptions {
	opts := completionOptions{maxTokens: 3200, strict: s.strict}
	if !last {
		for _, name := range []string{"get_current_page", "read_toc", "get_outline", "read_current_section", "read_section", "read_chapter", "search_book", "get_annotations", "recall_sources"} {
			if s.mayRead(name) {
				spec := pdfReads[name]
				if name == "read_section" && s.access.section == 0 {
					spec = s.expandHeading()
				}
				if name == "read_chapter" && s.access.scope.First == s.access.scope.Last {
					spec = singleChapter
				}
				if s.task == "" && !s.access.readOnly {
					opts.tools = append(opts.tools, spec.initial)
				} else {
					opts.tools = append(opts.tools, spec.followup)
				}
			}
		}
	}
	if s.mayDraw() {
		opts.tools = append(opts.tools, s.writeTool())
	} else if s.mayAnswer() {
		opts.tools = append(opts.tools, s.answerTool())
	}
	// Force a structured result only in the delivery phase. During planning
	// the model may answer a non-book question or clarify the student's scope.
	opts.requireTool = s.strict && (!s.access.selected || s.mayAnswer()) && len(s.lines) > 0 && len(opts.tools) == 1
	return opts
}

// Log only known tool names and local rejection categories. A streaming
// response may have sent HTTP 200 before this failure, so status isn't enough.
func (s *pdfSession) rejectTool(name, reason string) error {
	if name != "annotate_pdf" && pdfReads[name] == nil {
		name = "unknown"
	}
	log.Printf("PDF coach: rejected tool=%s reason=%s section_bound=%t evidence=%t", name, reason, s.access.section > 0, len(s.lines) > 0)
	if s.access.section > 0 {
		return issue(ErrInvalidTool, "已限定 %d.%d 节，伴学请求的工具或参数与本轮范围不符。", s.access.scope.First, s.access.section)
	}
	return ErrInvalidTool
}

// The same allowlist is enforced at execution even if an upstream provider
// invents an unavailable tool or adds an unexpected argument.
func (s *pdfSession) annotate(calls []ToolCall, last bool) ([]string, error) {
	if !s.mayDraw() {
		return nil, s.rejectTool("annotate_pdf", "write_unavailable")
	}
	var plans []string
	for _, call := range calls {
		if call.Function.Name != "annotate_pdf" {
			return nil, s.rejectTool(call.Function.Name, "mixed_read_write")
		}
		plans = append(plans, call.Function.Arguments)
	}
	// A selection already entered with verified evidence, without a read call.
	if s.access.selected {
		s.task = markTask
	}
	if err := s.draw(plans, last || s.repaired); err != nil {
		return s.repairArguments(calls, err, last)
	}
	return nil, nil
}

func (s *pdfSession) retrieve(ctx context.Context, calls []ToolCall) ([]string, error) {
	// Calls in a parallel response may only refer to evidence disclosed
	// before that response, never to a guessed ID from another pending call.
	var reads []pdfRead
	var fix argumentIssue
	task := s.task
	for _, call := range calls {
		if !s.mayRead(call.Function.Name) {
			return nil, s.rejectTool(call.Function.Name, "read_unavailable")
		}
		r, err := s.parseRead(call.Function.Name, call.Function.Arguments)
		if err != nil {
			if errors.As(err, &fix) {
				continue
			}
			if errors.Is(err, ErrInvalidTool) {
				return nil, s.rejectTool(call.Function.Name, "invalid_read_arguments")
			}
			return nil, err
		}
		if task != "" && task != r.task {
			fix = "并行查书时每次调用须使用相同的 task。"
		}
		task = r.task
		reads = append(reads, r)
	}
	if fix != "" {
		return s.repairArguments(calls, fix, false)
	}
	s.task = task
	var results []string
	for _, r := range reads {
		name := r.name
		lines, err := s.read(ctx, r)
		if err != nil {
			var invalid domain.InvalidInput
			if errors.Is(err, reading.ErrIncompletePage) || !errors.As(err, &invalid) {
				return nil, err
			}
			if name == "read_toc" && !s.access.scope.Contents {
				s.record("未识别到印刷目录")
				results = append(results, `{"lines":[],"message":"未找到印刷目录。学习正文时可改读章节；若要求在目录页标记，请告知未定位，不可改画正文。"}`)
				continue
			}
			if name != "search_book" {
				return nil, err
			}
			s.record("检索原文 · 未命中")
			results = append(results, `{"lines":[],"message":"范围内没有命中，换一个关键词或向学生说明。"}`)
			continue
		}
		if len(lines) == 0 && name == "get_outline" {
			s.record("未识别到编号标题")
			results = append(results, `{"lines":[],"message":"没有可靠的编号标题，请改用关键词检索。"}`)
			continue
		}
		if len(lines) == 0 {
			return nil, domain.InvalidInput("此处没有可定位的文字，扫描页暂不支持。")
		}
		out := s.register(lines)
		if (name == "read_section" || name == "read_current_section") && len(out) != len(lines) {
			return nil, domain.InvalidInput("这节超过单次取材上限，无法完整读取。请缩小范围或划选原文。")
		}
		if len(out) == 0 {
			return nil, ErrToolBudget
		}
		result := map[string]any{"lines": out, "truncated": len(lines) > len(out)}
		s.recallFromRead(r, out, result)
		data, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		s.report(name, out)
		results = append(results, string(data))
	}
	return results, nil
}

type pdfRead struct {
	name, query             string
	task                    pdfTask
	scope                   reading.ChapterRange
	chapter, section, index int
	related                 []string
}

func (s *pdfSession) parseRead(name, args string) (pdfRead, error) {
	r := pdfRead{name: name, scope: s.access.scope}
	var input map[string]json.RawMessage
	if json.Unmarshal([]byte(args), &input) != nil || input == nil {
		return r, argumentIssue("参数必须是完整的 JSON 对象。")
	}
	if s.strict {
		omitStrictDefaults(name, input)
	}
	task, taskErr := s.readTask(input)
	if taskErr == ErrInvalidTool {
		return r, taskErr
	}
	r.task = task
	switch name {
	case "read_section":
		if s.access.section > 0 {
			r.chapter, r.section = r.scope.First, s.access.section
			// An echoed address must match exactly. It cannot override the
			// user's bound chapter or stand in for a verified heading ID.
			if len(input) == 1 && string(input["section"]) == fmt.Sprintf(`"%d.%d"`, r.chapter, r.section) {
				return r, argumentIssue("小节已经定位。请重新调用 read_section，省略 section，只按工具定义填参。")
			}
			if len(input) != 0 {
				return r, ErrInvalidTool
			}
			break
		}
		var id int
		if len(input) == 0 {
			return r, argumentIssue("read_section 需要带 section 的标题行 heading_id。")
		}
		if len(input) != 1 || json.Unmarshal(input["heading_id"], &id) != nil || id < 1 || id > len(s.lines) || s.lines[id-1].Section <= 0 {
			return r, ErrInvalidTool
		}
		r.chapter, r.section = s.lines[id-1].Chapter, s.lines[id-1].Section
	case "read_chapter":
		if len(input) > 0 {
			if len(input) != 1 || input["chapter"] == nil {
				return r, ErrInvalidTool
			}
			var n int
			if json.Unmarshal(input["chapter"], &n) != nil {
				return r, argumentIssue("read_chapter 的 chapter 只能是授权范围内的整数；读取已定位范围请省略章号。")
			}
			if n < 1 || n < r.scope.First || n > r.scope.Last {
				return r, ErrInvalidTool
			}
			r.scope.First, r.scope.Last = n, n
		}
	case "search_book":
		for k := range input {
			if k != "query" && k != "related" {
				return r, ErrInvalidTool
			}
		}
		if terms, ok := input["related"]; ok && (json.Unmarshal(terms, &r.related) != nil || !validTerms(r.related)) {
			return r, argumentIssue("related 请传 1–3 个教材术语，每个 2–32 字，或省略。")
		}
		err := json.Unmarshal(input["query"], &r.query)
		r.query = strings.TrimSpace(r.query)
		if err != nil || r.query == "" || utf8.RuneCountInString(r.query) > 80 || strings.ContainsRune(r.query, 0) {
			return r, argumentIssue("search_book 需要非空字符串 query，最多 80 字。")
		}
	case "get_annotations", "recall_sources":
		if len(input) > 0 && (len(input) != 1 || json.Unmarshal(input["index"], &r.index) != nil || r.index < 1 || r.index > 15) {
			return r, ErrInvalidTool
		}
	default:
		if len(input) > 0 {
			return r, ErrInvalidTool
		}
	}
	return r, taskErr
}

func (s *pdfSession) read(ctx context.Context, r pdfRead) ([]reading.InkLine, error) {
	name, query, related, index, scope := r.name, r.query, r.related, r.index, r.scope
	key := name
	if query != "" {
		key += "/" + strings.ToLower(query+"\x00"+strings.Join(related, "\x00"))
	} else if name == "get_annotations" || name == "recall_sources" {
		key += fmt.Sprintf("/%d", index)
	} else if name == "read_chapter" && scope.First != scope.Last {
		key += "/range"
	} else if name == "read_chapter" && s.access.scope.First != s.access.scope.Last {
		key += fmt.Sprintf("/%d", scope.First)
	}
	if s.used[key] {
		return nil, ErrToolBudget
	}
	s.used[key] = true
	switch name {
	case "get_current_page":
		return s.pageLines(ctx, nil)
	case "read_current_section":
		return s.doc.SectionLines(ctx, s.page, s.focus.Chapter, s.focus.Section)
	case "read_section":
		return s.doc.SectionLines(ctx, s.page, r.chapter, r.section)
	case "get_annotations", "recall_sources":
		return s.doc.Recall(ctx, name == "get_annotations", index)
	case "get_outline":
		return s.doc.HeadingLines(ctx, s.page, scope)
	case "read_chapter", "read_toc", "search_book":
		if len(related) > 0 {
			rows, err := s.doc.Related(ctx, s.page, scope, s.access.book, append([]string{query}, related...), nil)
			if err == nil && len(rows) == 0 {
				return nil, domain.InvalidInput("未找到相关原文")
			}
			if err == nil {
				s.record(fmt.Sprintf("关联检索 · %d 个检索词 · 按段落排序", 1+len(related)))
			}
			return rows, err
		}
		if s.access.book && name == "search_book" {
			return s.doc.SearchBook(ctx, s.page, query)
		}
		scope.Contents = name == "read_toc"
		return s.doc.ReadScope(ctx, s.page, scope, query)
	default:
		return nil, ErrInvalidTool
	}
}

func (s *pdfSession) pageLines(ctx context.Context, selection *string) ([]reading.InkLine, error) {
	full, err := s.doc.InkLines(ctx, s.page)
	if err != nil {
		return nil, err
	}
	lines := full
	if selection != nil {
		lines, err = reading.SelectInkLines(full, *selection)
		if err != nil {
			return nil, err
		}
	}
	for i := range lines {
		lines[i].Page = s.page
		// Include neighbouring columns locally, not in selected evidence.
		if len(lines[i].Boxes) > 0 {
			leader := reading.InkMark{Rect: lines[i].Boxes[0]}
			leader.PlaceLeader(full)
			lines[i].LineEnd = leader.LineEnd
		}
	}
	return lines, nil
}
