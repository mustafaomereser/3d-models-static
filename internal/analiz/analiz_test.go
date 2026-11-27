package analiz

import (
	"context"
	"math"
	"sync/atomic"
	"testing"

	"fdm-analizor/internal/mesh"
)

func kalinlikHesapla(t *testing.T, m *mesh.Mesh) *KalinlikSonuc {
	t.Helper()
	var ilerleme atomic.Int64
	s, err := Kalinlik(context.Background(), m, mesh.BVHKur(m), &ilerleme)
	if err != nil {
		t.Fatal(err)
	}
	if int(ilerleme.Load()) != len(m.Ucgenler) {
		t.Fatalf("ilerleme %d, beklenen %d", ilerleme.Load(), len(m.Ucgenler))
	}
	return s
}

func TestKabukKutuKalinligi(t *testing.T) {
	// 20 mm dış ölçü, 2 mm duvar: her yüz 2 mm ölçülmeli
	m := mesh.Kur(mesh.KabukKutu([3]float32{0, 0, 0}, [3]float32{20, 20, 20}, 2), 0)
	if !m.Topo.Kapali || m.Topo.KabukSayisi != 2 {
		t.Fatalf("kabuk kutu topolojisi: %+v", m.Topo)
	}
	if math.Abs(m.Topo.HacimMM3-(8000-4096)) > 1e-6 {
		t.Fatalf("hacim %v", m.Topo.HacimMM3)
	}
	s := kalinlikHesapla(t, m)
	for i, v := range s.Degerler {
		if math.Abs(float64(v)-2) > 1e-5 {
			t.Fatalf("%d. üçgen kalınlığı %v, beklenen 2", i, v)
		}
	}
	if s.Olcmeyen != 0 || math.Abs(s.MinMM-2) > 1e-5 {
		t.Fatalf("özet: %+v", s)
	}
}

func TestPlakaKalinligi(t *testing.T) {
	// 10x10x1 plaka: üst/alt yüzler 1 mm, yan yüzler 10 mm
	m := mesh.Kur(mesh.KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{10, 10, 1}, false), 0)
	s := kalinlikHesapla(t, m)
	for i, v := range s.Degerler {
		beklenen := 10.0
		if math.Abs(math.Abs(m.Normaller[i][2])-1) < 1e-9 {
			beklenen = 1
		}
		if math.Abs(float64(v)-beklenen) > 1e-5 {
			t.Fatalf("%d. üçgen (n=%v) kalınlığı %v, beklenen %v", i, m.Normaller[i], v, beklenen)
		}
	}
	b := InceBolgeler(m, s.Degerler, 1.6)
	if len(b) != 2 {
		t.Fatalf("1.6 mm eşiğinde 2 ince bölge (üst ve alt) bekleniyordu, %d geldi", len(b))
	}
	for _, x := range b {
		if math.Abs(x.AlanMM2-100) > 1e-6 || x.UcgenSayisi != 2 {
			t.Fatalf("bölge: %+v", x)
		}
	}
}

func TestAcikMeshOlculemeyen(t *testing.T) {
	u := mesh.KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{10, 10, 10}, false)
	m := mesh.Kur(u[2:], 0) // alt yüz yok
	s := kalinlikHesapla(t, m)
	if s.Olcmeyen != 2 { // üst yüzün iki üçgeni aşağı ışın atar, karşısı boş
		t.Fatalf("2 ölçülemeyen bekleniyordu, %d", s.Olcmeyen)
	}
}

// lProfil, 20x20 kare kesitten 10x10 çeyrek çıkarılmış L profil (yükseklik 5).
func lProfil() *mesh.Mesh {
	p := [][2]float32{{0, 0}, {20, 0}, {20, 10}, {10, 10}, {10, 20}, {0, 20}}
	return mesh.Kur(mesh.Ekstruzyon(p, 3, 5), 0)
}

func TestLProfilIcKose(t *testing.T) {
	m := lProfil()
	if !m.Topo.Kapali {
		t.Fatalf("L profil kapalı olmalı: %+v", m.Topo)
	}
	k := KeskinIcKoseler(m, 150, nil)
	if len(k) != 1 {
		t.Fatalf("1 iç köşe kenarı bekleniyordu, %d geldi", len(k))
	}
	if math.Abs(k[0].Aci-90) > 1e-6 {
		t.Fatalf("köşe açısı %v, beklenen 90", k[0].Aci)
	}
	e := m.Kenarlar[k[0].Kenar]
	a, b := m.Tepeler[e.A], m.Tepeler[e.B]
	if a[0] != 10 || a[1] != 10 || b[0] != 10 || b[1] != 10 {
		t.Fatalf("köşe kenarı (10,10) dikeyinde olmalı: %v %v", a, b)
	}
	bl := KoseBolgeleri(m, k)
	if len(bl) != 1 || math.Abs(bl[0].UzunlukMM-5) > 1e-9 {
		t.Fatalf("bölge: %+v", bl)
	}
	// Açı eşiği 80° olursa 90°'lik köşe yakalanmamalı
	if len(KeskinIcKoseler(m, 80, nil)) != 0 {
		t.Fatal("80° eşiğinde köşe olmamalı")
	}
}

func TestKupteIcKoseYok(t *testing.T) {
	m := mesh.Kur(mesh.KutuUcgenleri([3]float32{0, 0, 0}, [3]float32{1, 1, 1}, false), 0)
	if k := KeskinIcKoseler(m, 179, nil); len(k) != 0 {
		t.Fatalf("dışbükey küpte iç köşe olmamalı: %d", len(k))
	}
}

// Büyük modelde performans ölçümü: go test -bench . ./internal/analiz
func BenchmarkKalinlik(b *testing.B) {
	m := kure(400, 400) // ~320k üçgen
	bv := mesh.BVHKur(m)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Kalinlik(context.Background(), m, bv, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBVHKur(b *testing.B) {
	m := kure(400, 400)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mesh.BVHKur(m)
	}
}

func TestKureKalinligi(t *testing.T) {
	// r=10 dolu küre: ters normal yönündeki ışın çapı (≈20 mm) ölçmeli
	m := kure(48, 24)
	if !m.Topo.Kapali {
		t.Fatalf("küre kapalı olmalı: %+v", m.Topo)
	}
	s := kalinlikHesapla(t, m)
	for i, v := range s.Degerler {
		if v < 19 || v > 20.01 {
			t.Fatalf("%d. üçgen %v mm, ~20 bekleniyordu", i, v)
		}
	}
}

func kure(dilim, yigin int) *mesh.Mesh { return mesh.Kur(mesh.Kure(10, dilim, yigin), 0) }
