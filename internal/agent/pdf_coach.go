package agent

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"desk/internal/domain"
	"desk/internal/reading"
)

type PDFQuestion struct {
	Attachments []PDFAttachment `json:"attachments,omitempty"`
	Text        string          `json:"text"`
	Selection   *string         `json:"selection,omitempty"`
	ThreadID    int64           `json:"thread_id,omitempty"`
	MemoryID    *int64          `json:"memory_id,omitempty"`
	Branch      *BranchQuestion `json:"branch,omitempty"`
	anchor      *reading.SelectionThread
	Confirm     string       `json:"confirm,omitempty"`
	Book        bool         `json:"book,omitempty"`
	View        *float64     `json:"view,omitempty"`
	Progress    func(string) `json:"-"`
}

type PDFReply struct {
	Answer    string                   `json:"answer"`
	Batches   []*reading.InkBatch      `json:"batches,omitempty"`
	Sources   []reading.Reference      `json:"sources,omitempty"`
	Demo      bool                     `json:"demo,omitempty"`
	Confirm   string                   `json:"confirm,omitempty"`
	Steps     []string                 `json:"steps,omitempty"`
	MessageID int64                    `json:"message_id,omitempty"`
	Thread    *reading.SelectionThread `json:"thread,omitempty"`
	TurnID    int64                    `json:"turn_id,omitempty"`
	MemoryRef *reading.MemoryRef       `json:"memory_ref,omitempty"`
	Branches  []reading.Branch         `json:"branches,omitempty"`
}

//go:embed skills/pdf-coach.md
var pdfTutorPrompt string

