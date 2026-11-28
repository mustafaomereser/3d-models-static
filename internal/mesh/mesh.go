// Package mesh, STL üçgen çorbasından indeksli, komşuluk bilgisi olan
// bir mesh kurar: vertex birleştirme (weld), kenar haritası, komşu üçgenler,
// kapalılık (watertight) kontrolü ve BVH.
package mesh

import (
	"math"
	"sync/atomic"

	"fdm-analizor/internal/stl"
)

// Kenar, iki tepe arasındaki benzersiz kenardır (A < B).
type Kenar struct {
	A, B int32
	U    [2]int32 // bu kenara bağlı ilk iki üçgen; yoksa -1
	Sayi int32    // bağlı üçgen sayısı: 1 = açık, 2 = normal, >2 = manifold dışı
}

// Topoloji, mesh'in sağlık raporudur.
type Topoloji struct {
	HamUcgen          int     `json:"hamUcgen"`
	DejenereUcgen     int     `json:"dejenereUcgen"`    // weld sonrası iki köşesi aynı olup atılan
	SifirAlanliUcgen  int     `json:"sifirAlanliUcgen"` // tutulan ama alanı ~0 olan
	TepeSayisi        int     `json:"tepeSayisi"`
	UcgenSayisi       int     `json:"ucgenSayisi"`
	KenarSayisi       int     `json:"kenarSayisi"`
	AcikKenar         int     `json:"acikKenar"`
	ManifoldDisiKenar int     `json:"manifoldDisiKenar"`
	YonTutarsizKenar  int     `json:"yonTutarsizKenar"`
	KabukSayisi       int     `json:"kabukSayisi"`
	ParcaSayisi       int     `json:"parcaSayisi"`
	Kapali            bool    `json:"kapali"`
	HacimMM3          float64 `json:"hacimMM3"`
	AlanMM2           float64 `json:"alanMM2"`
	TersCevrildi      bool    `json:"tersCevrildi"` // hacim negatif olduğu için yüzler çevrildi
	ArtikKabuk        int     `json:"artikKabuk"`   // atılan ihmal edilebilir kabuk sayısı
	WeldToleransi     float64 `json:"weldToleransi"`
}

// Mesh, analizlerin üzerinde çalıştığı indeksli üçgen ağıdır.
type Mesh struct {
	Tepeler    []Vec3
	Ucgenler   [][3]int32
	Normaller  []Vec3    // birim yüz normali (sarım sırasından; dışa doğru)
	Alanlar    []float64 // yüz alanı (mm²)
	Kenarlar   []Kenar
	UcgenKenar [][3]int32 // üçgenin i. kenarı (v[i] -> v[i+1]) için Kenarlar indeksi
	Komsu      [][3]int32 // i. kenarın karşısındaki komşu üçgen; açık/manifold dışı ise -1
	Parcalar   []Parca    // üçgenler parçaya göre ardışık sıralıdır
	Min, Max   Vec3
	Topo       Topoloji

	// Kabuklar: son düzendeki kabuklar ve üçgen → kabuk eşlemesi (Kur doldurur;
	// elle kurulan mesh'lerde nil olabilir). Sınırlı parite testleri için.
	Kabuklar   []KabukBilgi
	UcgenKabuk []int32
	izgara     atomic.Pointer[kabukIzgara]

	ekHam    []int32 // KurEk: ham üçgen → hedef ham üçgen (geçici)
	ekGecici []int32 // weld sonrası: üçgen → hedef üçgen (parcalariKur'a dek)
}

// Kosegen, sınır kutusunun köşegen uzunluğu.
func (m *Mesh) Kosegen() float64 { return m.Max.Sub(m.Min).Len() }

// Merkez, üçgenin ağırlık merkezi.
func (m *Mesh) Merkez(t int) Vec3 {
	u := m.Ucgenler[t]
	return m.Tepeler[u[0]].Add(m.Tepeler[u[1]]).Add(m.Tepeler[u[2]]).Scale(1.0 / 3)
}

// Kur, STL üçgenlerinden mesh oluşturur. tolerans <= 0 ise model
// boyutuna göre otomatik seçilir.
func Kur(ham []stl.Ucgen, tolerans float64) *Mesh { return KurEk(ham, tolerans, nil) }

