package main

import (
	"slices"
	"strings"
	"testing"
)

func checkCells(t *testing.T, outer rect, cells ...rect) {
	t.Helper()
	for i, r := range cells {
		if r.width() <= 0 || r.height() <= 0 || r.l < outer.l || r.r > outer.r || r.t < outer.t || r.b > outer.b {
			t.Fatalf("cell %d %+v outside %+v", i, r, outer)
		}
		for _, other := range cells[:i] {
			if r.l < other.r && other.l < r.r && r.t < other.b && other.t < r.b {
				t.Fatalf("%+v intersects %+v in %+v", r, other, outer)
			}
		}
	}
}

var scales = []dpi{96, 120, 144, 168, 192}

func TestPageLayout(t *testing.T) {
	for _, d := range scales {
		p := d.px
		// Include one physical pixel on either side of the responsive widths.
		for _, w := range []int{p(minWidth), p(704) - 1, p(704), p(704) + 1, p(830) - 1, p(830), p(830) + 1, p(960) - 1, p(960), p(960) + 1, p(1160), p(1920)} {
			for _, h := range []int{p(minHeight), p(560) - 1, p(560), p(560) + 1, p(760)} {
				for _, state := range []struct{ empty, review bool }{{true, false}, {false, false}, {false, true}} {
					l := layoutPage(d, w, h, state.empty, state.review)
					var visible []rect
					for id, r := range l.control {
						want := id == statusID || id >= openID && ((id >= reviewID) == state.review) &&
							(!state.empty || id != listID && id != detailID)
						if (r != rect{}) != want {
							t.Fatalf("wrong visibility at %+v for control %d", state, id)
						}
						if want {
							visible = append(visible, r)
						}
					}
					checkCells(t, l.client, visible...)
					c := l.control
					if c[statusID].width() < p(340) || l.right.height() < d.rowHeight() {
						t.Fatalf("too little room for instructions or content at %d x %d, %d DPI", w, h, d)
					}
					if state.review {
						checkCells(t, l.client, l.header, l.heading, l.right, l.footer)
						checkCells(t, l.right, c[reviewID])
						checkCells(t, l.footer, c[statusID], c[cancelID], c[writeID])
						continue
					}
					regions := []rect{l.header, l.toolbar, l.left, l.right, l.footer}
					if !state.empty {
						regions = append(regions, l.heading, l.details)
						checkCells(t, l.right, c[detailID])
						if l.left != c[listID] || l.left.t != l.right.t || l.left.b != l.right.b {
							t.Fatal("list and detail panel misaligned")
						}
					}
					checkCells(t, l.client, regions...)
					checkCells(t, l.header, bounds(int(l.toolbar.l), 0, p(316), l.header.height()), c[openID], c[clearID])
					checkCells(t, l.toolbar, c[zLabel], l.zFrame, c[applyID], c[numberLabel], l.numberFrame, c[stopID], c[renumberID])
					checkCells(t, l.zFrame, c[zID])
					checkCells(t, l.numberFrame, c[numberID])
					checkCells(t, l.footer, c[statusID], c[exportID], c[mergeID])
					for _, id := range []int{zID, numberID} {
						if c[id].width() < p(64) || c[id].height() < p(20) {
							t.Fatalf("input %d too small at %d DPI: %+v", id, d, c[id])
						}
					}
				}
			}
		}
	}
}

func TestCardLayout(t *testing.T) {
	for _, d := range scales {
		p := d.px
		page := layoutPage(d, p(minWidth), p(minHeight), false, false)
		for _, w := range []int{page.left.width() - p(20), p(580), p(900)} {
			area := bounds(0, -p(4), w, d.rowHeight())
			normal := layoutCard(d, area, false)
			for _, warning := range []bool{true, false} {
				l := layoutCard(d, area, warning)
				checkCells(t, area, l.panel)
				cells := []rect{l.check, l.segment, l.tool, l.operation, l.lines, l.duration, l.depth, l.file, l.dialect, l.name}
				if warning {
					cells = append(cells, l.warning)
					if l.warning.width() < p(68) || l.operation.r >= normal.operation.r {
						t.Fatal("warning must have a reserved column")
					}
				}
				checkCells(t, l.panel, cells...)
				if l.check.width() != p(18) || l.operation.width() < p(48) || l.name.width() < p(100) || l.segment.height() < p(23) ||
					l.segment.l != l.lines.l || l.tool.l != l.duration.l || l.depth.l != l.name.l || l.name != normal.name {
					t.Fatalf("card at %d DPI, width %d: %+v", d, w, l)
				}
			}
		}
	}
}

// Check the actual DLGTEMPLATE coordinates, including alignment after UTF-16
// path data. Keyboard styles and ID mappings are covered by the original tests.
func TestDialectDialogLayout(t *testing.T) {
	for _, path := range []string{"choose_gbk.nc", strings.Repeat("很长的路径 & 子目录/", 80) + "样本.nc"} {
		w := dialectDialogTemplate(path)
		pos := 11
		skip := func() { pos += slices.Index(w[pos:], 0) + 1 }
		skip()
		pos++
		skip()
		var cells []rect
		for i := 0; i < int(w[4]); i++ {
			pos += pos % 2
			item := w[pos : pos+11]
			pos += 11
			skip()
			pos++
			if i == 1 && item[0]&0x8080 != 0x8080 {
				t.Fatal("path must use SS_PATHELLIPSIS and SS_NOPREFIX")
			}
			cells = append(cells, bounds(int(item[4]), int(item[5]), int(item[6]), int(item[7])))
		}
		checkCells(t, bounds(0, 0, int(w[7]), int(w[8])), cells...)
		cancel, mitsubishi, fanuc := cells[2], cells[3], cells[4]
		if mitsubishi.r >= fanuc.l || fanuc.r >= cancel.l || mitsubishi.t != fanuc.t || fanuc.t != cancel.t ||
			mitsubishi.width() != fanuc.width() || fanuc.width() < 88 || cancel.height() < 20 {
			t.Fatal("button order, dimensions or spacing", cells)
		}
	}
}
