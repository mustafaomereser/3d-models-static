package gcode

import (
	"errors"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"fdm-analizor/internal/stl"
)

// Izgara, ikili doluluk ızgarası (voksel merkezleri).
type Izgara struct {
	nx, ny, nz int
	x0, y0, z0 float64 // (0,0,0) vokselinin köşesi
	r, rz      float64 // XY ve Z adımı
	bit        []uint64
}

func (g *Izgara) indeks(i, j, k int) int { return (k*g.ny+j)*g.nx + i }

func (g *Izgara) dolu(i, j, k int) bool {
	if i < 0 || j < 0 || k < 0 || i >= g.nx || j >= g.ny || k >= g.nz {
		return false
	}
	n := g.indeks(i, j, k)
	return g.bit[n>>6]&(1<<(uint(n)&63)) != 0
}

func (g *Izgara) koy(i, j, k int) {
	n := g.indeks(i, j, k)
	atomic.OrUint64(&g.bit[n>>6], 1<<(uint(n)&63))
}

// maksVoksel, bellek güvenliği için üst sınır (≈ 2 milyar bit = 256 MB).
const maksVoksel = 2_000_000_000

// ErrBuyuk, ızgara bellek sınırını aşarsa.
var ErrBuyuk = errors.New("gcode: model bu çözünürlük için çok büyük; çözünürlüğü artırın (ör. 0.2 mm)")

// Hacimlendir, segmentleri r (XY) çözünürlüklü ızgaraya işler. Z adımı en ince
// katman yüksekliğidir.
func Hacimlendir(segs []Segment, r float64) (*Izgara, error) {
	minX, minY, minZ := math.Inf(1), math.Inf(1), math.Inf(1)
	maxX, maxY, maxZ := math.Inf(-1), math.Inf(-1), math.Inf(-1)
	hmin := math.Inf(1)
	for _, s := range segs {
		w := float64(s.W) / 2
		minX = math.Min(minX, math.Min(float64(s.X0), float64(s.X1))-w)
		maxX = math.Max(maxX, math.Max(float64(s.X0), float64(s.X1))+w)
		minY = math.Min(minY, math.Min(float64(s.Y0), float64(s.Y1))-w)
		maxY = math.Max(maxY, math.Max(float64(s.Y0), float64(s.Y1))+w)
		minZ = math.Min(minZ, float64(s.Z-s.H))
		maxZ = math.Max(maxZ, float64(s.Z))
		hmin = math.Min(hmin, float64(s.H))
	}
	// Z adımı = en ince katman: baskının gerçek Z çözünürlüğü (her katman bir voksel dilimi)
	rz := hmin
	// Kenarlarda 2 boş voksel pay: yüzey çıkarımı sınır dışına taşmaz
	g := &Izgara{r: r, rz: rz, x0: minX - 2*r, y0: minY - 2*r, z0: minZ - 2*rz}
	g.nx = int(math.Ceil((maxX-minX)/r)) + 4
	g.ny = int(math.Ceil((maxY-minY)/r)) + 4
	g.nz = int(math.Ceil((maxZ-minZ)/rz)) + 4
	if float64(g.nx)*float64(g.ny)*float64(g.nz) > maksVoksel {
		return nil, ErrBuyuk
	}
	g.bit = make([]uint64, (g.nx*g.ny*g.nz+63)/64)

	// Segmentleri çekirdeklere paylaştır
	var sira atomic.Int64
	const parca = 4096
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				bas := int(sira.Add(parca)) - parca
				if bas >= len(segs) {
					return
				}
				for _, s := range segs[bas:min(bas+parca, len(segs))] {
					g.kapsul(s)
				}
			}
		}()
	}
	wg.Wait()
	return g, nil
}

