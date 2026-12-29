package agent

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// A bare decimal may be a value rather than an address. Don't force a read
// for arithmetic or clarification. Once a tool ran, require fresh evidence.
func (s *pdfSession) needsEvidence() bool {
	return len(s.used) > 0 || s.access.book || s.access.pageOnly || s.access.scope.First > 0 && !s.access.sectionCandidate
}

// One corrective pass at most, within the original call/time budgets. The
// checks are about missing evidence and actions, not a grade of the teaching.
func (s *pdfSession) review(text string) string {
	if s.repaired || !s.needsEvidence() && !s.access.writable {
		return ""
	}
	var feedback string
	switch {
	case len(s.lines) == 0 && len(s.used) == 0:
		feedback = "没有教材证据。请用本轮可用工具查证学生请求的内容，再回答。"
	case len(s.lines) > 0 && (s.wantsInk() || s.access.writable):
		feedback = "目前没有执行圈画。若有合适依据，请调用 annotate_pdf 完成学生要求的圈画，并为每条给出 explanation。确实没有依据则如实说明。"
	case len(s.lines) > 0:
		tags := citationTag.FindAllStringSubmatch(text, -1)
		valid := len(tags) > 0
		for _, tag := range tags {
			id, _ := strconv.Atoi(tag[1])
			valid = valid && id > 0 && id <= len(s.lines)
		}
		if !valid {
			feedback = "引用缺失或无效。请在每个教材要点后给出本轮已读取的 [[行号]]，不得捏造。"
		}
	}
	if feedback != "" {
		s.repaired = true
		s.record("检查任务 · 补充未完成的步骤")
	}
	return feedback
}

// Only report work that actually happened. Never expose the model's internal
// reasoning, book text, prompts or untrusted tool arguments as progress.
func (s *pdfSession) record(step string) {
	s.reply.Steps = append(s.reply.Steps, step)
	if s.progress != nil {
		s.progress(step)
	}
}

func (s *pdfSession) report(name string, rows []evidence) {
	label := map[string]string{
		"read_current_section": "细读焦点小节", "read_section": "细读小节", "read_toc": "查阅印刷目录", "get_outline": "查阅章节索引",
		"read_chapter": "抽取章节摘句", "get_current_page": "阅读当前页", "search_book": "检索原文",
		"recall_sources": "回查上次引用", "get_annotations": "回查旁批",
	}[name]
	if name == "search_book" && s.access.book {
		label = "全书检索"
	}
	pages := map[int]bool{}
	for _, r := range rows {
		pages[r.Page] = true
	}
	var sorted []int
	for p := range pages {
		sorted = append(sorted, p)
	}
	sort.Ints(sorted)
	var spans []string
	for i := 0; i < len(sorted); i++ {
		start := sorted[i]
		for i+1 < len(sorted) && sorted[i+1] == sorted[i]+1 {
			i++
		}
		span := strconv.Itoa(start)
		if sorted[i] != start {
			span += "–" + strconv.Itoa(sorted[i])
		}
		spans = append(spans, span)
	}
	where := "P" + strings.Join(spans, "、")
	if len(spans) > 5 {
		where = fmt.Sprintf("%d 个页面", len(sorted))
	}
	s.record(fmt.Sprintf("%s · %s · %d 行", label, where, len(rows)))
}
