// Package analiz, mesh üzerinde baskı dayanımıyla ilgili geometrik analizleri yapar.
package analiz

import (
	"context"
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"fdm-analizor/internal/mesh"
)

// Olculemedi, ışının karşı yüzeye ulaşamadığı üçgenler için değer.
const Olculemedi float32 = -1

// IcYuz, başka bir katının içinde kalan (görünmeyen) yüzler için değer:
// çakışan gövdeler veya gömülü takviye kaburgasının temas yüzleri.
const IcYuz float32 = -2

// KalinlikSonuc, üçgen başına duvar kalınlığı.
type KalinlikSonuc struct {
	Degerler   []float32     // üçgen başına mm; Olculemedi = -1
	Sure       time.Duration // hesap süresi
	Olcmeyen   int           // ölçülemeyen üçgen sayısı
	MinMM      float64
	OrtalamaMM float64 // alan ağırlıklı ortalama
}

// Kalinlik, her üçgenin ağırlık merkezinden ters normal yönünde ışın atıp
// malzemeden çıkılan ilk yüze (normali ışınla aynı yöne bakan yüz) olan
// mesafeyi ölçer. İş, CPU çekirdeklerine paylaştırılır.
// ilerleme sayacı (varsa) her parçadan sonra atomik olarak artırılır.
func Kalinlik(ctx context.Context, m *mesh.Mesh, b *mesh.BVH, ilerleme *atomic.Int64) (*KalinlikSonuc, error) {
	bas := time.Now()
	n := len(m.Ucgenler)
	sonuc := &KalinlikSonuc{Degerler: make([]float32, n)}
	// Gömülü ekler (takviye kaburgası) ölçümde yok sayılır: ışın kaburga yüzüne çarpıp
	// duvarı olduğundan ince göstermesin. Gövde duvarı kaburgasız (temkinli) ölçülür.
	if ekVar(m) {
		var govde []int32
		for t := 0; t < n; t++ {
			if !m.EkKabukUcgeni(int32(t)) {
				govde = append(govde, int32(t))
			}
		}
		b = mesh.BVHKurSecili(m, govde)
	}
	diag := m.Kosegen()
	eps := math.Max(diag*1e-7, 1e-7) // kendi yüzeyine isabeti önlemek için
	tMax := diag * 1.01

	// Parite (çakışan gövde / gömülü kabuk) kontrolü yalnız gerektiği yerde: birden
	// fazla kabuğu olan ya da sınır kutusu başka bir parçayla kesişen parçalar.
	kontrol := parcaKontrolGerekli(m)
	const parca = 2048
	var sira atomic.Int64
	isci := runtime.NumCPU()
	var wg sync.WaitGroup
	for w := 0; w < isci; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				s := int(sira.Add(parca)) - parca
				if s >= n {
					return
				}
				e := min(s+parca, n)
				for t := s; t < e; t++ {
					nr := m.Normaller[t]
					if nr == (mesh.Vec3{}) {
						sonuc.Degerler[t] = Olculemedi
						continue
					}
					if m.EkKabukUcgeni(int32(t)) {
						sonuc.Degerler[t] = IcYuz
						continue
					}
					d := nr.Scale(-1)
					o := m.Merkez(t)
					cokKabuk := kontrol(int32(t))
					// Yalnız sınır kutusu noktayı içeren kabuklar sayılır (sonuç tam aramayla aynı)
					if cokKabuk && b.MalzemeIcindeKabuk(m, o.Add(nr.Scale(eps*20)), -1) {
						sonuc.Degerler[t] = IcYuz
						continue
					}
					is := b.EnYakin(o, d, eps, tMax, int32(t), true)
					// Çok kabuklu modelde çıkış yüzünün arkası başka bir katının içi
					// olabilir (çakışan gövde, takviye kaburgası): malzeme bitene dek yürü.
					for adim := 0; cokKabuk && is.Ucgen >= 0 && adim < 8; adim++ {
						p := o.Add(d.Scale(is.T + eps*10))
						// Malzeme hâlâ sürüyor mu (iç boşluk kabukları da sayılır)
						if !b.MalzemeIcindeKabuk(m, p, -1) {
							break
						}
						sonraki := b.EnYakin(o, d, is.T+eps*10, tMax, int32(t), true)
						if sonraki.Ucgen < 0 {
							break
						}
						is = sonraki
					}
					if is.Ucgen < 0 {
						sonuc.Degerler[t] = Olculemedi
					} else {
						sonuc.Degerler[t] = float32(is.T)
					}
				}
				if ilerleme != nil {
					ilerleme.Add(int64(e - s))
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Özet istatistikler
	sonuc.MinMM = math.Inf(1)
	var toplam, alan float64
	for t, v := range sonuc.Degerler {
		if v < 0 {
			if v == Olculemedi {
				sonuc.Olcmeyen++
			}
			continue
		}
		sonuc.MinMM = math.Min(sonuc.MinMM, float64(v))
		toplam += float64(v) * m.Alanlar[t]
		alan += m.Alanlar[t]
	}
	if alan > 0 {
		sonuc.OrtalamaMM = toplam / alan
	}
	if math.IsInf(sonuc.MinMM, 1) {
		sonuc.MinMM = 0
	}
	sonuc.Sure = time.Since(bas)
	return sonuc, nil
}

// Bolge, eşik altındaki birbirine komşu üçgenlerden oluşan sorunlu bölge.
type Bolge struct {
	UcgenSayisi int       `json:"ucgenSayisi"`
	AlanMM2     float64   `json:"alanMM2"`
	MinMM       float64   `json:"minMM"`
	Merkez      mesh.Vec3 `json:"merkez"`
	Min         mesh.Vec3 `json:"min"`
	Max         mesh.Vec3 `json:"max"`
	Ucgenler    []int32   `json:"-"`
}

// InceBolgeler, kalınlığı esik'in altında kalan üçgenleri kenar komşuluğuyla
// gruplar ve alana göre büyükten küçüğe sıralı döndürür.
func InceBolgeler(m *mesh.Mesh, degerler []float32, esik float64) []Bolge {
	n := len(m.Ucgenler)
	ince := func(t int32) bool { v := degerler[t]; return v >= 0 && float64(v) < esik }
	ziyaret := make([]bool, n)
	var bolgeler []Bolge
	var yigin []int32
	for s := 0; s < n; s++ {
		if ziyaret[s] || !ince(int32(s)) {
			continue
		}
		b := Bolge{
			MinMM: math.Inf(1),
			Min:   mesh.Vec3{math.Inf(1), math.Inf(1), math.Inf(1)},
			Max:   mesh.Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)},
		}
		var agirlik mesh.Vec3
		yigin = append(yigin[:0], int32(s))
		ziyaret[s] = true
		for len(yigin) > 0 {
			t := yigin[len(yigin)-1]
			yigin = yigin[:len(yigin)-1]
			b.Ucgenler = append(b.Ucgenler, t)
			b.UcgenSayisi++
			a := m.Alanlar[t]
			b.AlanMM2 += a
			b.MinMM = math.Min(b.MinMM, float64(degerler[t]))
			c := m.Merkez(int(t))
			agirlik = agirlik.Add(c.Scale(a))
			for _, v := range m.Ucgenler[t] {
				b.Min, b.Max = mesh.MinV(b.Min, m.Tepeler[v]), mesh.MaxV(b.Max, m.Tepeler[v])
			}
			for _, k := range m.Komsu[t] {
				if k >= 0 && !ziyaret[k] && ince(k) {
					ziyaret[k] = true
					yigin = append(yigin, k)
				}
			}
		}
		if b.AlanMM2 > 0 {
			b.Merkez = agirlik.Scale(1 / b.AlanMM2)
		} else {
			b.Merkez = b.Min.Add(b.Max).Scale(0.5)
		}
		bolgeler = append(bolgeler, b)
	}
	sort.SliceStable(bolgeler, func(i, j int) bool { return bolgeler[i].AlanMM2 > bolgeler[j].AlanMM2 })
	return bolgeler
}