// kapsul, tek segmenti katman dilimi boyunca 2B kapsül (yuvarlak uçlu şerit) olarak işler.
func (g *Izgara) kapsul(s Segment) {
	ax, ay := float64(s.X0), float64(s.Y0)
	bx, by := float64(s.X1), float64(s.Y1)
	rad := float64(s.W) / 2
	r2 := rad * rad
	// Katman dilimi: (Z - H, Z]
	k0 := int(math.Ceil((float64(s.Z-s.H)-g.z0)/g.rz - 0.5))
	k1 := int(math.Floor((float64(s.Z)-g.z0)/g.rz - 0.5))
	if k1 < k0 {
		k1 = k0 // çok ince katman: en az bir dilim
	}
	i0 := int(math.Floor((math.Min(ax, bx) - rad - g.x0) / g.r))
	i1 := int(math.Ceil((math.Max(ax, bx) + rad - g.x0) / g.r))
	j0 := int(math.Floor((math.Min(ay, by) - rad - g.y0) / g.r))
	j1 := int(math.Ceil((math.Max(ay, by) + rad - g.y0) / g.r))
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	for j := max(j0, 0); j <= min(j1, g.ny-1); j++ {
		py := g.y0 + (float64(j)+0.5)*g.r
		for i := max(i0, 0); i <= min(i1, g.nx-1); i++ {
			px := g.x0 + (float64(i)+0.5)*g.r
			t := 0.0
			if l2 > 0 {
				t = math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/l2))
			}
			ex, ey := ax+t*dx-px, ay+t*dy-py
			if ex*ex+ey*ey <= r2 {
				for k := max(k0, 0); k <= min(k1, g.nz-1); k++ {
					g.koy(i, j, k)
				}
			}
		}
	}
}

// Yuzey, ızgaradan "surface nets" ile kapalı üçgen yüzey çıkarır. Her hücre
// (8 voksel merkezi arasındaki küp) için, doluluğun değiştiği kenarların orta
// noktalarının ortalamasında bir tepe oluşur; doluluğu değişen her voksel
// komşuluğu için bu tepelerden bir dörtgen üretilir.
func (g *Izgara) Yuzey() []stl.Ucgen {
	nc := runtime.NumCPU()
	parcalar := make([][]stl.Ucgen, g.nz)
	var sira atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < nc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				k := int(sira.Add(1)) - 1
				if k >= g.nz {
					return
				}
				parcalar[k] = g.yuzeyKatman(k)
			}
		}()
	}
	wg.Wait()
	n := 0
	for _, p := range parcalar {
		n += len(p)
	}
	out := make([]stl.Ucgen, 0, n)
	for _, p := range parcalar {
		out = append(out, p...)
	}
	return out
}

// hucreTepe, (i,j,k) hücresinin (köşeleri voksel i..i+1, j..j+1, k..k+1) tepesi.
func (g *Izgara) hucreTepe(i, j, k int) [3]float32 {
	var d [8]bool
	for c := 0; c < 8; c++ {
		d[c] = g.dolu(i+c&1, j+(c>>1)&1, k+(c>>2)&1)
	}
	var sx, sy, sz float64
	n := 0
	// 12 kenar: köşe çiftleri
	kenar := [12][2]int{{0, 1}, {2, 3}, {4, 5}, {6, 7}, {0, 2}, {1, 3}, {4, 6}, {5, 7}, {0, 4}, {1, 5}, {2, 6}, {3, 7}}
	for _, e := range kenar {
		if d[e[0]] != d[e[1]] {
			a, b := e[0], e[1]
			sx += float64(a&1+b&1) / 2
			sy += float64((a>>1)&1+(b>>1)&1) / 2
			sz += float64((a>>2)&1+(b>>2)&1) / 2
			n++
		}
	}
	if n == 0 {
		sx, sy, sz, n = 0.5, 0.5, 0.5, 1
	}
	fx, fy, fz := sx/float64(n), sy/float64(n), sz/float64(n)
	return [3]float32{
		float32(g.x0 + (float64(i)+0.5+fx)*g.r),
		float32(g.y0 + (float64(j)+0.5+fy)*g.r),
		float32(g.z0 + (float64(k)+0.5+fz)*g.rz),
	}
}

