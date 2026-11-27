package mesh

import "math"

// Dongu, düzlem kesitinde oluşan tek bir kapalı (veya açık) çokgen.
// Yönü: düzlem normaline göre saat yönünün tersi = malzeme solda (dış sınır),
// saat yönü = delik.
type Dongu struct {
	Noktalar []Vec3
	Kapali   bool
}

// Kes, mesh'i p noktasından geçen ve normali n olan düzlemle keser.
// filtre nil değilse yalnız filtre(t) == true olan üçgenler kullanılır.
func (m *Mesh) Kes(p, n Vec3, filtre func(t int) bool) []Dongu {
	n = n.Norm()
	uz := make(map[int32]float64) // tepe -> işaretli uzaklık (önbellek)
	uzak := func(v int32) float64 {
		if d, ok := uz[v]; ok {
			return d
		}
		d := m.Tepeler[v].Sub(p).Dot(n)
		if d == 0 {
			d = 1e-12 // düzlem üzerindeki tepeyi pozitif tarafa it (dejenerelik önlenir)
		}
		uz[v] = d
		return d
	}
	sonraki := map[int32]int32{} // kenar -> segmentin bittiği kenar
	nokta := map[int32]Vec3{}    // kenar -> kesişim noktası
	for t, u := range m.Ucgenler {
		if filtre != nil && !filtre(t) {
			continue
		}
		var kenar [2]int32
		var pt [2]Vec3
		k := 0
		for i := 0; i < 3 && k < 2; i++ {
			a, b := u[i], u[(i+1)%3]
			da, db := uzak(a), uzak(b)
			if (da > 0) == (db > 0) {
				continue
			}
			s := da / (da - db)
			pa, pb := m.Tepeler[a], m.Tepeler[b]
			kenar[k] = m.UcgenKenar[t][i]
			pt[k] = pa.Add(pb.Sub(pa).Scale(s))
			k++
		}
		if k != 2 {
			continue
		}
		// Malzeme solda kalacak yön: n × yüz normali
		yon := n.Cross(m.Normaller[t])
		if pt[1].Sub(pt[0]).Dot(yon) < 0 {
			kenar[0], kenar[1] = kenar[1], kenar[0]
			pt[0], pt[1] = pt[1], pt[0]
		}
		sonraki[kenar[0]] = kenar[1]
		nokta[kenar[0]] = pt[0]
		nokta[kenar[1]] = pt[1]
	}

	// Segmentleri döngülere bağla
	gelen := map[int32]bool{}
	for _, b := range sonraki {
		gelen[b] = true
	}
	ziyaret := map[int32]bool{}
	var donguler []Dongu
	yuru := func(bas int32) {
		d := Dongu{}
		e := bas
		for {
			ziyaret[e] = true
			d.Noktalar = append(d.Noktalar, nokta[e])
			s, ok := sonraki[e]
			if !ok {
				break
			}
			if s == bas {
				d.Kapali = true
				break
			}
			if ziyaret[s] {
				break
			}
			e = s
		}
		if len(d.Noktalar) >= 2 {
			donguler = append(donguler, d)
		}
	}
	// Önce açık zincirlerin başları, sonra kapalı döngüler
	for e := range sonraki {
		if !gelen[e] && !ziyaret[e] {
			yuru(e)
		}
	}
	for e := range sonraki {
		if !ziyaret[e] {
			yuru(e)
		}
	}
	return donguler
}

// KesitOzellik, düzlemsel kesitin alan ve atalet özellikleri (2B taban: E1, E2).
type KesitOzellik struct {
	Alan     float64 // mm²
	Merkez   Vec3    // 3B ağırlık merkezi
	Ixx, Iyy float64 // ağırlık merkezine göre ∫y² dA, ∫x² dA (mm⁴); x: E1, y: E2
	Ixy      float64
	E1, E2   Vec3         // düzlem içi birim eksenler
	Noktalar [][2]float64 // ağırlık merkezine göre 2B noktalar (uç lif mesafesi için)
}

// DuzlemTabani, n'ye dik iki birim eksen üretir.
func DuzlemTabani(n Vec3) (Vec3, Vec3) {
	n = n.Norm()
	ref := Vec3{1, 0, 0}
	if math.Abs(n[0]) > 0.9 {
		ref = Vec3{0, 1, 0}
	}
	e1 := ref.Sub(n.Scale(ref.Dot(n))).Norm()
	return e1, n.Cross(e1)
}

