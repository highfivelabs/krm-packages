// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// The layout: StackTemplates side by side, each holding its StackInstances,
// each holding its Components in columns, producers first. Arrows never
// cross a box: an edge inside a StackInstance runs in the gutter right of a
// column (and, between columns, a corridor above them), and one that leaves
// it runs in the gutter left of the first column and a corridor above every
// template. Everything is computed
// from sorted input in whole pixels, so the same diagram is placed the same
// way every time.

type drawShape struct {
	ID     string
	X, Y   int
	W, H   int
	Stroke string
	Fill   string
	Dashed bool
	Weight int
	Groups []string // innermost first
	Data   map[string]any
}

type drawLabel struct {
	ID     string
	X, Y   int
	Text   string // one line
	Size   int
	Color  string
	Groups []string
	Data   map[string]any
	// In is the box the label is in, "" for one in no box. Excalidraw binds
	// one text to a box, so a box's labels are one text there.
	In string
}

type drawArrow struct {
	ID       string
	Points   [][2]int
	Stroke   string
	Dashed   bool
	Weight   int
	From, To string // shape IDs
	Data     map[string]any
}

type layout struct {
	W, H   int
	Shapes []*drawShape
	Labels []*drawLabel
	Arrows []*drawArrow
}

const (
	sizeTitle, sizeHead, sizeBody, sizeSmall = 24, 17, 13, 11
	pad                                      = 12
	lane                                     = 14
	portGap                                  = 16
	gap                                      = 24
	maxColumn                                = 2400
	minCompW                                 = 260

	ink      = "#1e1e1e"
	muted    = "#495057"
	blue     = "#1971c2"
	violet   = "#6741d9"
	external = "#e8590c"
	red      = "#e03131"
	green    = "#2f9e44"
)

// textW is a generous estimate of a line's width, so text fits its box in
// Excalidraw's hand-drawn font and in the SVG's fallbacks.
func textW(s string, size int) int { return utf8.RuneCountInString(s) * size * 62 / 100 }

func lineH(size int) int { return size * 3 / 2 }

type textLine struct {
	key, text, color string
	size             int
}

type dBox struct {
	c        *DiagramComponent
	head     []textLine
	res      []*DiagramResource
	w, h     int
	x, y     int
	inPorts  []*DiagramEdge // external edges, left side
	rgtPorts []*DiagramEdge // edges inside the instance, right side
}

// maxLiveID keeps a long live ID's end, which tells it apart; the whole of
// it is in the element's customData.
const maxLiveID = 60

func resourceText(r *DiagramResource) string {
	t := r.Name
	if id := []rune(r.LiveID); len(id) > maxLiveID {
		t += " = …" + string(id[len(id)-maxLiveID:])
	} else if len(id) > 0 {
		t += " = " + r.LiveID
	}
	if r.From != "unread" {
		t += "  [" + r.From + "]"
	}
	if len(r.Flags) > 0 {
		t += "  ! " + strings.Join(r.Flags, ", ")
	}
	return t
}

func componentLines(c *DiagramComponent, d *Diagram, names map[string]*DiagramComponent) []textLine {
	pkg := c.Package
	if c.PackageVersion != "" {
		pkg += "@" + c.PackageVersion
	}
	col := muted
	if c.Status == StatusQualified {
		col = green
	}
	out := []textLine{
		{"name", c.Name, ink, sizeHead},
		{"package", "Package " + pkg + " · " + c.Status, col, sizeBody},
	}
	if len(c.Units) > 1 {
		out = append(out, textLine{"units", "units: " + strings.Join(c.Units, ", "), muted, sizeBody})
	}
	if len(c.Flags) > 0 {
		out = append(out, textLine{"flags", "! " + strings.Join(c.Flags, ", "), red, sizeBody})
	}
	// What each incoming edge carries, so the arrows read without their data.
	for _, e := range d.Edges {
		if e.To != c.ID {
			continue
		}
		from := names[e.From]
		src := from.Name
		color := muted
		if e.Kind == "pinned-external" {
			src, color = from.Stack+"/"+from.Name, external
		}
		if len(e.Wires) == 0 {
			out = append(out, textLine{"edge:" + e.Name, e.Name + " after " + src, color, sizeBody})
		}
		for i, w := range e.Wires {
			output, input, _ := strings.Cut(w, " -> ")
			out = append(out, textLine{fmt.Sprintf("edge:%s:%d", e.Name, i), e.Name + " " + input + " <- " + src + "." + output, color, sizeBody})
		}
	}
	return out
}

