package mesh

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// BVHDugum, sınırlayıcı hacim hiyerarşisinin tek düğümü.
// İç düğümde Sol = sol çocuğun indeksi (sağ çocuk Sol+1), Sayi = 0.
// Yaprakta Sol = Sira dizisindeki ilk üçgen konumu, Sayi = üçgen adedi.
type BVHDugum struct {
	Min, Max Vec3
	Sol      int32
	Sayi     int32
}

// BVH, ışın sorguları için üçgen hiyerarşisi.
// Üçgen verisi BVH sırasına göre (önbellek dostu) v0, e1, e2 olarak saklanır.
type BVH struct {
	Dugumler []BVHDugum
	Sira     []int32 // BVH konumu -> orijinal üçgen indeksi
	v0       []Vec3
	e1       []Vec3
	e2       []Vec3
	n        []Vec3 // yüz normalleri (filtre için)
}

const (
	bvhKutuSayisi  = 16    // binned SAH kutu sayısı
	bvhYaprakMaks  = 4     // bu sayının altında her zaman yaprak
	bvhYaprakSinir = 16    // SAH bölmeyi kârlı bulmazsa izin verilen en büyük yaprak
	bvhParalelEsik = 20000 // bu sayıdan büyük alt ağaçlar paralel kurulur
)

// BVHKur, mesh'in tüm üçgenleri için binned-SAH ile BVH oluşturur.
func BVHKur(m *Mesh) *BVH { return BVHKurSecili(m, nil) }

// BVHKurSecili, yalnız verilen üçgenler (nil ise tümü) için BVH oluşturur.
// Sorgular yine orijinal üçgen indekslerini döndürür.
func BVHKurSecili(m *Mesh, sec []int32) *BVH {
	if sec == nil {
		sec = make([]int32, len(m.Ucgenler))
		for i := range sec {
			sec[i] = int32(i)
		}
	} else {
		sec = append([]int32(nil), sec...)
	}
	n := len(sec)
	b := &BVH{Sira: sec}
	if n == 0 {
		return b
	}
	toplam := len(m.Ucgenler)
	merkez := make([]Vec3, toplam)
	kmin := make([]Vec3, toplam)
	kmax := make([]Vec3, toplam)
	parcala(0, n, func(_, bs, es int) {
		for _, t := range sec[bs:es] {
			u := m.Ucgenler[t]
			a, bb, c := m.Tepeler[u[0]], m.Tepeler[u[1]], m.Tepeler[u[2]]
			kmin[t] = MinV(a, MinV(bb, c))
			kmax[t] = MaxV(a, MaxV(bb, c))
			merkez[t] = kmin[t].Add(kmax[t]).Scale(0.5)
		}
	})
	// İkili ağaçta en fazla 2n-1 düğüm olur; dizi önceden ayrılır ki alt ağaçlar
	// goroutine'lerde eşzamanlı kurulabilsin (indeksler atomik sayaçla dağıtılır).
	b.Dugumler = make([]BVHDugum, 2*n)
	k := &kurucu{b: b, merkez: merkez, kmin: kmin, kmax: kmax}
	k.sonraki.Store(1)
	k.bol(0, 0, n)
	k.wg.Wait()
	b.Dugumler = b.Dugumler[:k.sonraki.Load()]

	// Üçgen verisini BVH sırasına diz
	b.v0 = make([]Vec3, n)
	b.e1 = make([]Vec3, n)
	b.e2 = make([]Vec3, n)
	b.n = make([]Vec3, n)
	parcala(0, n, func(_, bs, es int) {
		for i := bs; i < es; i++ {
			t := b.Sira[i]
			u := m.Ucgenler[t]
			a := m.Tepeler[u[0]]
			b.v0[i] = a
			b.e1[i] = m.Tepeler[u[1]].Sub(a)
			b.e2[i] = m.Tepeler[u[2]].Sub(a)
			b.n[i] = m.Normaller[t]
		}
	})
	return b
}

type kurucu struct {
	b                  *BVH
	sonraki            atomic.Int64   // bir sonraki boş düğüm indeksi
	wg                 sync.WaitGroup // paralel alt ağaçlar
	merkez, kmin, kmax []Vec3
}

type kutu struct {
	mn, mx Vec3
	sayi   int
}

func bosKutu() kutu {
	return kutu{mn: Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}, mx: Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
}

func (k *kutu) genislet(mn, mx Vec3) { k.mn, k.mx = MinV(k.mn, mn), MaxV(k.mx, mx) }

func (k *kutu) yuzey() float64 {
	if k.sayi == 0 {
		return 0
	}
	d := k.mx.Sub(k.mn)
	return 2 * (d[0]*d[1] + d[1]*d[2] + d[2]*d[0])
}

