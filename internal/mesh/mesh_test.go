package mesh

import (
	"math"
	"testing"

	"fdm-analizor/internal/stl"
)

func yakin(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestKupWeldVeKapalilik(t *testing.T) {
	m := Kur(KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{10, 10, 10}, false), 0)
	tp := m.Topo
	if tp.TepeSayisi != 8 || tp.UcgenSayisi != 12 || tp.KenarSayisi != 18 {
		t.Fatalf("tepe/üçgen/kenar = %d/%d/%d, beklenen 8/12/18", tp.TepeSayisi, tp.UcgenSayisi, tp.KenarSayisi)
	}
	if !tp.Kapali || tp.AcikKenar != 0 || tp.ManifoldDisiKenar != 0 || tp.YonTutarsizKenar != 0 {
		t.Fatalf("küp kapalı olmalı: %+v", tp)
	}
	if !yakin(tp.HacimMM3, 1000, 1e-6) || !yakin(tp.AlanMM2, 600, 1e-6) {
		t.Fatalf("hacim/alan = %v/%v", tp.HacimMM3, tp.AlanMM2)
	}
	if tp.TersCevrildi || tp.KabukSayisi != 1 {
		t.Fatalf("beklenmeyen: %+v", tp)
	}
	for tr, k := range m.Komsu {
		for i, n := range k {
			if n < 0 {
				t.Fatalf("%d. üçgenin %d. kenarında komşu yok", tr, i)
			}
		}
	}
}

func TestTersKupCevrilir(t *testing.T) {
	m := Kur(KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{1, 1, 1}, true), 0)
	if !m.Topo.TersCevrildi || !yakin(m.Topo.HacimMM3, 1, 1e-9) {
		t.Fatalf("ters küp çevrilmeliydi: %+v", m.Topo)
	}
	// Çevrildikten sonra x+ yüzünün normali +x olmalı
	for i, u := range m.Ucgenler {
		c := m.Tepeler[u[0]].Add(m.Tepeler[u[1]]).Add(m.Tepeler[u[2]]).Scale(1.0 / 3)
		if yakin(c[0], 1, 1e-9) && !yakin(m.Normaller[i][0], 1, 1e-9) {
			t.Fatalf("x+ yüz normali yanlış: %v", m.Normaller[i])
		}
	}
}

func TestAcikKutu(t *testing.T) {
	u := KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{1, 1, 1}, false)
	u = u[2:] // alt yüzün iki üçgenini kaldır
	m := Kur(u, 0)
	if m.Topo.Kapali || m.Topo.AcikKenar != 4 {
		t.Fatalf("4 açık kenarlı açık kutu bekleniyordu: %+v", m.Topo)
	}
}

func TestYonTutarsiz(t *testing.T) {
	u := KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{1, 1, 1}, false)
	u[0].V[1], u[0].V[2] = u[0].V[2], u[0].V[1] // tek üçgeni ters çevir
	m := Kur(u, 0)
	if m.Topo.Kapali || m.Topo.YonTutarsizKenar != 3 {
		t.Fatalf("3 yönü tutarsız kenar bekleniyordu: %+v", m.Topo)
	}
}

func TestDejenere(t *testing.T) {
	u := KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{1, 1, 1}, false)
	u = append(u, stl.Ucgen{V: [3][3]float32{{0, 0, 0}, {0, 0, 0}, {1, 0, 0}}})
	m := Kur(u, 0)
	if m.Topo.DejenereUcgen != 1 || m.Topo.UcgenSayisi != 12 || !m.Topo.Kapali {
		t.Fatalf("dejenere üçgen atılmalıydı: %+v", m.Topo)
	}
}

