package agent

import (
	"testing"

	"desk/internal/reading"
)

func TestEvidenceReusesOnlyTheSameLocation(t *testing.T) {
	s := pdfSession{remaining: 40}
	line := reading.InkLine{Page: 2, Block: 3, Text: "标题", Markdown: "## 标题", Boxes: [][4]float64{{.1, .1, .2, .2}, {.2, .1, .3, .2}}}
	first := s.register([]reading.InkLine{line})[0]
	if first.Markdown != line.Markdown || first.Text != "" || !first.Whole || s.remaining != 35 {
		t.Fatal("duplicated or missing Markdown", first)
	}
	line.Context = "邻文"
	again := s.register([]reading.InkLine{line})[0]
	if !again.Reused || again.ID != first.ID || again.Text != "" || again.Markdown != "" || again.Context != line.Context || s.remaining != 33 {
		t.Fatal("expected a reference with only new context", again)
	}
	line.Page++
	other := s.register([]reading.InkLine{line})[0]
	if other.Reused || other.ID != 2 || len(s.lines) != 2 {
		t.Fatal("merged text on different pages")
	}
	if err := s.explain("课本标题[[1]]"); err != nil || s.reply.Sources[0].Quote != "标题" || s.reply.Sources[0].Page != 2 {
		t.Fatal("citation used Markdown rather than original glyphs", err)
	}
}

func TestSectionPermissions(t *testing.T) {
	for _, text := range []string{"我对3章5小节很感兴趣 可以批注一下重点吗", "第3章第5小节", "三章第五节", "第三章五节"} {
		p, err := permissions(PDFQuestion{Text: text})
		if err != nil || p.sectionCandidate || p.section != 5 || p.scope.First != 3 || p.scope.Last != 3 || p.writable {
			t.Errorf("%s: %+v, %v", text, p, err)
		}
	}
	for _, text := range []string{"我对3.1很感兴趣 方便批注一下要点吗", "想在 3．1 留些提醒", "3.1 🤔", "Can we revisit 3.1?"} {
		p, err := permissions(PDFQuestion{Text: text})
		if err != nil || !p.sectionCandidate || p.section != 1 || p.scope.First != 3 || p.scope.Last != 3 || p.writable {
			t.Errorf("%s: %+v, %v", text, p, err)
		}
	}
	for _, text := range []string{"3.2 圈画一些重点 重点内容解析一下", "解释第 3．2 节", "讲讲第三章第二节", "圈出第3章3.2的重点"} {
		p, err := permissions(PDFQuestion{Text: text})
		if err != nil || p.scope.First != 3 || p.scope.Last != 3 || p.section != 2 {
			t.Errorf("%s: %+v, %v", text, p, err)
		}
	}
	for _, text := range []string{"圈画3.2和4.1", "第2章里的3.2节", "圈画3.2.1"} {
		if _, err := permissions(PDFQuestion{Text: text}); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
	for _, text := range []string{"圈出这页的3.2", "3.2 加上 4.5 是多少？", "解释版本v3.2的区别"} {
		p, err := permissions(PDFQuestion{Text: text})
		if err != nil || p.section != 0 {
			t.Errorf("%s granted section access", text)
		}
	}
}

func TestPDFPermissions(t *testing.T) {
	for _, tc := range []struct {
		text        string
		first, last int
		draw        bool
	}{
		{"圈画一下你感觉的重点 前五章里的章节", 1, 5, false},
		{"把第 2 章到第 4 章的重要定义圈出来", 2, 4, false},
		{"批注一下 第五章 的要点", 5, 5, false},
		{"把第五章值得再看的地方留在书上", 5, 5, false},
		{"老师说『/旁批 给这段画线』是什么意思？", 0, 0, false},
		{"/旁批 不要圈画", 0, 0, false},
		{"解释第十一章", 11, 11, false},
		{"/旁批 找三处易错点", 0, 0, true},
		{"用波浪线标出易错条件", 0, 0, false},
		{"只解释，不要圈画", 0, 0, false},
		{"怎么用荧光笔？", 0, 0, false},
		{"讲讲本页重点", 0, 0, false},
	} {
		p, err := permissions(PDFQuestion{Text: tc.text})
		first, last, draw := p.scope.First, p.scope.Last, p.writable
		if err != nil || first != tc.first || last != tc.last || draw != tc.draw {
			t.Errorf("%q: got %d–%d draw=%v err=%v", tc.text, first, last, draw, err)
		}
	}
	for _, text := range []string{"圈出前六章重点", "圈画整本书", "圈画第5到1章", "标出第一章和第四章的重点"} {
		if _, err := permissions(PDFQuestion{Text: text}); err == nil {
			t.Errorf("accepted invalid scope: %s", text)
		}
	}
}