func (r *Runtime) CoachPDF(ctx context.Context, doc *reading.Document, page int, q PDFQuestion) (PDFReply, error) {
	var empty PDFReply
	q.Text = strings.TrimSpace(q.Text)
	key := doc.ConversationKey()
	if _, busy := r.active.LoadOrStore(key, true); busy {
		return empty, ErrBusy
	}
	defer r.active.Delete(key)
	if q.Attachments != nil && (len(q.Attachments) < 1 || len(q.Attachments) > 4 || q.MemoryID != nil || q.Branch != nil ||
		q.Selection != nil || q.ThreadID != 0 || q.Confirm != "" || q.Book || q.View != nil || strings.HasPrefix(q.Text, "/旁批")) {
		return empty, domain.InvalidInput("组合提问仅讲解所选的 1–4 条引用，请移除其他范围或旁批指令。")
	}
	if q.MemoryID != nil && (*q.MemoryID < 0 || q.Selection != nil || q.ThreadID != 0 || q.Branch != nil || q.Confirm != "") {
		return empty, domain.InvalidInput("只能在普通教材问答中联系学习记忆。")
	}
	if q.Branch != nil && (q.Selection != nil || q.ThreadID != 0 || q.Book || q.View != nil || q.Confirm != "" || strings.HasPrefix(q.Text, "/旁批")) {
		return empty, domain.InvalidInput("分支只用于追问解释，请返回主线后再查书或圈画。")
	}
	if q.ThreadID < 0 || q.ThreadID != 0 && q.Selection == nil {
		return empty, domain.InvalidInput("继续对话需要原便签的选段。")
	}
	if q.Confirm != "" {
		value, _ := r.inkPreviews.Load(key)
		preview, ok := value.(*inkPreview)
		if !ok || q.Text != "" || q.Selection != nil || q.Book || q.View != nil || preview.token != q.Confirm || preview.page != page {
			return empty, domain.InvalidInput("这组候选笔迹已过期或不在原页，请重新提问。")
		}
		reply, err := r.savePDF(ctx, doc, page, preview.question, preview.reply)
		if err == nil {
			r.inkPreviews.Delete(key)
		}
		return reply, err
	}
	if q.Text == "" || utf8.RuneCountInString(q.Text) > 4000 {
		return empty, domain.InvalidInput("请输入 1–4000 字的问题")
	}
	if q.Branch != nil {
		return r.followBranch(ctx, doc, q)
	}
	access := pdfAccess{selected: true, readOnly: true}
	if q.Attachments == nil {
		var err error
		access, err = permissions(q)
		if err != nil {
			return empty, err
		}
	}
	if r.provider == nil {
		if access.writable {
			return empty, ErrInkUnconfigured
		}
		return PDFReply{Demo: true, Answer: "本地演示：尚未配置模型。可以先用「AI 旁批 → 本地试笔」查看笔迹。"}, nil
	}
	r.inkPreviews.Delete(key)
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	if q.View != nil && (*q.View < 0 || *q.View > 1) {
		return empty, domain.InvalidInput("无效的页内阅读位置。")
	}
	var focusHeading reading.Heading
	if (access.currentSection || q.View != nil) && !access.selected && !access.book && access.scope.First == 0 && !access.pageOnly {
		headings, err := doc.Outline(ctx)
		if err != nil && access.currentSection {
			return empty, err
		}
		focus := 0.5
		if q.View != nil {
			focus = *q.View
		}
		for _, h := range headings {
			if h.Page > page || h.Page == page && h.Top > focus {
				break
			}
			focusHeading = h
		}
		if access.currentSection {
			if focusHeading.Section == 0 {
				return empty, domain.InvalidInput("没有定位到当前小节，请指定编号，例如「讲解 3.2 节」。")
			}
			access.scope = reading.ChapterRange{First: focusHeading.Chapter, Last: focusHeading.Chapter}
			access.section = focusHeading.Section
		}
	}
	s := pdfSession{doc: doc, page: page, access: access, focus: focusHeading, remaining: 24000, used: make(map[string]bool), progress: q.Progress}
	q.Progress = nil
	messages := []modelMessage{{Role: "system", Content: pdfTutorPrompt}}
	input := map[string]any{"instruction": q.Text, "page": page}
	if q.Attachments != nil {
		items, err := r.attachments(ctx, &s, q.Attachments)
		if err != nil {
			return empty, err
		}
		input["selection"] = items
		messages[0].Content += attachmentPrompt
	} else if access.selected {
		// A selection is an exclusive capability, not a hint: validate it before
		// the first model call. Never send ordinary history, filename or read tools.
		lines, err := s.pageLines(ctx, q.Selection)
		if err != nil {
			return empty, err
		}
		q.anchor, err = doc.ThreadAnchor(page, lines)
		if err != nil {
			return empty, err
		}
		if q.ThreadID != 0 {
			turns, err := doc.ThreadTurns(ctx, q.ThreadID, q.anchor)
			if err != nil {
				return empty, err
			}
			q.anchor.ID = q.ThreadID
			for _, turn := range turns {
				messages = append(messages, modelMessage{Role: "user", Content: truncate(turn.Question, 1200)}, modelMessage{Role: "assistant", Content: truncate(turn.Answer, 1200)})
			}
		}
		input["selection"] = s.register(lines)
		s.record(fmt.Sprintf("核对选段 · 第 %d 页", page))
	} else {
		input["filename"] = doc.Filename
		if access.book {
			input["scope"] = "全书检索：可查全书标题和关键词命中片段，不是通读全书"
		} else if access.section > 0 {
			input["section"] = fmt.Sprintf("%d.%d", access.scope.First, access.section)
			if access.sectionCandidate {
				input["section_candidate"] = true
			}
		} else if access.scope.First > 0 {
			input["chapters"] = []int{access.scope.First, access.scope.Last}
		} else if focusHeading.Chapter > 0 {
			input["reading_focus"] = map[string]any{"chapter": focusHeading.Chapter, "section": focusHeading.Section, "title": truncate(focusHeading.Text, 120)}
		}
		if q.MemoryID != nil {
			if err := s.prepareMemory(ctx, *q.MemoryID, q.Text+"\n"+focusHeading.Text, input); err != nil {
				return empty, err
			}
			messages[0].Content += memoryPrompt
		}
		history, _, err := r.memory.History(ctx, key, 1<<63-1, 8)
		if err != nil {
			return empty, err
		}
		// Don't replay an old personalized explanation after correction, opt-out,
		// or a new attempt. History in the UI remains available for review.
		for i := 1; i < len(history); i++ {
			user, assistant := history[i-1], history[i]
			if user.Role != "user" || assistant.Role != "assistant" {
				continue
			}
			var meta struct {
				Ref *reading.MemoryRef `json:"memory_ref"`
			}
			if len(assistant.Details) > 0 && json.Unmarshal(assistant.Details, &meta) != nil {
				continue
			}
			if meta.Ref != nil && (s.reply.MemoryRef == nil || *meta.Ref != *s.reply.MemoryRef) {
				continue
			}
			messages = append(messages, modelMessage{Role: "user", Content: truncate(user.Text, 1200)}, modelMessage{Role: "assistant", Content: truncate(assistant.Text, 1200)})
		}
	}
	if access.readOnly {
		input["read_only"] = true
	}
	body, err := json.Marshal(input)
	if err != nil {
		return empty, err
	}
	messages = append(messages, modelMessage{Role: "user", Content: string(body)})
	if err := r.runPDF(ctx, &s, messages); err != nil {
		return empty, err
	}
	if access.section > 0 && len(s.lines) > 0 {
		first, last := s.lines[0].Page, s.lines[len(s.lines)-1].Page
		span := strconv.Itoa(first)
		if last != first {
			span += "–" + strconv.Itoa(last)
		}
		s.reply.Answer = fmt.Sprintf("%d.%d 节（第 %s 页）\n%s", access.scope.First, access.section, span, s.reply.Answer)
	}
	if len(s.reply.Batches) > 0 && (!access.writable || s.skipped > 0) {
		preview := &inkPreview{token: rand.Text(), page: page, question: q, reply: s.reply}
		r.inkPreviews.Store(key, preview)
		time.AfterFunc(3*time.Minute, func() { r.inkPreviews.CompareAndDelete(key, preview) })
		intro := "点击原句可在书上预览，确认后才会写入。"
		if s.skipped > 0 {
			intro = fmt.Sprintf("有 %d 处无法对应到原文，已排除。以下候选都已核对，确认后才会写入。", s.skipped)
		}
		pending := PDFReply{Answer: intro + s.teaching, Confirm: preview.token, Steps: s.reply.Steps, MemoryRef: s.reply.MemoryRef}
		for _, b := range s.reply.Batches {
			for _, m := range b.Marks {
				pending.Sources = append(pending.Sources, reading.Reference{Index: len(pending.Sources) + 1, Page: b.Page, Quote: m.Quote, Rect: m.Rect, Note: m.Note, Kind: m.Kind, Color: m.Color})
			}
		}
		return pending, nil
	}
	return r.savePDF(ctx, doc, page, q, s.reply)
}

