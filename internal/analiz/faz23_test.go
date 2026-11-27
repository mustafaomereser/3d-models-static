package analiz

import (
	"context"
	"math"
	"testing"

	"fdm-analizor/internal/mesh"
)

func petg() Malzeme {
	tb, err := MalzemeCoz(VarsayilanMalzemeler())
	if err != nil {
		panic(err)
	}
	m, _ := tb.Bul("petg")
	return m
}

func TestEtkinDayanim(t *testing.T) {
	m := petg()
	if math.Abs(m.EtkinDayanim(0)-m.CekmeXY) > 1e-9 || math.Abs(m.EtkinDayanim(1)-m.CekmeZ) > 1e-9 {
		t.Fatalf("uç değerler: %v %v", m.EtkinDayanim(0), m.EtkinDayanim(1))
	}
	if s := m.EtkinDayanim(math.Sin(math.Pi / 4)); s <= m.CekmeZ || s >= m.CekmeXY {
		t.Fatalf("45° ara değer dışında: %v", s)
	}
}

// cubuk: 4 (x) × 10 (y) × 40 (z) dikey çubuk.
func cubuk() *mesh.Mesh {
	return mesh.Kur(mesh.KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{4, 10, 40}, false), 0)
}

func TestKonsolKiris(t *testing.T) {
	m := cubuk()
	kok := mesh.Vec3{2, 5, 0}
	y := Yuk{Ad: "klips", Uc: mesh.Vec3{2, 5, 40}, UcUcgen: 0, Kok: &kok, Yon: mesh.Vec3{1, 0, 0}, Kuvvet: 10}
	mz := petg()
	k, uy := KirisHesapla(m, y, mz, 0)
	if k == nil {
		t.Fatalf("kiriş hesaplanamadı: %v", uy)
	}
	L := 40 * 0.97
	I := 10 * 64.0 / 12
	if math.Abs(k.UzunlukMM-L) > 1e-9 || math.Abs(k.AtaletMM4-I) > 1e-6 || math.Abs(k.KalinlikMM-4) > 1e-9 || math.Abs(k.GenislikMM-10) > 1e-9 {
		t.Fatalf("kesit: %+v", k)
	}
	sig := 10 * L * 2 / I
	if math.Abs(k.EgilmeMPa-sig) > 1e-6 {
		t.Fatalf("eğilme %v, beklenen %v", k.EgilmeMPa, sig)
	}
	d := 10 * L * L * L / (3 * mz.E * I)
	if math.Abs(k.SehimMM-d) > 1e-6 {
		t.Fatalf("sehim %v, beklenen %v", k.SehimMM, d)
	}

	// Z yukarı basılmış dikey çubukta eğilme gerilmesi katmanlar arasına düşer
	r := YukAnaliz(m, []Yuk{y}, mesh.Vec3{0, 0, 1}, mz)[0]
	if math.Abs(r.KatmanAcisi-90) > 1e-6 || math.Abs(r.Guvenlik-mz.CekmeZ/sig) > 1e-6 {
		t.Fatalf("dikey: açı %v SF %v", r.KatmanAcisi, r.Guvenlik)
	}
	// Yatırılmış (X yukarı) baskıda gerilme XY düzleminde
	r2 := YukAnaliz(m, []Yuk{y}, mesh.Vec3{1, 0, 0}, mz)[0]
	if math.Abs(r2.KatmanAcisi) > 1e-6 || r2.Guvenlik <= r.Guvenlik || r2.Risk >= r.Risk {
		t.Fatalf("yatık baskı daha iyi olmalı: %+v vs %+v", r2, r)
	}
}

func TestYonOnerisiYukuDikkateAlir(t *testing.T) {
	m := cubuk()
	kok := mesh.Vec3{2, 5, 0}
	y := Yuk{Uc: mesh.Vec3{2, 5, 40}, Kok: &kok, Yon: mesh.Vec3{1, 0, 0}, Kuvvet: 20}
	en, tum := YonOner(m, nil, YonGirdi{Esik: 1.6, KoseAci: 150, Parca: -1, Yukler: []Yuk{y}}, 3)
	if len(en) != 3 || len(tum) < 200 {
		t.Fatalf("aday sayısı: %d / %d", len(en), len(tum))
	}
	if math.Abs(en[0].Yon[2]) > 0.3 {
		t.Fatalf("kiriş ekseni (Z) katman normaline dik olmalı; önerilen %v", en[0].Yon)
	}
	// Yüksüz durumda en büyük yüzün tablaya yatırılması öne çıkmalı (4x40 veya 10x40 yüz)
	en, _ = YonOner(m, nil, YonGirdi{Esik: 1.6, KoseAci: 150, Parca: -1}, 1)
	if math.Abs(en[0].Yon[0]) < 0.99 && math.Abs(en[0].Yon[1]) < 0.99 {
		t.Fatalf("yüksüz: geniş yüz tablada olmalıydı, %v", en[0].Yon)
	}
}

