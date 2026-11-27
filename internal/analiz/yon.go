package analiz

import (
	"math"
	"runtime"
	"sort"
	"sync"

	"fdm-analizor/internal/mesh"
)

// YonGirdi, yön önerisi için kullanıcı tercihleri.
type YonGirdi struct {
	Esik      float64 // ince duvar eşiği (mm)
	KoseAci   float64 // keskin iç köşe eşiği (°)
	Parca     int     // -1 = tüm model
	Yukler    []Yuk
	SarkmaAci float64   // destek gerektiren sarkma açısı (° dikeyden); varsayılan 45
	BVH       *mesh.BVH // varsa takviyeyle dolmuş köşeler atlanır
}

// YonAday, değerlendirilmiş bir baskı yönü. Bileşenler 0–1 arası cezadır (düşük iyi).
type YonAday struct {
	Yon         mesh.Vec3 `json:"yon"` // katman normali (model koordinatında yukarı)
	Skor        float64   `json:"skor"`
	Yuk         float64   `json:"yuk"`
	Kirik       float64   `json:"kirik"` // işaretli kırılma noktalarında katman ayrılma payı
	Kose        float64   `json:"kose"`
	Ince        float64   `json:"ince"`
	Destek      float64   `json:"destek"`
	Taban       float64   `json:"taban"`
	Yukseklik   float64   `json:"yukseklik"`
	DestekAlan  float64   `json:"destekAlanMM2"`
	TabanAlan   float64   `json:"tabanAlanMM2"`
	YukseklikMM float64   `json:"yukseklikMM"`
	Kaynak      string    `json:"kaynak"` // "eksen", "yüzey", "küre"
}

// Ağırlıklar: yük yönü en önemli, sonra destek ve iç köşe/ince duvar.
const (
	agYuk       = 3.0
	agKirik     = 10.0 // doğrulanmış kırılma: baskıya uygunluk dışındaki her şeyden önce gelir
	agKose      = 1.5
	agInce      = 0.5
	agDestek    = 2.0
	agTaban     = 3.0
	agYukseklik = 0.3
)

