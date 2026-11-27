// Package gcode, dilimlenmiş G-code'dan gerçekte basılan hacmi yeniden kurar
// ve dilimleyici ayarlarını okur.
//
// Yöntem: her ekstrüzyon hareketi, dilimleyicinin yazdığı gerçek çizgi
// genişliği (;WIDTH) ve katman yüksekliği (;HEIGHT) ile bir "kapsül" olarak
// hacim ızgarasına (voksel) işlenir; brim, skirt, destek gibi parçaya ait
// olmayan türler atlanır. Ardından ızgaradan "surface nets" ile kapalı,
// su geçirmez bir yüzey çıkarılır.
package gcode

import (
	"bufio"
	"bytes"
	"errors"
	"math"
	"strconv"
	"strings"
)

// Segment, tek bir ekstrüzyon hareketi (katman düzleminde düz çizgi).
type Segment struct {
	X0, Y0, X1, Y1 float32
	Z              float32 // katmanın üst yüzü (nozul yüksekliği)
	H              float32 // katman yüksekliği
	W              float32 // çizgi genişliği
}

// Sonuc, çözümlenen G-code.
type Sonuc struct {
	Segmentler []Segment
	Ayarlar    map[string]string // dilimleyici ayarları (yorum satırlarından)
	Atlanan    int               // destek/brim gibi atlanan ekstrüzyon hareketi
	Katman     int
}

// ErrBos, dosyada ekstrüzyon bulunamadığında.
var ErrBos = errors.New("gcode: ekstrüzyon hareketi bulunamadı")

// atlanacakTur, parçaya ait olmayan özellik türleri.
func atlanacakTur(t string) bool {
	t = strings.ToLower(t)
	for _, k := range []string{"support", "brim", "skirt", "tower", "raft", "custom", "wipe", "prime"} {
		if strings.Contains(t, k) {
			return true
		}
	}
	return false
}

