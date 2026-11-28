package mesh

import (
	"container/heap"
	"math"

	"fdm-analizor/internal/stl"
)

// KalinlastirBolge, bir kalınlaştırma isteği: hangi üçgenler, ne kadar.
type KalinlastirBolge struct {
	Ucgenler []int32
	Miktar   float64 // mm, dış normal yönünde
}

// Kalinlastir, verilen bölgelerin tepelerini açı ağırlıklı tepe normali
// boyunca dışa iter. Bölge dışındaki tepeler 'gecis' (mm) mesafesinde yumuşak
// geçişle daha az itilir. Topoloji değişmez; kapalı mesh kapalı kalır.
// koru true ise her tepe kendi parçasının orijinal sınır kutusu içinde tutulur:
// dış ölçü büyümez, malzeme içe (boşluk tarafına) eklenir.
func Kalinlastir(m *Mesh, bolgeler []KalinlastirBolge, gecis float64, koru bool) []stl.Ucgen {
	nv := len(m.Tepeler)
	kaydir := make([]float64, nv)
	komsu := m.tepeKomsulari()
	nr := m.TepeNormalleri()
	mt := yeniMesafeTampon(nv)
	// Miktarı 0,02 mm'ye kadar aynı olan bölgeler tek Dijkstra'da birleşir: on binlerce küçük
	// bölgede her biri için ayrı tarama yerine en fazla birkaç yüz tarama yapılır
	// (yuvarlama yukarı: duvar hedefin altında kalmaz).
	gruplar := map[int64]*KalinlastirBolge{}
	var sira []int64
	for _, b := range bolgeler {
		if b.Miktar <= 0 || len(b.Ucgenler) == 0 {
			continue
		}
		k := int64(math.Ceil(b.Miktar / 0.02))
		g, ok := gruplar[k]
		if !ok {
			g = &KalinlastirBolge{Miktar: float64(k) * 0.02}
			gruplar[k] = g
			sira = append(sira, k)
		}
		g.Ucgenler = append(g.Ucgenler, b.Ucgenler...)
	}
	birlesik := make([]KalinlastirBolge, 0, len(sira))
	for _, k := range sira {
		birlesik = append(birlesik, *gruplar[k])
	}
	for _, b := range birlesik {
		if b.Miktar <= 0 || len(b.Ucgenler) == 0 {
			continue
		}
		mt.hesapla(m, komsu, b.Ucgenler, gecis)
		for _, v := range mt.dokunulan {
			d := mt.d[v]
			var w float64
			if d == 0 {
				w = 1
			} else if gecis > 0 && d < gecis {
				s := d / gecis
				w = 1 - s*s*(3-2*s) // smoothstep tersi
			}
			if k := b.Miktar * w; k > kaydir[v] {
				kaydir[v] = k
			}
		}
	}
	// Düzlemsel ofset: tepe, komşu her yüz düzlemi d kadar kayacak şekilde
	// 1 / min(n_tepe · n_yüz) ile ölçeklenir (kutu köşesinde √3). Keskin
	// kenarlarda patlamaması için ölçek 3 ile sınırlanır.
	enKucuk := make([]float64, nv)
	for i := range enKucuk {
		enKucuk[i] = 1
	}
	for t, u := range m.Ucgenler {
		n := m.Normaller[t]
		if n == (Vec3{}) {
			continue
		}
		for _, v := range u {
			if d := nr[v].Dot(n); d < enKucuk[v] {
				enKucuk[v] = d
			}
		}
	}
	// Dış ölçüyü koru: tepe → parça sınır kutusu
	var kutuMin, kutuMax []Vec3
	if koru && len(m.Parcalar) > 0 {
		kutuMin, kutuMax = make([]Vec3, nv), make([]Vec3, nv)
		for _, p := range m.Parcalar {
			for t := p.Bas; t < p.Son; t++ {
				for _, v := range m.Ucgenler[t] {
					kutuMin[v], kutuMax[v] = p.Min, p.Max
				}
			}
		}
	}
	yeni := make([]Vec3, nv)
	for i, p := range m.Tepeler {
		olcek := 1 / math.Max(enKucuk[i], 1.0/3)
		q := p.Add(nr[i].Scale(kaydir[i] * olcek))
		if kutuMin != nil {
			q = MaxV(kutuMin[i], MinV(kutuMax[i], q))
		}
		yeni[i] = q
	}
	return corbaYap(m.Ucgenler, yeni)
}

