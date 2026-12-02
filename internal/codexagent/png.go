package codexagent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const pngTableMarker = "MAX_PNG_TABLE:"

type pngTable struct {
	Caption string     `json:"caption"`
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
}

func parsePNGTable(text string) (pngTable, bool) {
	var payload pngTable
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, pngTableMarker) || json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(text, pngTableMarker))), &payload) != nil {
		return payload, false
	}
	if len(payload.Headers) == 0 || len(payload.Headers) > 10 || len(payload.Rows) == 0 || len(payload.Rows) > 30 {
		return payload, false
	}
	for i := range payload.Rows {
		if len(payload.Rows[i]) > len(payload.Headers) {
			payload.Rows[i] = payload.Rows[i][:len(payload.Headers)]
		}
	}
	return payload, true
}

func renderPNGTable(table pngTable) ([]byte, error) {
	face, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	fontFace, err := opentype.NewFace(face, &opentype.FaceOptions{Size: 16, DPI: 96, Hinting: font.HintingFull})
	if err != nil {
		return nil, err
	}
	defer fontFace.Close()
	const colWidth, rowHeight, pad = 220, 48, 12
	w := len(table.Headers)*colWidth + 1
	h := (len(table.Rows)+1)*rowHeight + 1
	if w > 2400 || h > 1800 {
		return nil, fmt.Errorf("таблица слишком большая для одного изображения")
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			canvas.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	d := font.Drawer{Dst: canvas, Src: image.NewUniform(color.RGBA{R: 25, G: 35, B: 45, A: 255}), Face: fontFace}
	for r := 0; r <= len(table.Rows); r++ {
		cells := table.Headers
		if r > 0 {
			cells = table.Rows[r-1]
		}
		for c := range table.Headers {
			x0, y0 := c*colWidth, r*rowHeight
			fill := color.RGBA{R: 244, G: 247, B: 250, A: 255}
			if r == 0 {
				fill = color.RGBA{R: 220, G: 232, B: 245, A: 255}
			}
			for y := y0; y < y0+rowHeight; y++ {
				for x := x0; x < x0+colWidth; x++ {
					canvas.SetRGBA(x, y, fill)
				}
			}
			text := ""
			if c < len(cells) {
				text = strings.ReplaceAll(strings.ReplaceAll(cells[c], "\n", " "), "\r", " ")
			}
			text = truncateCell(text, 28)
			d.Dot = fixed.P(x0+pad, y0+30)
			d.DrawString(text)
		}
	}
	for x := 0; x < w; x++ {
		for y := 0; y < h; y += rowHeight {
			canvas.SetRGBA(x, y, color.RGBA{R: 190, G: 200, B: 210, A: 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func truncateCell(s string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes-1]) + "…"
}