// bol, [bas, son) aralığındaki üçgenler için düğümü doldurur ve gerekirse böler.
func (k *kurucu) bol(dugum int, bas, son int) {
	sira := k.b.Sira
	sinir, mSinir := k.sinirlar(bas, son) // üçgen sınırı ve merkezlerin sınırı
	d := &k.b.Dugumler[dugum]
	d.Min, d.Max = sinir.mn, sinir.mx
	sayi := son - bas

	yaprak := func() {
		d := &k.b.Dugumler[dugum]
		d.Sol, d.Sayi = int32(bas), int32(sayi)
	}
	if sayi <= bvhYaprakMaks {
		yaprak()
		return
	}

	// En uzun eksen (merkezler üzerinden)
	ext := mSinir.mx.Sub(mSinir.mn)
	eksen := 0
	if ext[1] > ext[eksen] {
		eksen = 1
	}
	if ext[2] > ext[eksen] {
		eksen = 2
	}
	if ext[eksen] <= 0 {
		// Tüm merkezler aynı noktada; bölünemez
		yaprak()
		return
	}

	// Binned SAH
	var kutular [bvhKutuSayisi]kutu
	for i := range kutular {
		kutular[i] = bosKutu()
	}
	olcek := float64(bvhKutuSayisi) / ext[eksen]
	kutuNo := func(t int32) int {
		bi := int((k.merkez[t][eksen] - mSinir.mn[eksen]) * olcek)
		if bi >= bvhKutuSayisi {
			bi = bvhKutuSayisi - 1
		}
		if bi < 0 {
			bi = 0
		}
		return bi
	}
	k.kutula(bas, son, &kutular, kutuNo)
	// Sağdan sola birikimli yüzeyler
	var sagYuzey [bvhKutuSayisi]float64
	var sagSayi [bvhKutuSayisi]int
	acc := bosKutu()
	for i := bvhKutuSayisi - 1; i > 0; i-- {
		acc.genislet(kutular[i].mn, kutular[i].mx)
		acc.sayi += kutular[i].sayi
		sagYuzey[i] = acc.yuzey()
		sagSayi[i] = acc.sayi
	}
	enIyi, enIyiMaliyet := -1, math.Inf(1)
	acc = bosKutu()
	for i := 0; i < bvhKutuSayisi-1; i++ {
		acc.genislet(kutular[i].mn, kutular[i].mx)
		acc.sayi += kutular[i].sayi
		if acc.sayi == 0 || sagSayi[i+1] == 0 {
			continue
		}
		c := acc.yuzey()*float64(acc.sayi) + sagYuzey[i+1]*float64(sagSayi[i+1])
		if c < enIyiMaliyet {
			enIyi, enIyiMaliyet = i, c
		}
	}
	ebeveynYuzey := sinir
	ebeveynYuzey.sayi = sayi
	yaprakMaliyet := ebeveynYuzey.yuzey() * float64(sayi)

	orta := bas
	if enIyi >= 0 && (enIyiMaliyet < yaprakMaliyet || sayi > bvhYaprakSinir) {
		// Bölme noktasına göre yerinde ayır
		i, j := bas, son-1
		for i <= j {
			if kutuNo(sira[i]) <= enIyi {
				i++
			} else {
				sira[i], sira[j] = sira[j], sira[i]
				j--
			}
		}
		orta = i
	} else if sayi <= bvhYaprakSinir {
		yaprak()
		return
	}
	if orta == bas || orta == son {
		orta = bas + sayi/2 // güvenlik: dengesiz bölme
	}

	sol := int(k.sonraki.Add(2)) - 2
	k.b.Dugumler[dugum].Sol = int32(sol)
	k.b.Dugumler[dugum].Sayi = 0
	if sayi > bvhParalelEsik {
		// Büyük alt ağacı ayrı goroutine'de kur (Sira'nın ayrık aralıkları; çakışma yok)
		k.wg.Add(1)
		go func() {
			defer k.wg.Done()
			k.bol(sol, bas, orta)
		}()
	} else {
		k.bol(sol, bas, orta)
	}
	k.bol(sol+1, orta, son)
}

// bvhParcaEsik: bu sayıdan büyük düğümlerde sınır ve kutulama döngüleri
// çekirdeklere bölünür (üst seviyeler aksi halde tek çekirdekte kalır).
const bvhParcaEsik = 100000