// tepeKomsulari, kenar listesinden tepe komşuluk listesi.
func (m *Mesh) tepeKomsulari() [][]int32 {
	k := make([][]int32, len(m.Tepeler))
	for _, e := range m.Kenarlar {
		k[e.A] = append(k[e.A], e.B)
		k[e.B] = append(k[e.B], e.A)
	}
	return k
}

// mesafeTampon, bölge başına Dijkstra için yeniden kullanılan tampon. Binlerce küçük
// bölgede her seferinde harita/kuyruk ayırmak yerine (eskiden tüm modelde ~1 dk) dizi
// kullanılır ve yalnız dokunulan tepeler sıfırlanır.
type mesafeTampon struct {
	d         []float64
	dokunulan []int32
	pq        oncelik
}

func yeniMesafeTampon(nv int) *mesafeTampon {
	d := make([]float64, nv)
	for i := range d {
		d[i] = -1
	}
	return &mesafeTampon{d: d}
}

// hesapla, bölge tepelerinden (mesafe 0) kenarlar üzerinden en fazla 'sinir' mm uzağa
// kadar jeodezik yaklaşık mesafeyi (Dijkstra) hesaplar; sonuç d[dokunulan] içindedir.
func (mt *mesafeTampon) hesapla(m *Mesh, komsu [][]int32, ucgenler []int32, sinir float64) {
	for _, v := range mt.dokunulan {
		mt.d[v] = -1
	}
	mt.dokunulan = mt.dokunulan[:0]
	mt.pq = mt.pq[:0]
	for _, t := range ucgenler {
		for _, v := range m.Ucgenler[t] {
			if mt.d[v] < 0 {
				mt.d[v] = 0
				mt.dokunulan = append(mt.dokunulan, v)
				heap.Push(&mt.pq, oge{v, 0})
			}
		}
	}
	for mt.pq.Len() > 0 {
		o := heap.Pop(&mt.pq).(oge)
		if o.d > mt.d[o.v] {
			continue
		}
		for _, w := range komsu[o.v] {
			nd := o.d + m.Tepeler[w].Sub(m.Tepeler[o.v]).Len()
			if nd >= sinir {
				continue
			}
			if eski := mt.d[w]; eski < 0 || nd < eski {
				if eski < 0 {
					mt.dokunulan = append(mt.dokunulan, w)
				}
				mt.d[w] = nd
				heap.Push(&mt.pq, oge{w, nd})
			}
		}
	}
}

type oge struct {
	v int32
	d float64
}
type oncelik []oge

func (h oncelik) Len() int           { return len(h) }
func (h oncelik) Less(i, j int) bool { return h[i].d < h[j].d }
func (h oncelik) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *oncelik) Push(x any)        { *h = append(*h, x.(oge)) }
func (h *oncelik) Pop() any {
	o := *h
	x := o[len(o)-1]
	*h = o[:len(o)-1]
	return x
}

func corbaYap(ucgenler [][3]int32, p []Vec3) []stl.Ucgen {
	out := make([]stl.Ucgen, len(ucgenler))
	for t, u := range ucgenler {
		a, b, c := p[u[0]], p[u[1]], p[u[2]]
		n := b.Sub(a).Cross(c.Sub(a)).Norm()
		out[t] = stl.Ucgen{Normal: n.f32(), V: [3][3]float32{a.f32(), b.f32(), c.f32()}}
	}
	return out
}

// Takviye, verilen konkav (iç köşe) kenarlar boyunca üçgen kesitli dolgu
// kaburgası (gusset/pah) üretir. boyut: köşeden her iki yüze doğru bacak uzunluğu (mm).
// Üretilen prizmalar ayrı kapalı kabuklardır; yüzeylere 0.05 mm gömülerek
// dilimleyicide gövdeyle birleşmeleri sağlanır.
func Takviye(m *Mesh, kenarlar []int32, boyut float64) []stl.Ucgen {
	u, _ := TakviyeHedefli(m, kenarlar, boyut)
	return u
}

