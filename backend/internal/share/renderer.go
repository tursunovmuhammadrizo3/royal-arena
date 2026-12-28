package share

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed assets/font-bold.ttf
var embeddedFontTTF []byte

//go:embed assets/wolf-mark.png
var embeddedWolfPNG []byte

const (
	CanvasWidth  = 1080
	CanvasHeight = 1920
)

var (
	colorBgDark     = color.NRGBA{R: 0x0F, G: 0x21, B: 0x2E, A: 0xFF}
	colorAccentBg   = color.NRGBA{R: 0x1A, G: 0x2C, B: 0x38, A: 0xFF}
	colorBorder     = color.NRGBA{R: 0x2F, G: 0x45, B: 0x53, A: 0xFF}
	colorBlue       = color.NRGBA{R: 0x14, G: 0x75, B: 0xE1, A: 0xFF}
	colorGreen      = color.NRGBA{R: 0x00, G: 0xE7, B: 0x01, A: 0xFF}
	colorWhite      = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	colorMutedLight = color.NRGBA{R: 0xB1, G: 0xBA, B: 0xD3, A: 0xFF}

	assetsOnce sync.Once
	parsedFont *opentype.Font
	scaledWolf *image.NRGBA
	assetsErr  error
)

func loadAssets() error {
	assetsOnce.Do(func() {
		f, err := opentype.Parse(embeddedFontTTF)
		if err != nil {
			assetsErr = fmt.Errorf("parse embedded font: %w", err)
			return
		}
		parsedFont = f

		wolfSrc, err := png.Decode(bytes.NewReader(embeddedWolfPNG))
		if err != nil {
			assetsErr = fmt.Errorf("decode embedded wolf logo: %w", err)
			return
		}
		cutout := removeCornerBackground(wolfSrc)
		targetW := 268
		bounds := cutout.Bounds()
		targetH := int(math.Round(float64(bounds.Dy()) * float64(targetW) / float64(bounds.Dx())))
		dst := image.NewNRGBA(image.Rect(0, 0, targetW, targetH))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), cutout, bounds, xdraw.Over, nil)
		scaledWolf = dst
	})
	return assetsErr
}

func RenderVictoryCardPNG(card VictoryCard, botUsername string) ([]byte, error) {
	if err := loadAssets(); err != nil {
		return nil, err
	}

	canvas := image.NewRGBA(image.Rect(0, 0, CanvasWidth, CanvasHeight))
	fillSolid(canvas, colorBgDark)
	drawGeometricAccents(canvas)
	drawSoftGlow(canvas, CanvasWidth/2, 340, 320, colorBlue, 0.14)
	drawSoftGlow(canvas, CanvasWidth/2, 1020, 460, colorGreen, 0.10)
	drawGradientBar(canvas, 0, 0, CanvasWidth, 12)

	if scaledWolf != nil {
		wb := scaledWolf.Bounds()
		wx := (CanvasWidth - wb.Dx()) / 2
		wy := 210
		draw.Draw(canvas, image.Rect(wx, wy, wx+wb.Dx(), wy+wb.Dy()), scaledWolf, wb.Min, draw.Over)
	}

	headerFace, err := newFace(68)
	if err != nil {
		return nil, err
	}
	defer headerFace.Close()
	drawCenteredText(canvas, headerFace, "DUEL CLUB", 548, colorWhite)
	drawGradientBar(canvas, (CanvasWidth-540)/2, 592, 540, 7)

	panelRect := image.Rect(88, 690, CanvasWidth-88, 1380)
	drawRoundedRect(canvas, panelRect, 40, colorAccentBg, colorBorder, 4)
	drawGradientBar(canvas, panelRect.Min.X+120, panelRect.Min.Y, panelRect.Dx()-240, 6)

	gameLabel := gameTitleRU(card.GameCode)
	gameFace, err := newFace(48)
	if err != nil {
		return nil, err
	}
	defer gameFace.Close()

	badgeW := max(360, measureTextWidth(gameFace, gameLabel)+120)
	if badgeW > 760 {
		badgeW = 760
	}
	badgeRect := image.Rect((CanvasWidth-badgeW)/2, 770, (CanvasWidth+badgeW)/2, 868)
	drawRoundedRect(canvas, badgeRect, 49, colorBgDark, colorBlue, 3)
	drawCenteredText(canvas, gameFace, gameLabel, 836, colorWhite)

	heroText := FormatWinAmountTON(card.WinAmount)
	if card.IsFreeGame {
		heroText = "ПОБЕДА В ДУЭЛИ"
	}
	heroFace, err := fitTextFace(heroText, 112, 52, 810)
	if err != nil {
		return nil, err
	}
	defer heroFace.Close()
	drawCenteredText(canvas, heroFace, heroText, 1085, colorGreen)

	dividerRect := image.Rect(190, 1175, CanvasWidth-190, 1178)
	fillRect(canvas, dividerRect, colorBorder)

	displayUser := formatDisplayUsername(card.Username)
	userFace, err := fitTextFace(displayUser, 48, 30, 790)
	if err != nil {
		return nil, err
	}
	defer userFace.Close()
	drawCenteredText(canvas, userFace, displayUser, 1280, colorMutedLight)

	botTag := "@" + normalizeBotUsername(botUsername)
	botFace, err := fitTextFace(botTag, 48, 32, 840)
	if err != nil {
		return nil, err
	}
	defer botFace.Close()
	drawCenteredText(canvas, botFace, botTag, 1650, colorWhite)

	ctaFace, err := fitTextFace("Играй и побеждай в Telegram", 34, 24, 900)
	if err != nil {
		return nil, err
	}
	defer ctaFace.Close()
	drawCenteredText(canvas, ctaFace, "Играй и побеждай в Telegram", 1720, colorMutedLight)

	drawGradientBar(canvas, 0, CanvasHeight-12, CanvasWidth, 12)

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, fmt.Errorf("encode victory card png: %w", err)
	}
	return buf.Bytes(), nil
}

