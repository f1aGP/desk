package reading

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"desk/internal/domain"
)

// Reference is an address into one version of the original PDF, not a model
// response or a drawing. The ordinal matches the order displayed to the student.
type Reference struct {
	Index   int        `json:"index"`
	Page    int        `json:"page"`
	Chapter int        `json:"chapter,omitempty"`
	Quote   string     `json:"quote"`
	Rect    [4]float64 `json:"rect"`
	Note    string     `json:"note,omitempty"`
	// Only populated on pending annotations, never used to authorize a write.
	Kind  string `json:"kind,omitempty"`
	Color string `json:"color,omitempty"`
	batch int64
}

func (d *Document) SaveSourcesTx(ctx context.Context, tx *sql.Tx, refs []Reference) error {
	return d.saveReferences(ctx, tx, "sources", refs)
}

func (d *Document) saveReferences(ctx context.Context, tx *sql.Tx, kind string, refs []Reference) error {
	if len(refs) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pdf_references WHERE material_id=? AND kind=?`, d.id, kind); err != nil {
		return err
	}
	for i, ref := range refs {
		ref.Index = i + 1
		data, err := json.Marshal(ref)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO pdf_references(material_id,kind,ordinal,batch_id,data) VALUES(?,?,?,NULLIF(?,0),?)`, d.id, kind, i+1, ref.batch, string(data))
		if err != nil {
			return err
		}
	}
	return nil
}

// Recall rechecks both the text and glyph location. An undo removes its
// reference via the batch foreign key; never renumber the surviving entries.
func (d *Document) Recall(ctx context.Context, annotations bool, index int) ([]InkLine, error) {
	kind := "sources"
	if annotations {
		kind = "annotations"
	}
	rows, err := d.store.db.QueryContext(ctx, `SELECT data FROM pdf_references WHERE material_id=? AND kind=? AND (?=0 OR ordinal=?) ORDER BY ordinal LIMIT 15`, d.id, kind, index, index)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []Reference
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var ref Reference
		if err := json.Unmarshal([]byte(raw), &ref); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return nil, domain.InvalidInput("没有对应的上次出处或旁批，可能已撤销。请指定原文。")
	}
	return d.Recheck(ctx, refs, index > 0)
}

// Recheck persisted references against the original glyphs, never client geometry.
func (d *Document) Recheck(ctx context.Context, refs []Reference, nearby bool) ([]InkLine, error) {
	pages := make(map[int][]InkLine)
	var result []InkLine
	for _, ref := range refs {
		lines, loaded := pages[ref.Page]
		if !loaded {
			var err error
			lines, err = d.InkLines(ctx, ref.Page)
			if err != nil {
				return nil, err
			}
			pages[ref.Page] = lines
		}
		found := false
		for i, l := range lines {
			rect, ok := l.Locate(ref.Quote)
			if !ok || rect != ref.Rect {
				continue
			}
			// Keep the full line locally so the selected phrase can be underlined
			// without changing its geometry. Only expose the anchored phrase by default.
			pos := len([]rune(strings.SplitN(l.Text, ref.Quote, 2)[0]))
			l.Boxes = l.Boxes[pos : pos+len([]rune(ref.Quote))]
			l.Text, l.Markdown = ref.Quote, "" // A recalled phrase never grants the whole Markdown line.
			l.Page, l.Chapter, l.Ordinal, l.Note = ref.Page, ref.Chapter, ref.Index, ref.Note
			if nearby {
				var nearby []string
				for _, line := range lines[max(0, i-1):min(len(lines), i+2)] {
					if line.ID != l.ID || line.Text != ref.Quote {
						nearby = append(nearby, line.Text)
					}
				}
				l.Context = strings.Join(nearby, "\n")
			}
			leader := InkMark{Rect: rect}
			leader.PlaceLeader(lines)
			l.LineEnd = leader.LineEnd
			result = append(result, l)
			found = true
			break
		}
		if !found {
			return nil, domain.InvalidInput("原文位置已变化，请重新选择教材中的文字。")
		}
	}
	return result, nil
}
