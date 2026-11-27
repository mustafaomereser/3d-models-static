# FDM Dayanım Analizörü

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
| Düşme testi | Kütle (ayarlardan) + ek kütle, yükseklik, temas rijitliği → 6 yönde kuvvet, gerilme, SF, en fazla düşme yüksekliği |
| Profil denetimi | Fan, yan fan, sıcaklık, hız, dikiş, akış, duvar/dolgu, malzeme |
| Düzenleme | Kalınlaştırma (dış ölçüyü koruyarak), iç köşe takviye kaburgası, geri al, yönlendirilmiş STL |
| Çıktı | Yazdırılabilir HTML/PDF rapor |

> Sonuçlar **yaklaşık tahmindir**, tam FEA değildir.

Testler: `go test ./...`
