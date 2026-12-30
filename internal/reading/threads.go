package reading

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
)

// The page index includes selection conversations (ID) and bookmarks into
// ordinary chat (MessageID). Both bind to glyphs checked by the server.
type SelectionThread struct {
	ID        int64         `json:"id,omitempty"`
	MessageID int64         `json:"message_id,omitempty"`
	Placement *PinPlacement `json:"placement,omitempty"`
	Page      int           `json:"page"`
	Selection string        `json:"selection"`
	Title     string        `json:"title"`
	Rects     [][4]float64  `json:"rects"`
	Count     int           `json:"count"`
	version   string
}

type SelectionTurn struct {
	TurnID   int64  `json:"turn_id,omitempty"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	PDFTurnLinks
}

type Branch struct {
	Parent   int         `json:"parent"` // 0 = original answer, otherwise one-based index into the append-only slice.
	Focus    string      `json:"focus,omitempty"`
	Question string      `json:"question"`
	Answer   string      `json:"answer"`
	Sources  []Reference `json:"sources,omitempty"`
}

// A reply points back to the approved card; never copy its private cue into chat metadata.
type MemoryRef struct {
	CardID   int64 `json:"card_id"`
	Page     int   `json:"page"`
	Revision int   `json:"revision"`
}

// Keep links and executed steps, not copies of marks that can be undone.
type PDFTurnLinks struct {
	MemoryRef *MemoryRef  `json:"memory_ref,omitempty"`
	Branches  []Branch    `json:"branches,omitempty"`
	Sources   []Reference `json:"sources,omitempty"`
	BatchIDs  []int64     `json:"batch_ids,omitempty"`
	Steps     []string    `json:"steps,omitempty"`
}

func (d *Document) ThreadAnchor(page int, lines []InkLine) (*SelectionThread, error) {
	version, err := d.studyVersion()
	if err != nil {
		return nil, err
	}
	t := &SelectionThread{Page: page, version: version}
	parts := make([]string, len(lines))
	for i, line := range lines {
		parts[i] = line.Text
		rect, ok := line.Locate(line.Text)
		if !ok || line.Page != page {
			return nil, domain.InvalidInput("无法核对便签位置，请重新划选。")
		}
		t.Rects = append(t.Rects, rect)
	}
	if len(t.Rects) == 0 {
		return nil, domain.ErrMissing
	}
	t.Selection = strings.Join(parts, "\n")
	if utf8.RuneCountInString(t.Selection) > 600 {
		return nil, domain.InvalidInput("选段原文超过 600 字，请缩短选段。")
	}
	return t, nil
}

func (d *Document) Threads(ctx context.Context) ([]SelectionThread, error) {
	version, err := d.studyVersion()
	if err != nil {
		return nil, err
	}
	rows, err := d.store.db.QueryContext(ctx, `SELECT t.id,t.page,t.selection,t.title,t.rects,count(*) FROM pdf_threads t
		JOIN pdf_thread_turns r ON r.thread_id=t.id WHERE t.material_id=? AND t.version=? GROUP BY t.id ORDER BY max(r.id) DESC`, d.id, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SelectionThread{}
	for rows.Next() {
		var t SelectionThread
		var raw []byte
		if err := rows.Scan(&t.ID, &t.Page, &t.Selection, &t.Title, &raw, &t.Count); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &t.Rects); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	pins, err := d.store.db.QueryContext(ctx, `SELECT data FROM pdf_pins WHERE material_id=? AND version=? ORDER BY message_id DESC`, d.id, version)
	if err != nil {
		return nil, err
	}
	defer pins.Close()
	for pins.Next() {
		var raw []byte
		var pin SelectionThread
		if err := pins.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &pin); err != nil {
			return nil, err
		}
		result = append(result, pin)
	}
	return result, pins.Err()
}

// Full replay is local. Continuation uses only the last four turns, after
// matching the freshly verified page and rectangles to this book's note.
func (d *Document) ThreadTurns(ctx context.Context, id int64, anchor *SelectionThread) ([]SelectionTurn, error) {
	version, err := d.studyVersion()
	if err != nil {
		return nil, err
	}
	query := `SELECT r.id,r.question,r.answer,r.details FROM pdf_thread_turns r JOIN pdf_threads t ON t.id=r.thread_id
		WHERE t.material_id=? AND t.version=? AND t.id=?`
	args := []any{d.id, version, id}
	if anchor != nil {
		coords, err := json.Marshal(anchor.Rects)
		if err != nil {
			return nil, err
		}
		query += ` AND t.page=? AND t.selection=? AND t.rects=? ORDER BY r.id DESC LIMIT 4`
		args = append(args, anchor.Page, anchor.Selection, string(coords))
	} else {
		query += ` ORDER BY r.id`
	}
	rows, err := d.store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []SelectionTurn
	for rows.Next() {
		var turn SelectionTurn
		var raw []byte
		if err := rows.Scan(&turn.TurnID, &turn.Question, &turn.Answer, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &turn.PDFTurnLinks); err != nil {
			return nil, err
		}
		result = append(result, turn)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return nil, domain.InvalidInput("未找到这段原文的对话便签，请重新划选。")
	}
	if anchor != nil {
		slices.Reverse(result)
	}
	return result, nil
}

func (d *Document) SaveThreadTurn(ctx context.Context, t *SelectionThread, turn *SelectionTurn, batches []*InkBatch) error {
	version, err := d.studyVersion()
	if err != nil {
		return err
	}
	if version != t.version {
		return domain.InvalidInput("原文已变化，请重新划选。")
	}
	coords, err := json.Marshal(t.Rects)
	if err != nil {
		return err
	}
	tx, err := d.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	previous := t.ID
	err = tx.QueryRowContext(ctx, `INSERT INTO pdf_threads(material_id,version,page,selection,rects,title) VALUES(?,?,?,?,?,substr(?,1,100))
		ON CONFLICT(material_id,version,page,selection,rects) DO UPDATE SET title=title RETURNING id,title`,
		d.id, version, t.Page, t.Selection, string(coords), turn.Question).Scan(&t.ID, &t.Title)
	if err != nil {
		return err
	}
	if previous != 0 && previous != t.ID {
		return domain.InvalidInput("对话便签已删除，请重新划选。")
	}
	if len(batches) > 0 {
		if err := d.SaveInkTx(ctx, tx, batches...); err != nil {
			return err
		}
		for _, b := range batches {
			turn.BatchIDs = append(turn.BatchIDs, b.ID)
		}
	}
	details, err := json.Marshal(turn.PDFTurnLinks)
	if err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `INSERT INTO pdf_thread_turns(thread_id,question,answer,details) VALUES(?,?,?,?) RETURNING id`, t.ID, turn.Question, turn.Answer, details).Scan(&turn.TurnID); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pdf_thread_turns WHERE thread_id=?`, t.ID).Scan(&t.Count); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *Document) DeleteThread(ctx context.Context, id int64) error {
	_, err := d.store.db.ExecContext(ctx, `DELETE FROM pdf_threads WHERE material_id=? AND id=?`, d.id, id)
	return err
}
