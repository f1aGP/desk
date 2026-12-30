package reading

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"unicode/utf8"
)

// Both index formats carry the PDF size, nanosecond timestamp and page count.
func (d *Document) cachedOutline() ([]Heading, int64) {
	info, err := os.Stat(d.path)
	if err != nil {
		return nil, 0
	}
	raw, err := os.ReadFile(filepath.Join(d.path+".parsed", "index.json"))
	if os.IsNotExist(err) {
		raw, err = os.ReadFile(d.path + ".desk-index-v1.json")
	}
	var index struct {
		Stamp   [3]int64
		Entries []Heading
	}
	if err != nil || json.Unmarshal(raw, &index) != nil || index.Entries == nil ||
		index.Stamp[0] != info.Size() || index.Stamp[1] != info.ModTime().UnixNano() || index.Stamp[2] <= 0 {
		return nil, 0
	}
	return index.Entries, index.Stamp[2]
}

// Page reads, selection validation and reference replay don't need a Python
// process on cache hits. The worker rebuilds missing or stale pages atomically.
type pageCache struct {
	Stamp     [2]int64  `json:"stamp"`
	Page      int       `json:"page"`
	Lines     []InkLine `json:"lines"`
	Truncated bool      `json:"truncated"`
}

func (d *Document) cachedPage(page int) (pageCache, bool) {
	var data pageCache
	info, err := os.Stat(d.path)
	if err != nil || page < 1 {
		return data, false
	}
	path := filepath.Join(d.path+".parsed", "evidence-v1", strconv.Itoa(page)+".json")
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &data) != nil || data.Page != page || data.Lines == nil ||
		data.Stamp != [2]int64{info.Size(), info.ModTime().UnixNano()} || len(data.Lines) > 320 {
		return data, false
	}
	for i, row := range data.Lines {
		if row.ID != i+1 || len(row.Boxes) == 0 || len(row.Boxes) != utf8.RuneCountInString(row.Text) {
			return data, false
		}
	}
	return data, true
}
