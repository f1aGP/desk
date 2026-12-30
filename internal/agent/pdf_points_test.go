package agent

import (
	"errors"
	"strings"
	"testing"

	"desk/internal/reading"
)

func TestResolvePoints(t *testing.T) {
	lines := []reading.InkLine{
		{Text: "甲", Boxes: [][4]float64{{.1, .2, .3, .4}}},
		{Text: "乙", Boxes: [][4]float64{{.1, .5, .2, .6}}},
	}
	const output = `{"groups":[{"title":"标题","points":[{"start":1,"end":2,"point":"要点","detail":"说明"}]}]}`
	points, err := resolvePoints(lines, output)
	if err != nil || len(points) != 1 || len(points[0].Rects) != 2 || points[0].Rects[1] != lines[1].Boxes[0] {
		t.Fatalf("%+v %v", points, err)
	}
	for _, bad := range []string{
		strings.Replace(output, `"end":2`, `"end":3`, 1),
		strings.Replace(output, `"start":1`, `"start":0`, 1),
		strings.Replace(output, `"start":1`, `"rect":[],"start":1`, 1),
		strings.Replace(output, `要点`, strings.Repeat("甲", 37), 1),
		strings.Replace(output, `说明`, ` `, 1),
		output + `{}`,
	} {
		if marks, err := resolvePoints(lines, bad); !errors.Is(err, ErrPoints) || marks != nil {
			t.Fatal(bad, marks, err)
		}
	}
	lines[1].Boxes = nil
	if marks, err := resolvePoints(lines, output); !errors.Is(err, ErrPoints) || marks != nil {
		t.Fatal(marks, err)
	}
}