func TestAyarOner(t *testing.T) {
	a := AyarOner(AyarGirdi{MinKalinlik: 0.6, Esik: 1.6, YukSonuclari: []YukSonuc{{Guvenlik: 0.8, Kiris: &KirisSonuc{}}}})
	if a.DuvarSayisi < 6 || a.Dolgu < 50 {
		t.Fatalf("SF<1 için güçlü ayar bekleniyordu: %+v", a)
	}
}

func TestTakviyeSonrasiAnaliz(t *testing.T) {
	p := [][2]float32{{0, 0}, {30, 0}, {30, 3}, {3, 3}, {3, 30}, {0, 30}}
	l := mesh.Kur(mesh.Ekstruzyon(p, 3, 10), 0)
	kose := KeskinIcKoseler(l, 150, nil)
	if len(kose) != 1 {
		t.Fatalf("1 köşe bekleniyordu: %d", len(kose))
	}
	u := append(l.Corba(nil), mesh.Takviye(l, []int32{kose[0].Kenar}, 4)...)
	m := mesh.Kur(u, 0)
	if m.Topo.KabukSayisi != 2 || m.Topo.ParcaSayisi != 1 {
		t.Fatalf("takviye gövdeyle aynı parçada olmalı: %+v", m.Topo)
	}
	b := mesh.BVHKur(m)
	if k := KeskinIcKoseler(m, 150, b); len(k) != 0 {
		t.Fatalf("takviyeli köşe hâlâ işaretli: %d", len(k))
	}
	s, err := Kalinlik(context.Background(), m, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range s.Degerler {
		if v >= 0 && v < 2.9 {
			t.Fatalf("üçgen %d (n=%v c=%v) %v mm ölçüldü; kaburga ince sanılmamalı", i, m.Normaller[i], m.Merkez(i), v)
		}
	}
}

func TestDusmeOlcekleme(t *testing.T) {
	m := cubuk()
	kok := mesh.Vec3{2, 5, 0}
	y := Yuk{Ad: "klips", Uc: mesh.Vec3{2, 5, 40}, UcUcgen: 0, Kok: &kok}
	mz := petg()
	k := KutleTahmini{ToplamG: 200}
	s1 := Dusme(m, []Yuk{y}, mesh.Vec3{1, 0, 0}, mz, 0.5, k, 0)
	s2 := Dusme(m, []Yuk{y}, mesh.Vec3{1, 0, 0}, mz, 2.0, k, 0)
	if len(s1.Noktalar) != 1 || len(s1.Noktalar[0].Yonler) != 6 {
		t.Fatalf("sonuç: %+v", s1)
	}
	a, b := s1.Noktalar[0].EnKotu, s2.Noktalar[0].EnKotu
	// Gerilme √H ile ölçeklenir: 4 kat yükseklik → 2 kat gerilme; H_maks yükseklikten bağımsız
	if math.Abs(b.Gerilme/a.Gerilme-2) > 1e-6 || math.Abs(a.HMaksCM-b.HMaksCM) > 1e-6 {
		t.Fatalf("ölçekleme: %+v / %+v", a, b)
	}
	// Enerji sınırlı darbede dikdörtgen kesitte σ ∝ c/√I = √(3/(b·h)): X ve Y eşit;
	// eksen boyunca (Z) darbe eksenel rijitlikle karşılanır ve çok daha az gerilme verir.
	y0 := s1.Noktalar[0].Yonler
	if math.Abs(y0[0].Gerilme/y0[2].Gerilme-1) > 1e-6 || math.Abs(y0[4].Gerilme/y0[0].Gerilme-1.0/3) > 1e-3 { // eksenel/eğilme = √(2/18) = 1/3
		t.Fatalf("yönler: X %.2f Y %.2f Z %.2f", y0[0].Gerilme, y0[2].Gerilme, y0[4].Gerilme)
	}
	if bk := BaskiKutlesi(1000, 600, 1, 0.2, 1.24); math.Abs(bk-(600+400*0.2)*1.24/1000) > 1e-9 {
		t.Fatalf("kütle %v", bk)
	}
}
