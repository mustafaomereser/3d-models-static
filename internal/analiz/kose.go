package analiz

import (
	"math"
	"sort"

	"fdm-analizor/internal/mesh"
)

// KoseKenar, keskin iç (konkav) köşe olarak işaretlenen tek kenar.
type KoseKenar struct {
	Kenar int32   // mesh.Kenarlar indeksi
	Aci   float64 // hava tarafındaki köşe açısı (derece); 90 = dik iç köşe
}

// KoseBolge, uç uca bağlı keskin iç köşe kenarlarından oluşan zincir.
type KoseBolge struct {
	KenarSayisi int       `json:"kenarSayisi"`
	UzunlukMM   float64   `json:"uzunlukMM"`
	MinAci      float64   `json:"minAci"`
	Merkez      mesh.Vec3 `json:"merkez"`
	Min         mesh.Vec3 `json:"min"`
	Max         mesh.Vec3 `json:"max"`
	Kenarlar    []int32   `json:"-"`
}

// KeskinIcKoseler, iki üçgen arasındaki dihedral açıya bakarak konkav ve
// hava tarafındaki açısı maksAci derecesine eşit veya daha küçük kenarları bulur.
//
// Konkavlık testi: t0 üçgeninin normali n0 ve t1'in kenar dışındaki tepesi c
// için (c - A)·n0 > 0 ise t1, t0'ın dış tarafına doğru kıvrılmıştır → iç köşe.
// Hava tarafı açı = 180° - (normaller arası açı).
// b verilirse ve model çok kabukluysa, hava tarafı başka bir katıyla (ör. takviye
// kaburgası) dolmuş köşeler atlanır.
func KeskinIcKoseler(m *mesh.Mesh, maksAci float64, b *mesh.BVH) []KoseKenar {
	var sonuc []KoseKenar
	// Parite kontrolü yalnız çakışan/çok kabuklu parçalarda (bkz. parcaKontrolGerekli)
	var kontrol func(int32) bool
	if b != nil {
		kontrol = parcaKontrolGerekli(m)
	}
	for e, k := range m.Kenarlar {
		if k.Sayi != 2 {
			continue
		}
		t0, t1 := k.U[0], k.U[1]
		n0, n1 := m.Normaller[t0], m.Normaller[t1]
		if n0 == (mesh.Vec3{}) || n1 == (mesh.Vec3{}) {
			continue
		}
		c := disTepe(m.Ucgenler[t1], k.A, k.B)
		a := m.Tepeler[k.A]
		uzunluk := m.Tepeler[k.B].Sub(a).Len()
		d := m.Tepeler[c].Sub(a)
		// Ölçek bağımsız konkavlık: d'nin n0 üzerindeki izdüşümü
		if d.Dot(n0) <= 1e-9*math.Max(uzunluk, d.Len()) {
			continue
		}
		cos := math.Max(-1, math.Min(1, n0.Dot(n1)))
		kirilma := math.Acos(cos) * 180 / math.Pi
		aci := 180 - kirilma
		if aci <= maksAci {
			if kontrol != nil && kontrol(k.U[0]) && koseDolu(m, b, k) {
				continue
			}
			sonuc = append(sonuc, KoseKenar{Kenar: int32(e), Aci: aci})
		}
	}
	return sonuc
}

// disTepe, üçgende a ve b dışında kalan tepeyi döndürür.
func disTepe(u [3]int32, a, b int32) int32 {
	for _, v := range u {
		if v != a && v != b {
			return v
		}
	}
	return u[0]
}

// KoseBolgeleri, ortak tepe paylaşan köşe kenarlarını zincirlere toplar;
// toplam uzunluğa göre büyükten küçüğe sıralar.
func KoseBolgeleri(m *mesh.Mesh, kenarlar []KoseKenar) []KoseBolge {
	if len(kenarlar) == 0 {
		return nil
	}
	// Yalnız ilgili tepeler için yerel indeks
	yerel := make(map[int32]int, len(kenarlar))
	id := func(v int32) int {
		if i, ok := yerel[v]; ok {
			return i
		}
		yerel[v] = len(yerel)
		return yerel[v]
	}
	for _, kk := range kenarlar {
		k := m.Kenarlar[kk.Kenar]
		id(k.A)
		id(k.B)
	}
	uf := mesh.YeniBirlesim(len(yerel))
	for _, kk := range kenarlar {
		k := m.Kenarlar[kk.Kenar]
		uf.Birlestir(yerel[k.A], yerel[k.B])
	}
	gruplar := map[int]*KoseBolge{}
	agirlik := map[int]mesh.Vec3{}
	for _, kk := range kenarlar {
		k := m.Kenarlar[kk.Kenar]
		r := uf.Bul(yerel[k.A])
		b, ok := gruplar[r]
		if !ok {
			b = &KoseBolge{
				MinAci: 180,
				Min:    mesh.Vec3{math.Inf(1), math.Inf(1), math.Inf(1)},
				Max:    mesh.Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)},
			}
			gruplar[r] = b
		}
		pa, pb := m.Tepeler[k.A], m.Tepeler[k.B]
		l := pb.Sub(pa).Len()
		b.Kenarlar = append(b.Kenarlar, kk.Kenar)
		b.KenarSayisi++
		b.UzunlukMM += l
		b.MinAci = math.Min(b.MinAci, kk.Aci)
		b.Min = mesh.MinV(b.Min, mesh.MinV(pa, pb))
		b.Max = mesh.MaxV(b.Max, mesh.MaxV(pa, pb))
		agirlik[r] = agirlik[r].Add(pa.Add(pb).Scale(0.5 * l))
	}
	sonuc := make([]KoseBolge, 0, len(gruplar))
	for r, b := range gruplar {
		if b.UzunlukMM > 0 {
			b.Merkez = agirlik[r].Scale(1 / b.UzunlukMM)
		} else {
			b.Merkez = b.Min.Add(b.Max).Scale(0.5)
		}
		sonuc = append(sonuc, *b)
	}
	sort.Slice(sonuc, func(i, j int) bool {
		// Önce daha keskin, sonra daha uzun
		if math.Abs(sonuc[i].MinAci-sonuc[j].MinAci) > 1 {
			return sonuc[i].MinAci < sonuc[j].MinAci
		}
		if math.Abs(sonuc[i].UzunlukMM-sonuc[j].UzunlukMM) > 1e-9 {
			return sonuc[i].UzunlukMM > sonuc[j].UzunlukMM
		}
		// Eşitlikte konuma göre: sıra her çağrıda aynı olmalı (indeksle seçim için)
		return sonuc[i].Kenarlar[0] < sonuc[j].Kenarlar[0]
	})
	return sonuc
}

// koseDolu, köşenin hava tarafındaki açıortay üzerinde, kenarın hemen
// yanındaki noktanın başka bir katının içinde kalıp kalmadığını test eder.
func koseDolu(m *mesh.Mesh, b *mesh.BVH, k mesh.Kenar) bool {
	a, bb := m.Tepeler[k.A], m.Tepeler[k.B]
	eh := bb.Sub(a).Norm()
	yonu := func(t int32) mesh.Vec3 {
		c := m.Tepeler[disTepe(m.Ucgenler[t], k.A, k.B)]
		d := c.Sub(a)
		return d.Sub(eh.Scale(d.Dot(eh))).Norm()
	}
	bis := yonu(k.U[0]).Add(yonu(k.U[1])).Norm()
	p := a.Add(bb).Scale(0.5).Add(bis.Scale(math.Max(0.1, m.Kosegen()*1e-4)))
	return b.MalzemeIcindeKabuk(m, p, -1)
}
