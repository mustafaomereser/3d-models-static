package mesh

import (
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"

	"fdm-analizor/internal/stl"
)

// Parca, tek bir katı gövde ve onun iç boşluklarından oluşan nesnedir.
// Bir STL dosyası birden fazla parça içerebilir. Mesh üçgenleri parçaya göre
// ardışık sıralandığı için parça [Bas, Son) aralığıyla ifade edilir.
type Parca struct {
	No          int     `json:"no"`
	Bas         int32   `json:"bas"`
	Son         int32   `json:"son"`
	UcgenSayisi int     `json:"ucgenSayisi"`
	KabukSayisi int     `json:"kabukSayisi"` // 1 dış kabuk + iç boşluklar
	HacimMM3    float64 `json:"hacimMM3"`
	AlanMM2     float64 `json:"alanMM2"`
	Min         Vec3    `json:"min"`
	Max         Vec3    `json:"max"`
	Kapali      bool    `json:"kapali"`
}

// kabuk, kenar komşuluğuyla bağlı üçgen kümesi (geçici).
type kabuk struct {
	ucgenler []int32
	hacim    float64 // işaretli hacim
	min, max Vec3
	acik     bool
	derinlik int // iç içe geçme derinliği: çift = katı, tek = boşluk
	ebeveyn  int // içinde bulunduğu kabuk; yoksa -1
	ortak    int // çakıştığı (aynı parçaya katılacağı) katı kabuk; yoksa -1
	parca    int
	alan     float64
	artik    bool // dilimleyici artığı: ihmal edilebilir alan, atılır
	ek       int  // KurEk: katılacağı gövde kabuğu (takviye kaburgası); yoksa -1
}