// yuzeyKatman, k katmanındaki vokseller için +x, +y, +z yönündeki geçiş dörtgenlerini üretir.
func (g *Izgara) yuzeyKatman(k int) []stl.Ucgen {
	var out []stl.Ucgen
	dortgen := func(a, b, c, d [3]float32) {
		out = append(out, stl.Ucgen{V: [3][3]float32{a, b, c}}, stl.Ucgen{V: [3][3]float32{a, c, d}})
	}
	for j := 0; j < g.ny; j++ {
		for i := 0; i < g.nx; i++ {
			v := g.dolu(i, j, k)
			// +x komşusu: dörtgen y-z düzleminde, hücreler (i, j-1..j, k-1..k)
			if v != g.dolu(i+1, j, k) {
				a, b, c, d := g.hucreTepe(i, j-1, k-1), g.hucreTepe(i, j, k-1), g.hucreTepe(i, j, k), g.hucreTepe(i, j-1, k)
				if v {
					dortgen(a, b, c, d)
				} else {
					dortgen(a, d, c, b)
				}
			}
			// +y komşusu: z-x düzlemi, hücreler (i-1..i, j, k-1..k)
			if v != g.dolu(i, j+1, k) {
				a, b, c, d := g.hucreTepe(i-1, j, k-1), g.hucreTepe(i-1, j, k), g.hucreTepe(i, j, k), g.hucreTepe(i, j, k-1)
				if v {
					dortgen(a, b, c, d)
				} else {
					dortgen(a, d, c, b)
				}
			}
			// +z komşusu: x-y düzlemi, hücreler (i-1..i, j-1..j, k)
			if v != g.dolu(i, j, k+1) {
				a, b, c, d := g.hucreTepe(i-1, j-1, k), g.hucreTepe(i, j-1, k), g.hucreTepe(i, j, k), g.hucreTepe(i-1, j, k)
				if v {
					dortgen(a, b, c, d)
				} else {
					dortgen(a, d, c, b)
				}
			}
		}
	}
	return out
}

// IcBosluklariDoldur, dışarıyla (ızgara sınırıyla) bağlantısı olmayan boş
// vokselleri doldurur: iç dolgu deseni ve kapalı boşluklar katı sayılır.
// Boş vokseller X boyunca koşulara (run) ayrılır; komşu satırlardaki örtüşen
// koşular birleşim-bul ile bağlanır (6-komşuluk). Sınıra değmeyen bileşenler doldurulur.
func (g *Izgara) IcBosluklariDoldur() int {
	type kosu struct{ i0, i1 int32 } // [i0, i1)
	satirlar := make([][]kosu, g.ny*g.nz)
	var wg sync.WaitGroup
	var sira atomic.Int64
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				s := int(sira.Add(1)) - 1
				if s >= len(satirlar) {
					return
				}
				j, k := s%g.ny, s/g.ny
				var ks []kosu
				i := 0
				for i < g.nx {
					for i < g.nx && g.dolu(i, j, k) {
						i++
					}
					if i >= g.nx {
						break
					}
					b := i
					for i < g.nx && !g.dolu(i, j, k) {
						i++
					}
					ks = append(ks, kosu{int32(b), int32(i)})
				}
				satirlar[s] = ks
			}
		}()
	}
	wg.Wait()
	// Koşulara genel indeks
	bas := make([]int32, len(satirlar)+1)
	for s, ks := range satirlar {
		bas[s+1] = bas[s] + int32(len(ks))
	}
	n := int(bas[len(satirlar)])
	ebeveyn := make([]int32, n)
	for i := range ebeveyn {
		ebeveyn[i] = int32(i)
	}
	var bul func(int32) int32
	bul = func(x int32) int32 {
		for ebeveyn[x] != x {
			ebeveyn[x] = ebeveyn[ebeveyn[x]]
			x = ebeveyn[x]
		}
		return x
	}
	birles := func(a, b int32) {
		ra, rb := bul(a), bul(b)
		if ra != rb {
			ebeveyn[ra] = rb
		}
	}
	// Örtüşen koşuları birleştir (iki işaretçi)
	bagla := func(s1, s2 int) {
		a, b := satirlar[s1], satirlar[s2]
		p, q := 0, 0
		for p < len(a) && q < len(b) {
			if a[p].i0 < b[q].i1 && b[q].i0 < a[p].i1 {
				birles(bas[s1]+int32(p), bas[s2]+int32(q))
			}
			if a[p].i1 < b[q].i1 {
				p++
			} else {
				q++
			}
		}
	}
	for k := 0; k < g.nz; k++ {
		for j := 0; j < g.ny; j++ {
			s := k*g.ny + j
			if j > 0 {
				bagla(s, s-1)
			}
			if k > 0 {
				bagla(s, s-g.ny)
			}
		}
	}
	// Sınıra değen bileşenler dış
	dis := make([]bool, n)
	for k := 0; k < g.nz; k++ {
		for j := 0; j < g.ny; j++ {
			s := k*g.ny + j
			for p, x := range satirlar[s] {
				if j == 0 || k == 0 || j == g.ny-1 || k == g.nz-1 || x.i0 == 0 || int(x.i1) == g.nx {
					dis[bul(bas[s]+int32(p))] = true
				}
			}
		}
	}
	dolan := 0
	for k := 0; k < g.nz; k++ {
		for j := 0; j < g.ny; j++ {
			s := k*g.ny + j
			for p, x := range satirlar[s] {
				if !dis[bul(bas[s]+int32(p))] {
					for i := int(x.i0); i < int(x.i1); i++ {
						g.koy(i, j, k)
						dolan++
					}
				}
			}
		}
	}
	return dolan
}

