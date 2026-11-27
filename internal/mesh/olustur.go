package mesh

import (
	"math"

	"fdm-analizor/internal/stl"
)

// Bu dosya testlerde ve örneklerde kullanılan basit geometri üreticilerini içerir.

// KutuUcgenleri, eksen hizalı bir kutunun 12 üçgenini üretir.
// iceDonuk true ise normaller kutunun içine bakar (boşluk yüzeyi için).
func KutuUcgenleri(mn, mx [3]float32, iceDonuk bool) []stl.Ucgen {
	p := func(x, y, z int) [3]float32 {
		s := [2][3]float32{mn, mx}
		return [3]float32{s[x][0], s[y][1], s[z][2]}
	}
	// 8 köşe: indeks bitleri (x,y,z)
	k := func(i int) [3]float32 { return p(i&1, (i>>1)&1, (i>>2)&1) }
	// Dışa bakan (saat yönünün tersi) dörtgenler
	yuzler := [6][4]int{
		{0, 2, 3, 1}, // z-
		{4, 5, 7, 6}, // z+
		{0, 1, 5, 4}, // y-
		{2, 6, 7, 3}, // y+
		{0, 4, 6, 2}, // x-
		{1, 3, 7, 5}, // x+
	}
	var u []stl.Ucgen
	for _, y := range yuzler {
		a, b, c, d := k(y[0]), k(y[1]), k(y[2]), k(y[3])
		t1 := stl.Ucgen{V: [3][3]float32{a, b, c}}
		t2 := stl.Ucgen{V: [3][3]float32{a, c, d}}
		if iceDonuk {
			t1.V[1], t1.V[2] = t1.V[2], t1.V[1]
			t2.V[1], t2.V[2] = t2.V[2], t2.V[1]
		}
		u = append(u, t1, t2)
	}
	return u
}

// KabukKutu, dış ölçüsü [mn,mx] olan ve her yönde 'duvar' kalınlığında
// kapalı bir iç boşluğu bulunan kutu üretir (iki kabuk, toplam 24 üçgen).
func KabukKutu(mn, mx [3]float32, duvar float32) []stl.Ucgen {
	dis := KutuUcgenleri(mn, mx, false)
	imn := [3]float32{mn[0] + duvar, mn[1] + duvar, mn[2] + duvar}
	imx := [3]float32{mx[0] - duvar, mx[1] - duvar, mx[2] - duvar}
	return append(dis, KutuUcgenleri(imn, imx, true)...)
}

// Ekstruzyon, XY düzlemindeki yıldız biçimli (merkez noktasından görülebilen)
// bir çokgeni Z yönünde h kadar uzatır. Çokgen saat yönünün tersine verilmeli;
// kapaklar 'merkez' indeksli tepeden yelpaze ile üçgenlenir.
func Ekstruzyon(nokta [][2]float32, merkez int, h float32) []stl.Ucgen {
	n := len(nokta)
	alt := func(i int) [3]float32 { return [3]float32{nokta[i][0], nokta[i][1], 0} }
	ust := func(i int) [3]float32 { return [3]float32{nokta[i][0], nokta[i][1], h} }
	var u []stl.Ucgen
	for j := 1; j < n-1; j++ {
		a := merkez
		b := (merkez + j) % n
		c := (merkez + j + 1) % n
		u = append(u,
			stl.Ucgen{V: [3][3]float32{ust(a), ust(b), ust(c)}}, // üst kapak (+Z)
			stl.Ucgen{V: [3][3]float32{alt(a), alt(c), alt(b)}}, // alt kapak (-Z)
		)
	}
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		u = append(u,
			stl.Ucgen{V: [3][3]float32{alt(i), alt(j), ust(j)}},
			stl.Ucgen{V: [3][3]float32{alt(i), ust(j), ust(i)}},
		)
	}
	return u
}

// Kure, merkezi orijinde r yarıçaplı UV küre üretir. dilim: boylam bölümü,
// yigin: enlem bölümü. Kutuplar yelpaze ile kapatılır (dejenere üçgen yok).
func Kure(r float64, dilim, yigin int) []stl.Ucgen {
	nokta := func(i, j int) [3]float32 {
		teta := math.Pi * float64(i) / float64(yigin) // 0 = kuzey kutbu
		fi := 2 * math.Pi * float64(j%dilim) / float64(dilim)
		return [3]float32{
			float32(r * math.Sin(teta) * math.Cos(fi)),
			float32(r * math.Sin(teta) * math.Sin(fi)),
			float32(r * math.Cos(teta)),
		}
	}
	kuzey := [3]float32{0, 0, float32(r)}
	guney := [3]float32{0, 0, float32(-r)}
	var u []stl.Ucgen
	for j := 0; j < dilim; j++ {
		u = append(u, stl.Ucgen{V: [3][3]float32{kuzey, nokta(1, j), nokta(1, j+1)}})
		u = append(u, stl.Ucgen{V: [3][3]float32{guney, nokta(yigin-1, j+1), nokta(yigin-1, j)}})
		for i := 1; i < yigin-1; i++ {
			a, b := nokta(i, j), nokta(i, j+1)
			c, d := nokta(i+1, j), nokta(i+1, j+1)
			u = append(u, stl.Ucgen{V: [3][3]float32{a, c, d}}, stl.Ucgen{V: [3][3]float32{a, d, b}})
		}
	}
	return u
}
