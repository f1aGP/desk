package agent

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"desk/internal/reading"
)

func TestDirectoryInkOnlyUsesVerifiedRows(t *testing.T) {
	lines := []reading.InkLine{{ID: 1, Page: 2, Chapter: 1, Text: "甲", Boxes: [][4]float64{{0, 0, .1, .1}}}}
	valid := `{"marks":[{"line_id":1}]}`
	if _, err := resolveInkPlan(lines, []string{valid}, 3, false); err == nil {
		t.Fatal("title shortcut used for body text")
	}
	for _, second := range []string{`{"marks":[{"line_id":2}]}`, `{"marks":[{"line_id":1,"rect":[0,0,1,1]}]}`, `{"marks":[{"line_id":1,"page":4}]}`} {
		if _, err := resolveInkPlan(lines, []string{valid, second}, 3, true); err == nil {
			t.Fatal("accepted unverified tool request")
		}
	}
	if _, err := resolveInkPlan(lines, []string{valid, valid}, 1, true); err == nil {
		t.Fatal("parallel tools bypassed total limit")
	}
}

func TestCoachUsesVerifiedTarget(t *testing.T) {
	plain := "按书上的原句圈画，即使标点不同也不能随意改写。"
	line := reading.InkLine{Text: plain + strings.Repeat("字", 50), Page: 4}
	for i := range []rune(line.Text) {
		line.Boxes = append(line.Boxes, [4]float64{float64(i) / 100, 0, float64(i+1) / 100, .1})
	}
	s := pdfSession{remaining: 24000}
	out := s.register([]reading.InkLine{line})
	if len(out) != 1 || out[0].Target != plain || out[0].Whole {
		t.Fatal("missing preverified span", out)
	}
	tool := s.writeTool()
	if !json.Valid(tool) || !strings.Contains(string(tool), `"maxItems":6`) || !strings.Contains(string(tool), `"enum":[1]`) {
		t.Fatal("missing scope-specific tool limit")
	}
	if err := s.draw([]string{`{"marks":[{"line_id":1,"explanation":"一句话"}]}`}, false); err != nil || s.reply.Batches[0].Marks[0].Quote != plain {
		t.Fatal(err)
	}
	if _, err := resolveInkPlan(s.lines, []string{`{"marks":[{"line_id":1,"quote":"改写后的句子"}]}`}, 6, false); !errors.Is(err, ErrInkNoMatch) {
		t.Fatal("overrode invalid explicit quote")
	}
}

func TestInkRejectsUngroundedActions(t *testing.T) {
	lines := []reading.InkLine{{ID: 1, Text: "一二一", Boxes: [][4]float64{{0, 0, .2, .1}, {.2, 0, .3, .1}, {.3, 0, .4, .1}}}}
	for _, action := range []string{
		`{"line_id":2,"quote":"二","kind":"circle","color":"blue"}`,
		`{"line_id":1,"quote":"三","kind":"circle","color":"blue"}`,
		`{"line_id":1,"quote":"一","kind":"circle","color":"blue"}`,
		`{"line_id":1,"quote":"二","kind":"circle","color":"blue","rect":[0,0,1,1]}`,
		`{"line_id":1,"quote":"二","kind":"html","color":"blue"}`,
		`{"line_id":1,"quote":"二","kind":"circle","color":"url(external)"}`,
	} {
		if _, err := resolveInk(lines, `{"marks":[`+action+`]}`); !errors.Is(err, ErrInkFailed) {
			t.Errorf("accepted %s", action)
		}
	}
	if marks, err := resolveInk(lines, `{"marks":[]}`); err != nil || len(marks) != 0 {
		t.Fatalf("empty result: %v %v", marks, err)
	}
}