// Coz, G-code metnini çözümler.
func Coz(veri []byte) (*Sonuc, error) {
	s := &Sonuc{Ayarlar: map[string]string{}}
	var (
		x, y, z, e    float64
		mutlakXYZ     = true
		mutlakE       = true
		genislik      = -1.0 // ;WIDTH
		yukseklik     = -1.0 // ;HEIGHT
		atla          = false
		filamentCap   = 1.75
		sonKatmanZ    = 0.0
		oncekiKatmanZ = 0.0
		katmanlar     = map[float32]bool{}
	)
	filamentAlan := func() float64 { return math.Pi * filamentCap * filamentCap / 4 }

	sc := bufio.NewScanner(bytes.NewReader(veri))
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		satir := sc.Bytes()
		if len(satir) == 0 {
			continue
		}
		// Yorumlar: özellik türü, genişlik, yükseklik ve ayarlar
		if satir[0] == ';' {
			yorumOku(string(satir[1:]), s, &genislik, &yukseklik, &atla, &filamentCap)
			continue
		}
		if i := bytes.IndexByte(satir, ';'); i >= 0 {
			satir = satir[:i]
		}
		alan := bytes.Fields(satir)
		if len(alan) == 0 {
			continue
		}
		komut := string(bytes.ToUpper(alan[0]))
		switch komut {
		case "G90":
			mutlakXYZ = true
		case "G91":
			mutlakXYZ = false
		case "M82":
			mutlakE = true
		case "M83":
			mutlakE = false
		case "G92":
			for _, a := range alan[1:] {
				if v, ok := deger(a, 'E'); ok {
					e = v
				}
				if v, ok := deger(a, 'Z'); ok {
					z = v
				}
			}
		case "G0", "G1", "G2", "G3":
			nx, ny, nz := x, y, z
			var de float64
			var ei, ej float64
			eVar := false
			for _, a := range alan[1:] {
				if len(a) < 2 {
					continue
				}
				v, err := strconv.ParseFloat(string(a[1:]), 64)
				if err != nil {
					continue
				}
				switch a[0] | 0x20 {
				case 'x':
					if mutlakXYZ {
						nx = v
					} else {
						nx = x + v
					}
				case 'y':
					if mutlakXYZ {
						ny = v
					} else {
						ny = y + v
					}
				case 'z':
					if mutlakXYZ {
						nz = v
					} else {
						nz = z + v
					}
				case 'e':
					eVar = true
					if mutlakE {
						de = v - e
						e = v
					} else {
						de = v
					}
				case 'i':
					ei = v
				case 'j':
					ej = v
				}
			}
			uzunluk := math.Hypot(nx-x, ny-y)
			if (komut == "G2" || komut == "G3") && (ei != 0 || ej != 0) {
				uzunluk = math.Max(uzunluk, math.Hypot(ei, ej)) // tam çember: başlangıç = bitiş
			}
			if eVar && de > 1e-6 && uzunluk > 1e-6 && komut != "G0" {
				if atla {
					s.Atlanan++
				} else {
					// Katman yüksekliği: ;HEIGHT varsa o, yoksa önceki baskı katmanına fark
					if nz != sonKatmanZ {
						oncekiKatmanZ, sonKatmanZ = sonKatmanZ, nz
					}
					h := yukseklik
					if h <= 0 {
						h = sonKatmanZ - oncekiKatmanZ
						if h <= 0 || h > 1 {
							h = 0.2
						}
					}
					w := genislik
					if w <= 0 {
						// Slic3r modeli: kesit = (w - h)·h + π(h/2)² → w = A/h + h(1 - π/4)
						a := de * filamentAlan() / uzunluk
						w = a/h + h*(1-math.Pi/4)
					}
					w = math.Max(0.05, math.Min(w, 5))
					katmanlar[float32(nz)] = true
					ekle := func(ax, ay, bx, by float64) {
						s.Segmentler = append(s.Segmentler, Segment{
							X0: float32(ax), Y0: float32(ay), X1: float32(bx), Y1: float32(by),
							Z: float32(nz), H: float32(h), W: float32(w),
						})
					}
					if komut == "G2" || komut == "G3" {
						yayParcala(x, y, nx, ny, ei, ej, komut == "G2", ekle)
					} else {
						ekle(x, y, nx, ny)
					}
				}
			}
			x, y, z = nx, ny, nz
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(s.Segmentler) == 0 {
		return nil, ErrBos
	}
	s.Katman = len(katmanlar)
	return s, nil
}

// yorumOku, ;TYPE / ;WIDTH / ;HEIGHT yorumlarını ve "; anahtar = değer" ayarlarını işler.
func yorumOku(y string, s *Sonuc, genislik, yukseklik *float64, atla *bool, filamentCap *float64) {
	switch {
	case strings.HasPrefix(y, "TYPE:"):
		*atla = atlanacakTur(y[5:])
		return
	case strings.HasPrefix(y, "WIDTH:"):
		if v, err := strconv.ParseFloat(strings.TrimSpace(y[6:]), 64); err == nil {
			*genislik = v
		}
		return
	case strings.HasPrefix(y, "HEIGHT:"):
		if v, err := strconv.ParseFloat(strings.TrimSpace(y[7:]), 64); err == nil {
			*yukseklik = v
		}
		return
	}
	y = strings.TrimSpace(y)
	// Ayar satırları: "anahtar = değer" (Orca/Bambu/Creality alt bilgisi) veya "anahtar: değer" (başlık)
	ayir := strings.Index(y, " = ")
	n := 3
	if ayir < 0 {
		ayir = strings.Index(y, ": ")
		n = 2
	}
	if ayir <= 0 || ayir > 64 {
		return
	}
	anahtar := strings.TrimSpace(y[:ayir])
	if strings.ContainsAny(anahtar, " \t") {
		return
	}
	d := strings.TrimSpace(y[ayir+n:])
	s.Ayarlar[anahtar] = d
	if anahtar == "filament_diameter" {
		if v, err := strconv.ParseFloat(strings.Split(d, ",")[0], 64); err == nil && v > 0 {
			*filamentCap = v
		}
	}
}

func deger(a []byte, harf byte) (float64, bool) {
	if len(a) < 2 || (a[0]|0x20) != (harf|0x20) {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(a[1:]), 64)
	return v, err == nil
}

// yayParcala, G2 (saat yönü) / G3 yayını kısa düz parçalara böler.
func yayParcala(x0, y0, x1, y1, i, j float64, saat bool, ekle func(ax, ay, bx, by float64)) {
	cx, cy := x0+i, y0+j
	r := math.Hypot(i, j)
	a0 := math.Atan2(y0-cy, x0-cx)
	a1 := math.Atan2(y1-cy, x1-cx)
	d := a1 - a0
	if saat {
		if d >= 0 {
			d -= 2 * math.Pi
		}
	} else if d <= 0 {
		d += 2 * math.Pi
	}
	// Parça boyu ≤ 0.2 mm ve ≤ 5°
	n := int(math.Ceil(math.Max(math.Abs(d)*r/0.2, math.Abs(d)/(5*math.Pi/180))))
	n = max(1, min(n, 720))
	px, py := x0, y0
	for k := 1; k <= n; k++ {
		var qx, qy float64
		if k == n {
			qx, qy = x1, y1
		} else {
			a := a0 + d*float64(k)/float64(n)
			qx, qy = cx+r*math.Cos(a), cy+r*math.Sin(a)
		}
		ekle(px, py, qx, qy)
		px, py = qx, qy
	}
}