func TestBVHIsin(t *testing.T) {
	// İki kabuklu kutu: 0..20, iç boşluk 2..18
	m := Kur(KabukKutu([3]float32{0, 0, 0}, [3]float32{20, 20, 20}, 2), 0)
	b := BVHKur(m)
	is := b.EnYakin(Vec3{-5, 7, 9}, Vec3{1, 0, 0}, 0, 100, -1, false)
	if is.Ucgen < 0 || !yakin(is.T, 5, 1e-9) {
		t.Fatalf("x=0 yüzüne 5 mm'de çarpmalıydı: %+v", is)
	}
	// Yalnız çıkış yüzleri: dışarıdan giren ışın ilk çıkış yüzü olan iç boşluk duvarına (x=2) çarpar
	is = b.EnYakin(Vec3{-5, 7, 9}, Vec3{1, 0, 0}, 0, 100, -1, true)
	if !yakin(is.T, 7, 1e-9) {
		t.Fatalf("çıkış yüzü 7 mm'de olmalıydı: %+v", is)
	}
	is = b.EnYakin(Vec3{-5, 7, 9}, Vec3{-1, 0, 0}, 0, 100, -1, false)
	if is.Ucgen >= 0 {
		t.Fatalf("ters yönde isabet olmamalıydı: %+v", is)
	}
}

func TestBVHKabaKuvvetIleAyni(t *testing.T) {
	// Çok üçgenli bir model üzerinde BVH ile kaba kuvvet aynı sonucu vermeli
	var u []stl.Ucgen
	for i := 0; i < 20; i++ {
		for j := 0; j < 20; j++ {
			x, y := float32(i*3), float32(j*3)
			u = append(u, KutuUcgenleri([3]float32{x, y, float32(i % 4)}, [3]float32{x + 2, y + 2, float32(i%4) + 1 + float32(j%3)}, false)...)
		}
	}
	m := Kur(u, 0)
	b := BVHKur(m)
	for k := 0; k < 200; k++ {
		o := Vec3{float64(k%57) + 0.31, float64(k%43) + 0.17, -3}
		d := Vec3{0.05 * float64(k%5), 0.03 * float64(k%7), 1}.Norm()
		is := b.EnYakin(o, d, 0, 1e9, -1, false)
		enT, enU := 1e9, int32(-1)
		for tr, uu := range m.Ucgenler {
			a := m.Tepeler[uu[0]]
			if tt, ok := ucgenKesis(o, d, a, m.Tepeler[uu[1]].Sub(a), m.Tepeler[uu[2]].Sub(a)); ok && tt > 0 && tt < enT {
				enT, enU = tt, int32(tr)
			}
		}
		if (enU < 0) != (is.Ucgen < 0) || (enU >= 0 && !yakin(enT, is.T, 1e-9)) {
			t.Fatalf("ışın %d: BVH %+v, kaba kuvvet t=%v u=%d", k, is, enT, enU)
		}
	}
}

func TestParcalar(t *testing.T) {
	// Parça A: içi boş kutu (2 kabuk). Parça B: ayrı, ters normalli küp.
	// Parça C: A'nın boşluğunun içinde duran küçük küp (iç içe katı).
	u := KabukKutu([3]float32{0, 0, 0}, [3]float32{20, 20, 20}, 2)
	u = append(u, KutuUcgenleri([3]float32{30, 0, 0}, [3]float32{35, 5, 5}, true)...)
	u = append(u, KutuUcgenleri([3]float32{8, 8, 8}, [3]float32{12, 12, 12}, false)...)
	m := Kur(u, 0)
	if m.Topo.KabukSayisi != 4 || m.Topo.ParcaSayisi != 3 {
		t.Fatalf("kabuk/parça = %d/%d, beklenen 4/3", m.Topo.KabukSayisi, m.Topo.ParcaSayisi)
	}
	if !m.Topo.TersCevrildi {
		t.Fatal("ters küp düzeltilmeliydi")
	}
	beklenen := []float64{8000 - 4096, 125, 64}
	for i, p := range m.Parcalar {
		if !yakin(p.HacimMM3, beklenen[i], 1e-6) {
			t.Fatalf("parça %d hacmi %v, beklenen %v", i+1, p.HacimMM3, beklenen[i])
		}
		for tr := p.Bas; tr < p.Son; tr++ {
			if m.ParcaBul(tr) != i {
				t.Fatalf("üçgen %d parça %d'de olmalı", tr, i)
			}
		}
	}
	if m.Parcalar[0].KabukSayisi != 2 || !m.Topo.Kapali {
		t.Fatalf("ilk parça 2 kabuklu olmalı: %+v", m.Parcalar[0])
	}
	if !yakin(m.Topo.HacimMM3, 8000-4096+125+64, 1e-6) {
		t.Fatalf("toplam hacim %v", m.Topo.HacimMM3)
	}
}

