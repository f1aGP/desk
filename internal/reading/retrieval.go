package reading

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
)

// Related combines a query and a few alternate textbook terms. Only the
// server can supply the book grant or a verified selection's physical bounds.
func (d *Document) Related(ctx context.Context, page int, scope ChapterRange, book bool, queries []string, selected []InkLine) ([]InkLine, error) {
	if page < 1 || len(queries) == 0 || len(queries) > 5 || scope.Contents || scope.First < 0 || scope.Last < scope.First || scope.Last > 99 || scope.Last-scope.First >= 5 || scope.First == 0 && scope.Last != 0 || book && scope.First != 0 {
		return nil, domain.InvalidInput("无效的关联检索范围")
	}
	for _, q := range queries {
		if strings.TrimSpace(q) == "" || utf8.RuneCountInString(q) > 100 || strings.ContainsRune(q, 0) {
			return nil, domain.InvalidInput("无效的关联检索词")
		}
	}
	in := map[string]any{"queries": queries, "book": book}
	if len(selected) > 0 {
		first, last := selected[0], selected[len(selected)-1]
		if book || scope.First != 0 || first.Page != page || last.Page != page || first.OriginalID < 1 || last.OriginalID < first.OriginalID {
			return nil, domain.InvalidInput("无法核对疑问位置")
		}
		in["anchor"] = map[string]any{"first": first.OriginalID, "last": last.OriginalID, "y": first.Y}
	}
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	rows, err := d.extractLines(ctx, page, strconv.Itoa(scope.First), strconv.Itoa(scope.Last), "ranked", string(data))
	if err != nil {
		return nil, err
	}
	if len(rows) > 15 || book && len(rows) > 10 {
		return nil, domain.InvalidInput("关联检索超出上限")
	}
	for _, r := range rows {
		if r.Page < 1 || scope.First > 0 && (r.Chapter < scope.First || r.Chapter > scope.Last) {
			return nil, domain.InvalidInput("关联检索超出指定章节")
		}
	}
	return rows, nil
}
