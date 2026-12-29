package reading

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"

	"desk/internal/domain"
)

func (d *Document) Open() (*os.File, error) {
	return os.Open(d.path)
}

func (block PDFBlock) readingRect() [4]float64 {
	if block.ReadingRect != nil {
		return *block.ReadingRect
	}
	return block.Rect
}

func (d *Document) blocks(page int) ([]PDFBlock, error) {
	if page < 1 {
		return nil, domain.InvalidInput("无效 PDF 页码")
	}
	file, err := os.Open(filepath.Join(d.path+".parsed", "blocks", fmt.Sprintf("%d.json", page)))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var blocks []PDFBlock
	err = json.NewDecoder(io.LimitReader(file, 16<<20)).Decode(&blocks)
	return blocks, err
}

// NearbyPDFBlocks returns the selected block and at most one neighbour on
// either side in the same column. It never searches outside the anchored page.
func NearbyPDFBlocks(blocks []PDFBlock, id int) ([]PDFBlock, error) {
	for _, center := range blocks {
		if center.ID != id {
			continue
		}
		selected := center.readingRect()
		x0, x1 := selected[0], selected[2]
		middle := (selected[1] + selected[3]) / 2
		result := []PDFBlock{center}
		var nearest [2]PDFBlock
		distance := [2]float64{.24, .24}
		for _, block := range blocks {
			r := block.readingRect()
			overlap := math.Min(x1, r[2]) - math.Max(x0, r[0])
			if block.ID == id || overlap <= .35*math.Min(x1-x0, r[2]-r[0]) {
				continue
			}
			delta := (r[1]+r[3])/2 - middle
			side, gap := 1, math.Max(0, r[1]-selected[3])
			if delta < 0 {
				side, gap = 0, math.Max(0, selected[1]-r[3])
			}
			if delta != 0 && gap < distance[side] {
				distance[side], nearest[side] = gap, block
			}
		}
		for _, block := range nearest {
			if block.ID != 0 {
				result = append(result, block)
			}
		}
		sort.SliceStable(result, func(i, j int) bool { return result[i].readingRect()[1] < result[j].readingRect()[1] })
		for i := range result {
			result[i].ReadingRect = nil
		}
		return result, nil
	}
	return nil, domain.ErrMissing
}
