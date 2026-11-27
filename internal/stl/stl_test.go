package stl

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// birimKup, kenarı 1 olan küpün 12 üçgeni (normaller önemsiz).
func birimKup() []Ucgen {
	k := func(i int) [3]float32 {
		return [3]float32{float32(i & 1), float32((i >> 1) & 1), float32((i >> 2) & 1)}
	}
	yuzler := [6][4]int{{0, 2, 3, 1}, {4, 5, 7, 6}, {0, 1, 5, 4}, {2, 6, 7, 3}, {0, 4, 6, 2}, {1, 3, 7, 5}}
	var u []Ucgen
	for _, y := range yuzler {
		u = append(u,
			Ucgen{Normal: [3]float32{0, 0, 1}, V: [3][3]float32{k(y[0]), k(y[1]), k(y[2])}},
			Ucgen{Normal: [3]float32{0, 0, 1}, V: [3][3]float32{k(y[0]), k(y[2]), k(y[3])}},
		)
	}
	return u
}

func ayniMi(t *testing.T, a, b []Ucgen) {
	t.Helper()
	if len(a) != len(b) {
		t.Fatalf("üçgen sayısı farklı: %d != %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("%d. üçgen farklı: %v != %v", i, a[i], b[i])
		}
	}
}

func TestIkiliGidisDonus(t *testing.T) {
	kup := birimKup()
	var buf bytes.Buffer
	// Başlığı bilerek "solid" ile başlatıyoruz: bazı dışa aktarıcılar böyle yapar.
	if err := IkiliYaz(&buf, kup, "solid aldatici baslik"); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 84+50*12 {
		t.Fatalf("beklenmeyen boyut %d", buf.Len())
	}
	u, b, err := Coz(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if b != Ikili {
		t.Fatalf("biçim ikili olmalıydı, %v geldi", b)
	}
	ayniMi(t, kup, u)
}

func TestASCIIGidisDonus(t *testing.T) {
	kup := birimKup()
	var buf bytes.Buffer
	if err := ASCIIYaz(&buf, kup, "kup"); err != nil {
		t.Fatal(err)
	}
	u, b, err := Coz(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if b != ASCII {
		t.Fatalf("biçim ascii olmalıydı, %v geldi", b)
	}
	ayniMi(t, kup, u)
}

func TestASCIIBicimsizBosluk(t *testing.T) {
	// Sekme, CRLF ve bilimsel gösterim içeren elle yazılmış dosya
	veri := "solid x\r\n facet normal 0 0 1\r\n\touter loop\r\n\t\tvertex 0 0 0\r\n" +
		"\t\tvertex 1.0e0 0 0\r\n\t\tvertex 0 1E+0 0\r\n\tendloop\r\n endfacet\r\nendsolid x\r\n"
	u, _, err := Coz([]byte(veri))
	if err != nil {
		t.Fatal(err)
	}
	if len(u) != 1 || u[0].V[1][0] != 1 || u[0].V[2][1] != 1 {
		t.Fatalf("yanlış okundu: %+v", u)
	}
}

func TestASCIIHatali(t *testing.T) {
	veri := "solid x\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nendloop\nendfacet\nendsolid\n"
	if _, _, err := Coz([]byte(veri)); err == nil {
		t.Fatal("iki vertex'li facet için hata bekleniyordu")
	}
}

func TestIkiliKisa(t *testing.T) {
	veri := make([]byte, 84)
	binary.LittleEndian.PutUint32(veri[80:], 5) // 5 üçgen diyor ama veri yok
	if _, _, err := Coz(veri); err == nil {
		t.Fatal("kısa dosya için hata bekleniyordu")
	}
}

func TestBos(t *testing.T) {
	if _, _, err := Coz(nil); err != ErrBos {
		t.Fatalf("ErrBos bekleniyordu, %v geldi", err)
	}
}