// ManifoldDuzelt, yüzeyi manifold dışı yapan belirsiz hücreleri (2×2×2 vokselde
// dolu ya da boş köşelerin 6-komşulukla tek parça olmadığı durumlar: köşegen
// temaslar) tamamen doldurur. Değişiklik kalmayana dek (en çok 40 tur) tekrarlar.
// Etki en fazla bir voksel kalınlığındadır.
func (g *Izgara) ManifoldDuzelt() int {
	toplam := 0
	for tur := 0; tur < 40; tur++ {
		var degisen atomic.Int64
		// Önce belirsiz hücreleri bul, sonra doldur (aynı turda okuma/yazma karışmasın)
		bul := make([][]int32, g.nz)
		var wg sync.WaitGroup
		var sira atomic.Int64
		for w := 0; w < runtime.NumCPU(); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// Kenarlarda 2 voksel boş pay var: sınır hücreleri belirsiz olamaz
				for {
					k := int(sira.Add(1)) - 1
					if k >= g.nz-1 {
						return
					}
					var liste []int32
					for j := 0; j < g.ny-1; j++ {
						for i := 0; i < g.nx-1; i++ {
							var m uint8
							for c := 0; c < 8; c++ {
								if g.dolu(i+c&1, j+(c>>1)&1, k+(c>>2)&1) {
									m |= 1 << c
								}
							}
							if m != 0 && m != 0xff && belirsiz[m] {
								liste = append(liste, int32(i), int32(j))
							}
						}
					}
					bul[k] = liste
				}
			}()
		}
		wg.Wait()
		for k, liste := range bul {
			for p := 0; p+1 < len(liste); p += 2 {
				i, j := int(liste[p]), int(liste[p+1])
				for c := 0; c < 8; c++ {
					ii, jj, kk := i+c&1, j+(c>>1)&1, k+(c>>2)&1
					if ii >= 0 && jj >= 0 && kk >= 0 && ii < g.nx && jj < g.ny && kk < g.nz && !g.dolu(ii, jj, kk) {
						g.koy(ii, jj, kk)
						degisen.Add(1)
					}
				}
			}
		}
		toplam += int(degisen.Load())
		if degisen.Load() == 0 {
			break
		}
	}
	return toplam
}

