package render

import (
	"bytes"
	"fmt"
	"html"
	"path/filepath"
	"strconv"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
)

type palette struct {
	bg, panel, fg, muted, border, accent, unknown string
	levels                                        [5]string
}

var light = palette{
	"#fffaf5", "#f3e9df", "#24221e", "#665850", "#e2d4c8", "#963d2c", "#806c61",
	[5]string{"#f0e7df", "#f7c4b2", "#ec896c", "#c95d44", "#8f3929"},
}
var dark = palette{
	"#1c1b18", "#26231f", "#fff4e9", "#cbbcaf", "#433830", "#ff9174", "#a89383",
	[5]string{"#302923", "#593025", "#9b4e38", "#d66e51", "#ff987b"},
}

const width = 880

type svg struct {
	bytes.Buffer
	p palette
}

func newSVG(p palette, height int, title, desc string) *svg {
	s := &svg{p: p}
	fmt.Fprintf(s, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%d\" height=\"%d\" viewBox=\"0 0 %d %d\" role=\"img\" aria-labelledby=\"title desc\">\n", width, height, width, height)
	fmt.Fprintf(s, "<title id=\"title\">%s</title><desc id=\"desc\">%s</desc>\n", html.EscapeString(title), html.EscapeString(desc))
	fmt.Fprintf(s, "<rect x=\"0.5\" y=\"0.5\" width=\"%d\" height=\"%d\" rx=\"16\" fill=\"%s\" stroke=\"%s\"/>\n", width-1, height-1, p.bg, p.border)
	s.WriteString("<g font-family=\"-apple-system, BlinkMacSystemFont, Segoe UI, sans-serif\">\n")
	return s
}

func (s *svg) text(x, y, size, weight int, color, anchor, value string) {
	fmt.Fprintf(s, "<text x=\"%d\" y=\"%d\" font-size=\"%d\" font-weight=\"%d\" fill=\"%s\" text-anchor=\"%s\">%s</text>\n",
		x, y, size, weight, color, anchor, html.EscapeString(value))
}

func (s *svg) rect(x, y, w, h, radius int, fill string) {
	fmt.Fprintf(s, "<rect x=\"%d\" y=\"%d\" width=\"%d\" height=\"%d\" rx=\"%d\" fill=\"%s\"/>\n", x, y, w, h, radius, fill)
}

func (s *svg) line(y int) {
	fmt.Fprintf(s, "<path d=\"M32 %dH848\" stroke=\"%s\"/>\n", y, s.p.border)
}

func (s *svg) cell(x, y int, color string, uncertain bool, title string) {
	stroke := ""
	if uncertain {
		stroke = fmt.Sprintf(" stroke=\"%s\" stroke-width=\"1\" stroke-dasharray=\"2 2\"", s.p.unknown)
	}
	fmt.Fprintf(s, "<rect x=\"%d\" y=\"%d\" width=\"11\" height=\"11\" rx=\"2\" fill=\"%s\"%s><title>%s</title></rect>\n",
		x, y, color, stroke, html.EscapeString(title))
}

func (s *svg) finish() []byte {
	s.WriteString("</g>\n</svg>\n")
	return s.Bytes()
}

func number(n int64) string {
	digits := strconv.FormatInt(n, 10)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

func Render(root string, accounts []Account) error {
	data := summarize(accounts)
	for _, asset := range []struct {
		name, kind string
		p          palette
	}{
		{"contributions.svg", "heatmap", light},
		{"contributions-dark.svg", "heatmap", dark},
		{"lifetime-stats.svg", "lifetime", light},
		{"lifetime-stats-dark.svg", "lifetime", dark},
	} {
		generate := heatmap
		if asset.kind == "lifetime" {
			generate = lifetime
		}
		if err := archive.WriteFile(filepath.Join(root, "assets", asset.name), generate(data, asset.p)); err != nil {
			return err
		}
	}
	return updateREADME(filepath.Join(root, "README.md"), accounts)
}