// parcala, [bas, son) aralığını çekirdek sayısı kadar parçaya bölüp fn'i paralel çağırır.
func parcala(bas, son int, fn func(p, b, s int)) int {
	p := min(runtime.NumCPU(), 64)
	if son-bas < bvhParcaEsik || p < 2 {
		fn(0, bas, son)
		return 1
	}
	adim := (son - bas + p - 1) / p
	var wg sync.WaitGroup
	for i := 0; i < p; i++ {
		b, s := bas+i*adim, min(bas+(i+1)*adim, son)
		if b >= s {
			p = i
			break
		}
		wg.Add(1)
		go func(i, b, s int) {
			defer wg.Done()
			fn(i, b, s)
		}(i, b, s)
	}
	wg.Wait()
	return p
}

// sinirlar, aralıktaki üçgenlerin ve merkezlerinin sınır kutularını hesaplar.
func (k *kurucu) sinirlar(bas, son int) (kutu, kutu) {
	if son-bas < bvhParcaEsik {
		a, m := bosKutu(), bosKutu()
		for i := bas; i < son; i++ {
			t := k.b.Sira[i]
			a.genislet(k.kmin[t], k.kmax[t])
			m.genislet(k.merkez[t], k.merkez[t])
		}
		return a, m
	}
	var s, ms [64]kutu
	n := parcala(bas, son, func(p, b, e int) {
		a, m := bosKutu(), bosKutu()
		for i := b; i < e; i++ {
			t := k.b.Sira[i]
			a.genislet(k.kmin[t], k.kmax[t])
			m.genislet(k.merkez[t], k.merkez[t])
		}
		s[p%64], ms[p%64] = a, m
	})
	a, m := bosKutu(), bosKutu()
	for i := 0; i < min(n, 64); i++ {
		a.genislet(s[i].mn, s[i].mx)
		m.genislet(ms[i].mn, ms[i].mx)
	}
	return a, m
}

// kutula, binned SAH kutularını (paralel, yerel toplamlarla) doldurur.
func (k *kurucu) kutula(bas, son int, kutular *[bvhKutuSayisi]kutu, kutuNo func(int32) int) {
	if son-bas < bvhParcaEsik {
		for i := bas; i < son; i++ {
			t := k.b.Sira[i]
			bi := kutuNo(t)
			kutular[bi].genislet(k.kmin[t], k.kmax[t])
			kutular[bi].sayi++
		}
		return
	}
	var yerel [64][bvhKutuSayisi]kutu
	n := parcala(bas, son, func(p, b, e int) {
		var ky [bvhKutuSayisi]kutu
		for i := range ky {
			ky[i] = bosKutu()
		}
		for i := b; i < e; i++ {
			t := k.b.Sira[i]
			bi := kutuNo(t)
			ky[bi].genislet(k.kmin[t], k.kmax[t])
			ky[bi].sayi++
		}
		yerel[p%64] = ky
	})
	for p := 0; p < min(n, 64); p++ {
		for i := range kutular {
			if yerel[p][i].sayi > 0 {
				kutular[i].genislet(yerel[p][i].mn, yerel[p][i].mx)
				kutular[i].sayi += yerel[p][i].sayi
			}
		}
	}
}

// kutuKesis, ışının kutuya giriş mesafesini döndürür; kesişmezse +Inf.
func kutuKesis(mn, mx, o, inv Vec3, tMin, tMax float64) float64 {
	for a := 0; a < 3; a++ {
		t0 := (mn[a] - o[a]) * inv[a]
		t1 := (mx[a] - o[a]) * inv[a]
		if t0 > t1 {
			t0, t1 = t1, t0
		}
		if t0 > tMin {
			tMin = t0
		}
		if t1 < tMax {
			tMax = t1
		}
		if tMax < tMin {
			return math.Inf(1)
		}
	}
	return tMin
}

// Isabet, ışın sorgusu sonucu.
type Isabet struct {
	T     float64 // mesafe (yön birim ise mm)
	Ucgen int32   // orijinal üçgen indeksi; -1 = isabet yok
}

