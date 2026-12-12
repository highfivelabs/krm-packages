// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html"
	"strings"
)

// Both writers draw the same layout. An element's seed comes from its ID,
// so a box keeps its hand-drawn wobble however the rest is regrouped.

func seedOf(id string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(id))
	return h.Sum32()%2147483000 + 1
}

// Excalidraw is the diagram as an .excalidraw file. Each box and arrow
// carries its ID and short name in customData, and each box's text is bound
// to it (containerId), so a changed text says which box it belongs to.
func (d *Diagram) Excalidraw() ([]byte, error) {
	l := layoutDiagram(d)
	bound := map[string][]map[string]string{}
	for _, a := range l.Arrows {
		for _, end := range []string{a.From, a.To} {
			bound[end] = append(bound[end], map[string]string{"type": "arrow", "id": a.ID})
		}
	}
	base := func(id, typ string, x, y, w, h int, groups []string, data map[string]any) map[string]any {
		if groups == nil {
			groups = []string{}
		}
		seed := seedOf(id)
		e := map[string]any{
			"id": id, "type": typ, "x": x, "y": y, "width": w, "height": h, "angle": 0,
			"strokeColor": ink, "backgroundColor": "transparent", "fillStyle": "solid", "strokeWidth": 1,
			"strokeStyle": "solid", "roughness": 1, "opacity": 100, "groupIds": groups, "frameId": nil,
			"roundness": nil, "seed": seed, "version": 1, "versionNonce": seed, "isDeleted": false,
			"boundElements": []any{}, "updated": 1, "link": nil, "locked": false,
		}
		if data != nil {
			e["customData"] = data
		}
		return e
	}
	els := []map[string]any{}
	for _, s := range l.Shapes {
		e := base(s.ID, "rectangle", s.X, s.Y, s.W, s.H, s.Groups, s.Data)
		e["strokeColor"], e["strokeWidth"], e["roundness"] = s.Stroke, s.Weight, map[string]int{"type": 3}
		if s.Fill != "" {
			e["backgroundColor"] = s.Fill
		}
		if s.Dashed {
			e["strokeStyle"] = "dashed"
		}
		if b := bound[s.ID]; b != nil {
			e["boundElements"] = b
		}
		els = append(els, e)
	}
	for _, a := range l.Arrows {
		x0, y0 := a.Points[0][0], a.Points[0][1]
		minX, maxX, minY, maxY := 0, 0, 0, 0
		points := [][2]int{}
		for _, p := range a.Points {
			dx, dy := p[0]-x0, p[1]-y0
			minX, maxX, minY, maxY = min(minX, dx), max(maxX, dx), min(minY, dy), max(maxY, dy)
			points = append(points, [2]int{dx, dy})
		}
		e := base(a.ID, "arrow", x0, y0, maxX-minX, maxY-minY, nil, a.Data)
		e["strokeColor"], e["strokeWidth"] = a.Stroke, a.Weight
		if a.Dashed {
			e["strokeStyle"] = "dashed"
		}
		e["points"], e["lastCommittedPoint"], e["elbowed"] = points, nil, false
		e["startArrowhead"], e["endArrowhead"] = nil, "arrow"
		e["startBinding"] = map[string]any{"elementId": a.From, "focus": 0, "gap": 1}
		e["endBinding"] = map[string]any{"elementId": a.To, "focus": 0, "gap": 1}
		els = append(els, e)
	}
	text := func(id, content, color, align, valign string, x, y, w, size, lines int, container any, groups []string, data map[string]any) map[string]any {
		e := base(id, "text", x, y, w, lines*size*5/4, groups, data)
		e["strokeColor"] = color
		e["text"], e["originalText"], e["fontSize"], e["fontFamily"] = content, content, size, 5
		e["textAlign"], e["verticalAlign"], e["containerId"] = align, valign, container
		e["lineHeight"], e["autoResize"] = 1.25, true
		return e
	}
	shapes := map[string]map[string]any{}
	for _, e := range els {
		shapes[e["id"].(string)] = e
	}
	inBox := map[string][]*drawLabel{}
	for _, t := range l.Labels {
		if t.In != "" {
			inBox[t.In] = append(inBox[t.In], t)
		}
	}
	for _, t := range l.Labels {
		if t.In == "" {
			els = append(els, text("text:"+t.ID, t.Text, t.Color, "left", "top", t.X, t.Y, textW(t.Text, t.Size), t.Size, 1, nil, t.Groups, t.Data))
		}
	}
	for _, s := range l.Shapes {
		labels := inBox[s.ID]
		if len(labels) == 0 {
			continue
		}
		// One text of one size and color: the first line's color, and the
		// size of the lines under it.
		size := labels[len(labels)-1].Size
		var lines []string
		w := 0
		for _, t := range labels {
			lines = append(lines, t.Text)
			w = max(w, textW(t.Text, size))
		}
		w = min(w, s.W-10)
		// Where Excalidraw puts bound text: 5 in from the box's edges.
		x, y, align, valign := s.X+5, s.Y+5, "left", "top"
		switch s.Data["kind"] {
		case "stackTemplate", "stackInstance":
			x, align = s.X+(s.W-w)/2, "center"
		case "resource", "note":
			y, valign = s.Y+(s.H-size*5/4)/2, "middle"
		}
		id := "text:" + s.ID
		els = append(els, text(id, strings.Join(lines, "\n"), labels[0].Color, align, valign, x, y, w, size, len(lines), s.ID, s.Groups, map[string]any{"kind": "label", "of": s.ID}))
		e := shapes[s.ID]
		list := []map[string]string{{"type": "text", "id": id}}
		if b, ok := e["boundElements"].([]map[string]string); ok {
			list = append(list, b...)
		}
		e["boundElements"] = list
	}
	b, err := json.MarshalIndent(map[string]any{
		"type": "excalidraw", "version": 2, "source": "https://excalidraw.com", "elements": els,
		"appState": map[string]any{"viewBackgroundColor": "#ffffff", "gridSize": nil}, "files": map[string]any{},
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// wobble is a deterministic offset of a few tenths of a pixel.
func wobble(id string, n int) float64 {
	return float64(int(seedOf(fmt.Sprintf("%s/%d", id, n))%29)-14) / 10
}

func roughRect(id string, x, y, w, h, pass int) string {
	r := min(10, h/4)
	j := func(n int) float64 { return wobble(id, pass*10+n) }
	f := func(v int) float64 { return float64(v) }
	return fmt.Sprintf("M%d %g Q%d %g %d %g Q%d %d %d %d Q%g %d %d %d Q%d %d %d %d Q%d %g %d %d Q%d %d %d %d Q%g %d %d %d Q%d %d %d %g Z",
		x+r, f(y)+j(0),
		x+w/2, f(y)+j(1), x+w-r, f(y)+j(2),
		x+w, y, x+w, y+r,
		f(x+w)+j(3), y+h/2, x+w, y+h-r,
		x+w, y+h, x+w-r, y+h,
		x+w/2, f(y+h)+j(4), x+r, y+h,
		x, y+h, x, y+h-r,
		f(x)+j(5), y+h/2, x, y+r,
		x, y, x+r, f(y)+j(0))
}

// SVG draws the diagram, hand-drawn in the manner of Excalidraw's export.
// Each box and arrow carries its ID as data-id and in its title.
func (d *Diagram) SVG() []byte {
	l := layoutDiagram(d)
	var b strings.Builder
	esc := html.EscapeString
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="Excalifont, Virgil, 'Comic Sans MS', 'Segoe Print', sans-serif">`+"\n", l.W, l.H, l.W, l.H)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`+"\n", l.W, l.H)
	for _, s := range l.Shapes {
		fill := s.Fill
		if fill == "" {
			fill = "none"
		}
		dash := ""
		if s.Dashed {
			dash = ` stroke-dasharray="8 6"`
		}
		fmt.Fprintf(&b, `<g data-id="%s"><title>%s</title>`, esc(s.ID), esc(s.ID))
		fmt.Fprintf(&b, `<path d="%s" fill="%s" stroke="%s" stroke-width="%d"%s/>`, roughRect(s.ID, s.X, s.Y, s.W, s.H, 0), fill, s.Stroke, s.Weight, dash)
		if !s.Dashed && s.Weight > 1 {
			fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="0.7"/>`, roughRect(s.ID, s.X, s.Y, s.W, s.H, 1), s.Stroke)
		}
		b.WriteString("</g>\n")
	}
	for _, a := range l.Arrows {
		var pts []string
		for _, p := range a.Points {
			pts = append(pts, fmt.Sprintf("%d,%d", p[0], p[1]))
		}
		dash := ""
		if a.Dashed {
			dash = ` stroke-dasharray="8 6"`
		}
		name, _ := a.Data["name"].(string)
		fmt.Fprintf(&b, `<g data-id="%s"><title>%s</title>`, esc(a.ID), esc(name+" "+a.ID))
		fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="%s" stroke-width="%d" stroke-linejoin="round"%s/>`, strings.Join(pts, " "), a.Stroke, a.Weight, dash)
		// The head, along the last segment.
		p, q := a.Points[len(a.Points)-2], a.Points[len(a.Points)-1]
		dir := 1
		if q[0] < p[0] {
			dir = -1
		}
		fmt.Fprintf(&b, `<path d="M%d %d L%d %d L%d %d" fill="none" stroke="%s" stroke-width="%d" stroke-linecap="round"/>`,
			q[0]-dir*10, q[1]-6, q[0], q[1], q[0]-dir*10, q[1]+6, a.Stroke, min(a.Weight, 3))
		b.WriteString("</g>\n")
	}
	for _, t := range l.Labels {
		// A white edge keeps a label readable where an arrow passes it.
		halo := ""
		if t.Data != nil {
			halo = ` stroke="#ffffff" stroke-width="3" paint-order="stroke"`
		}
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="%d" fill="%s"%s>%s</text>`+"\n", t.X, t.Y+t.Size, t.Size, t.Color, halo, esc(t.Text))
	}
	b.WriteString("</svg>\n")
	return []byte(b.String())
}