func TestKesitDikdortgen(t *testing.T) {
	// 10 (x) × 4 (y) × 30 (z) çubuk; z=15'te kesit: A=40, Ixx=10*4³/12, Iyy=4*10³/12
	m := Kur(KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{10, 4, 30}, false), 0)
	d := m.Kes(Vec3{0, 0, 15}, Vec3{0, 0, 1}, nil)
	if len(d) != 1 || !d[0].Kapali {
		t.Fatalf("tek kapalı döngü bekleniyordu: %+v", d)
	}
	k := KesitHesapla(d, Vec3{0, 0, 1})
	if !yakin(k.Alan, 40, 1e-9) || !yakin(k.Merkez[0], 5, 1e-9) || !yakin(k.Merkez[1], 2, 1e-9) {
		t.Fatalf("alan/merkez: %v %v", k.Alan, k.Merkez)
	}
	// Y yönünde yük: kalınlık 4 mm, I = 10*4³/12
	I, c, h, b := k.Atalet(Vec3{0, 1, 0})
	if !yakin(I, 10*64.0/12, 1e-9) || !yakin(c, 2, 1e-9) || !yakin(h, 4, 1e-9) || !yakin(b, 10, 1e-9) {
		t.Fatalf("Y yükü: I=%v c=%v h=%v b=%v", I, c, h, b)
	}
	I, c, _, _ = k.Atalet(Vec3{1, 0, 0})
	if !yakin(I, 4*1000.0/12, 1e-9) || !yakin(c, 5, 1e-9) {
		t.Fatalf("X yükü: I=%v c=%v", I, c)
	}
}

func TestKesitDelikli(t *testing.T) {
	// Kabuk kutunun kesiti: 20x20 dış, 16x16 delik → A = 400-256
	m := Kur(KabukKutu([3]float32{0, 0, 0}, [3]float32{20, 20, 20}, 2), 0)
	d := m.Kes(Vec3{0, 0, 10}, Vec3{0, 0, 1}, nil)
	k := KesitHesapla(d, Vec3{0, 0, 1})
	if len(d) != 2 || !yakin(k.Alan, 144, 1e-9) {
		t.Fatalf("döngü %d, alan %v", len(d), k.Alan)
	}
	I, _, _, _ := k.Atalet(Vec3{1, 0, 0})
	if !yakin(I, (20*8000.0-16*4096.0)/12, 1e-6) {
		t.Fatalf("I = %v", I)
	}
}

func TestKalinlastirKapaliKalir(t *testing.T) {
	m := Kur(KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{10, 10, 1}, false), 0)
	var ust []int32
	for i, n := range m.Normaller {
		if n[2] > 0.99 {
			ust = append(ust, int32(i))
		}
	}
	m2 := Kur(Kalinlastir(m, []KalinlastirBolge{{Ucgenler: ust, Miktar: 1}}, 0, false), 0)
	if !m2.Topo.Kapali || m2.Max[2] < 1.5 {
		t.Fatalf("kalınlaştırma sonrası: kapalı=%v maxZ=%v", m2.Topo.Kapali, m2.Max[2])
	}
}

func TestTakviyePrizma(t *testing.T) {
	// L profilin iç köşesine takviye: kapalı ve pozitif hacimli yeni kabuk
	p := [][2]float32{{0, 0}, {20, 0}, {20, 3}, {3, 3}, {3, 20}, {0, 20}}
	m := Kur(Ekstruzyon(p, 3, 10), 0)
	var kose []int32
	for e, k := range m.Kenarlar {
		a, b := m.Tepeler[k.A], m.Tepeler[k.B]
		if a[0] == 3 && a[1] == 3 && b[0] == 3 && b[1] == 3 {
			kose = append(kose, int32(e))
		}
	}
	u := Takviye(m, kose, 4)
	g := Kur(u, 0)
	if len(kose) != 1 || !g.Topo.Kapali || !yakin(g.Topo.HacimMM3, 0.5*4*4*10, 3) {
		t.Fatalf("takviye: kenar %d kapalı=%v hacim=%v", len(kose), g.Topo.Kapali, g.Topo.HacimMM3)
	}
	// Prizma hava tarafında olmalı (x,y > 3)
	if g.Max[0] < 6.9 || g.Max[1] < 6.9 {
		t.Fatalf("prizma yanlış tarafta: %v %v", g.Min, g.Max)
	}
}