// EnYakin, o noktasından d yönündeki ışının (tMin, tMax) aralığındaki en yakın
// isabetini bulur. haric üçgeni atlanır. sadeceCikis true ise yalnızca
// normali ışınla aynı yöne bakan (yani malzemeden çıkılan) yüzler sayılır.
func (b *BVH) EnYakin(o, d Vec3, tMin, tMax float64, haric int32, sadeceCikis bool) Isabet {
	sonuc := Isabet{T: tMax, Ucgen: -1}
	if len(b.Dugumler) == 0 {
		return sonuc
	}
	inv := Vec3{1 / d[0], 1 / d[1], 1 / d[2]}
	// Yığın, düğümle birlikte giriş mesafesini taşır: düğüm yığından çıkınca
	// kutu testi tekrarlanmaz, yalnız o arada bulunan daha yakın isabetle kıyaslanır.
	type oge struct {
		d int32
		t float64
	}
	var yigin [64]oge
	sp := 0
	if t0 := kutuKesis(b.Dugumler[0].Min, b.Dugumler[0].Max, o, inv, tMin, sonuc.T); t0 != math.Inf(1) {
		yigin[0] = oge{0, t0}
		sp = 1
	}
	for sp > 0 {
		sp--
		if yigin[sp].t >= sonuc.T {
			continue
		}
		dg := &b.Dugumler[yigin[sp].d]
		if dg.Sayi > 0 {
			for i := dg.Sol; i < dg.Sol+dg.Sayi; i++ {
				if b.Sira[i] == haric {
					continue
				}
				if sadeceCikis && b.n[i].Dot(d) <= 0 {
					continue
				}
				if t, ok := ucgenKesis(o, d, b.v0[i], b.e1[i], b.e2[i]); ok && t > tMin && t < sonuc.T {
					sonuc.T, sonuc.Ucgen = t, b.Sira[i]
				}
			}
			continue
		}
		// Yakın çocuğu sona it (önce işlensin)
		s, g := dg.Sol, dg.Sol+1
		ts := kutuKesis(b.Dugumler[s].Min, b.Dugumler[s].Max, o, inv, tMin, sonuc.T)
		tg := kutuKesis(b.Dugumler[g].Min, b.Dugumler[g].Max, o, inv, tMin, sonuc.T)
		if ts > tg {
			s, g = g, s
			ts, tg = tg, ts
		}
		if sp+2 > len(yigin) {
			// Aşırı derin ağaç (pratikte olmaz); güvenli tarafta kal
			continue
		}
		if tg != math.Inf(1) {
			yigin[sp] = oge{g, tg}
			sp++
		}
		if ts != math.Inf(1) {
			yigin[sp] = oge{s, ts}
			sp++
		}
	}
	return sonuc
}

// ucgenKesis, Möller–Trumbore ışın-üçgen kesişimi (çift taraflı).
func ucgenKesis(o, d, v0, e1, e2 Vec3) (float64, bool) {
	p := d.Cross(e2)
	det := e1.Dot(p)
	if det > -1e-14 && det < 1e-14 {
		return 0, false
	}
	invDet := 1 / det
	s := o.Sub(v0)
	u := s.Dot(p) * invDet
	if u < 0 || u > 1 {
		return 0, false
	}
	q := s.Cross(e1)
	v := d.Dot(q) * invDet
	if v < 0 || u+v > 1 {
		return 0, false
	}
	return e2.Dot(q) * invDet, true
}

// Say, o noktasından d yönündeki ışının tMin'den sonraki tüm üçgen
// kesişimlerini sayar (parite testi için). filtre nil değilse yalnız
// filtre(orijinalÜçgen) == true olanlar sayılır.
func (b *BVH) Say(o, d Vec3, tMin float64, filtre func(int32) bool) int {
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
		if kutuKesis(dg.Min, dg.Max, o, inv, tMin, math.Inf(1)) == math.Inf(1) {
			continue
		}
		if dg.Sayi > 0 {
			for i := dg.Sol; i < dg.Sol+dg.Sayi; i++ {
				if filtre != nil && !filtre(b.Sira[i]) {
					continue
				}
				if t, ok := ucgenKesis(o, d, b.v0[i], b.e1[i], b.e2[i]); ok && t > tMin {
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

// pariteYonu, eksen ve yüzlere hizalanmayan sabit bir yön (kenar isabetlerini önler).
var pariteYonu = Vec3{0.5772, 0.5781, 0.5766}.Norm()

// MalzemeIcinde, p noktasının herhangi bir kapalı kabuğun (katı) içinde olup
// olmadığını parite ile test eder. Boşluk kabukları doğru sayılır.
func (b *BVH) MalzemeIcinde(p Vec3) bool { return b.Say(p, pariteYonu, 0, nil)%2 == 1 }

// Gez, ışının tMin'den sonraki tüm üçgen kesişimleri için fn(orijinalÜçgen) çağırır.
func (b *BVH) Gez(o, d Vec3, tMin float64, fn func(int32)) {
	if len(b.Dugumler) == 0 {
		return
	}
	inv := Vec3{1 / d[0], 1 / d[1], 1 / d[2]}
	var yigin [64]int32
	sp := 1
	for sp > 0 {
		sp--
		dg := &b.Dugumler[yigin[sp]]
		if kutuKesis(dg.Min, dg.Max, o, inv, tMin, math.Inf(1)) == math.Inf(1) {
			continue
		}
		if dg.Sayi > 0 {
			for i := dg.Sol; i < dg.Sol+dg.Sayi; i++ {
				if t, ok := ucgenKesis(o, d, b.v0[i], b.e1[i], b.e2[i]); ok && t > tMin {
					fn(b.Sira[i])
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
}
