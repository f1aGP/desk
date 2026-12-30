package reading

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
)

// Heading is navigation metadata. It is not proof of a quote or permission to draw.
type Heading struct {
	Chapter int     `json:"chapter"`
	Section int     `json:"section,omitempty"`
	Page    int     `json:"page"`
	Top     float64 `json:"top"`
	Text    string  `json:"text"`
}

func (d *Document) Outline(ctx context.Context) ([]Heading, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if headings, pages := d.cachedOutline(); pages > 0 {
		return headings, nil
	}
	var headings []Heading
	err := d.extract(ctx, &headings, 1, "index")
	return headings, err
}

// HeadingLines verifies each indexed heading against the corresponding page evidence.
func (d *Document) HeadingLines(ctx context.Context, page int, scope ChapterRange) ([]InkLine, error) {
	if scope.First < 0 || scope.Last < scope.First || scope.Last > 99 || scope.Last-scope.First >= 5 || (scope.First == 0 && scope.Last != 0) || scope.Contents {
		return nil, domain.InvalidInput("无效的目录范围")
	}
	lines, err := d.extractLines(ctx, page, strconv.Itoa(scope.First), strconv.Itoa(scope.Last), "outline")
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		if l.Page < 1 || l.Chapter < 1 || (scope.First > 0 && (l.Chapter < scope.First || l.Chapter > scope.Last)) {
			return nil, domain.InvalidInput("目录超出指定范围")
		}
	}
	return lines, nil
}

// SearchBook is for explicitly authorized book-wide search only. A match is a
// bounded source line with local context, not a copy of the text index.
func (d *Document) SearchBook(ctx context.Context, page int, query string) ([]InkLine, error) {
	q := strings.Join(strings.Fields(query), "")
	if n := utf8.RuneCountInString(q); n < 2 || n > 80 || strings.ContainsRune(q, 0) {
		return nil, domain.InvalidInput("全书检索请用 2–80 字的关键词。")
	}
	lines, err := d.extractLines(ctx, page, "book", q)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, domain.InvalidInput("没有匹配的原文。")
	}
	if len(lines) > 10 {
		return nil, domain.InvalidInput("检索结果超出上限。")
	}
	return lines, nil
}