// KesitHesapla, kapalı döngülerin (delikler dahil, işaretli alan) kesit özelliklerini hesaplar.
func KesitHesapla(donguler []Dongu, n Vec3) KesitOzellik {
	e1, e2 := DuzlemTabani(n)
	var o Vec3
	if len(donguler) > 0 && len(donguler[0].Noktalar) > 0 {
		o = donguler[0].Noktalar[0]
	}
	var A, Sx, Sy, Ixx, Iyy, Ixy float64
	var tum [][2]float64
	for _, d := range donguler {
		if !d.Kapali {
			continue
		}
		k := len(d.Noktalar)
		for i := 0; i < k; i++ {
			pa, pb := d.Noktalar[i].Sub(o), d.Noktalar[(i+1)%k].Sub(o)
			x0, y0 := pa.Dot(e1), pa.Dot(e2)
			x1, y1 := pb.Dot(e1), pb.Dot(e2)
			cr := x0*y1 - x1*y0
			A += cr / 2
			Sx += (x0 + x1) * cr / 6
			Sy += (y0 + y1) * cr / 6
			Ixx += (y0*y0 + y0*y1 + y1*y1) * cr / 12
			Iyy += (x0*x0 + x0*x1 + x1*x1) * cr / 12
			Ixy += (x0*y1 + 2*x0*y0 + 2*x1*y1 + x1*y0) * cr / 24
			tum = append(tum, [2]float64{x0, y0})
		}
	}
	ko := KesitOzellik{E1: e1, E2: e2}
	if math.Abs(A) < 1e-12 {
		return ko
	}
	cx, cy := Sx/A, Sy/A
	ko.Alan = A
	ko.Merkez = o.Add(e1.Scale(cx)).Add(e2.Scale(cy))
	ko.Ixx = Ixx - A*cy*cy
	ko.Iyy = Iyy - A*cx*cx
	ko.Ixy = Ixy - A*cx*cy
	for i := range tum {
		tum[i][0] -= cx
		tum[i][1] -= cy
	}
	ko.Noktalar = tum
	return ko
}

// Atalet, kesitin düzlem içi f yönündeki koordinata göre ikinci momenti ∫s² dA
// (s = f yönündeki uzaklık) ve uç lif mesafesi c ile f'ye dik genişliği döndürür.
func (k KesitOzellik) Atalet(f Vec3) (I, c, kalinlik, genislik float64) {
	fx, fy := f.Dot(k.E1), f.Dot(k.E2)
	l := math.Hypot(fx, fy)
	if l == 0 {
		return 0, 0, 0, 0
	}
	fx, fy = fx/l, fy/l
	I = fx*fx*k.Iyy + 2*fx*fy*k.Ixy + fy*fy*k.Ixx
	smin, smax := math.Inf(1), math.Inf(-1)
	wmin, wmax := math.Inf(1), math.Inf(-1)
	for _, p := range k.Noktalar {
		s := p[0]*fx + p[1]*fy
		w := -p[0]*fy + p[1]*fx
		smin, smax = math.Min(smin, s), math.Max(smax, s)
		wmin, wmax = math.Min(wmin, w), math.Max(wmax, w)
	}
	return I, math.Max(-smin, smax), smax - smin, wmax - wmin
}

// NoktaDonguIcinde, p noktasının (düzleme izdüşümü) kapalı döngü içinde olup
// olmadığını çift-tek kuralıyla test eder.
func NoktaDonguIcinde(p Vec3, d Dongu, n Vec3) bool {
	e1, e2 := DuzlemTabani(n)
	px, py := p.Dot(e1), p.Dot(e2)
	ic := false
	k := len(d.Noktalar)
	for i, j := 0, k-1; i < k; j, i = i, i+1 {
		xi, yi := d.Noktalar[i].Dot(e1), d.Noktalar[i].Dot(e2)
		xj, yj := d.Noktalar[j].Dot(e1), d.Noktalar[j].Dot(e2)
		if (yi > py) != (yj > py) && px < (xj-xi)*(py-yi)/(yj-yi)+xi {
			ic = !ic
		}
	}
	return ic
}

// DonguAlani, döngünün düzlem normaline göre işaretli alanı.
func DonguAlani(d Dongu, n Vec3) float64 {
	e1, e2 := DuzlemTabani(n)
	var a float64
	k := len(d.Noktalar)
	for i := 0; i < k; i++ {
		p, q := d.Noktalar[i], d.Noktalar[(i+1)%k]
		a += p.Dot(e1)*q.Dot(e2) - q.Dot(e1)*p.Dot(e2)
	}
	return a / 2
}

// DonguMesafe, p'nin döngü kenarlarına en kısa uzaklığı.
func DonguMesafe(p Vec3, d Dongu) float64 {
	en := math.Inf(1)
	k := len(d.Noktalar)
	for i := 0; i < k; i++ {
		a, b := d.Noktalar[i], d.Noktalar[(i+1)%k]
		ab := b.Sub(a)
		t := 0.0
		if l2 := ab.Dot(ab); l2 > 0 {
			t = math.Max(0, math.Min(1, p.Sub(a).Dot(ab)/l2))
		}
		en = math.Min(en, p.Sub(a.Add(ab.Scale(t))).Len())
	}
	return en
}
