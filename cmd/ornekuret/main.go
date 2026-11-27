// Komut ornekuret, arayüzü denemek için örnek STL dosyaları üretir.
//
//	go run ./cmd/ornekuret -cikti ornekler
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"fdm-analizor/internal/mesh"
	"fdm-analizor/internal/stl"
)

func main() {
	cikti := flag.String("cikti", "ornekler", "çıktı klasörü")
	flag.Parse()
	if err := os.MkdirAll(*cikti, 0o755); err != nil {
		log.Fatal(err)
	}

	// 1) İçi boş kutu, 1.2 mm duvar (eşik 1.6 mm ile tamamen kırmızı görünmeli)
	yaz(filepath.Join(*cikti, "kabuk_kutu_1.2mm.stl"), mesh.KabukKutu([3]float32{0, 0, 0}, [3]float32{60, 40, 30}, 1.2))

	// 2) L braket: 3 mm et kalınlığı, fillet'siz 90° iç köşe
	l := [][2]float32{{0, 0}, {40, 0}, {40, 3}, {3, 3}, {3, 30}, {0, 30}}
	yaz(filepath.Join(*cikti, "l_braket.stl"), mesh.Ekstruzyon(l, 3, 20))

	// 2b) Çok parçalı demo: 1.2 mm duvarlı kutu + yanında klipsli L braket (ayrı parça)
	coklu := mesh.KabukKutu([3]float32{0, 0, 0}, [3]float32{60, 40, 30}, 1.2)
	klips := [][2]float32{{80, 0}, {120, 0}, {120, 3}, {83, 3}, {83, 30}, {80, 30}}
	coklu = append(coklu, mesh.Ekstruzyon(klips, 3, 20)...)
	yaz(filepath.Join(*cikti, "coklu_parca.stl"), coklu)

	// 3) Performans denemesi: ~500k üçgenli küre (ASCII değil ikili)
	yaz(filepath.Join(*cikti, "kure_500k.stl"), mesh.Kure(25, 560, 450))
}

func yaz(yol string, u []stl.Ucgen) {
	f, err := os.Create(yol)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := stl.IkiliYaz(f, u, "fdm-analizor ornek"); err != nil {
		log.Fatal(err)
	}
	log.Printf("%s: %d üçgen", yol, len(u))
}
