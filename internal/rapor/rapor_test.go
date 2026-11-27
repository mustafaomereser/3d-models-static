package rapor

import (
	"bytes"
	"strings"
	"testing"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/mesh"
)

func TestRaporUretir(t *testing.T) {
	m := mesh.Kur(mesh.KabukKutu([3]float32{0, 0, 0}, [3]float32{60, 40, 30}, 1.2), 0)
	v := &Veri{
		DosyaAdi: "kutu.stl", Tarih: "28.11.2026", Topo: m.Topo, Min: m.Min, Max: m.Max, Parcalar: m.Parcalar,
		BaskiYonu: mesh.Vec3{0, 0, 1}, Esik: 1.6, Kalinlik: &KalinlikOzet{MinMM: 1.2, OrtalamaMM: 1.2, InceOran: 1},
		InceBolgeler: []analiz.Bolge{{MinMM: 1.2, AlanMM2: 100}}, InceToplam: 1, KoseAci: 150,
		Ayar:         analiz.AyarOner(analiz.AyarGirdi{MinKalinlik: 1.2, Esik: 1.6, InceOran: 1}),
		YukSonuclari: []analiz.YukSonuc{{Ad: "klips", Risk: 80, RiskSeviye: "yüksek", Guvenlik: 0.9, GuvenlikSeviye: "kırılır", Kiris: &analiz.KirisSonuc{ToplamMPa: 30}}},
		Malzemeler:   []analiz.MalzemeSkor{{Ad: "PETG", EnKotuSF: 2.1, IsiC: 70, Uygun: true}},
		Gorsel:       "javascript:alert(1)",
	}
	var b bytes.Buffer
	if err := Yaz(&b, v); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, beklenen := range []string{"60,0 × 40,0 × 30,0 mm", "Yaklaşık tahmin", "&#43;Z yukarı", "kırılır", "PETG"} {
		if !strings.Contains(s, beklenen) {
			t.Fatalf("raporda %q yok", beklenen)
		}
	}
	if strings.Contains(s, "javascript:") {
		t.Fatal("güvensiz görsel URL'si rapora girmemeli")
	}
}

func TestTrSayi(t *testing.T) {
	if g := trSayi(12345.678, 1); g != "12.345,7" {
		t.Fatalf("%q", g)
	}
	if g := trSayi(-0.5, 2); g != "-0,50" {
		t.Fatalf("%q", g)
	}
}
