package main

import (
	"slices"
	"testing"

	"ktorium/motion"
)

func TestPaperPaintBoundsPreservesNestedPaintOrder(t *testing.T) {
	spans := []paperPaintSpan{{10, 120}, {15, 25}, {30, 50}, {40, 48}, {72, 93}, {110, 119}, {200, 250}}
	var bounds paperPaintBounds
	bounds.build(len(spans), func(i int) paperPaintSpan { return spans[i] })
	for _, window := range []paperPaintSpan{{0, 9}, {37, 41}, {43, 46}, {81, 200}, {240, 260}, {260, 280}} {
		var want []int
		for i, span := range spans {
			if span.bottom >= window.top && span.top <= window.bottom {
				want = append(want, i)
			}
		}
		if got := slices.Collect(bounds.intersecting(window.top, window.bottom)); !slices.Equal(got, want) {
			t.Fatalf("paint order in %+v = %v, want %v", window, got, want)
		}
	}
}

func TestPaperViewportKeepsEdgeRowsAndFlowSlides(t *testing.T) {
	p := paper{
		rows: []*paperRow{
			{y: 0, heightSpring: motion.Spring{Value: 15}},
			{y: 15, heightSpring: motion.Spring{Value: 22}},
			{y: 37, heightSpring: motion.Spring{Value: 100}},
			{y: 137, heightSpring: motion.Spring{Value: 20}},
			{y: 157, heightSpring: motion.Spring{Value: 90}},
		},
	}
	check := func(coord, top, bottom float32) {
		t.Helper()
		filter := func(rows []*paperRow) []*paperRow {
			var visible []*paperRow
			for _, row := range rows {
				y, h := coord+row.y, float32(row.heightSpring.Value)
				if h > 0 && y+h >= top && y <= bottom {
					visible = append(visible, row)
				}
			}
			return visible
		}
		if got, want := filter(p.rowsInViewport(coord, top, bottom)), filter(p.rows); !slices.Equal(got, want) {
			t.Fatalf("paint rows at (%v, %v) with offset %v = %v, want %v", top, bottom, coord, got, want)
		}
	}
	check(-9, 28, 128)
	check(-100, 1, 2)
	check(-20, 10, 11)
	check(0, 260, 300)
	p.rowsSliding = true
	p.rows[4].y = 18
	check(-10, 10, 17)
}
