package agent

import (
	"regexp"
	"strconv"
	"strings"

	"desk/internal/domain"
	"desk/internal/reading"
)

// These are permission checks, not a dispatcher. Neither model arguments nor
// content from an earlier turn may grant cross-chapter access or write access.
var (
	chapterGrant     = regexp.MustCompile(`(前|第)([一二三四五六七八九十0-9]+)(?:章?(?:到|至|[-~—–～])第?([一二三四五六七八九十0-9]+))?章`)
	sectionLabel     = regexp.MustCompile(`\b([1-9][0-9]?)[.．]([1-9][0-9]?)([.．][0-9]+)*\b`)
	sectionList      = regexp.MustCompile(`[0-9][.．][0-9]+[、和与,，][0-9]+[.．][0-9]`)
	thisSection      = regexp.MustCompile(`本小?节|这一?小?节`)
	bookSearch       = regexp.MustCompile(`(?:全书|整本书).{0,6}(?:查|搜|找|检索|目录)|(?:查|搜|找|检索).{0,5}(?:全书|整本书)`)
	namedSection     = regexp.MustCompile(`第?([一二三四五六七八九十0-9]+)章第?([一二三四五六七八九十0-9]+)小?节`)
	unbounded        = regexp.MustCompile(`整本|全书(的|所有|重点|都|内容|$)|每一?章|所有章|全部章|前[几多少]+章|前[一二三四五六七八九十0-9]+页|[一二三四五六七八九十0-9]+[、和与,，]第?[一二三四五六七八九十0-9]+章`)
	otherPage        = regexp.MustCompile(`第[一二三四五六七八九十百0-9]+页|[上下]一页|多页`)
	selectionRequest = regexp.MustCompile(`选段|选中|划选|选取的`)
	noWrite          = regexp.MustCompile(`(?i)不要|不用|不想|别[给帮画划标圈做]|无需|先不|禁止|不许|取消|撤销|删除|只(回答|解释|讲解|看|读)|\b(do not|don't)\b`)
)

type pdfAccess struct {
	scope                                  reading.ChapterRange
	section                                int  // Bounded subheading within scope.First.
	sectionCandidate                       bool // Bare number: the model may instead answer a non-book question.
	selected, writable, readOnly, pageOnly bool
	book, currentSection                   bool
}

func chapterNum(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	digit := func(v string) int {
		for i, d := range []rune("一二三四五六七八九") {
			if string(d) == v {
				return i + 1
			}
		}
		return 0
	}
	if a, b, ok := strings.Cut(s, "十"); ok {
		if a == "" {
			a = "一"
		}
		if digit(a) == 0 || (b != "" && digit(b) == 0) {
			return 0
		}
		return digit(a)*10 + digit(b)
	}
	return digit(s)
}

func permissions(q PDFQuestion) (pdfAccess, error) {
	compact := strings.Join(strings.Fields(q.Text), "")
	a := pdfAccess{selected: q.Selection != nil, readOnly: noWrite.MatchString(q.Text)}
	// A literal one-shot command or confirmation grants persistence. Natural
	// language can propose the same work, never confer write permission.
	fields := strings.Fields(q.Text)
	a.writable = len(fields) > 1 && fields[0] == "/旁批" && !a.readOnly
	grant := bookSearch.MatchString(compact) && !strings.Contains(compact, "不") && !strings.Contains(compact, "别") && !strings.Contains(compact, "禁止")
	a.book = q.Book || grant
	a.currentSection = thisSection.MatchString(compact)
	if !a.selected && selectionRequest.MatchString(compact) {
		return a, domain.InvalidInput("请先划选同一页的原文，点「问选段」再提交。")
	}
	if otherPage.MatchString(compact) {
		if a.writable {
			return a, domain.InvalidInput("请先翻到目标页，或明确指定章节。")
		}
		a.readOnly = true
	}
	matches := chapterGrant.FindAllStringSubmatch(compact, -1)
	if unbounded.MatchString(compact) && !grant || len(matches) > 1 {
		return a, domain.InvalidInput("请指定一个连续范围，例如「圈出前五章的重点」。")
	}
	a.pageOnly = strings.Contains(compact, "本页") || strings.Contains(compact, "这页") || strings.Contains(compact, "这一页") || strings.Contains(compact, "当前页")
	// Only parse the address here, never the requested action. An isolated
	// decimal is a candidate, not proof the user is asking about the book.
	sections := namedSection.FindAllStringSubmatch(compact, -1)
	labels := sectionLabel.FindAllStringSubmatch(q.Text, -1)
	if !a.pageOnly && len(labels) > 0 {
		if sectionList.MatchString(compact) {
			return a, domain.InvalidInput("请一次指定一个正文小节，例如「3.2 节」。")
		}
		for _, label := range labels {
			if label[3] != "" {
				return a, domain.InvalidInput("目前只支持两级编号，例如「3.2 节」。请划选更小范围的原文。")
			}
			explicit := strings.Contains(compact, label[0]+"节") || len(matches) > 0
			if !explicit {
				// Do not infer a wider scope from numbers in a selection or a calculation.
				if a.selected || len(labels) != 1 || a.currentSection || a.book {
					continue
				}
				a.sectionCandidate = true
			}
			sections = append(sections, label)
		}
	}
	if a.book && (a.selected || a.pageOnly || len(matches) > 0 || len(sections) > 0 || a.currentSection) {
		return a, domain.InvalidInput("全书检索不能与选段、单页或指定章节混用，请只选一个范围。")
	}
	if len(matches) == 0 && len(sections) == 0 {
		return a, nil
	}
	if a.selected {
		return a, domain.InvalidInput("当前仅使用选段，如需读取章节请先取消选段。")
	}
	if len(sections) > 0 {
		chapter, section := chapterNum(sections[0][1]), chapterNum(sections[0][2])
		if len(sections) != 1 || chapter < 1 || chapter > 99 || section < 1 || section > 99 || strings.Contains(compact, "目录") || a.pageOnly ||
			len(matches) > 0 && (matches[0][1] != "第" || chapterNum(matches[0][2]) != chapter || matches[0][3] != "") {
			return a, domain.InvalidInput("请一次指定一个正文小节，例如「讲讲 3.2 节」。")
		}
		a.scope = reading.ChapterRange{First: chapter, Last: chapter}
		a.section = section
		return a, nil
	}
	a.pageOnly = false
	m := matches[0]
	first, last := chapterNum(m[2]), chapterNum(m[2])
	if m[1] == "前" {
		first = 1
	}
	if m[3] != "" {
		last = chapterNum(m[3])
	}
	if first < 1 || last < first || last-first >= 5 || last > 99 || (m[1] == "前" && m[3] != "") {
		return a, domain.InvalidInput("一次最多读取连续 5 章，请指定明确的起止章节。")
	}
	a.scope = reading.ChapterRange{First: first, Last: last, Contents: strings.Contains(compact, "目录") && !strings.Contains(compact, "正文")}
	return a, nil
}
