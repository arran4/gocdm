package dashboard

import (
	"fmt"
	"testing"
)

func TestPackNoOverlapAndOverflow(t *testing.T) {
	for _, mode := range []Mode{BestFit, Compact} {
		for w := 20; w <= 160; w += 7 {
			for h := 10; h <= 50; h += 4 {
				bounds := Rect{W: w, H: h}
				cw, ch := min(w, 60), min(h, 10)
				control := Rect{X: (w - cw) / 2, Y: (h - ch) / 2, W: cw, H: ch}
				var panels []Panel
				for i := 0; i < 14; i++ {
					panels = append(panels, Panel{Key: fmt.Sprint(i), Title: "Metric", Lines: []string{"one"}, Width: 12 + i%3*5, Height: 3 + i%4})
				}
				placed, overflow := Pack(bounds, control, panels, mode)
				if len(placed)+len(overflow) != len(panels) {
					t.Fatal("lost panel")
				}
				seen := map[string]bool{}
				for i, p := range placed {
					r := p.Rect
					if seen[p.Panel.Key] || r.Overlaps(control) || r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
						t.Fatalf("invalid %s %dx%d: %+v", mode, w, h, p)
					}
					seen[p.Panel.Key] = true
					for _, other := range placed[:i] {
						if r.Overlaps(other.Rect) {
							t.Fatalf("overlap %v %v", p, other)
						}
					}
				}
			}
		}
	}
}
func TestBestFitUsesOppositeSides(t *testing.T) {
	p := []Panel{{Key: "a", Title: "A", Lines: []string{"a"}, Width: 20, Height: 4}, {Key: "b", Title: "B", Lines: []string{"b"}, Width: 20, Height: 4}, {Key: "c", Title: "C", Lines: []string{"c"}, Width: 20, Height: 4}, {Key: "d", Title: "D", Lines: []string{"d"}, Width: 20, Height: 4}}
	placed, overflow := Pack(Rect{W: 120, H: 40}, Rect{X: 30, Y: 15, W: 60, H: 10}, p, BestFit)
	if len(overflow) != 0 || len(placed) != 4 {
		t.Fatal("unexpected overflow")
	}
	if placed[0].Rect.Y >= 15 || placed[1].Rect.Y < 25 || placed[2].Rect.X >= 30 || placed[3].Rect.X < 90 {
		t.Fatalf("not spread over four bands: %+v", placed)
	}
}