// KurEk, Kur gibidir; ekHedef verilirse (len(ham) uzunlukta, -1 = yok) o ham üçgenin
// ait olduğu kabuk, hedef ham üçgenin bulunduğu gövdeye doğrudan katılır. Takviye
// kaburgaları için: iç/dış ışın testine girmez, açık (kapalı olmayan) gövdelerde de
// doğru parçaya bağlanır ve binlerce kaburgada kurulum hızlı kalır.
func KurEk(ham []stl.Ucgen, tolerans float64, ekHedef []int32) *Mesh {
	m := &Mesh{}
	if len(ekHedef) != len(ham) {
		ekHedef = nil
	}
	m.ekHam = ekHedef
	m.Topo.HamUcgen = len(ham)

	// Sınır kutusu (tolerans seçimi için)
	mn := Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}
	mx := Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for i := range ham {
		for _, v := range ham[i].V {
			p := Vec3{float64(v[0]), float64(v[1]), float64(v[2])}
			mn, mx = MinV(mn, p), MaxV(mx, p)
		}
	}
	if len(ham) == 0 {
		mn, mx = Vec3{}, Vec3{}
	}
	m.Min, m.Max = mn, mx
	if tolerans <= 0 {
		tolerans = math.Max(mx.Sub(mn).Len()*1e-7, 1e-6)
	}
	m.Topo.WeldToleransi = tolerans

	m.weld(ham, tolerans)
	m.ekHam = nil
	m.kenarKur()     // geçici: kabukları bulmak için komşuluk
	m.parcalariKur() // kabuk sınıflandırma, yön düzeltme, parçaya göre sıralama
	m.normalAlan()
	m.kenarKur() // kesin komşuluk (sıralama sonrası)
	for i := range m.Parcalar {
		p := &m.Parcalar[i]
		for t := p.Bas; t < p.Son; t++ {
			p.AlanMM2 += m.Alanlar[t]
		}
	}
	return m
}

// weld, aynı konumdaki (tolerans ızgarasına yuvarlanmış) tepeleri birleştirir
// ve iki köşesi çakışan dejenere üçgenleri atar.
func (m *Mesh) weld(ham []stl.Ucgen, tol float64) {
	inv := 1 / tol
	harita := yeniTepeTablosu(len(ham)/2 + 16)
	m.Tepeler = make([]Vec3, 0, len(ham)/2+16)
	m.Ucgenler = make([][3]int32, 0, len(ham))

	var hamYeni []int32
	if m.ekHam != nil {
		hamYeni = make([]int32, len(ham))
		m.ekGecici = make([]int32, 0, len(ham))
	}
	for i := range ham {
		if hamYeni != nil {
			hamYeni[i] = -1
		}
		var idx [3]int32
		for k, v := range ham[i].V {
			p := Vec3{float64(v[0]), float64(v[1]), float64(v[2])}
			anahtar := [3]int64{
				int64(math.Round(p[0] * inv)),
				int64(math.Round(p[1] * inv)),
				int64(math.Round(p[2] * inv)),
			}
			id, yeni := harita.bulVeyaEkle(anahtar)
			if yeni {
				m.Tepeler = append(m.Tepeler, p)
			}
			idx[k] = id
		}
		if idx[0] == idx[1] || idx[1] == idx[2] || idx[0] == idx[2] {
			m.Topo.DejenereUcgen++
			continue
		}
		if hamYeni != nil {
			hamYeni[i] = int32(len(m.Ucgenler))
			m.ekGecici = append(m.ekGecici, m.ekHam[i])
		}
		m.Ucgenler = append(m.Ucgenler, idx)
	}
	for t, h := range m.ekGecici {
		if h >= 0 && int(h) < len(hamYeni) {
			m.ekGecici[t] = hamYeni[h]
		} else {
			m.ekGecici[t] = -1
		}
	}
	m.Topo.TepeSayisi = len(m.Tepeler)
	m.Topo.UcgenSayisi = len(m.Ucgenler)
}

// normalAlan, yüz normallerini ve alanlarını hesaplar.
func (m *Mesh) normalAlan() {
	n := len(m.Ucgenler)
	m.Normaller = make([]Vec3, n)
	m.Alanlar = make([]float64, n)
	diag := m.Kosegen()
	esik := diag * diag * 1e-14
	for i, u := range m.Ucgenler {
		a, b, c := m.Tepeler[u[0]], m.Tepeler[u[1]], m.Tepeler[u[2]]
		cr := b.Sub(a).Cross(c.Sub(a))
		l := cr.Len()
		m.Alanlar[i] = l / 2
		m.Topo.AlanMM2 += l / 2
		if l <= esik {
			m.Topo.SifirAlanliUcgen++
			continue // normal sıfır kalır; analizlerde atlanır
		}
		m.Normaller[i] = cr.Scale(1 / l)
	}
}

