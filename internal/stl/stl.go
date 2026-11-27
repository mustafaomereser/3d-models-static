// Package stl, ikili (binary) ve ASCII STL dosyalarını okur ve yazar.
// Harici bağımlılık kullanmaz.
package stl

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
)

// Ucgen, STL dosyasındaki tek bir yüzeyi temsil eder.
// Normal alanı dosyadan olduğu gibi okunur; birçok dışa aktarıcı bunu
// yanlış/boş yazdığı için mesh tarafında normaller sarım sırasından yeniden hesaplanır.
type Ucgen struct {
	Normal [3]float32
	V      [3][3]float32
}

// Bicim, dosyanın hangi STL biçiminde olduğunu belirtir.
type Bicim int

const (
	Bilinmiyor Bicim = iota
	Ikili
	ASCII
	TMF // 3MF paketi
)

func (b Bicim) String() string {
	switch b {
	case Ikili:
		return "ikili"
	case ASCII:
		return "ascii"
	case TMF:
		return "3mf"
	}
	return "bilinmiyor"
}

// Hata değerleri.
var (
	ErrBos      = errors.New("stl: dosya boş")
	ErrKisa     = errors.New("stl: ikili dosya beklenenden kısa")
	ErrUcgenYok = errors.New("stl: dosyada üçgen bulunamadı")
	ErrTanimsiz = errors.New("stl: dosya biçimi tanınamadı")
)

// bosluk, ASCII başlığında atlanacak boşluk karakterleri.
const bosluk = " \t\r\n"

// Oku, okuyucudaki tüm veriyi alıp çözer.
func Oku(r io.Reader) ([]Ucgen, Bicim, error) {
	veri, err := io.ReadAll(r)
	if err != nil {
		return nil, Bilinmiyor, err
	}
	return Coz(veri)
}

// Coz, bellekteki STL verisinin biçimini tespit edip çözer.
func Coz(veri []byte) ([]Ucgen, Bicim, error) {
	if len(veri) == 0 {
		return nil, Bilinmiyor, ErrBos
	}
	b := BicimTespit(veri)
	var (
		u   []Ucgen
		err error
	)
	switch b {
	case TMF:
		u, _, err = tmfCoz(veri)
	case Ikili:
		u, err = ikiliCoz(veri)
	case ASCII:
		u, err = asciiCoz(veri)
	default:
		return nil, Bilinmiyor, ErrTanimsiz
	}
	if err != nil {
		return nil, b, err
	}
	if len(u) == 0 {
		return nil, b, ErrUcgenYok
	}
	return u, b, nil
}

// BicimTespit, verinin ikili mi ASCII mi olduğuna karar verir.
// Not: Bazı ikili dosyaların 80 baytlık başlığı da "solid" ile başlar;
// bu yüzden önce boyut tutarlılığına bakılır.
func BicimTespit(veri []byte) Bicim {
	if TMFMi(veri) {
		return TMF
	}
	if len(veri) >= 84 {
		n := binary.LittleEndian.Uint32(veri[80:84])
		beklenen := 84 + 50*uint64(n)
		if beklenen == uint64(len(veri)) {
			return Ikili
		}
	}
	bas := bytes.TrimLeft(bytes.TrimPrefix(veri[:min(len(veri), 512)], []byte{0xEF, 0xBB, 0xBF}), bosluk)
	if bytes.HasPrefix(bas, []byte("solid")) && bytes.Contains(veri[:min(len(veri), 4096)], []byte("facet")) {
		return ASCII
	}
	// Sonunda fazladan bayt olan ikili dosyalar
	if len(veri) >= 84 {
		n := binary.LittleEndian.Uint32(veri[80:84])
		if n > 0 && 84+50*uint64(n) <= uint64(len(veri)) {
			return Ikili
		}
	}
	return Bilinmiyor
}

// ikiliCoz, ikili STL verisini çözer.
// Yapı: 80 bayt başlık, uint32 üçgen sayısı, her üçgen için 50 bayt
// (12 float32 + 2 bayt öznitelik).
func ikiliCoz(veri []byte) ([]Ucgen, error) {
	if len(veri) < 84 {
		return nil, ErrKisa
	}
	n := int(binary.LittleEndian.Uint32(veri[80:84]))
	if 84+50*uint64(n) > uint64(len(veri)) {
		return nil, ErrKisa
	}
	sonuc := make([]Ucgen, n)
	f := func(o int) float32 {
		return math.Float32frombits(binary.LittleEndian.Uint32(veri[o : o+4]))
	}
	for i := 0; i < n; i++ {
		o := 84 + i*50
		u := &sonuc[i]
		u.Normal = [3]float32{f(o), f(o + 4), f(o + 8)}
		for k := 0; k < 3; k++ {
			p := o + 12 + k*12
			u.V[k] = [3]float32{f(p), f(p + 4), f(p + 8)}
		}
	}
	return sonuc, nil
}

