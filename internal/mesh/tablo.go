package mesh

// Bu dosya, milyonlarca kayıtta Go map'inden belirgin hızlı olan açık
// adresli (doğrusal yoklamalı) hash tablolarını içerir.

const bosAnahtar = ^uint64(0)

// kenarTablosu, uint64 anahtar → int32 değer.
type kenarTablosu struct {
	anahtar []uint64
	deger   []int32
	maske   uint64
}

func yeniKenarTablosu(kapasite int) *kenarTablosu {
	n := 1
	for n < kapasite*2 {
		n <<= 1
	}
	t := &kenarTablosu{anahtar: make([]uint64, n), deger: make([]int32, n), maske: uint64(n - 1)}
	for i := range t.anahtar {
		t.anahtar[i] = bosAnahtar
	}
	return t
}

func karistir(k uint64) uint64 {
	k ^= k >> 33
	k *= 0xff51afd7ed558ccd
	k ^= k >> 33
	k *= 0xc4ceb9fe1a85ec53
	k ^= k >> 33
	return k
}

// bulVeyaEkle, anahtar varsa değerini (true), yoksa yeni değeri ekleyip (false) döndürür.
func (t *kenarTablosu) bulVeyaEkle(k uint64, yeni int32) (int32, bool) {
	i := karistir(k) & t.maske
	for {
		a := t.anahtar[i]
		if a == k {
			return t.deger[i], true
		}
		if a == bosAnahtar {
			t.anahtar[i] = k
			t.deger[i] = yeni
			return yeni, false
		}
		i = (i + 1) & t.maske
	}
}

// tepeTablosu, nicemlenmiş 3B koordinat → tepe indeksi (weld için).
type tepeTablosu struct {
	yuva  []int32 // -1 boş; aksi halde tepe indeksi
	anah  [][3]int64
	maske uint64
}

func yeniTepeTablosu(kapasite int) *tepeTablosu {
	n := 1
	for n < kapasite*2 {
		n <<= 1
	}
	t := &tepeTablosu{yuva: make([]int32, n), anah: make([][3]int64, 0, kapasite), maske: uint64(n - 1)}
	for i := range t.yuva {
		t.yuva[i] = -1
	}
	return t
}

// bulVeyaEkle, anahtarın tepe indeksini döndürür; yoksa yeni indeks atar (ekle = true).
func (t *tepeTablosu) bulVeyaEkle(k [3]int64) (int32, bool) {
	h := karistir(uint64(k[0])*0x9E3779B97F4A7C15 ^ uint64(k[1])*0xC2B2AE3D27D4EB4F ^ uint64(k[2])*0x165667B19E3779F9)
	i := h & t.maske
	for {
		v := t.yuva[i]
		if v < 0 {
			id := int32(len(t.anah))
			t.yuva[i] = id
			t.anah = append(t.anah, k)
			return id, true
		}
		if t.anah[v] == k {
			return v, false
		}
		i = (i + 1) & t.maske
	}
}
