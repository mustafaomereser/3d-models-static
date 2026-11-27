package gcode

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"fdm-analizor/internal/mesh"
)

// duvarGcode: n katman, her katmanda x=0..20 boyunca tek çizgi (0.5 mm genişlik, 0.2 mm katman).
func duvarGcode(n int) string {
	var b strings.Builder
	b.WriteString("; filament_diameter: 1.75\n; wall_loops = 2\nG90\nM83\n")
	b.WriteString(";TYPE:Brim\n;WIDTH:0.5\nG1 X-5 Y-5 Z0.2\nG1 X-5 Y5 E1\n") // atlanmalı
	for k := 1; k <= n; k++ {
		z := 0.2 * float64(k)
		fmt.Fprintf(&b, ";LAYER_CHANGE\n;HEIGHT:0.2\n;TYPE:Outer wall\n;WIDTH:0.5\nG1 X0 Y0 Z%.1f F3000\nG1 X20 Y0 E1.0\n", z)
	}
	return b.String()
}

func TestGcodeCozumleme(t *testing.T) {
	s, err := Coz([]byte(duvarGcode(10)))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Segmentler) != 10 || s.Atlanan != 1 || s.Katman != 10 {
		t.Fatalf("segment %d atlanan %d katman %d", len(s.Segmentler), s.Atlanan, s.Katman)
	}
	if s.Ayarlar["wall_loops"] != "2" || s.Ayarlar["filament_diameter"] != "1.75" {
		t.Fatalf("ayarlar: %v", s.Ayarlar)
	}
	if s.Segmentler[3].W != 0.5 || math.Abs(float64(s.Segmentler[3].H)-0.2) > 1e-6 {
		t.Fatalf("segment: %+v", s.Segmentler[3])
	}
}

func TestHacimVeYuzey(t *testing.T) {
	s, _ := Coz([]byte(duvarGcode(10)))
	g, err := Hacimlendir(s.Segmentler, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	m := mesh.Kur(g.Yuzey(), 0)
	if !m.Topo.Kapali || m.Topo.ParcaSayisi != 1 {
		t.Fatalf("yüzey kapalı tek parça olmalı: %+v", m.Topo)
	}
	// Beklenen hacim: (20 mm × 0.5 + π·0.25²) × 2 mm yükseklik ≈ 20.39 mm³
	beklenen := (20*0.5 + math.Pi*0.25*0.25) * 2.0
	if math.Abs(m.Topo.HacimMM3-beklenen)/beklenen > 0.06 {
		t.Fatalf("hacim %.2f, beklenen ≈%.2f", m.Topo.HacimMM3, beklenen)
	}
	// Ölçüler: X ≈ -0.25..20.25, Z ≈ 0..2
	if math.Abs(m.Max[0]-m.Min[0]-20.5) > 0.15 || math.Abs(m.Max[2]-m.Min[2]-2) > 0.15 {
		t.Fatalf("ölçüler: %v %v", m.Min, m.Max)
	}
}

func TestYay(t *testing.T) {
	// Tam çember G3 (yarıçap 5) tek katman: segmentlerin toplam boyu ≈ 2π·5
	src := "G90\nM83\n;HEIGHT:0.2\n;WIDTH:0.45\n;TYPE:Outer wall\nG1 X5 Y0 Z0.2\nG3 X5 Y0 I-5 J0 E3\n"
	s, err := Coz([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var l float64
	for _, x := range s.Segmentler {
		l += math.Hypot(float64(x.X1-x.X0), float64(x.Y1-x.Y0))
	}
	if math.Abs(l-2*math.Pi*5) > 0.05 {
		t.Fatalf("yay boyu %.3f", l)
	}
}

func TestDolguVeManifold(t *testing.T) {
	// 10×10 mm kare çevre (2 duvar) + içte seyrek dolgu çizgileri: doldurulunca tek, kapalı, dolu kutu
	var b strings.Builder
	b.WriteString("G90\nM83\n")
	for k := 1; k <= 10; k++ {
		fmt.Fprintf(&b, ";HEIGHT:0.2\n;TYPE:Outer wall\n;WIDTH:0.45\nG1 X0 Y0 Z%.1f\nG1 X10 Y0 E1\nG1 X10 Y10 E1\nG1 X0 Y10 E1\nG1 X0 Y0 E1\n", 0.2*float64(k))
		if k == 1 || k == 10 {
			// Alt/üst kapak: 0.4 mm aralıklı dolu tarama
			b.WriteString(";TYPE:Bottom surface\n;WIDTH:0.45\n")
			for y := 0.4; y < 9.7; y += 0.4 {
				fmt.Fprintf(&b, "G1 X0.2 Y%.2f\nG1 X9.8 Y%.2f E1\n", y, y)
			}
		} else {
			b.WriteString(";TYPE:Sparse infill\n;WIDTH:0.45\nG1 X2 Y0.5\nG1 X8 Y9.5 E1\nG1 X8 Y0.5\nG1 X2 Y9.5 E1\n")
		}
	}
	s, err := Coz([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	g, _ := Hacimlendir(s.Segmentler, 0.1)
	g.IcBosluklariDoldur()
	g.ManifoldDuzelt()
	m := mesh.Kur(g.Yuzey(), 0)
	if !m.Topo.Kapali || m.Topo.ParcaSayisi != 1 || m.Topo.KabukSayisi != 1 {
		t.Fatalf("tek kapalı kabuk bekleniyordu: %+v", m.Topo)
	}
	beklenen := 10.45 * 10.45 * 2.0
	if math.Abs(m.Topo.HacimMM3-beklenen)/beklenen > 0.05 {
		t.Fatalf("hacim %.1f, beklenen ≈%.1f (iç dolu)", m.Topo.HacimMM3, beklenen)
	}
}