// asciiCoz, ASCII STL verisini satır satır çözer.
func asciiCoz(veri []byte) ([]Ucgen, error) {
	sc := bufio.NewScanner(bytes.NewReader(veri))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	var (
		sonuc   []Ucgen
		cur     Ucgen
		vSayi   int
		icinde  bool
		satirNo int
	)
	sonuc = make([]Ucgen, 0, len(veri)/250) // kaba tahmin: üçgen başına ~250 bayt

	for sc.Scan() {
		satirNo++
		satir := bytes.TrimSpace(sc.Bytes())
		if len(satir) == 0 {
			continue
		}
		alanlar := bytes.Fields(satir)
		switch string(alanlar[0]) {
		case "facet":
			if len(alanlar) < 5 {
				return nil, fmt.Errorf("stl: %d. satır: eksik normal", satirNo)
			}
			n, err := ucFloat(alanlar[2:5])
			if err != nil {
				return nil, fmt.Errorf("stl: %d. satır: %w", satirNo, err)
			}
			cur = Ucgen{Normal: n}
			vSayi = 0
			icinde = true
		case "vertex":
			if !icinde {
				return nil, fmt.Errorf("stl: %d. satır: facet dışında vertex", satirNo)
			}
			if len(alanlar) < 4 {
				return nil, fmt.Errorf("stl: %d. satır: eksik koordinat", satirNo)
			}
			if vSayi >= 3 {
				return nil, fmt.Errorf("stl: %d. satır: facet içinde 3'ten fazla vertex", satirNo)
			}
			v, err := ucFloat(alanlar[1:4])
			if err != nil {
				return nil, fmt.Errorf("stl: %d. satır: %w", satirNo, err)
			}
			cur.V[vSayi] = v
			vSayi++
		case "endfacet":
			if vSayi != 3 {
				return nil, fmt.Errorf("stl: %d. satır: facet %d vertex içeriyor (3 olmalı)", satirNo, vSayi)
			}
			sonuc = append(sonuc, cur)
			icinde = false
		}
		// "solid", "outer loop", "endloop", "endsolid" satırları yok sayılır.
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return sonuc, nil
}

func ucFloat(a [][]byte) ([3]float32, error) {
	var r [3]float32
	for i := 0; i < 3; i++ {
		f, err := strconv.ParseFloat(string(a[i]), 32)
		if err != nil {
			return r, fmt.Errorf("sayı okunamadı %q", a[i])
		}
		r[i] = float32(f)
	}
	return r, nil
}

// IkiliYaz, üçgenleri ikili STL olarak yazar.
func IkiliYaz(w io.Writer, ucgenler []Ucgen, baslik string) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	var bas [80]byte
	copy(bas[:], baslik)
	if _, err := bw.Write(bas[:]); err != nil {
		return err
	}
	var tmp [50]byte
	binary.LittleEndian.PutUint32(tmp[:4], uint32(len(ucgenler)))
	if _, err := bw.Write(tmp[:4]); err != nil {
		return err
	}
	for i := range ucgenler {
		u := &ucgenler[i]
		put := func(o int, v float32) { binary.LittleEndian.PutUint32(tmp[o:], math.Float32bits(v)) }
		for k := 0; k < 3; k++ {
			put(k*4, u.Normal[k])
		}
		for j := 0; j < 3; j++ {
			for k := 0; k < 3; k++ {
				put(12+j*12+k*4, u.V[j][k])
			}
		}
		tmp[48], tmp[49] = 0, 0
		if _, err := bw.Write(tmp[:]); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// ASCIIYaz, üçgenleri ASCII STL olarak yazar.
func ASCIIYaz(w io.Writer, ucgenler []Ucgen, ad string) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	fmt.Fprintf(bw, "solid %s\n", ad)
	for _, u := range ucgenler {
		fmt.Fprintf(bw, "  facet normal %g %g %g\n    outer loop\n", u.Normal[0], u.Normal[1], u.Normal[2])
		for _, v := range u.V {
			fmt.Fprintf(bw, "      vertex %g %g %g\n", v[0], v[1], v[2])
		}
		fmt.Fprintf(bw, "    endloop\n  endfacet\n")
	}
	fmt.Fprintf(bw, "endsolid %s\n", ad)
	return bw.Flush()
}