type inkPreview struct {
	token    string
	page     int
	question PDFQuestion
	reply    PDFReply
}

func (r *Runtime) savePDF(ctx context.Context, doc *reading.Document, page int, q PDFQuestion, reply PDFReply) (PDFReply, error) {
	var err error
	if len(reply.Batches) > 0 {
		reply.Steps = append(reply.Steps, fmt.Sprintf("写入旁批 · %d 页，可撤销", len(reply.Batches)))
	}
	links := reading.PDFTurnLinks{Sources: reply.Sources, Steps: reply.Steps, MemoryRef: reply.MemoryRef}
	if q.Selection != nil {
		turn := reading.SelectionTurn{Question: q.Text, Answer: reply.Answer, PDFTurnLinks: links}
		err = doc.SaveThreadTurn(ctx, q.anchor, &turn, reply.Batches)
		reply.TurnID = turn.TurnID
		reply.Thread = q.anchor
	} else {
		question := fmt.Sprintf("PDF 第 %d 页：%s", page, q.Text)
		err = r.memory.SaveTurnWith(ctx, doc.ConversationKey(), question, reply.Answer, func(tx *sql.Tx, id int64) ([]byte, error) {
			reply.MessageID = id
			if len(reply.Batches) > 0 {
				if err := doc.SaveInkTx(ctx, tx, reply.Batches...); err != nil {
					return nil, err
				}
				for _, b := range reply.Batches {
					links.BatchIDs = append(links.BatchIDs, b.ID)
				}
			} else if err := doc.SaveSourcesTx(ctx, tx, reply.Sources); err != nil {
				return nil, err
			}
			return json.Marshal(links)
		})
	}
	if err != nil {
		return PDFReply{}, err
	}
	return reply, nil
}

var citationTag = regexp.MustCompile(`\[\[([0-9]+)\]\]`)
var claimsInk = regexp.MustCompile(`(?:我已经?|已为你|已帮你|已在|^已).{0,12}(?:圈出|圈画|标出|标记|标注|画出|添加旁批)`)

