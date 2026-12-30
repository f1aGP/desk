package reading

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"desk/internal/domain"
)

// PinPlacement is a display position only. Page, selection and rects on the
// thread always describe the verified source, even for a drop on another page.
type PinPlacement struct {
	Page int     `json:"page"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// A pin is only a bookmark. The answer and its branches still belong to the
// book conversation, never to a selection conversation at the same glyphs.
func (d *Document) Pin(ctx context.Context, id int64, title string, refs []Reference, placement *PinPlacement) (*SelectionThread, error) {
	if len(refs) == 0 {
		return nil, domain.InvalidInput("这条回答没有可定位的教材出处。")
	}
	if placement != nil {
		_, pages := d.cachedOutline()
		if pages == 0 {
			if err := d.extract(ctx, &pages, 1, "page_count"); err != nil {
				return nil, err
			}
		}
		if placement.Page < 1 || int64(placement.Page) > pages || placement.X <= 0 || placement.X >= 1 || placement.Y <= 0 || placement.Y >= 1 {
			return nil, domain.InvalidInput("请把便签拖到书页内。")
		}
	}
	lines, err := d.Recheck(ctx, refs, false)
	if err != nil {
		return nil, err
	}
	pin, err := d.ThreadAnchor(lines[0].Page, lines[:1])
	if err != nil {
		return nil, err
	}
	if runes := []rune(title); len(runes) > 100 {
		title = string(runes[:100])
	}
	pin.MessageID, pin.Title, pin.Count = id, title, 1
	pin.Placement = placement
	raw, err := json.Marshal(pin)
	if err != nil {
		return nil, err
	}
	_, err = d.store.db.ExecContext(ctx, `INSERT INTO pdf_pins(message_id,material_id,version,data) VALUES(?,?,?,?)
		ON CONFLICT(message_id) DO UPDATE SET version=excluded.version,data=excluded.data`, id, d.id, pin.version, raw)
	return pin, err
}

func (d *Document) Unpin(ctx context.Context, id int64) error {
	_, err := d.store.db.ExecContext(ctx, `DELETE FROM pdf_pins WHERE material_id=? AND message_id=?`, d.id, id)
	return err
}

// Load exactly one parent turn. Neither the parent text nor coordinates are
// accepted from the browser. Reconstruct the selection from the original PDF.
func (d *Document) BranchSelection(ctx context.Context, id int64) (SelectionTurn, []InkLine, []byte, error) {
	var turn SelectionTurn
	version, err := d.studyVersion()
	if err != nil {
		return turn, nil, nil, err
	}
	var page int
	var text, coords string
	var raw []byte
	err = d.store.db.QueryRowContext(ctx, `SELECT t.page,t.selection,t.rects,r.question,r.answer,r.details
		FROM pdf_thread_turns r JOIN pdf_threads t ON t.id=r.thread_id WHERE t.material_id=? AND t.version=? AND r.id=?`, d.id, version, id).
		Scan(&page, &text, &coords, &turn.Question, &turn.Answer, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrMissing
	}
	if err != nil {
		return turn, nil, nil, err
	}
	if err := json.Unmarshal(raw, &turn.PDFTurnLinks); err != nil {
		return turn, nil, nil, err
	}
	lines, err := d.InkLines(ctx, page)
	if err != nil {
		return turn, nil, nil, err
	}
	lines, err = SelectInkLines(lines, text)
	if err != nil {
		return turn, nil, nil, err
	}
	for i := range lines {
		lines[i].Page = page
	}
	anchor, err := d.ThreadAnchor(page, lines)
	if err != nil {
		return turn, nil, nil, err
	}
	checked, err := json.Marshal(anchor.Rects)
	if err != nil || string(checked) != coords {
		return turn, nil, nil, domain.InvalidInput("选段已变化，请重新划选。")
	}
	return turn, lines, raw, nil
}

func (d *Document) UpdateSelectionLinks(ctx context.Context, id int64, before, after []byte) error {
	res, err := d.store.db.ExecContext(ctx, `UPDATE pdf_thread_turns SET details=? WHERE id=? AND details=?
		AND thread_id IN (SELECT id FROM pdf_threads WHERE material_id=?)`, after, id, before, d.id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return domain.InvalidInput("便签已变化，请重新打开。")
	}
	return nil
}

// CheckPin rejects detached and stale bookmarks even if the original chat survives.
func (d *Document) CheckPin(ctx context.Context, id int64) error {
	version, err := d.studyVersion()
	if err != nil {
		return err
	}
	var found int
	return d.store.db.QueryRowContext(ctx, "SELECT 1 FROM pdf_pins WHERE message_id=? AND material_id=? AND version=?", id, d.id, version).Scan(&found)
}

// LatestSelection attaches only the last exchange, with the same version and
// glyph checks as a branch from that turn.
func (d *Document) LatestSelection(ctx context.Context, threadID int64) (SelectionTurn, []InkLine, error) {
	var id int64
	err := d.store.db.QueryRowContext(ctx, `SELECT r.id FROM pdf_thread_turns r JOIN pdf_threads t ON t.id=r.thread_id
		WHERE t.material_id=? AND t.id=? ORDER BY r.id DESC LIMIT 1`, d.id, threadID).Scan(&id)
	if err != nil {
		return SelectionTurn{}, nil, err
	}
	turn, lines, _, err := d.BranchSelection(ctx, id)
	return turn, lines, err
}