// kenarKur, kenar haritasını, üçgen-kenar ilişkisini ve komşuları kurar;
// açık, manifold dışı ve yönü tutarsız kenarları sayar.
func (m *Mesh) kenarKur() {
	m.Topo.AcikKenar, m.Topo.ManifoldDisiKenar, m.Topo.YonTutarsizKenar = 0, 0, 0
	n := len(m.Ucgenler)
	harita := yeniKenarTablosu(n*3/2 + 16)
	m.Kenarlar = make([]Kenar, 0, n*3/2+16)
	m.UcgenKenar = make([][3]int32, n)
	ilkIleri := make([]bool, 0, n*3/2+16) // ilk üçgende kenar A->B yönünde mi
	tutarsiz := make([]bool, 0, n*3/2+16)

	for t, u := range m.Ucgenler {
		for i := 0; i < 3; i++ {
			a, b := u[i], u[(i+1)%3]
			ileri := true
			if a > b {
				a, b = b, a
				ileri = false
			}
			anahtar := uint64(uint32(a))<<32 | uint64(uint32(b))
			e, ok := harita.bulVeyaEkle(anahtar, int32(len(m.Kenarlar)))
			if !ok {
				m.Kenarlar = append(m.Kenarlar, Kenar{A: a, B: b, U: [2]int32{-1, -1}})
				ilkIleri = append(ilkIleri, ileri)
				tutarsiz = append(tutarsiz, false)
			} else if m.Kenarlar[e].Sayi == 1 && ilkIleri[e] == ileri {
				// Komşu iki üçgen kenarı aynı yönde dolaşıyor → normal yönleri tutarsız
				tutarsiz[e] = true
			}
			k := &m.Kenarlar[e]
			if k.Sayi < 2 {
				k.U[k.Sayi] = int32(t)
			}
			k.Sayi++
			m.UcgenKenar[t][i] = e
		}
	}

	m.Komsu = make([][3]int32, n)
	for t := range m.Komsu {
		for i := 0; i < 3; i++ {
			k := m.Kenarlar[m.UcgenKenar[t][i]]
			m.Komsu[t][i] = -1
			if k.Sayi == 2 {
				if k.U[0] == int32(t) {
					m.Komsu[t][i] = k.U[1]
				} else {
					m.Komsu[t][i] = k.U[0]
				}
			}
		}
	}

	for e, k := range m.Kenarlar {
		switch {
		case k.Sayi == 1:
			m.Topo.AcikKenar++
		case k.Sayi > 2:
			m.Topo.ManifoldDisiKenar++
		case tutarsiz[e]:
			m.Topo.YonTutarsizKenar++
		}
	}
	m.Topo.KenarSayisi = len(m.Kenarlar)
	m.Topo.Kapali = n > 0 && m.Topo.AcikKenar == 0 && m.Topo.ManifoldDisiKenar == 0 && m.Topo.YonTutarsizKenar == 0
}

// Birlesim, birleşim-bul (union-find) veri yapısı.
type Birlesim struct {
	ebeveyn []int32
	sayi    int
}

// YeniBirlesim, n elemanlı birleşim-bul oluşturur.
func YeniBirlesim(n int) *Birlesim {
	b := &Birlesim{ebeveyn: make([]int32, n), sayi: n}
	for i := range b.ebeveyn {
		b.ebeveyn[i] = int32(i)
	}
	return b
}

// Bul, elemanın kök temsilcisini döndürür (yol sıkıştırmalı).
func (b *Birlesim) Bul(x int) int {
	for int(b.ebeveyn[x]) != x {
		b.ebeveyn[x] = b.ebeveyn[b.ebeveyn[x]]
		x = int(b.ebeveyn[x])
	}
	return x
}

// Birlestir, iki kümeyi birleştirir.
func (b *Birlesim) Birlestir(x, y int) {
	rx, ry := b.Bul(x), b.Bul(y)
	if rx != ry {
		b.ebeveyn[rx] = int32(ry)
		b.sayi--
	}
}

// KumeSayisi, ayrık küme sayısı.
func (b *Birlesim) KumeSayisi() int { return b.sayi }
