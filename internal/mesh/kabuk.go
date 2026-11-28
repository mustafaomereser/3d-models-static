package mesh

import (
	"math"
	"sync"
)

// KabukBilgi, son parça düzenindeki bir kabuk.
type KabukBilgi struct {
	Min, Max Vec3
	Kapali   bool
	Parca    int
	Hacim    float64 // mm³ (mutlak)
	Gomulu   bool    // başka bir katıyla çakışıp onun parçasına katılmış (ör. takviye kaburgası)
	Ek       bool    // KurEk ile bildirilmiş ek (takviye kaburgası)
}

// EkKabuk, kabuğun gövdeye gömülü küçük bir ek (takviye kaburgası gibi) olup olmadığı:
// parçasının hacminin %2'sinden küçük, çakışan katı.
func (m *Mesh) EkKabuk(k int32) bool {
	if k < 0 || int(k) >= len(m.Kabuklar) {
		return false
	}
	kb := &m.Kabuklar[k]
	return kb.Ek || kb.Gomulu && kb.Parca < len(m.Parcalar) && kb.Hacim < 0.02*m.Parcalar[kb.Parca].HacimMM3
}

// EkKabukUcgeni, üçgenin ek kabuğa ait olup olmadığı.
func (m *Mesh) EkKabukUcgeni(t int32) bool {
	return m.UcgenKabuk != nil && t >= 0 && int(t) < len(m.UcgenKabuk) && m.EkKabuk(m.UcgenKabuk[t])
}

// AnaKabukSayisi, parçanın ek kabuklar dışındaki kabuk sayısı (dış kabuk + iç boşluklar + büyük çakışanlar).
func (m *Mesh) AnaKabukSayisi(p int) int {
	if m.Kabuklar == nil {
		return m.Parcalar[p].KabukSayisi
	}
	n := 0
	for k := range m.Kabuklar {
		if m.Kabuklar[k].Parca == p && !m.EkKabuk(int32(k)) {
			n++
		}
	}
	return n
}

// kabukIzgara, kabuk sınır kutularını düzgün bir ızgaraya dağıtır: bir noktayı
// içerebilecek kabuklar tek hücreye bakarak bulunur.
type kabukIzgara struct {
	n        int
	min, boy Vec3
	hucre    [][]int32
}

const izgaraN = 48

var izgaraMu sync.Mutex

func (m *Mesh) kabukIzgarasi() *kabukIzgara {
	if g := m.izgara.Load(); g != nil {
		return g
	}
	izgaraMu.Lock()
	defer izgaraMu.Unlock()
	if g := m.izgara.Load(); g != nil {
		return g
	}
	g := &kabukIzgara{n: izgaraN, min: m.Min, hucre: make([][]int32, izgaraN*izgaraN*izgaraN)}
	for i := 0; i < 3; i++ {
		g.boy[i] = math.Max(m.Max[i]-m.Min[i], 1e-9) / izgaraN
	}
	for k, kb := range m.Kabuklar {
		a, b := g.hucreNo(kb.Min), g.hucreNo(kb.Max)
		for z := a[2]; z <= b[2]; z++ {
			for y := a[1]; y <= b[1]; y++ {
				for x := a[0]; x <= b[0]; x++ {
					h := (z*g.n+y)*g.n + x
					g.hucre[h] = append(g.hucre[h], int32(k))
				}
			}
		}
	}
	m.izgara.Store(g)
	return g
}

func (g *kabukIzgara) hucreNo(p Vec3) [3]int {
	var c [3]int
	for i := 0; i < 3; i++ {
		c[i] = min(max(int((p[i]-g.min[i])/g.boy[i]), 0), g.n-1)
	}
	return c
}

// AdayKabuklar, sınır kutusu p'yi içeren kabukları out'a ekler.
func (m *Mesh) AdayKabuklar(p Vec3, out []int32) []int32 {
	if len(m.Kabuklar) == 0 {
		return out
	}
	g := m.kabukIzgarasi()
	c := g.hucreNo(p)
	tol := m.Topo.WeldToleransi
	for _, k := range g.hucre[(c[2]*g.n+c[1])*g.n+c[0]] {
		kb := &m.Kabuklar[k]
		if p[0] >= kb.Min[0]-tol && p[0] <= kb.Max[0]+tol &&
			p[1] >= kb.Min[1]-tol && p[1] <= kb.Max[1]+tol &&
			p[2] >= kb.Min[2]-tol && p[2] <= kb.Max[2]+tol {
			out = append(out, k)
		}
	}
	return out
}