// parcaKontrolGerekli, üçgen için parite kontrolünün gerekip gerekmediğini döndüren fonksiyon üretir.
func parcaKontrolGerekli(m *mesh.Mesh) func(int32) bool {
	if m.Topo.KabukSayisi <= 1 || len(m.Parcalar) == 0 {
		return func(int32) bool { return false }
	}
	gerek := make([]bool, len(m.Parcalar))
	for i, p := range m.Parcalar {
		// Gömülü küçük ekler (takviye kaburgası) parçayı çok kabuklu saymaz: onların
		// yüzleri ölçülmez, gövde duvarı kaburgasız (temkinli) ölçülür.
		if m.AnaKabukSayisi(i) > 1 {
			gerek[i] = true
			continue
		}
		for j, q := range m.Parcalar {
			if i != j && kutularKesisir(p.Min, p.Max, q.Min, q.Max) {
				gerek[i] = true
				break
			}
		}
	}
	return func(t int32) bool {
		if p := m.ParcaBul(t); p >= 0 {
			return gerek[p]
		}
		return true
	}
}

func kutularKesisir(amin, amax, bmin, bmax mesh.Vec3) bool {
	for i := 0; i < 3; i++ {
		if amax[i] < bmin[i] || amin[i] > bmax[i] {
			return false
		}
	}
	return true
}

// ekVar, mesh'te gömülü ek kabuk (takviye kaburgası) olup olmadığı.
func ekVar(m *mesh.Mesh) bool {
	for k := range m.Kabuklar {
		if m.EkKabuk(int32(k)) {
			return true
		}
	}
	return false
}

// InceAlan, eşik altındaki ölçülmüş yüzey alanı (mm²); parca >= 0 ise yalnız o parçada.
func InceAlan(m *mesh.Mesh, degerler []float32, esik float64, parca int) float64 {
	bas, son := 0, len(degerler)
	if parca >= 0 && parca < len(m.Parcalar) {
		bas, son = int(m.Parcalar[parca].Bas), int(m.Parcalar[parca].Son)
	}
	var a float64
	for t := bas; t < son; t++ {
		if v := degerler[t]; v >= 0 && float64(v) < esik {
			a += m.Alanlar[t]
		}
	}
	return a
}