func gameTitleRU(gameCode string) string {
	switch strings.ToLower(strings.TrimSpace(gameCode)) {
	case "poker":
		return "ПОКЕР"
	case "chess":
		return "ШАХМАТЫ"
	case "bura":
		return "БУРА"
	case "checkers":
		return "ШАШКИ"
	default:
		return "ДУЭЛЬ"
	}
}

func formatDisplayUsername(raw string) string {
	cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "@")
	if cleaned == "" {
		return "@duelclub_player"
	}
	runes := []rune(cleaned)
	if len(runes) > 28 {
		cleaned = string(runes[:28])
	}
	return "@" + cleaned
}

func newFace(size float64) (font.Face, error) {
	return opentype.NewFace(parsedFont, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}

func fitTextFace(text string, startSize float64, minSize float64, maxWidth int) (font.Face, error) {
	for size := startSize; size >= minSize; size -= 4 {
		face, err := newFace(size)
		if err != nil {
			return nil, err
		}
		if measureTextWidth(face, text) <= maxWidth || size <= minSize {
			return face, nil
		}
		_ = face.Close()
	}
	return newFace(minSize)
}

func measureTextWidth(face font.Face, text string) int {
	return font.MeasureString(face, text).Ceil()
}

func drawCenteredText(dst *image.RGBA, face font.Face, text string, baselineY int, col color.NRGBA) {
	width := font.MeasureString(face, text)
	x := (fixed.I(dst.Bounds().Dx()) - width) / 2
	d := font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.Point26_6{X: x, Y: fixed.I(baselineY)},
	}
	d.DrawString(text)
}

func fillSolid(dst *image.RGBA, col color.NRGBA) {
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: col}, image.Point{}, draw.Src)
}

func fillRect(dst *image.RGBA, rect image.Rectangle, col color.NRGBA) {
	draw.Draw(dst, rect.Intersect(dst.Bounds()), &image.Uniform{C: col}, image.Point{}, draw.Over)
}

func drawGradientBar(dst *image.RGBA, x int, y int, width int, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	denom := float64(max(width-1, 1))
	for px := 0; px < width; px++ {
		t := float64(px) / denom
		col := lerpColor(colorBlue, colorGreen, t)
		for py := 0; py < height; py++ {
			dst.SetRGBA(x+px, y+py, color.RGBA{R: col.R, G: col.G, B: col.B, A: 0xFF})
		}
	}
}

func drawGeometricAccents(dst *image.RGBA) {
	for y := 0; y < CanvasHeight; y++ {
		for x := 0; x < CanvasWidth; x++ {
			diagA := x + y
			diagB := x - y + CanvasHeight
			drawAccent := (diagA > 140 && diagA < 380) ||
				(diagA > 2180 && diagA < 2520) ||
				(diagB > 1750 && diagB < 1940) ||
				(diagB > 250 && diagB < 360)
			if drawAccent {
				dst.SetRGBA(x, y, color.RGBA{R: colorAccentBg.R, G: colorAccentBg.G, B: colorAccentBg.B, A: 0xFF})
			}
		}
	}
	stripeColor := color.NRGBA{R: 0x21, G: 0x37, B: 0x43, A: 0x70}
	drawRoundedRect(dst, image.Rect(-140, 1460, 260, 1860), 70, color.NRGBA{}, stripeColor, 3)
	drawRoundedRect(dst, image.Rect(860, 120, 1240, 500), 70, color.NRGBA{}, stripeColor, 3)
}