// MalzemeIcindeKabuk, MalzemeIcinde ile aynı parite testidir; ancak yalnız sınır
// kutusu p'yi içeren kabukları sayar ve ışını o kutulardan çıktığı yerde keser.
// Kutusu p'yi içermeyen kapalı bir kabuk p'yi çift sayıda keser, sonucu değiştirmez;
// bu yüzden sonuç tam aramayla aynıdır, maliyet ise çok daha düşüktür.
// haric: bilinen biçimde p'nin dışında kaldığı kabuk (ör. az önce çıkılan yüzün
// kabuğu); -1 ise yok sayılmaz.
func (b *BVH) MalzemeIcindeKabuk(m *Mesh, p Vec3, haric int32) bool {
	if m.UcgenKabuk == nil {
		return b.MalzemeIcinde(p)
	}
	var tampon [32]int32
	aday := m.AdayKabuklar(p, tampon[:0])
	n := 0
	for _, k := range aday {
		if k != haric {
			aday[n] = k
			n++
		}
	}
	aday = aday[:n]
	if len(aday) == 0 {
		return false
	}
	d := pariteYonu
	inv := Vec3{1 / d[0], 1 / d[1], 1 / d[2]}
	tMax := 0.0
	for _, k := range aday {
		kb := &m.Kabuklar[k]
		if t := kutuCikis(kb.Min, kb.Max, p, inv); t > tMax {
			tMax = t
		}
	}
	tMax += m.Topo.WeldToleransi * 10
	tol := m.Topo.WeldToleransi
	say := b.sayAralik(p, d, 0, tMax, func(t int32) bool {
		k := m.UcgenKabuk[t]
		if k == haric {
			return false
		}
		kb := &m.Kabuklar[k]
		return p[0] >= kb.Min[0]-tol && p[0] <= kb.Max[0]+tol &&
			p[1] >= kb.Min[1]-tol && p[1] <= kb.Max[1]+tol &&
			p[2] >= kb.Min[2]-tol && p[2] <= kb.Max[2]+tol
	})
	return say%2 == 1
}

// kutuCikis, kutunun içindeki (ya da yakınındaki) o noktasından çıkan ışının kutudan çıkış mesafesi.
func kutuCikis(mn, mx, o, inv Vec3) float64 {
	t := math.Inf(1)
	for a := 0; a < 3; a++ {
		var s float64
		if inv[a] >= 0 {
			s = (mx[a] - o[a]) * inv[a]
		} else {
			s = (mn[a] - o[a]) * inv[a]
		}
		if s < t {
			t = s
		}
	}
	return math.Max(t, 0)
}

// sayAralik, Say gibidir; yalnız (tMin, tMax) aralığındaki kesişimleri sayar.
func (b *BVH) sayAralik(o, d Vec3, tMin, tMax float64, filtre func(int32) bool) int {
	if len(b.Dugumler) == 0 {
		return 0
	}
	inv := Vec3{1 / d[0], 1 / d[1], 1 / d[2]}
	var yigin [64]int32
	sp := 1
	sayi := 0
	for sp > 0 {
		sp--
		dg := &b.Dugumler[yigin[sp]]
		if kutuKesis(dg.Min, dg.Max, o, inv, tMin, tMax) == math.Inf(1) {
			continue
		}
		if dg.Sayi > 0 {
			for i := dg.Sol; i < dg.Sol+dg.Sayi; i++ {
				if !filtre(b.Sira[i]) {
					continue
				}
				if t, ok := ucgenKesis(o, d, b.v0[i], b.e1[i], b.e2[i]); ok && t > tMin && t < tMax {
					sayi++
				}
			}
			continue
		}
		if sp+2 > len(yigin) {
			continue
		}
		yigin[sp], yigin[sp+1] = dg.Sol, dg.Sol+1
		sp += 2
	}
	return sayi
}