// diagramOrder lists an instance's Components with producers before consumers,
// ties by name; a cycle is broken at its first name.
func diagramOrder(in *DiagramInstance, d *Diagram) []*DiagramComponent {
	here := map[string]*DiagramComponent{}
	for _, c := range in.Components {
		here[c.ID] = c
	}
	waits := map[string]map[string]bool{}
	for _, e := range d.Edges {
		if here[e.From] != nil && here[e.To] != nil {
			if waits[e.To] == nil {
				waits[e.To] = map[string]bool{}
			}
			waits[e.To][e.From] = true
		}
	}
	var out []*DiagramComponent
	done := map[string]bool{}
	for len(out) < len(in.Components) {
		var pick *DiagramComponent
		for _, c := range in.Components { // sorted by name
			if done[c.ID] {
				continue
			}
			ready := true
			for p := range waits[c.ID] {
				ready = ready && done[p]
			}
			if ready {
				pick = c
				break
			}
		}
		if pick == nil {
			for _, c := range in.Components {
				if !done[c.ID] {
					pick = c
					break
				}
			}
		}
		done[pick.ID] = true
		out = append(out, pick)
	}
	return out
}

func layoutDiagram(d *Diagram) *layout {
	l := &layout{}
	names := map[string]*DiagramComponent{}
	instOf := map[string]string{} // component ID -> instance ID
	for _, in := range allInstances(d) {
		for _, c := range in.Components {
			names[c.ID], instOf[c.ID] = c, in.ID
		}
	}

	boxes := map[string]*dBox{}
	for _, c := range names {
		b := &dBox{c: c, head: componentLines(c, d, names), res: c.Resources}
		boxes[c.ID] = b
	}
	leaves := map[string]int{} // instance ID -> external edge ends
	inside := map[string][]*DiagramEdge{}
	var ext []*DiagramEdge
	for _, e := range d.Edges {
		a, b := instOf[e.From], instOf[e.To]
		if a == b {
			inside[a] = append(inside[a], e)
			boxes[e.From].rgtPorts = append(boxes[e.From].rgtPorts, e)
			boxes[e.To].rgtPorts = append(boxes[e.To].rgtPorts, e)
			continue
		}
		ext = append(ext, e)
		leaves[a]++
		leaves[b]++
		boxes[e.From].inPorts = append(boxes[e.From].inPorts, e)
		boxes[e.To].inPorts = append(boxes[e.To].inPorts, e)
	}
	for _, b := range boxes {
		w := minCompW
		for _, t := range b.head {
			w = max(w, textW(t.text, max(t.size, sizeBody))+2*pad)
		}
		for _, r := range b.res {
			w = max(w, textW(resourceText(r), sizeSmall)+4*pad)
		}
		h := 2 * pad
		for _, t := range b.head {
			h += lineH(t.size)
		}
		if len(b.res) == 0 {
			h += lineH(sizeBody)
		} else {
			h += len(b.res)*(lineH(sizeSmall)+6) + pad/2
		}
		b.w = w
		b.h = max(h, (max(len(b.inPorts), len(b.rgtPorts))+1)*portGap)
	}

	// Header: title, counts, legend and findings.
	comps, pkgs := 0, map[string]bool{}
	for _, c := range names {
		comps++
		pkgs[c.Package] = true
	}
	header := []textLine{
		{"title", "Import structure: " + d.Estate, ink, sizeTitle},
		{"counts", fmt.Sprintf("%d StackTemplates, %d StackInstances, %d Components, %d Packages, %d edges leaving a StackInstance",
			len(d.Stacks), len(allInstances(d)), comps, len(pkgs), len(ext)), muted, sizeBody},
		{"legend-wired", "solid arrow: wired reference; dashed: order only; arrows point from producer to consumer", muted, sizeBody},
		{"legend-external", "thick orange: leaves its StackInstance (pinned-external, stays a literal)", external, sizeBody},
		{"legend-flags", "red ! : unmapped, split, shared or cycle", red, sizeBody},
	}
	for i, f := range d.Findings {
		header = append(header, textLine{fmt.Sprintf("finding:%d", i), "! " + f, red, sizeBody})
	}
	y := gap
	for _, t := range header {
		l.Labels = append(l.Labels, &drawLabel{ID: "header:" + t.key, X: gap, Y: y, Text: t.text, Size: t.size, Color: t.color})
		l.W = max(l.W, gap+textW(t.text, t.size)+gap)
		y += lineH(t.size)
	}

	corridor := y + gap
	top := corridor + len(ext)*lane + gap

	laneX := map[string]map[string]int{} // edge ID -> instance ID -> x
	note := func(edge, inst string, x int) {
		if laneX[edge] == nil {
			laneX[edge] = map[string]int{}
		}
		laneX[edge][inst] = x
	}
	x := gap
	bottom := top
	fromX, toX, overY := map[string]int{}, map[string]int{}, map[string]int{}
	type end struct{ edge, inst string }
	detourX, detourY := map[end]int{}, map[end]int{}
	for _, s := range d.Stacks {
		tg := []string{s.ID}
		tx, iy := x, top+lineH(sizeHead)+pad
		width := 0
		var instShapes []*drawShape
		titleAt := pad
		for _, in := range s.Instances {
			ig := []string{in.ID, s.ID}
			ix := tx + pad
			left := pad + 60
			if n := leaves[in.ID]; n > 0 {
				left = 60 + n*lane + pad
			}
			// The external edges of this instance, one lane each.
			k := 0
			for _, e := range ext {
				if instOf[e.From] == in.ID || instOf[e.To] == in.ID {
					note(e.ID, in.ID, ix+pad+k*lane)
					k++
				}
			}
			cw := 0
			for _, c := range in.Components {
				cw = max(cw, boxes[c.ID].w)
			}
			// Components fill columns top to bottom, producers first.
			var cols [][]*dBox
			colOf := map[string]int{}
			pos := map[string]int{}
			h := 0
			for i, c := range diagramOrder(in, d) {
				b := boxes[c.ID]
				if len(cols) == 0 || h+b.h > maxColumn {
					cols, h = append(cols, nil), 0
				}
				cols[len(cols)-1] = append(cols[len(cols)-1], b)
				colOf[c.ID], pos[c.ID] = len(cols)-1, i
				h += b.h + gap
			}
			// Edges inside: within a column, short spans take the inner
			// lanes; between columns, an edge also crosses the corridor
			// above the instance's columns.
			es := append([]*DiagramEdge(nil), inside[in.ID]...)
			span := func(e *DiagramEdge) int { return max(pos[e.From]-pos[e.To], pos[e.To]-pos[e.From]) }
			sort.SliceStable(es, func(i, j int) bool {
				if span(es[i]) != span(es[j]) {
					return span(es[i]) < span(es[j])
				}
				return es[i].ID < es[j].ID
			})
			over := iy + lineH(sizeBody) + pad
			cy := over
			for _, e := range es {
				if colOf[e.From] != colOf[e.To] {
					overY[e.ID] = cy
					cy += lane
				}
			}
			// An external end outside the first column reaches the left
			// gutter over the same corridor, never through a column.
			ends := map[int][]*DiagramEdge{}
			for _, e := range ext {
				for _, id := range []string{e.From, e.To} {
					if n := colOf[id]; instOf[id] == in.ID && n > 0 {
						ends[n] = append(ends[n], e)
						detourY[end{e.ID, in.ID}] = cy
						cy += lane
					}
				}
			}
			if cy > over {
				cy += gap
			}
			cx, bottomY := ix+left, cy
			right := pad
			for n, col := range cols {
				if m := len(ends[n]); m > 0 {
					for k, e := range ends[n] {
						detourX[end{e.ID, in.ID}] = cx + k*lane
					}
					cx += m*lane + 60
				}
				y := cy
				for _, b := range col {
					b.x, b.y, b.w = cx, y, cw
					y += b.h + gap
				}
				bottomY = max(bottomY, y)
				k := 0
				for _, e := range es {
					x := cx + cw + 60 + k*lane
					used := false
					if colOf[e.From] == n {
						fromX[e.ID], used = x, true
					}
					if colOf[e.To] == n {
						toX[e.ID], used = x, true
					}
					if used {
						k++
					}
				}
				right = pad
				if k > 0 {
					right = 60 + k*lane + pad
				}
				if n < len(cols)-1 {
					cx += cw + right + gap
				}
			}
			cy = bottomY
			title := "StackInstance " + in.Name + " · env " + in.Environment
			for _, key := range sortedKeys(in.Labels) {
				title += " · " + key + " " + in.Labels[key]
			}
			iw := max(cx+cw+right-ix, left+textW(title, sizeBody)+pad)
			titleAt = max(titleAt, pad+left)
			ih := cy - iy - gap + pad
			sh := &drawShape{ID: in.ID, X: ix, Y: iy, W: iw, H: ih, Stroke: violet, Weight: 1, Dashed: true, Groups: ig,
				Data: map[string]any{"kind": "stackInstance", "id": in.ID, "name": in.Name + "@" + in.Environment, "environment": in.Environment}}
			instShapes = append(instShapes, sh)
			l.Labels = append(l.Labels, &drawLabel{ID: in.ID + "#title", X: ix + left, Y: iy + 6, Text: title, Size: sizeBody, Color: violet, Groups: ig, In: in.ID})
			width = max(width, iw+2*pad)
			iy += ih + gap
		}
		th := iy - gap + pad - top
		width = max(width, titleAt+textW("StackTemplate "+s.Name, sizeHead)+pad)
		l.Shapes = append(l.Shapes, &drawShape{ID: s.ID, X: tx, Y: top, W: width, H: th, Stroke: blue, Weight: 2, Groups: tg,
			Data: map[string]any{"kind": "stackTemplate", "id": s.ID, "name": s.Name}})
		l.Labels = append(l.Labels, &drawLabel{ID: s.ID + "#title", X: tx + titleAt, Y: top + 6, Text: "StackTemplate " + s.Name, Size: sizeHead, Color: blue, Groups: tg, In: s.ID})
		l.Shapes = append(l.Shapes, instShapes...)
		x += width + gap*2
		bottom = max(bottom, top+th)
	}
	l.W, l.H = max(l.W, x-gap), bottom+gap

	// Components and their resources, in stack order.
	for _, s := range d.Stacks {
		for _, in := range s.Instances {
			for _, c := range diagramOrder(in, d) {
				placeComponent(l, boxes[c.ID], []string{c.ID, in.ID, s.ID})
			}
		}
	}

	port := func(list []*DiagramEdge, id string) int {
		for i, e := range list {
			if e.ID == id {
				return (i + 1) * portGap
			}
		}
		return portGap
	}
	extIndex := map[string]int{}
	for i, e := range ext {
		extIndex[e.ID] = i
	}
	for _, e := range d.Edges {
		from, to := boxes[e.From], boxes[e.To]
		a := &drawArrow{ID: e.ID, From: e.From, To: e.To, Stroke: muted, Weight: 2, Dashed: e.Kind == "ordered",
			Data: map[string]any{"kind": "edge", "id": e.ID, "name": e.Name, "edgeKind": e.Kind, "from": e.From, "to": e.To,
				"wires": nonNil(e.Wires), "flags": nonNil(e.Flags)}}
		var lx, ly int
		if i, leaving := extIndex[e.ID]; leaving {
			a.Stroke, a.Weight = external, 4
			y1, y2 := from.y+port(from.inPorts, e.ID), to.y+port(to.inPorts, e.ID)
			x1, x2 := laneX[e.ID][instOf[e.From]], laneX[e.ID][instOf[e.To]]
			cy := corridor + i*lane
			// From a box to the corridor above every template, through
			// its instance's left gutter.
			up := func(b *dBox, y, x int) [][2]int {
				k := end{e.ID, instOf[b.c.ID]}
				if dx, ok := detourX[k]; ok {
					return [][2]int{{b.x, y}, {dx, y}, {dx, detourY[k]}, {x, detourY[k]}, {x, cy}}
				}
				return [][2]int{{b.x, y}, {x, y}, {x, cy}}
			}
			a.Points = up(from, y1, x1)
			down := up(to, y2, x2)
			for n := len(down) - 1; n >= 0; n-- {
				a.Points = append(a.Points, down[n])
			}
			lx, ly = to.x-textW(e.Name, sizeSmall)-18, y2-lineH(sizeSmall)-2
		} else {
			y1, y2 := from.y+port(from.rgtPorts, e.ID), to.y+port(to.rgtPorts, e.ID)
			x1, x2 := fromX[e.ID], toX[e.ID]
			a.Points = [][2]int{{from.x + from.w, y1}, {x1, y1}, {x1, y2}, {to.x + to.w, y2}}
			if y, crosses := overY[e.ID]; crosses {
				a.Points = [][2]int{{from.x + from.w, y1}, {x1, y1}, {x1, y}, {x2, y}, {x2, y2}, {to.x + to.w, y2}}
			}
			lx, ly = to.x+to.w+18, y2-lineH(sizeSmall)-2
		}
		text := e.Name
		if len(e.Flags) > 0 {
			a.Stroke = red
			text += " !"
		}
		l.Arrows = append(l.Arrows, a)
		l.Labels = append(l.Labels, &drawLabel{ID: e.ID + "#label", X: lx, Y: ly, Text: text, Size: sizeSmall, Color: a.Stroke, Data: a.Data})
	}
	return l
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func placeComponent(l *layout, b *dBox, groups []string) {
	c := b.c
	data := map[string]any{"kind": "component", "id": c.ID, "name": c.Stack + "/" + c.Name, "stack": c.Stack, "units": nonNil(c.Units),
		"package": c.Package, "packageVersion": c.PackageVersion, "status": c.Status, "flags": nonNil(c.Flags)}
	stroke, fill := ink, "#e7f5ff"
	if len(c.Flags) > 0 {
		stroke, fill = red, "#fff5f5"
	}
	l.Shapes = append(l.Shapes, &drawShape{ID: c.ID, X: b.x, Y: b.y, W: b.w, H: b.h, Stroke: stroke, Fill: fill, Weight: 2, Groups: groups, Data: data})
	y := b.y + pad
	for _, t := range b.head {
		l.Labels = append(l.Labels, &drawLabel{ID: c.ID + "#" + t.key, X: b.x + pad, Y: y, Text: t.text, Size: t.size, Color: t.color, Groups: groups, In: c.ID})
		y += lineH(t.size)
	}
	if len(b.res) == 0 {
		none := "no resources read (--states, --ledger or --estate)"
		if len(c.Units) > 0 && len(c.StateUnits) == len(c.Units) {
			none = "its state holds no resources"
		}
		l.Labels = append(l.Labels, &drawLabel{ID: c.ID + "#none", X: b.x + pad, Y: y, Text: none, Size: sizeSmall, Color: muted, Groups: groups, In: c.ID})
		return
	}
	for _, r := range b.res {
		g := append([]string{r.ID}, groups...)
		stroke, color := "#868e96", ink
		if len(r.Flags) > 0 {
			stroke, color = red, red
		}
		h := lineH(sizeSmall) + 2
		l.Shapes = append(l.Shapes, &drawShape{ID: r.ID, X: b.x + pad, Y: y, W: b.w - 2*pad, H: h, Stroke: stroke, Fill: "#ffffff", Weight: 1, Groups: g,
			Data: map[string]any{"kind": resourceKind(r), "id": r.ID, "name": r.Name, "component": c.ID, "address": r.Address, "from": r.From, "liveId": r.LiveID, "flags": nonNil(r.Flags)}})
		l.Labels = append(l.Labels, &drawLabel{ID: r.ID + "#label", X: b.x + 2*pad, Y: y + 1, Text: resourceText(r), Size: sizeSmall, Color: color, Groups: g, In: r.ID})
		y += h + 4
	}
}

func resourceKind(r *DiagramResource) string {
	if r.From == "unread" {
		return "note"
	}
	return "resource"
}