// TakviyeHedefli, Takviye gibidir; ayrıca her kaburga üçgeni için bağlı olduğu gövde
// üçgenini (m'deki indeks, Corba(nil) sırasıyla aynı) döndürür: KurEk'e ipucu olarak verilir.
func TakviyeHedefli(m *Mesh, kenarlar []int32, boyut float64) ([]stl.Ucgen, []int32) {
	var out []stl.Ucgen
	var hedef []int32
	const gom = 0.05
	for _, e := range kenarlar {
		k := m.Kenarlar[e]
		if k.Sayi != 2 {
			continue
		}
		a, b := m.Tepeler[k.A], m.Tepeler[k.B]
		ek := b.Sub(a)
		if ek.Len() < 1e-9 {
			continue
		}
		eh := ek.Norm()
		// Her yüz için kenardan uzaklaşan, yüz düzlemindeki birim yön
		yonu := func(t int32) Vec3 {
			c := m.Tepeler[disTepeMesh(m.Ucgenler[t], k.A, k.B)]
			d := c.Sub(a)
			return d.Sub(eh.Scale(d.Dot(eh))).Norm()
		}
		t0, t1 := yonu(k.U[0]), yonu(k.U[1])
		bis := t0.Add(t1).Norm()
		kay := bis.Scale(-gom) // malzemeye doğru hafif gömme
		// Yüzlere de hafifçe gömmek için bacak uçlarını yüz normalinin tersine kaydır
		n0, n1 := m.Normaller[k.U[0]], m.Normaller[k.U[1]]
		p := [6]Vec3{
			a.Add(kay),
			a.Add(t0.Scale(boyut)).Sub(n0.Scale(gom)),
			a.Add(t1.Scale(boyut)).Sub(n1.Scale(gom)),
			b.Add(kay),
			b.Add(t0.Scale(boyut)).Sub(n0.Scale(gom)),
			b.Add(t1.Scale(boyut)).Sub(n1.Scale(gom)),
		}
		prizma := [][3]int{
			{0, 1, 2}, {3, 5, 4}, // kapaklar
			{0, 3, 4}, {0, 4, 1},
			{1, 4, 5}, {1, 5, 2},
			{2, 5, 3}, {2, 3, 0},
		}
		// Hacim negatifse yönü çevir
		var hacim float64
		for _, f := range prizma {
			hacim += p[f[0]].Dot(p[f[1]].Cross(p[f[2]]))
		}
		for _, f := range prizma {
			i, j, l := f[0], f[1], f[2]
			if hacim < 0 {
				j, l = l, j
			}
			n := p[j].Sub(p[i]).Cross(p[l].Sub(p[i])).Norm()
			out = append(out, stl.Ucgen{Normal: n.f32(), V: [3][3]float32{p[i].f32(), p[j].f32(), p[l].f32()}})
			hedef = append(hedef, k.U[0])
		}
	}
	return out, hedef
}

func disTepeMesh(u [3]int32, a, b int32) int32 {
	for _, v := range u {
		if v != a && v != b {
			return v
		}
	}
	return u[0]
}

// Dondur, birim u vektörünü +Z'ye çeviren dönüşümü (Rodrigues) döndürür.
func Dondur(u Vec3) func(Vec3) Vec3 {
	u = u.Norm()
	z := Vec3{0, 0, 1}
	c := u.Dot(z)
	if c > 1-1e-12 {
		return func(p Vec3) Vec3 { return p }
	}
	if c < -1+1e-12 {
		return func(p Vec3) Vec3 { return Vec3{p[0], -p[1], -p[2]} } // X etrafında 180°
	}
	k := u.Cross(z).Norm()
	s := math.Sqrt(1 - c*c)
	return func(p Vec3) Vec3 {
		return p.Scale(c).Add(k.Cross(p).Scale(s)).Add(k.Scale(k.Dot(p) * (1 - c)))
	}
}
