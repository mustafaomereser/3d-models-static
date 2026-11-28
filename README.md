# FDM Dayanım Analizörü

> **TR:** Bu bir hobi projesidir. İsteyen istediği gibi geliştirebilir, değiştirebilir ve arayüze istediği dili kendisi ekleyebilir.
>
> **EN:** This is a hobby project. Anyone is free to develop and modify it as they like, and to add any language they want to the interface themselves.

3D yazıcıda basılacak (ya da basılmış) parçaların nereden ve neden kırıldığını gösteren, kırılmayı önleyecek yönü, ayarları ve düzenlemeleri öneren Windows uygulaması. Tek exe; kendi penceresinde açılır.

```
go build -ldflags "-H windowsgui -s -w" -o analizor.exe ./cmd/analizor   # pencere sürümü
go build -o analizor-konsol.exe ./cmd/analizor                          # günlük gösteren sürüm
```

Bayraklar: `-tarayici` (pencere yerine tarayıcı), `-yalniz-sunucu`, `-port 8080`, `-malzeme malzemeler.json` (exe yanında; yoksa varsayılanla oluşur).

## Girdiler
- **STL** (ikili/ASCII), **3MF** (Bambu/Orca/Creality proje dosyaları dahil; plakadaki tüm nesneler, dönüşümler, birimler)
- **G-code**: basılan hacim ;WIDTH/;HEIGHT değerleriyle vokselleştirilip kapalı mesh olarak yeniden kurulur (brim/destek atlanır, iç dolgu katı sayılır)
- 3MF ve G-code içindeki dilimleyici ayarları okunur ve **profil denetiminden** geçer

## Neler yapar
| Alan | |
|---|---|
| Geometri | Parça ayrıştırma (boşluk/çakışan gövde), duvar kalınlığı ısı haritası, keskin iç köşe, sarkma görünümü |
| Kırılma | Kırıldığı yeri işaretle → yön önerisi bunu baskın kriter alır; konsol kiriş gerilmesi, katman anizotropisi, SF |
| Yön | 200+ aday; kırılma/yük ekseni, iç köşe, ince duvar, destek, tabla teması; seçili parçaya uygulanır |
| Zayıf noktalar | Tırnak, klips, kanatçık gibi ince çıkıntıları otomatik bulur; baskı yönüne göre ucuna ne kadar yanal yük gelince kopacağını tahmin eder, tek tıkla kırılma noktası olarak işaretlenir |
| Düşme simülasyonu | Parçayı rastgele 500 açıyla düşürür (köşeden çarpmada dönme dahil); her malzeme için 30 cm – 1,5 m kırılma oranı ve güvenli yükseklik, düşüş animasyonu |
| Düşme testi | Kütle (ayarlardan) + ek kütle, yükseklik, temas rijitliği → 6 yönde kuvvet, gerilme, SF, en fazla düşme yüksekliği |
| Profil denetimi | Fan, yan fan, sıcaklık, hız, dikiş, akış, duvar/dolgu, malzeme |
| Düzenleme | Kalınlaştırma (dış ölçüyü koruyarak), iç köşe takviye kaburgası, geri al, yönlendirilmiş STL |
| Dilimleyiciye aktar | Tüm plakalar, tek plaka ya da seçili nesneler (sağ tık / Ctrl+Shift+E) → 3MF proje: yön, konum ve dayanım için düzeltilmiş ayarlar (sıcaklık, fan, yan fan, duvar, dolgu, hız, dikiş, destek) içinde. Creality Print / Orca / Bambu Studio'da açıp yalnız dilimlenir. Proje ayarı kaynak 3MF'ten, yoksa son açılan 3MF'ten alınır. Seçenekler: bastığın filament, işaretli kırılma/yük bölgelerine ayar kutusu (modifier: %100 dolgu, +2 duvar, yavaş), hızı optimize et (genel hızlı, kritik bölge yavaş), kırılan bölgeden test parçası (negatif hacimle kesilir) |
| Proje dosyası | Ctrl+S ile `.fdmproje`: düzenlenmiş geometri (kaburga, kalınlaştırma, silme, çoğaltma), yerleşim, roller, işaretler ve dilimleyici ayarları tek dosyada; Aç ile olduğu gibi geri gelir. Son açılan 6 dosya ve oturumları otomatik saklanır |
| Dilimleyici araçları | Şekil ekle (kutu, silindir, koni, küre), kesici (negatif hacim: bindiği modelden dilimleyicide çıkarılır), ayar kutusu (modifier), birleştir (tek nesne), boyut / ölçek, yükseklik (PgUp / PgDn) |
| Çıktı | STL (plaka / seçim), yazdırılabilir HTML/PDF rapor |

> Sonuçlar **yaklaşık tahmindir**, tam FEA değildir.

Testler: `go test ./...`