// The model supplies an ephemeral row number, never a location. Only a row
// actually disclosed in this turn can produce a clickable reference.
func (s *pdfSession) explain(answer string) error {
	if len(s.lines) == 0 && s.needsEvidence() {
		s.reply.Answer = "这次没有取得可核对的原文，未添加笔迹。请换一个关键词或核对章节编号。"
		return nil
	}
	seen := map[int]int{}
	invalid := false
	s.reply.Answer = citationTag.ReplaceAllStringFunc(answer, func(tag string) string {
		id, _ := strconv.Atoi(tag[2 : len(tag)-2])
		if n := seen[id]; n > 0 {
			return fmt.Sprintf("〔%d〕", n)
		}
		if id < 1 || id > len(s.lines) {
			invalid = true
			return ""
		}
		if len(seen) >= 15 {
			return ""
		}
		line := s.lines[id-1]
		quote := sourceQuote(line)
		rect, ok := line.Locate(quote)
		if !ok {
			invalid = true
			return ""
		}
		n := len(seen) + 1
		seen[id] = n
		s.reply.Sources = append(s.reply.Sources, reading.Reference{Index: n, Page: line.Page, Chapter: line.Chapter, Quote: quote, Rect: rect})
		return fmt.Sprintf("〔%d〕", n)
	})
	if invalid || len(s.used) > 0 && len(s.lines) > 0 && len(seen) == 0 {
		return ErrInvalidSource
	}
	if len(seen) > 0 {
		s.record(fmt.Sprintf("核对原文 · %d 处引用", len(seen)))
	}
	// Never use a model's prose as an acknowledgement of a side effect.
	if (s.wantsInk() || s.access.writable) && strings.Contains(answer, "已完成") || claimsInk.MatchString(answer) {
		return ErrInkNoTool
	}
	if s.wantsInk() || s.access.writable {
		s.reply.Answer = "本轮没有新增笔迹。\n" + s.reply.Answer
	}
	return nil
}

func (s *pdfSession) markLimit() int {
	limit := 6
	chapters := s.access.scope
	if chapters.First > 0 && s.access.section == 0 {
		limit = 3 * (chapters.Last - chapters.First + 1)
	}
	for _, line := range s.lines {
		if line.Ordinal > 0 {
			limit = 15
			break
		}
	}
	return limit
}

func (s *pdfSession) draw(plans []string, outOfRetries bool) error {
	chapters := s.access.scope
	actions, err := parseInkPlan(plans, s.markLimit())
	if err != nil {
		return err
	}
	// Never guess a replacement line. After the correction budget is spent,
	// any surviving subset needs fresh approval, even with a /旁批 command.
	if outOfRetries && len(actions) > 0 {
		n := len(actions)
		actions = slices.DeleteFunc(actions, func(a inkAction) bool {
			return a.LineID < 1 || a.LineID > len(s.lines)
		})
		if len(actions) == 0 {
			return issue(ErrInkNoMatch, "这组批注都无法对应到本轮原文。")
		}
		s.skipped = n - len(actions)
	}
	marks, err := resolveInkActions(s.lines, actions, false)
	if err != nil {
		return err
	}
	if len(marks) == 0 {
		return issue(ErrInkNoTool, "没有提交任何标记，请选择有依据的行。")
	}
	sort.SliceStable(marks, func(i, j int) bool { return marks[i].Page < marks[j].Page })
	counts := map[int]int{}
	var batches []*reading.InkBatch
	var batch *reading.InkBatch
	total := 0
	var teaching strings.Builder
	singleSection := s.access.section > 0 || s.used["read_current_section"] && len(s.used) == 1
	for i, m := range marks {
		if m.Page < 1 {
			return ErrInkNoMatch
		}
		if s.task == teachTask && m.explanation == "" {
			return issue(ErrInkFailed, "第 %d 页的第 %d 个候选缺少逐条讲解。", m.Page, i+1)
		}
		if !singleSection && m.Chapter > 0 && counts[m.Chapter] >= 3 {
			return issue(ErrInkFailed, "第 %d 章超过 3 处，请只选最重要的原文。", m.Chapter)
		}
		counts[m.Chapter]++
		total++
		if batch == nil || m.Page != batch.Page {
			batch = &reading.InkBatch{Page: m.Page}
			batches = append(batches, batch)
		}
		batch.Marks = append(batch.Marks, m.InkMark)
		if m.explanation != "" {
			fmt.Fprintf(&teaching, "\n\n%d.「%s」（第 %d 页）\n%s", total, m.Quote, m.Page, m.explanation)
		}
	}
	if s.skipped > 0 {
		s.record(fmt.Sprintf("排除无法定位的批注 · %d 处", s.skipped))
	}
	s.reply.Batches = batches
	s.teaching = teaching.String()
	s.record(fmt.Sprintf("核对原文与位置 · %d 处", total))
	s.reply.Answer = fmt.Sprintf("已在 %d 个页面标出 %d 处。展开回答详情可跳回原文。", len(s.reply.Batches), total) + s.teaching
	for n := chapters.First; n > 0 && n <= chapters.Last; n++ {
		if counts[n] == 0 {
			s.reply.Answer += fmt.Sprintf("第 %d 章未标记。", n)
		}
	}
	return nil
}