// parcalariKur, kabukları bulur; iç içe geçmeye göre her kabuğun katı mı
// boşluk mu olduğuna karar verip yönünü buna göre düzeltir; boşlukları
// ait oldukları gövdeyle birleştirip parçaları oluşturur ve üçgenleri
// parçaya göre yeniden sıralar.
func (m *Mesh) parcalariKur() {
	n := len(m.Ucgenler)
	if n == 0 {
		return
	}
	uf := YeniBirlesim(n)
	for _, k := range m.Kenarlar {
		if k.Sayi == 2 {
			uf.Birlestir(int(k.U[0]), int(k.U[1]))
		}
	}
	kokNo := map[int]int{}
	var kabuklar []*kabuk
	for t := 0; t < n; t++ {
		r := uf.Bul(t)
		i, ok := kokNo[r]
		if !ok {
			i = len(kabuklar)
			kokNo[r] = i
			kabuklar = append(kabuklar, &kabuk{
				min: Vec3{math.Inf(1), math.Inf(1), math.Inf(1)},
				max: Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)},
			})
		}
		kb := kabuklar[i]
		kb.ucgenler = append(kb.ucgenler, int32(t))
		u := m.Ucgenler[t]
		a, b, c := m.Tepeler[u[0]], m.Tepeler[u[1]], m.Tepeler[u[2]]
		kb.hacim += a.Dot(b.Cross(c)) / 6
		kb.alan += b.Sub(a).Cross(c.Sub(a)).Len() / 2
		kb.min = MinV(kb.min, MinV(a, MinV(b, c)))
		kb.max = MaxV(kb.max, MaxV(a, MaxV(b, c)))
		for i := 0; i < 3; i++ {
			if m.Kenarlar[m.UcgenKenar[t][i]].Sayi != 2 {
				kb.acik = true
			}
		}
	}
	m.Topo.KabukSayisi = len(kabuklar)
	// Bildirilen ekler (takviye): hedef üçgenin kabuğuna katılır
	for i, kb := range kabuklar {
		kb.ek = -1
		if m.ekGecici == nil {
			continue
		}
		for _, t := range kb.ucgenler {
			if h := m.ekGecici[t]; h >= 0 {
				if j := kokNo[uf.Bul(int(h))]; j != i {
					kb.ek = j
				}
				break
			}
		}
	}
	m.ekGecici = nil
	// Alanı ihmal edilebilir (< 0.01 mm²) açık kabuklar dilimleyici/dönüştürücü
	// artığıdır; parça listesini kirletmemeleri için atılır.
	for _, kb := range kabuklar {
		if kb.alan < 0.01 && kb.acik {
			kb.artik = true
			m.Topo.ArtikKabuk++
		}
	}

	// Büyükten küçüğe: kapsayan kabuk her zaman önce işlenir
	sira := make([]int, len(kabuklar))
	for i := range sira {
		sira[i] = i
	}
	sort.SliceStable(sira, func(i, j int) bool {
		return math.Abs(kabuklar[sira[i]].hacim) > math.Abs(kabuklar[sira[j]].hacim)
	})
	// Birden fazla kabuk varsa iç/dış testleri için geçici BVH (kabuk filtreli parite)
	var bvh *BVH
	kabukNo := make([]int32, n)
	if len(kabuklar) > 1 {
		for i, kb := range kabuklar {
			for _, t := range kb.ucgenler {
				kabukNo[t] = int32(i)
			}
		}
		// BVH yalnız başka bir kabukla sınır kutusu kesişen kapalı kabuklar
		// üzerinde kurulur: ayrık parçalarda (en sık durum) hiç kurulmaz.
		var aday []int32
		for i, c := range kabuklar {
			if c.acik || c.artik || c.ek >= 0 {
				continue
			}
			for j, s := range kabuklar {
				if i != j && !s.artik && s.ek < 0 && kutuKesisir(s.min, s.max, c.min, c.max, 0) {
					aday = append(aday, c.ucgenler...)
					break
				}
			}
		}
		if len(aday) > 0 {
			m.normalAlan()
			bvh = BVHKurSecili(m, aday)
		}
	}
	konum := make([]int, len(kabuklar)) // kabuk -> sıradaki yeri (büyük hacim önce)
	for r, i := range sira {
		konum[i] = r
	}
	// Işın testleri yalnız sabit verilere (kabukNo, konum, BVH) bakar: tüm kabuklar
	// için paralel hesaplanır, kararlar ardından sırayla verilir. Takviye gibi
	// binlerce küçük kabuk eklendiğinde tek çekirdekte dakikalar sürüyordu.
	type isinSonuc struct{ derin, icteki []int }
	sonuclar := make([]isinSonuc, len(kabuklar))
	if bvh != nil {
		is := runtime.NumCPU()
		var sonraki atomic.Int64
		var wg sync.WaitGroup
		for w := 0; w < is; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sayac := make([]int32, len(kabuklar))
				var dokunulan []int32
				for {
					si := int(sonraki.Add(1) - 1)
					if si >= len(sira) {
						return
					}
					kb := kabuklar[sira[si]]
					if kb.ek >= 0 {
						continue // bildirilen ek: test gerekmez
					}
					// Küçük kabuklarda (ör. takviye kaburgası) daha az örnek yeterli
					ornekSay := 8
					if len(kb.ucgenler) < 64 {
						ornekSay = 4
					}
					ornek := m.ornekNoktalar(kb, ornekSay)
					r := isinSonuc{make([]int, len(ornek)), make([]int, len(ornek))}
					for pi, p := range ornek {
						// Tek ışın: daha büyük kapalı kabuklardan kaçının içinde olduğu
						// (iç içe derinlik) ve en içteki kapsayan
						bvh.Gez(p, pariteYonu, 1e-9, func(t int32) {
							k := kabukNo[t]
							if sayac[k] == 0 {
								dokunulan = append(dokunulan, k)
							}
							sayac[k]++
						})
						dr, ek := 0, -1
						for _, k := range dokunulan {
							if konum[k] < si && !kabuklar[k].acik && sayac[k]%2 == 1 {
								dr++
								if ek < 0 || konum[k] > konum[ek] {
									ek = int(k)
								}
							}
							sayac[k] = 0
						}
						dokunulan = dokunulan[:0]
						r.derin[pi], r.icteki[pi] = dr, ek
					}
					sonuclar[sira[si]] = r
				}
			}()
		}
		wg.Wait()
	}
	for _, i := range sira {
		kb := kabuklar[i]
		kb.ebeveyn, kb.ortak = -1, -1
		if kb.ek >= 0 {
			kb.ortak, kb.derinlik = kb.ek, 0
		} else if bvh != nil {
			derin, icteki := sonuclar[i].derin, sonuclar[i].icteki
			tutarli := true
			for _, d := range derin {
				if d != derin[0] {
					tutarli = false
				}
			}
			if tutarli {
				// Tamamen iç içe: tek derinlik boşluk, çift derinlik katı
				kb.derinlik, kb.ebeveyn = derin[0], icteki[0]
			} else {
				// Örneklerin bir kısmı başka bir katının malzemesinde: çakışan katı
				// (ör. gömülü takviye kaburgası). Katı kabul edilir ve o gövdenin parçasına katılır.
				kb.derinlik = -1
				for pi, d := range derin {
					if d%2 == 0 && kb.derinlik < 0 {
						kb.derinlik = d
					}
					if d%2 == 1 && icteki[pi] >= 0 && kb.ortak < 0 {
						kb.ortak = icteki[pi]
					}
				}
				if kb.derinlik < 0 {
					kb.derinlik = derin[0] + 1
				}
			}
		}
		// Katı kabuk pozitif, boşluk negatif hacimli olmalı
		bosluk := kb.derinlik%2 == 1
		if (!bosluk && kb.hacim < 0) || (bosluk && kb.hacim > 0) {
			for _, t := range kb.ucgenler {
				u := &m.Ucgenler[t]
				u[1], u[2] = u[2], u[1]
			}
			kb.hacim = -kb.hacim
			m.Topo.TersCevrildi = true
		}
	}

	// Parçalar: her bağımsız katı kabuk bir parça; boşluklar ebeveyninin,
	// çakışan katılar çakıştıkları gövdenin parçasına girer
	parcaNo := 0
	for _, i := range sira {
		kb := kabuklar[i]
		switch {
		case kb.artik:
			kb.parca = -1
		case kb.derinlik%2 == 1:
			kb.parca = kabuklar[kb.ebeveyn].parca
		case kb.ortak >= 0:
			kb.parca = kabuklar[kb.ortak].parca
		default:
			kb.parca = parcaNo
			parcaNo++
		}
	}
	// Ekler, hedefleri sıralamada sonra gelse de hedefin parçasına girer
	for _, kb := range kabuklar {
		if kb.ek >= 0 && !kb.artik {
			kb.parca = kabuklar[kb.ek].parca
		}
	}
	m.Parcalar = make([]Parca, parcaNo)
	for i := range m.Parcalar {
		m.Parcalar[i] = Parca{
			No:     i + 1,
			Min:    Vec3{math.Inf(1), math.Inf(1), math.Inf(1)},
			Max:    Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)},
			Kapali: true,
		}
	}
	for _, kb := range kabuklar {
		if kb.parca < 0 {
			continue
		}
		p := &m.Parcalar[kb.parca]
		p.KabukSayisi++
		p.UcgenSayisi += len(kb.ucgenler)
		p.HacimMM3 += kb.hacim
		p.Min, p.Max = MinV(p.Min, kb.min), MaxV(p.Max, kb.max)
		if kb.acik {
			p.Kapali = false
		}
	}
	// Üçgenleri parçaya göre ardışık diz
	yeni := make([][3]int32, 0, n)
	m.Kabuklar = m.Kabuklar[:0]
	m.UcgenKabuk = make([]int32, 0, n)
	var hacim float64
	for pi := range m.Parcalar {
		p := &m.Parcalar[pi]
		p.Bas = int32(len(yeni))
		for _, i := range sira {
			if kb := kabuklar[i]; kb.parca == pi {
				k := int32(len(m.Kabuklar))
				m.Kabuklar = append(m.Kabuklar, KabukBilgi{Min: kb.min, Max: kb.max, Kapali: !kb.acik, Parca: pi, Hacim: math.Abs(kb.hacim), Gomulu: kb.ortak >= 0, Ek: kb.ek >= 0})
				for _, t := range kb.ucgenler {
					yeni = append(yeni, m.Ucgenler[t])
					m.UcgenKabuk = append(m.UcgenKabuk, k)
				}
			}
		}
		p.Son = int32(len(yeni))
		hacim += p.HacimMM3
	}
	m.Ucgenler = yeni
	m.Topo.UcgenSayisi = len(yeni)
	m.Topo.KabukSayisi -= m.Topo.ArtikKabuk
	m.Topo.HacimMM3 = hacim
	m.Topo.ParcaSayisi = len(m.Parcalar)
}

