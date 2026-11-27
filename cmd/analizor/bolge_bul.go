package main

import (
	"math"
	"net/http"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/mesh"
)

// inceBolgeleri, eşik için ince bölge listesini (önbellekten ya da yeniden) döndürür.
// Sıra InceBolgeler ile aynıdır; düzenleme istekleri bu indeksleri kullanır.
func (md *model) inceBolgeleri(esik float64) []analiz.Bolge {
	md.mu.Lock()
	defer md.mu.Unlock()
	if md.inceBolgeOnb != nil && md.inceEsik == esik {
		return md.inceBolgeOnb
	}
	if md.kalinlik == nil {
		return nil
	}
	md.inceEsik = esik
	md.inceBolgeOnb = analiz.InceBolgeler(md.m, md.kalinlik.Degerler, esik)
	return md.inceBolgeOnb
}

// bolgeBul, sağ tık menüsü için tıklanan üçgenin ait olduğu ince bölgeyi ve
// noktaya en yakın keskin iç köşe bölgesini bulur (liste kısaltılmış olsa da).
//
//	GET /api/model/{id}/bolge-bul?ucgen=T&x=..&y=..&z=..&esik=1.6&aci=150
func (s *sunucu) bolgeBul(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	t := int32(sayiParam(r, "ucgen", -1))
	p := mesh.Vec3{sayiParam(r, "x", 0), sayiParam(r, "y", 0), sayiParam(r, "z", 0)}
	esik := sayiParam(r, "esik", 1.6)
	aci := sayiParam(r, "aci", 150)
	sonuc := map[string]any{}

	// İnce bölge: üçgeni içeren bölge
	if t >= 0 && int(t) < len(md.m.Ucgenler) {
		for i, b := range md.inceBolgeleri(esik) {
			if bolgedeMi(b.Ucgenler, t) {
				sonuc["ince"] = map[string]any{"indeks": i, "bolge": b}
				break
			}
		}
	}

	// Köşe: noktaya kenar uzaklığı en küçük bölge (tolerans parça boyutuna göre)
	md.mu.Lock()
	kb := md.koseBolgeOnb
	if md.koseAci != aci {
		kb = nil
	}
	md.mu.Unlock()
	if kb != nil {
		tol := math.Max(1.5, md.m.Max.Sub(md.m.Min).Len()*0.004)
		en, enD := -1, tol
		for i, b := range kb {
			// Sınır kutusu ön elemesi
			if p[0] < b.Min[0]-enD || p[0] > b.Max[0]+enD || p[1] < b.Min[1]-enD || p[1] > b.Max[1]+enD || p[2] < b.Min[2]-enD || p[2] > b.Max[2]+enD {
				continue
			}
			for _, e := range b.Kenarlar {
				k := md.m.Kenarlar[e]
				if d := parcaUzaklik(p, md.m.Tepeler[k.A], md.m.Tepeler[k.B]); d < enD {
					en, enD = i, d
				}
			}
		}
		if en >= 0 {
			sonuc["kose"] = map[string]any{"indeks": en, "bolge": kb[en], "uzaklikMM": enD}
		}
	}
	jsonYaz(w, http.StatusOK, sonuc)
}

func bolgedeMi(u []int32, t int32) bool {
	for _, x := range u {
		if x == t {
			return true
		}
	}
	return false
}

// parcaUzaklik, p noktasının [a,b] doğru parçasına uzaklığı.
func parcaUzaklik(p, a, b mesh.Vec3) float64 {
	ab := b.Sub(a)
	l2 := ab.Dot(ab)
	if l2 == 0 {
		return p.Sub(a).Len()
	}
	s := math.Max(0, math.Min(1, p.Sub(a).Dot(ab)/l2))
	return p.Sub(a.Add(ab.Scale(s))).Len()
}