func drawSoftGlow(dst *image.RGBA, cx int, cy int, radius int, col color.NRGBA, maxAlpha float64) {
	r2 := float64(radius * radius)
	minX := max(0, cx-radius)
	maxX := min(dst.Bounds().Dx()-1, cx+radius)
	minY := max(0, cy-radius)
	maxY := min(dst.Bounds().Dy()-1, cy+radius)

	for y := minY; y <= maxY; y++ {
		dy := float64(y - cy)
		for x := minX; x <= maxX; x++ {
			dx := float64(x - cx)
			dist2 := dx*dx + dy*dy
			if dist2 >= r2 {
				continue
			}
			factor := 1.0 - math.Sqrt(dist2)/float64(radius)
			alpha := maxAlpha * factor * factor
			blendPixel(dst, x, y, col, alpha)
		}
	}
}

func drawRoundedRect(dst *image.RGBA, rect image.Rectangle, radius int, fill color.NRGBA, border color.NRGBA, borderW int) {
	b := rect.Intersect(dst.Bounds())
	rad := float64(radius)
	inner := rad - float64(borderW)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dist := roundedRectSDF(float64(x)+0.5, float64(y)+0.5, float64(rect.Min.X), float64(rect.Min.Y), float64(rect.Max.X), float64(rect.Max.Y), rad)
			if dist > 0.5 {
				continue
			}
			if border.A > 0 && borderW > 0 && dist > -(float64(borderW)-0.5) {
				if dist > -0.5 {
					edgeAlpha := (0.5 - dist) * (float64(border.A) / 255.0)
					blendPixel(dst, x, y, border, edgeAlpha)
				} else {
					blendPixel(dst, x, y, border, float64(border.A)/255.0)
				}
				continue
			}
			if fill.A > 0 {
				if inner > 0 && borderW == 0 && dist > -0.5 {
					edgeAlpha := (0.5 - dist) * (float64(fill.A) / 255.0)
					blendPixel(dst, x, y, fill, edgeAlpha)
				} else {
					blendPixel(dst, x, y, fill, float64(fill.A)/255.0)
				}
			}
		}
	}
}

func roundedRectSDF(px, py, x0, y0, x1, y1, r float64) float64 {
	cx := (x0 + x1) * 0.5
	cy := (y0 + y1) * 0.5
	hw := (x1-x0)*0.5 - r
	hh := (y1-y0)*0.5 - r
	dx := math.Max(math.Abs(px-cx)-hw, 0)
	dy := math.Max(math.Abs(py-cy)-hh, 0)
	return math.Sqrt(dx*dx+dy*dy) - r
}

func blendPixel(dst *image.RGBA, x int, y int, src color.NRGBA, alpha float64) {
	if alpha <= 0 {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	cur := dst.RGBAAt(x, y)
	inv := 1.0 - alpha
	dst.SetRGBA(x, y, color.RGBA{
		R: uint8(math.Round(float64(cur.R)*inv + float64(src.R)*alpha)),
		G: uint8(math.Round(float64(cur.G)*inv + float64(src.G)*alpha)),
		B: uint8(math.Round(float64(cur.B)*inv + float64(src.B)*alpha)),
		A: 0xFF,
	})
}

func lerpColor(a color.NRGBA, b color.NRGBA, t float64) color.NRGBA {
	inv := 1.0 - t
	return color.NRGBA{
		R: uint8(math.Round(float64(a.R)*inv + float64(b.R)*t)),
		G: uint8(math.Round(float64(a.G)*inv + float64(b.G)*t)),
		B: uint8(math.Round(float64(a.B)*inv + float64(b.B)*t)),
		A: 0xFF,
	}
}

func removeCornerBackground(src image.Image) *image.NRGBA {
	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), src, bounds.Min, draw.Src)
	if w == 0 || h == 0 {
		return out
	}

	corners := [][2]int{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}}
	var sumR, sumG, sumB int
	for _, c := range corners {
		p := out.NRGBAAt(c[0], c[1])
		sumR += int(p.R)
		sumG += int(p.G)
		sumB += int(p.B)
	}
	bgR := sumR / len(corners)
	bgG := sumG / len(corners)
	bgB := sumB / len(corners)

	visited := make([]bool, w*h)
	queue := make([][2]int, 0, w*2+h*2)
	isBgLike := func(x, y int) bool {
		p := out.NRGBAAt(x, y)
		if p.A < 32 {
			return true
		}
		dr := absInt(int(p.R) - bgR)
		dg := absInt(int(p.G) - bgG)
		db := absInt(int(p.B) - bgB)
		return dr <= 42 && dg <= 42 && db <= 42
	}

	push := func(x, y int) {
		if x < 0 || x >= w || y < 0 || y >= h {
			return
		}
		idx := y*w + x
		if visited[idx] || !isBgLike(x, y) {
			return
		}
		visited[idx] = true
		queue = append(queue, [2]int{x, y})
	}

	for x := 0; x < w; x++ {
		push(x, 0)
		push(x, h-1)
	}
	for y := 0; y < h; y++ {
		push(0, y)
		push(w-1, y)
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		x, y := cur[0], cur[1]
		out.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
		push(x+1, y)
		push(x-1, y)
		push(x, y+1)
		push(x, y-1)
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
