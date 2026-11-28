package ui

import (
	"image"
	"image/color"
	"image/draw"
	"sync"
	"weak"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/fixed"
)

// glyph is one character drawn by a pixel face, kept for reuse.
type glyph struct {
	mask    *image.Alpha
	rect    image.Rectangle // relative to the dot
	advance fixed.Int26_6
	adv     int  // advance in whole pixels
	ok      bool // there is something to draw
	missing bool // drawn as a stand-in: the face doesn't have this character
	// mark: a combining mark, drawn over the character before it, its
	// cell (cell pixels wide) centred on that character's advance.
	mark bool
	cell int
}

// pictures caches images scaled to a size at art-pixel resolution, with
// stepped corners (clear in the alpha channel), so cover art isn't rescaled
// every frame.
var pictures = struct {
	sync.Mutex
	m     map[picKey]*image.RGBA
	bytes int // the scaled pictures' pixels, together
}{m: map[picKey]*image.RGBA{}}

// maxPictureBytes caps the scaled pictures kept: 96 large covers would
// otherwise hold tens of megabytes, more than an app has to spare.
const maxPictureBytes = 6 << 20

// picKey names a scaled picture by its source. An *image.RGBA source (what
// the apps decode covers and posters into) is held by a weak pointer, so a
// picture the app's own cache has let go of can be freed while its scaled
// copy is still kept here; any other image type is held as it is.
type picKey struct {
	rgba   weak.Pointer[image.RGBA]
	img    image.Image
	w, h   int
	radius int
}

func newPicKey(img image.Image, w, h, rad int) picKey {
	if p, ok := img.(*image.RGBA); ok {
		return picKey{rgba: weak.Make(p), w: w, h: h, radius: rad}
	}
	return picKey{img: img, w: w, h: h, radius: rad}
}

// ScaleCrop scales img to fill w x h with a Catmull-Rom filter, cutting
// the longer side equally so the picture keeps its proportions. Cover art
// and screenshots are photos: a sharp, smooth scale matters more for them
// than speed, and callers cache the result.
func ScaleCrop(img image.Image, w, h int) *image.RGBA {
	b := img.Bounds()
	src := b
	// int64: a picture from the network can be wide enough to overflow a
	// 32-bit int on the device when multiplied by the target size.
	dx, dy, w64, h64 := int64(b.Dx()), int64(b.Dy()), int64(w), int64(h)
	switch {
	case dx*h64 > dy*w64: // wider than the target: crop the sides
		cw := int(dy * w64 / h64)
		src.Min.X = b.Min.X + (b.Dx()-cw)/2
		src.Max.X = src.Min.X + cw
	case dx*h64 < dy*w64: // taller: crop top and bottom
		ch := int(dx * h64 / w64)
		src.Min.Y = b.Min.Y + (b.Dy()-ch)/2
		src.Max.Y = src.Min.Y + ch
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if src.Dx() == w && src.Dy() == h {
		draw.Draw(out, out.Bounds(), img, src.Min, draw.Src)
		return out
	}
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, src, draw.Src, nil)
	return out
}

// scaledRound scales img to w x h at full resolution (pictures are the one
// thing not drawn in 2x2 blocks: cover art in blocks looked blurred), with
// corners stepped in art pixels to match the frames around them.
func scaledRound(img image.Image, w, h, rad int) *image.RGBA {
	k := newPicKey(img, w, h, rad)
	pictures.Lock()
	defer pictures.Unlock()
	if p, ok := pictures.m[k]; ok {
		return p
	}
	if len(pictures.m) > 96 || pictures.bytes+w*h*4 > maxPictureBytes {
		pictures.m, pictures.bytes = map[picKey]*image.RGBA{}, 0
	}
	p := ScaleCrop(img, w, h)
	pictures.bytes += len(p.Pix)
	sh := rectShape(p.Bounds(), rad)
	for y := 0; y < h; y++ {
		sp := sh.rows[y/art]
		row := p.Pix[y*p.Stride : y*p.Stride+w*4]
		for x := 0; x < w; x++ {
			if x/art < sp.l || x/art >= sp.r {
				row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = 0, 0, 0, 0 // outside the corner
			} else {
				row[x*4+3] = 255
			}
		}
	}
	pictures.m[k] = p
	return p
}

// drawCached blends a cached picture (alpha = coverage) at r.Min.
func (s *Screen) drawCached(p *image.RGBA, at image.Point) {
	b := p.Bounds()
	dst := image.Rectangle{Min: at, Max: at.Add(b.Size())}.Intersect(s.Rect)
	for y := dst.Min.Y; y < dst.Max.Y; y++ {
		src := p.Pix[(y-at.Y)*p.Stride:]
		for x := dst.Min.X; x < dst.Max.X; {
			si := (x - at.X) * 4
			a := src[si+3]
			switch a {
			case 0:
				x++
			case 255: // opaque: copy the whole run at once
				e := x + 1
				for e < dst.Max.X && src[(e-at.X)*4+3] == 255 {
					e++
				}
				di := s.PixOffset(x, y)
				copy(s.Pix[di:di+(e-x)*4], src[si:si+(e-x)*4])
				x = e
			default:
				s.blend(x, y, color.RGBA{src[si], src[si+1], src[si+2], 0xff}, float64(a)/255)
				x++
			}
		}
	}
}