// YonOner, aday yönleri (eksenler, büyük düz yüzeylerin tablaya yatırılması ve
// Fibonacci küresi üzerindeki yönler) değerlendirir; en iyi 'adet' yönü,
// birbirinden en az 25° farklı olacak şekilde döndürür. Tümü de döner (ısı haritası için).
func YonOner(m *mesh.Mesh, kalinlik []float32, g YonGirdi, adet int) (enIyi []YonAday, tum []YonAday) {
	if g.SarkmaAci <= 0 {
		g.SarkmaAci = 45
	}
	bas, son := int32(0), int32(len(m.Ucgenler))
	if g.Parca >= 0 && g.Parca < len(m.Parcalar) {
		bas, son = m.Parcalar[g.Parca].Bas, m.Parcalar[g.Parca].Son
	}

	// Ön hesap: üçgen merkezleri, ince ağırlıkları, köşe kenarları, tepe listesi
	type ucgenVeri struct {
		n, c mesh.Vec3
		alan float64
		ince float64 // ince ise alan, değilse 0
	}
	ud := make([]ucgenVeri, 0, son-bas)
	tepeVar := map[int32]struct{}{}
	var toplamAlan, inceAlan float64
	for t := bas; t < son; t++ {
		v := ucgenVeri{n: m.Normaller[t], c: m.Merkez(int(t)), alan: m.Alanlar[t]}
		if kalinlik != nil && kalinlik[t] >= 0 && float64(kalinlik[t]) < g.Esik {
			v.ince = v.alan
			inceAlan += v.alan
		}
		toplamAlan += v.alan
		ud = append(ud, v)
		for _, p := range m.Ucgenler[t] {
			tepeVar[p] = struct{}{}
		}
	}
	tepeler := make([]mesh.Vec3, 0, len(tepeVar))
	for p := range tepeVar {
		tepeler = append(tepeler, m.Tepeler[p])
	}
	type koseVeri struct {
		yon mesh.Vec3
		l   float64
	}
	var koseler []koseVeri
	var koseUzunluk float64
	for _, k := range KeskinIcKoseler(m, g.KoseAci, g.BVH) {
		e := m.Kenarlar[k.Kenar]
		if e.U[0] < bas || e.U[0] >= son {
			continue
		}
		d := m.Tepeler[e.B].Sub(m.Tepeler[e.A])
		l := d.Len()
		// Keskin köşe daha ağır: 90° → 1, eşik → ~0.3
		w := l * (0.3 + 0.7*math.Max(0, math.Min(1, (g.KoseAci-k.Aci)/math.Max(1, g.KoseAci-90))))
		koseler = append(koseler, koseVeri{d.Scale(1 / l), w})
		koseUzunluk += w
	}
	type yukVeri struct {
		s     mesh.Vec3
		w     float64
		kirik bool
	}
	var yukler []yukVeri
	var yukToplam, kirikToplam float64
	for _, y := range g.Yukler {
		s := y.Yon.Norm()
		if y.Kok != nil {
			s = y.Uc.Sub(*y.Kok).Norm()
		}
		w := math.Max(y.Kuvvet, 1)
		yukler = append(yukler, yukVeri{s, w, y.Kirik})
		if y.Kirik {
			kirikToplam += w
		} else {
			yukToplam += w
		}
	}
	diag := m.Kosegen()

	// Adaylar
	var adaylar []YonAday
	for _, e := range []mesh.Vec3{{0, 0, 1}, {0, 0, -1}, {1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}} {
		adaylar = append(adaylar, YonAday{Yon: e, Kaynak: "eksen"})
	}
	// Büyük düz yüzeyler: normali nicemlenmiş yüz kümeleri; u = -n (yüz tablaya)
	kume := map[[3]int]*struct {
		n mesh.Vec3
		a float64
	}{}
	for _, v := range ud {
		if v.n == (mesh.Vec3{}) {
			continue
		}
		k := [3]int{int(math.Round(v.n[0] * 50)), int(math.Round(v.n[1] * 50)), int(math.Round(v.n[2] * 50))}
		if kume[k] == nil {
			kume[k] = &struct {
				n mesh.Vec3
				a float64
			}{}
		}
		kume[k].n = kume[k].n.Add(v.n.Scale(v.alan))
		kume[k].a += v.alan
	}
	type yuzey struct {
		n mesh.Vec3
		a float64
	}
	var yuzeyler []yuzey
	for _, k := range kume {
		yuzeyler = append(yuzeyler, yuzey{k.n.Norm(), k.a})
	}
	sort.Slice(yuzeyler, func(i, j int) bool { return yuzeyler[i].a > yuzeyler[j].a })
	for i := 0; i < len(yuzeyler) && i < 24; i++ {
		adaylar = append(adaylar, YonAday{Yon: yuzeyler[i].n.Scale(-1), Kaynak: "yüzey"})
	}
	const kureN = 200
	altin := math.Pi * (3 - math.Sqrt(5))
	for i := 0; i < kureN; i++ {
		z := 1 - 2*(float64(i)+0.5)/kureN
		r := math.Sqrt(1 - z*z)
		f := altin * float64(i)
		adaylar = append(adaylar, YonAday{Yon: mesh.Vec3{r * math.Cos(f), r * math.Sin(f), z}, Kaynak: "küre"})
	}

	cosSarkma := math.Cos((90 - g.SarkmaAci) * math.Pi / 180) // n·u < -cos → destek
	degerlendir := func(a *YonAday) {
		u := a.Yon.Norm()
		a.Yon = u
		hmin, hmax := math.Inf(1), math.Inf(-1)
		for _, p := range tepeler {
			h := p.Dot(u)
			hmin, hmax = math.Min(hmin, h), math.Max(hmax, h)
		}
		tabanTol := math.Max(0.05, diag*1e-4)
		var destek, taban, ince float64
		for _, v := range ud {
			nd := v.n.Dot(u)
			if nd < -cosSarkma {
				if nd < -0.999 && v.c.Dot(u)-hmin < tabanTol {
					taban += v.alan
				} else {
					destek += v.alan * (-nd) // daha yatay sarkma daha kötü
				}
			}
			if v.ince > 0 {
				ince += v.ince * (1 - math.Abs(nd)) // dikey ince duvarlar katman yönünde zayıf
			}
		}
		var kose float64
		for _, k := range koseler {
			kose += k.l * (1 - math.Abs(k.yon.Dot(u))) // yatay iç köşe çizgisi = katman çizgisi
		}
		var yuk, kirik float64
		for _, y := range yukler {
			d := y.s.Dot(u)
			if y.kirik {
				kirik += y.w * d * d
			} else {
				yuk += y.w * d * d
			}
		}
		a.DestekAlan, a.TabanAlan, a.YukseklikMM = destek, taban, hmax-hmin
		a.Destek = destek / math.Max(toplamAlan*0.25, 1e-9)
		a.Destek = math.Min(a.Destek, 1)
		if inceAlan > 0 {
			a.Ince = ince / inceAlan
		}
		if koseUzunluk > 0 {
			a.Kose = kose / koseUzunluk
		}
		if yukToplam > 0 {
			a.Yuk = yuk / yukToplam
		}
		if kirikToplam > 0 {
			a.Kirik = kirik / kirikToplam
		}
		a.Taban = 1 - math.Min(1, taban/math.Max(toplamAlan*0.05, 1e-9))
		if taban < math.Max(25, toplamAlan*0.01) {
			// Kenar ya da köşe üstünde duruyor: basılamaz kabul edilir (destekli yatık yön her zaman yeğlenir)
			a.Taban = 2.5
		}
		a.Yukseklik = a.YukseklikMM / math.Max(diag, 1e-9)
		a.Skor = agKirik*a.Kirik + agYuk*a.Yuk + agKose*a.Kose + agInce*a.Ince + agDestek*a.Destek + agTaban*a.Taban + agYukseklik*a.Yukseklik
	}

	var wg sync.WaitGroup
	is := make(chan int)
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range is {
				degerlendir(&adaylar[i])
			}
		}()
	}
	for i := range adaylar {
		is <- i
	}
	close(is)
	wg.Wait()

	tum = append([]YonAday(nil), adaylar...)
	sort.SliceStable(adaylar, func(i, j int) bool { return adaylar[i].Skor < adaylar[j].Skor })
	cos25 := math.Cos(25 * math.Pi / 180)
	for _, a := range adaylar {
		ayri := true
		for _, b := range enIyi {
			if a.Yon.Dot(b.Yon) > cos25 {
				ayri = false
				break
			}
		}
		if ayri {
			enIyi = append(enIyi, a)
			if len(enIyi) == adet {
				break
			}
		}
	}
	return enIyi, tum
}