func TestDondur(t *testing.T) {
	for _, u := range []Vec3{{1, 0, 0}, {0, -1, 0}, {0, 0, -1}, {1, 1, 1}} {
		r := Dondur(u)(u.Norm())
		if !yakin(r[2], 1, 1e-9) {
			t.Fatalf("%v → %v", u, r)
		}
	}
}

func TestBosluktakiTakviyeKati(t *testing.T) {
	// Kabuk kutunun kapalı boşluğuna gömülü bir prizma: boşluk sanılmamalı (ters çevrilmemeli)
	kutu := KabukKutu([3]float32{0, 0, 0}, [3]float32{20, 20, 20}, 2)
	m0 := Kur(kutu, 0)
	var kenar []int32
	for e, k := range m0.Kenarlar {
		a, b := m0.Tepeler[k.A], m0.Tepeler[k.B]
		// Boşluğun (2..18) x=2,y=2 dikey köşe kenarı
		if a[0] == 2 && a[1] == 2 && b[0] == 2 && b[1] == 2 {
			kenar = append(kenar, int32(e))
		}
	}
	if len(kenar) != 1 {
		t.Fatalf("boşluk köşe kenarı bulunamadı: %d", len(kenar))
	}
	u := append(m0.Corba(nil), Takviye(m0, kenar, 3)...)
	m := Kur(u, 0)
	if m.Topo.ParcaSayisi != 1 || m.Topo.KabukSayisi != 3 {
		t.Fatalf("parça/kabuk: %+v", m.Topo)
	}
	beklenen := 8000.0 - 4096 + 0.5*3*3*16
	if !yakin(m.Topo.HacimMM3, beklenen, 2) {
		t.Fatalf("hacim %v, beklenen ≈%v (prizma katı sayılmalı)", m.Topo.HacimMM3, beklenen)
	}
}

func TestKalinlastirKutuKosesi(t *testing.T) {
	// Tüm yüzler 0.5 mm dışa: 10 mm küp 11 mm olmalı (köşe tepeleri √3 ölçeklenir)
	m := Kur(KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{10, 10, 10}, false), 0)
	tum := make([]int32, len(m.Ucgenler))
	for i := range tum {
		tum[i] = int32(i)
	}
	m2 := Kur(Kalinlastir(m, []KalinlastirBolge{{Ucgenler: tum, Miktar: 0.5}}, 0, false), 0)
	if !yakin(m2.Max[0]-m2.Min[0], 11, 1e-4) || !yakin(m2.Max[2]-m2.Min[2], 11, 1e-4) {
		t.Fatalf("boyut %v → %v", m2.Min, m2.Max)
	}
}

func TestKalinlastirDisOlcuKorunur(t *testing.T) {
	// 1.2 mm duvarlı kabuk kutunun tüm yüzleri 0.4 mm itilir; dış ölçü sabit kalmalı,
	// iç boşluk küçülmeli (duvar içe doğru kalınlaşır).
	m := Kur(KabukKutu([3]float32{0, 0, 0}, [3]float32{20, 20, 20}, 1.2), 0)
	tum := make([]int32, len(m.Ucgenler))
	for i := range tum {
		tum[i] = int32(i)
	}
	m2 := Kur(Kalinlastir(m, []KalinlastirBolge{{Ucgenler: tum, Miktar: 0.4}}, 0, true), 0)
	if !yakin(m2.Max[0]-m2.Min[0], 20, 1e-4) || !yakin(m2.Max[2]-m2.Min[2], 20, 1e-4) {
		t.Fatalf("dış ölçü değişti: %v %v", m2.Min, m2.Max)
	}
	ic := 20 - 2*1.6 // iç boşluk 0.4 küçülür (her yandan)
	if !yakin(m2.Topo.HacimMM3, 8000-ic*ic*ic, 1) || !m2.Topo.Kapali {
		t.Fatalf("hacim %.1f, beklenen %.1f", m2.Topo.HacimMM3, 8000-ic*ic*ic)
	}
}
