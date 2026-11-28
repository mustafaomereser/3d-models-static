package main

import (
	"math"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"fdm-analizor/internal/mesh"
	"fdm-analizor/internal/stl"
)

// agacNesne, arayüzdeki nesne ağacının bir düğümü: dosyadaki nesne ve onun
// gövdeleri (mesh parçaları); çok bileşenli nesnelerde alt parçalar ayrı düğümdür.
type agacNesne struct {
	Ad       string    `json:"ad"`
	Plaka    int       `json:"plaka"`
	Parcalar []int     `json:"parcalar"` // doğrudan bu nesneye bağlı gövdeler
	Altlar   []agacAlt `json:"altlar,omitempty"`
}

type agacAlt struct {
	Ad       string `json:"ad"`
	Parcalar []int  `json:"parcalar"`
}

// agac, plaka → nesne → (alt parça) → gövde hiyerarşisi.
type agac struct {
	PlakaSayisi int         `json:"plakaSayisi"`
	Nesneler    []agacNesne `json:"nesneler"`
}

// ucgenAnahtar, üçgenin sıradan bağımsız, weld ızgarasına yuvarlanmış kimliği.
type ucgenAnahtar [9]int64

func anahtarYap(a, b, c [3]int64) ucgenAnahtar {
	v := [3][3]int64{a, b, c}
	sort.Slice(v[:], func(i, j int) bool {
		for k := 0; k < 3; k++ {
			if v[i][k] != v[j][k] {
				return v[i][k] < v[j][k]
			}
		}
		return false
	})
	return ucgenAnahtar{v[0][0], v[0][1], v[0][2], v[1][0], v[1][1], v[1][2], v[2][0], v[2][1], v[2][2]}
}

// agacKur, her gövdenin (mesh parçasının) dosyadaki hangi nesneye/alt parçaya
// ait olduğunu bulur. Kur üçgenleri kaynaştırıp yeniden sıraladığı için eşleme
// geometriyle yapılır: her gövdenin ilk üçgeni ham üçgenler arasında aranır.
func agacKur(ham []stl.Ucgen, m *mesh.Mesh, y *stl.Yapi) *agac {
	if y == nil || len(y.Nesneler) == 0 || len(m.Parcalar) == 0 {
		return nil
	}
	inv := 1 / m.Topo.WeldToleransi
	q := func(x float64) int64 { return int64(math.Round(x * inv)) }
	tepe := func(p mesh.Vec3) [3]int64 { return [3]int64{q(p[0]), q(p[1]), q(p[2])} }

	ara := make(map[ucgenAnahtar][]int, len(m.Parcalar))
	for i, p := range m.Parcalar {
		if p.Son <= p.Bas {
			continue
		}
		u := m.Ucgenler[p.Bas]
		k := anahtarYap(tepe(m.Tepeler[u[0]]), tepe(m.Tepeler[u[1]]), tepe(m.Tepeler[u[2]]))
		ara[k] = append(ara[k], i)
	}

	// Ham üçgenleri paralel tara; her gövde için bulunan ilk ham indeks
	bulunan := make([]int, len(m.Parcalar))
	for i := range bulunan {
		bulunan[i] = -1
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	is := runtime.NumCPU()
	dilim := (len(ham) + is - 1) / is
	for w := 0; w < is; w++ {
		bas, son := w*dilim, min((w+1)*dilim, len(ham))
		if bas >= son {
			break
		}
		wg.Add(1)
		go func(bas, son int) {
			defer wg.Done()
			hv := func(v [3]float32) [3]int64 {
				return [3]int64{q(float64(v[0])), q(float64(v[1])), q(float64(v[2]))}
			}
			for t := bas; t < son; t++ {
				h := &ham[t]
				pl, ok := ara[anahtarYap(hv(h.V[0]), hv(h.V[1]), hv(h.V[2]))]
				if !ok {
					continue
				}
				mu.Lock()
				for _, p := range pl {
					if bulunan[p] < 0 || t < bulunan[p] {
						bulunan[p] = t
					}
				}
				mu.Unlock()
			}
		}(bas, son)
	}
	wg.Wait()

	a := &agac{PlakaSayisi: y.PlakaSayisi}
	for _, n := range y.Nesneler {
		an := agacNesne{Ad: n.Ad, Plaka: n.Plaka, Parcalar: []int{}}
		for _, alt := range n.Altlar {
			an.Altlar = append(an.Altlar, agacAlt{Ad: alt.Ad, Parcalar: []int{}})
		}
		a.Nesneler = append(a.Nesneler, an)
	}
	var sahipsiz []int
	for p, t := range bulunan {
		ni, ai := -1, -1
		if t >= 0 {
			for i, n := range y.Nesneler {
				if t >= n.Bas && t < n.Son {
					ni = i
					for j, alt := range n.Altlar {
						if t >= alt.Bas && t < alt.Son {
							ai = j
						}
					}
					break
				}
			}
		}
		switch {
		case ni < 0:
			sahipsiz = append(sahipsiz, p)
		case ai >= 0:
			a.Nesneler[ni].Altlar[ai].Parcalar = append(a.Nesneler[ni].Altlar[ai].Parcalar, p)
		default:
			a.Nesneler[ni].Parcalar = append(a.Nesneler[ni].Parcalar, p)
		}
	}
	if len(sahipsiz) > 0 {
		a.Nesneler = append(a.Nesneler, agacNesne{Ad: "Diğer gövdeler", Plaka: 1, Parcalar: sahipsiz})
	}
	return a
}

// devral, düzenlemeyle oluşan yeni sürüme kaynağın ayarlarını ve (gövde sayısı
// değişmediyse) nesne ağacını aktarır.
func (md *model) devral(kaynak *model) {
	if md.ayarlar == nil {
		md.ayarlar, md.kaynak, md.proje = kaynak.ayarlar, kaynak.kaynak, kaynak.proje
	}
	if kaynak.agac != nil && len(kaynak.m.Parcalar) == len(md.m.Parcalar) {
		md.agac = kaynak.agac
	}
}

// tabla, yazıcının baskı alanı (mm). Dilimleyici ayarı yoksa nil döner; arayüz varsayılanı kullanır.
type tabla struct {
	W      float64 `json:"w"`
	D      float64 `json:"d"`
	H      float64 `json:"h"`
	Yazici string  `json:"yazici,omitempty"`
}

// tablaOlcusu, 3MF/G-code ayarlarındaki printable_area ("0x0,220x0,220x220,0x220")
// ve printable_height değerlerinden baskı alanını çıkarır.
func tablaOlcusu(a map[string]string) *tabla {
	alan := a["printable_area"]
	if alan == "" {
		return nil
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, n := range strings.Split(alan, ",") {
		xy := strings.SplitN(strings.TrimSpace(n), "x", 2)
		if len(xy) != 2 {
			continue
		}
		x, e1 := strconv.ParseFloat(xy[0], 64)
		y, e2 := strconv.ParseFloat(xy[1], 64)
		if e1 != nil || e2 != nil {
			continue
		}
		x0, y0, x1, y1 = math.Min(x0, x), math.Min(y0, y), math.Max(x1, x), math.Max(y1, y)
	}
	if !(x1 > x0 && y1 > y0) {
		return nil
	}
	t := &tabla{W: x1 - x0, D: y1 - y0, H: 250}
	if h, err := strconv.ParseFloat(a["printable_height"], 64); err == nil && h > 0 {
		t.H = h
	}
	t.Yazici = a["printer_model"]
	if t.Yazici == "" {
		t.Yazici = a["printer_settings_id"]
	}
	return t
}
