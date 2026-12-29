package dashboard

import "strings"

type Rect struct{ X, Y, W, H int }

func (a Rect) Overlaps(b Rect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 && a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

type Panel struct {
	Key, Title    string
	Lines         []string
	Width, Height int
}
type Placement struct {
	Panel Panel
	Rect  Rect
}
type row struct {
	panels        []Panel
	width, height int
}
type band struct {
	rect   Rect
	rows   []row
	height int
}

// Pack allocates panels only in the four disjoint regions outside the active
// control. Best-fit balances region occupancy and distributes unused space;
// compact packs from the leading edge. Panels that cannot fit are returned.
func Pack(bounds, control Rect, panels []Panel, mode Mode) ([]Placement, []Panel) {
	bands := []band{
		{rect: Rect{bounds.X, bounds.Y, bounds.W, max(0, control.Y-bounds.Y)}},
		{rect: Rect{bounds.X, control.Y + control.H, bounds.W, max(0, bounds.Y+bounds.H-control.Y-control.H)}},
		{rect: Rect{bounds.X, control.Y, max(0, control.X-bounds.X), control.H}},
		{rect: Rect{control.X + control.W, control.Y, max(0, bounds.X+bounds.W-control.X-control.W), control.H}},
	}
	const gap = 1
	var overflow []Panel
	for _, p := range panels {
		if len(p.Lines) == 0 {
			continue
		}
		pick := -1
		best := 2.0
		for i, b := range bands {
			if p.Width <= 0 || p.Height <= 0 || p.Width+2*gap > b.rect.W {
				continue
			}
			h := p.Height
			if n := len(b.rows); n > 0 {
				r := b.rows[n-1]
				if r.width+gap+p.Width+2*gap <= b.rect.W {
					h = max(0, p.Height-r.height)
				} else {
					h += gap
				}
			}
			if b.height+h+2*gap > b.rect.H {
				continue
			}
			used := 0
			for _, r := range b.rows {
				used += r.width * r.height
			}
			score := float64(used) / float64(b.rect.W*b.rect.H)
			if mode == Compact {
				score = float64(i)
			}
			if pick < 0 || score < best {
				pick = i
				best = score
			}
		}
		if pick < 0 {
			overflow = append(overflow, p)
			continue
		}
		b := &bands[pick]
		if n := len(b.rows); n > 0 && b.rows[n-1].width+gap+p.Width+2*gap <= b.rect.W {
			r := &b.rows[n-1]
			r.panels = append(r.panels, p)
			r.width += gap + p.Width
			b.height += max(0, p.Height-r.height)
			r.height = max(r.height, p.Height)
		} else {
			if len(b.rows) > 0 {
				b.height += gap
			}
			b.rows = append(b.rows, row{panels: []Panel{p}, width: p.Width, height: p.Height})
			b.height += p.Height
		}
	}
	var placed []Placement
	for _, b := range bands {
		y := b.rect.Y + gap
		for ri, r := range b.rows {
			x := b.rect.X + gap
			if mode != Compact {
				y = b.rect.Y + gap + (b.rect.H-b.height-2*gap)*(ri+1)/(len(b.rows)+1)
				for i := 0; i < ri; i++ {
					y += b.rows[i].height + gap
				}
			}
			for pi, p := range r.panels {
				px := x
				if mode != Compact {
					px += (b.rect.W - r.width - 2*gap) * (pi + 1) / (len(r.panels) + 1)
				}
				py := y
				if mode != Compact {
					py += (r.height - p.Height) / 2
				}
				placed = append(placed, Placement{Panel: p, Rect: Rect{px, py, p.Width, p.Height}})
				x += p.Width + gap
			}
			if mode == Compact {
				y += r.height + gap
			}
		}
	}
	return placed, overflow
}

func (p Panel) Text() string { return strings.Join(p.Lines, "\n") }