// belirsiz[m]: 8 bitlik hücre deseninde dolu ya da boş köşeler 6-komşulukla
// birden fazla parçaya ayrılıyorsa true (surface nets'te manifold dışı tepe üretir).
var belirsiz = func() (t [256]bool) {
	parcaSayisi := func(m uint8, deger bool) int {
		var gorulen uint8
		n := 0
		for c := 0; c < 8; c++ {
			if (m&(1<<c) != 0) != deger || gorulen&(1<<c) != 0 {
				continue
			}
			n++
			yigin := []int{c}
			gorulen |= 1 << c
			for len(yigin) > 0 {
				x := yigin[len(yigin)-1]
				yigin = yigin[:len(yigin)-1]
				for _, b := range []int{1, 2, 4} { // eksen komşuları: tek bit farkı
					y := x ^ b
					if (m&(1<<y) != 0) == deger && gorulen&(1<<y) == 0 {
						gorulen |= 1 << y
						yigin = append(yigin, y)
					}
				}
			}
		}
		return n
	}
	for m := 0; m < 256; m++ {
		t[m] = parcaSayisi(uint8(m), true) > 1 || parcaSayisi(uint8(m), false) > 1
	}
	return
}()

// KucukParcalariSil, en büyük katı bileşenin hacminin %oran'ından küçük
// bağlı katı bileşenleri (sızıntı, ip, kopuk damla) siler. 6-komşuluklu
// koşu (run) bileşenleri birleşim-bul ile bulunur. Silinen voksel sayısını döndürür.
func (g *Izgara) KucukParcalariSil(oran float64) int {
	type kosu struct{ i0, i1 int32 }
	satirlar := make([][]kosu, g.ny*g.nz)
	for s := range satirlar {
		j, k := s%g.ny, s/g.ny
		var ks []kosu
		i := 0
		for i < g.nx {
			for i < g.nx && !g.dolu(i, j, k) {
				i++
			}
			if i >= g.nx {
				break
			}
			b := i
			for i < g.nx && g.dolu(i, j, k) {
				i++
			}
			ks = append(ks, kosu{int32(b), int32(i)})
		}
		satirlar[s] = ks
	}
	bas := make([]int32, len(satirlar)+1)
	for s, ks := range satirlar {
		bas[s+1] = bas[s] + int32(len(ks))
	}
	n := int(bas[len(satirlar)])
	ebeveyn := make([]int32, n)
	for i := range ebeveyn {
		ebeveyn[i] = int32(i)
	}
	bul := func(x int32) int32 {
		for ebeveyn[x] != x {
			ebeveyn[x] = ebeveyn[ebeveyn[x]]
			x = ebeveyn[x]
		}
		return x
	}
	bagla := func(s1, s2 int) {
		a, b := satirlar[s1], satirlar[s2]
		p, q := 0, 0
		for p < len(a) && q < len(b) {
			if a[p].i0 < b[q].i1 && b[q].i0 < a[p].i1 {
				ra, rb := bul(bas[s1]+int32(p)), bul(bas[s2]+int32(q))
				if ra != rb {
					ebeveyn[ra] = rb
				}
			}
			if a[p].i1 < b[q].i1 {
				p++
			} else {
				q++
			}
		}
	}
	for k := 0; k < g.nz; k++ {
		for j := 0; j < g.ny; j++ {
			s := k*g.ny + j
			if j > 0 {
				bagla(s, s-1)
			}
			if k > 0 {
				bagla(s, s-g.ny)
			}
		}
	}
	boyut := make([]int64, n)
	var enBuyuk int64
	for s, ks := range satirlar {
		for p, x := range ks {
			r := bul(bas[s] + int32(p))
			boyut[r] += int64(x.i1 - x.i0)
			enBuyuk = max(enBuyuk, boyut[r])
		}
	}
	sinir := int64(float64(enBuyuk) * oran)
	silinen := 0
	for s, ks := range satirlar {
		j, k := s%g.ny, s/g.ny
		for p, x := range ks {
			if boyut[bul(bas[s]+int32(p))] < sinir {
				for i := int(x.i0); i < int(x.i1); i++ {
					n := g.indeks(i, j, k)
					g.bit[n>>6] &^= 1 << (uint(n) & 63)
					silinen++
				}
			}
		}
	}
	return silinen
}