// kutuIcinde, [amin,amax] kutusunun [bmin,bmax] içinde olup olmadığı.
func kutuIcinde(amin, amax, bmin, bmax Vec3, tol float64) bool {
	for i := 0; i < 3; i++ {
		if amin[i] < bmin[i]-tol || amax[i] > bmax[i]+tol {
			return false
		}
	}
	return true
}

// ornekNoktalar, kabuktan en fazla k tepe ve k üçgen merkezi örnekler.
func (m *Mesh) ornekNoktalar(kb *kabuk, k int) []Vec3 {
	var out []Vec3
	adim := max(1, len(kb.ucgenler)/k)
	for i := 0; i < len(kb.ucgenler) && len(out) < 2*k; i += adim {
		u := m.Ucgenler[kb.ucgenler[i]]
		a, b, c := m.Tepeler[u[0]], m.Tepeler[u[1]], m.Tepeler[u[2]]
		out = append(out, a, a.Add(b).Add(c).Scale(1.0/3))
	}
	return out
}

// kutuKesisir, iki sınır kutusunun kesişip kesişmediği.
func kutuKesisir(amin, amax, bmin, bmax Vec3, tol float64) bool {
	for i := 0; i < 3; i++ {
		if amax[i] < bmin[i]-tol || amin[i] > bmax[i]+tol {
			return false
		}
	}
	return true
}

// ParcaBul, üçgenin ait olduğu parçanın indeksini döndürür.
func (m *Mesh) ParcaBul(t int32) int {
	i := sort.Search(len(m.Parcalar), func(i int) bool { return m.Parcalar[i].Son > t })
	if i >= len(m.Parcalar) {
		return -1
	}
	return i
}

// TepeNormalleri, açı ağırlıklı tepe normallerini hesaplar.
func (m *Mesh) TepeNormalleri() []Vec3 {
	nr := make([]Vec3, len(m.Tepeler))
	for t, u := range m.Ucgenler {
		n := m.Normaller[t]
		for i := 0; i < 3; i++ {
			p := m.Tepeler[u[i]]
			e1 := m.Tepeler[u[(i+1)%3]].Sub(p).Norm()
			e2 := m.Tepeler[u[(i+2)%3]].Sub(p).Norm()
			aci := math.Acos(math.Max(-1, math.Min(1, e1.Dot(e2))))
			nr[u[i]] = nr[u[i]].Add(n.Scale(aci))
		}
	}
	for i := range nr {
		nr[i] = nr[i].Norm()
	}
	return nr
}

// Corba, mesh'i STL üçgen listesine çevirir. don != nil ise her nokta dönüştürülür.
func (m *Mesh) Corba(don func(Vec3) Vec3) []stl.Ucgen {
	out := make([]stl.Ucgen, len(m.Ucgenler))
	for t, u := range m.Ucgenler {
		var n Vec3
		var p [3]Vec3
		for i := 0; i < 3; i++ {
			p[i] = m.Tepeler[u[i]]
			if don != nil {
				p[i] = don(p[i])
			}
		}
		n = p[1].Sub(p[0]).Cross(p[2].Sub(p[0])).Norm()
		out[t] = stl.Ucgen{Normal: n.f32(), V: [3][3]float32{p[0].f32(), p[1].f32(), p[2].f32()}}
	}
	return out
}

func (a Vec3) f32() [3]float32 { return [3]float32{float32(a[0]), float32(a[1]), float32(a[2])} }
