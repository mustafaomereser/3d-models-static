import * as THREE from 'three';
import { OrbitControls } from 'three/addons/OrbitControls.js';

// === Durum ve DOM Başla ===
const $ = (id) => document.getElementById(id);

const durum = {
  model: null,          // sunucudan gelen özet (id, topo, min, max, parcalar...)
  ucgenSayisi: 0,
  tepeKonum: null,      // Float32Array, indeksli tepe konumları
  pozisyon: null,       // Float32Array, indekssiz (üçgen başına 9) konumlar
  alanlar: null,        // Float32Array, üçgen alanları (mm²)
  normaller: null,      // Float32Array, üçgen normalleri (3 × üçgen)
  ucgenParca: null,     // Uint16/32Array, üçgen → parça indeksi
  kalinlik: null,       // Float32Array, üçgen başına mm (<0 = ölçülemedi / iç yüz)
  analizBilgi: null,
  esik: 1.6,
  aci: 150,
  renkModu: 'kalinlik',
  akis: null,
  seciliIsaret: null,
  baskiYonu: [0, 0, 1], // katman normali (model koordinatında yukarı)
  yonAday: null,        // uygulanmış öneri (rapor için)
  yonOnerileri: [],
  parcaGorunur: [],
  seciliParca: -1,     // tek parça seçiliyse o; seçim yok ya da birden çoksa -1
  secim: new Set(),
  bekleyenGizli: new Set(), // sunucuda silinmeyi bekleyen gövdeler (anında gizlenir)     // seçili parçalar (Ctrl/Shift+tık, Ctrl+A)
  plakaKilit: new Set(), // kilitli plakalar: sığdırma ve taşıma bunlara dokunmaz
  yukler: [],           // {ad, uc, kok, yonTip, kuvvet, yuzeyN}
  seciliYuk: -1,
  yukDegerlendirme: null,
  malzeme: 'PETG',
  kullanimIsi: 50,
  secMod: null,         // 'yukUc' | 'yukKok' | 'tabla'
  bekleyenYuk: null,
  seciliInce: -1,
  seciliKose: -1,
  geri: [],             // geri al adımları (yerleşim anlık görüntüsü ya da önceki model)
  ileri: [],            // yinele adımları
  duzenlemeler: [],     // uygulanan düzenleme açıklamaları
  tabla: tablaVarsayilan(), // yazıcı baskı alanı (mm)
  plakaSayisi: 1,
};
// Durum ve DOM Bitir

// === Sahne Kurulumu Başla ===
const tuval = $('tuval');
const renderer = new THREE.WebGLRenderer({ canvas: tuval, antialias: true, alpha: true });
renderer.setClearColor(0x000000, 0); // arka plan CSS gradyanından gelir
renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));

const sahne = new THREE.Scene();
const kamera = new THREE.PerspectiveCamera(40, 1, 0.1, 10000);
kamera.up.set(0, 0, 1); // STL'de Z yukarı
kamera.position.set(180, -220, 160);

const kontrol = new OrbitControls(kamera, tuval);
kontrol.enableDamping = true;
// Fare: sol = seçim (tık / kutu), orta = kaydır, sağ sürükle = döndür (sağ tık = menü), tekerlek = yakınlaştır
kontrol.mouseButtons = { LEFT: -1, MIDDLE: THREE.MOUSE.PAN, RIGHT: THREE.MOUSE.ROTATE };
kontrol.dampingFactor = 0.12;

sahne.add(new THREE.HemisphereLight(0xdfe8ff, 0x20242a, 1.6));
const isik1 = new THREE.DirectionalLight(0xffffff, 1.6);
isik1.position.set(1, -1.4, 2);
sahne.add(isik1);
const isik2 = new THREE.DirectionalLight(0xffffff, 0.5);
isik2.position.set(-1.5, 1, -0.5);
sahne.add(isik2);

// Model grubu: baskı yönüne göre döndürülür ve tablaya (min z = 0) oturtulur.
// Sunucudan gelen tüm koordinatlar (bölgeler, kenarlar, yükler) bu grubun içine eklenir.
const modelGrup = new THREE.Group();
sahne.add(modelGrup);
let yukNesneleri = [];   // yük okları/işaretleri (ilgili parçanın grubunda)

// === Plakalar Başla ===
// Her plaka yazıcının baskı alanıdır (w × d, yükseklik h). Plakalar X ekseninde yan yana
// dizilir; her parçanın bir plakası vardır (durum.yerlesim[i].plaka, 1'den başlar).
const YAZICILAR = [
  ['Creality K1 / K1C', 220, 220, 250],
  ['Creality K1 Max', 300, 300, 300],
  ['Creality Ender-3 V3', 220, 220, 250],
  ['Bambu Lab X1 / P1 / A1', 256, 256, 256],
  ['Bambu Lab A1 mini', 180, 180, 180],
  ['Prusa MK4', 250, 210, 220],
  ['Prusa MINI', 180, 180, 180],
  ['Voron 2.4 (350)', 350, 350, 340],
];
const plakaGrup = new THREE.Group();
sahne.add(plakaGrup);
let plakaImza = '';

const plakaAraligi = () => Math.max(30, durum.tabla.w * 0.25);
const plakaMerkez = (k) => [(k - 1) * (durum.tabla.w + plakaAraligi()), 0];

// plakaBul: tabla düzlemindeki noktanın üstünde olduğu plaka (yoksa 0)
function plakaBul(x, y) {
  const { w, d } = durum.tabla;
  for (let k = 1; k <= durum.plakaSayisi; k++) {
    const [cx, cy] = plakaMerkez(k);
    if (Math.abs(x - cx) <= w / 2 + plakaAraligi() / 2 && Math.abs(y - cy) <= d / 2) return k;
  }
  return 0;
}

function etiketDokusu(metin) {
  const c = document.createElement('canvas');
  c.width = 256; c.height = 64;
  const g = c.getContext('2d');
  g.font = '600 34px Segoe UI, system-ui, sans-serif';
  g.fillStyle = '#8a909a';
  g.textBaseline = 'middle';
  g.fillText(metin, 4, 34);
  const t = new THREE.CanvasTexture(c);
  t.colorSpace = THREE.SRGBColorSpace;
  return t;
}

// plakalariCiz: plaka sayısı ya da ölçüsü değiştiyse tablaları yeniden kurar
function plakalariCiz() {
  kirlet();
  const { w, d } = durum.tabla;
  const imza = `${w}x${d}x${durum.plakaSayisi}`;
  if (imza === plakaImza) return;
  plakaImza = imza;
  for (const g of [...plakaGrup.children]) {
    plakaGrup.remove(g);
    g.traverse((x) => { x.geometry?.dispose(); x.material?.map?.dispose(); x.material?.dispose(); });
  }
  const adim = Math.max(w, d) > 400 ? 50 : 10;
  for (let k = 1; k <= durum.plakaSayisi; k++) {
    const [cx, cy] = plakaMerkez(k);
    const g = new THREE.Group();
    g.position.set(cx, cy, 0);
    const zemin = new THREE.Mesh(new THREE.PlaneGeometry(w, d), new THREE.MeshBasicMaterial({ color: 0x1a1c21, transparent: true, opacity: 0.9, depthWrite: false }));
    zemin.position.z = -0.05;
    zemin.renderOrder = -2;
    g.add(zemin);
    const n = [];
    for (let x = -w / 2 + adim; x < w / 2 - 1e-6; x += adim) n.push(x, -d / 2, 0, x, d / 2, 0);
    for (let y = -d / 2 + adim; y < d / 2 - 1e-6; y += adim) n.push(-w / 2, y, 0, w / 2, y, 0);
    const izgara = new THREE.LineSegments(new THREE.BufferGeometry().setAttribute('position', new THREE.Float32BufferAttribute(n, 3)),
      new THREE.LineBasicMaterial({ color: 0x2a2e36, transparent: true, opacity: 0.9, depthWrite: false }));
    izgara.renderOrder = -1;
    g.add(izgara);
    const kenar = new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints([
      new THREE.Vector3(-w / 2, -d / 2, 0), new THREE.Vector3(w / 2, -d / 2, 0), new THREE.Vector3(w / 2, d / 2, 0), new THREE.Vector3(-w / 2, d / 2, 0),
    ]), new THREE.LineBasicMaterial({ color: 0x4a505b }));
    g.add(kenar);
    // Ön kenarın altında yere yatık etiket
    const eh = Math.max(w * 0.07, 8);
    const etiket = new THREE.Mesh(new THREE.PlaneGeometry(eh * 4, eh), new THREE.MeshBasicMaterial({ map: etiketDokusu(`Plaka ${k}`), transparent: true, depthWrite: false }));
    etiket.position.set(-w / 2 + eh * 2, -d / 2 - eh * 0.75, 0);
    g.add(etiket);
    g.userData = { k, kenar };
    plakaGrup.add(g);
  }
  plakaGrup.visible = $('tablaGoster').checked;
  plakaAraclariKur.imza = null;
}

// plakaRenkleri: seçili parçanın plakası vurgulu, taşan parçası olan plaka kırmızı
function plakaRenkleri() {
  kirlet();
  const aktif = new Set([...durum.secim].map((i) => durum.yerlesim?.[i]?.plaka));
  const tasan = new Set((durum.yerlesim || []).filter((y, i) => y.sigmiyor && durum.parcaGorunur[i]).map((y) => y.plaka));
  for (const g of plakaGrup.children) {
    const k = g.userData.k;
    g.userData.kenar.material.color.setHex(tasan.has(k) ? 0xff6369 : aktif.has(k) ? 0x3b9eff : durum.plakaKilit.has(k) ? 0xc9a227 : 0x4a505b);
  }
  plakaAraclariKur();
}

// === Plaka Araç Düğmeleri Başla ===
// Her plakanın sağ üst köşesinde dikey düğme sütunu (sil, seç, diz, kilit, menü) ve son
// plakanın yanında "plaka ekle". Konumları her çizimde 3B köşenin ekran izdüşümünden alınır.
const plakaAraclari = document.getElementById('plakaAraclari');
const kilitli = (k) => durum.plakaKilit.has(k);
// yerKopya: yerleşim girdisinin kopyası (yön, konum, plaka, yükseklik, ölçek, rol, ayar)
const yerKopya = (o, ek) => ({ q: o.q.clone(), x: o.x, y: o.y, plaka: o.plaka, z: o.z || 0, s: o.s ? o.s.slice() : undefined, rol: o.rol, ayar: o.ayar ? { ...o.ayar } : undefined, ...ek });
// hareketli: kilitli plakalardaki parçalar taşınmaz, çevrilmez, yeniden dizilmez
const hareketli = (liste) => liste.filter((i) => !kilitli(durum.yerlesim[i].plaka));

function plakaAraclariKur() {
  if (!plakaAraclari) return;
  const imza = durum.model ? `${durum.plakaSayisi}|${[...durum.plakaKilit].sort().join(',')}` : '';
  if (imza === plakaAraclariKur.imza) return;
  plakaAraclariKur.imza = imza;
  plakaAraclari.innerHTML = '';
  if (!durum.model) return;
  const dugme = (ad, ikon, eylem, sinif = '') => {
    const b = document.createElement('button');
    b.className = `plaka-dugme ${sinif}`;
    b.title = ad;
    b.setAttribute('aria-label', ad);
    b.innerHTML = simge(ikon);
    b.onclick = (e) => { e.stopPropagation(); eylem(e); };
    return b;
  };
  for (let k = 1; k <= durum.plakaSayisi; k++) {
    const d = document.createElement('div');
    d.className = 'plaka-arac';
    d.dataset.k = k;
    const kl = kilitli(k);
    d.append(
      dugme(durum.plakaSayisi > 1 ? `Plaka ${k}'yi sil` : 'Son plaka silinemez', 'carpi', () => plakaSil(k), durum.plakaSayisi > 1 && !kl ? 'tehlike' : 'pasif'),
      dugme(`Plaka ${k}'deki parçaları seç`, 'kupler', () => plakaSec(k)),
      dugme(kl ? 'Plaka kilitli: dizilemez' : `Plaka ${k}'yi otomatik diz`, 'izgara', () => plakalaraSigdir(k), kl ? 'pasif' : ''),
      dugme(kl ? 'Kilidi aç' : 'Plakayı kilitle (sığdırma ve taşıma dokunmaz)', kl ? 'kilit' : 'kilit-acik', () => plakaKilitle(k), kl ? 'aktif' : ''),
      dugme('Plaka menüsü', 'nokta', (e) => { const r = e.currentTarget.getBoundingClientRect(); grupMenuAc(r.right, r.top, plakaDugumu(k)); }),
    );
    // Son plakanın sütununda, ayrık duran "plaka ekle"
    if (k === durum.plakaSayisi) d.append(dugme('Yeni boş plaka ekle', 'arti', plakaEkle, 'ekle'));
    plakaAraclari.appendChild(d);
  }
  kirlet();
}

// plakaAraclariKonumla: çizimden hemen sonra çağrılır; düğmeleri plaka köşelerine taşır
const _pk = new THREE.Vector3();
function plakaAraclariKonumla() {
  if (!plakaAraclari) return;
  const goster = !!durum.model && $('tablaGoster').checked && !durum.secMod;
  plakaAraclari.hidden = !goster;
  if (!goster) return;
  const r = tuval.getBoundingClientRect();
  const { w, d } = durum.tabla;
  // Sütun, plakanın ekrandaki sınır kutusunun sağ kenarına ve üst hizasına oturur: kamera
  // hangi açıdan bakarsa baksın düğmeler plakanın sağında dik durur (köşeye yapışıp dönmez).
  for (const el of plakaAraclari.children) {
    const k = +el.dataset.k, [cx, cy] = plakaMerkez(k);
    let sag = -Infinity, ust = Infinity, alt = -Infinity, sol = Infinity, arkada = false;
    for (const [sx, sy] of [[-1, -1], [1, -1], [1, 1], [-1, 1]]) {
      _pk.set(cx + sx * w / 2, cy + sy * d / 2, 0).project(kamera);
      if (_pk.z >= 1) { arkada = true; break; }
      const x = (_pk.x + 1) / 2 * r.width, y = (1 - _pk.y) / 2 * r.height;
      sag = Math.max(sag, x); sol = Math.min(sol, x); ust = Math.min(ust, y); alt = Math.max(alt, y);
    }
    const yuk = el.offsetHeight || 200;
    const gor = !arkada && sag > 0 && sol < r.width - 40 && alt > 0 && ust < r.height;
    el.style.display = gor ? '' : 'none';
    if (!gor) continue;
    const x = Math.min(sag, r.width - 50);
    const y = Math.max(8, Math.min(ust, alt - yuk, r.height - yuk - 8));
    el.style.transform = `translate(${Math.round(x)}px, ${Math.round(y)}px)`;
  }
}

function plakaDugumu(k) {
  return { anahtar: `pl${k}`, ad: `Plaka ${k}`, parcalar: durum.yerlesim.map((y, i) => (y.plaka === k ? i : -1)).filter((i) => i >= 0), plaka: k };
}

function plakaEkle() {
  kaydet('Plaka ekle');
  durum.plakaSayisi++;
  tablaGuncelle();
  parcaListeYaz();
  kameraSifirla();
}

function plakaSec(k) {
  const liste = durum.yerlesim.map((y, i) => (y.plaka === k && durum.parcaGorunur[i] ? i : -1)).filter((i) => i >= 0);
  if (!liste.length) { bilgiGoster(`Plaka ${k} boş.`); return; }
  secimAyarla(liste);
}

function plakaKilitle(k) {
  kaydet(kilitli(k) ? 'Plaka kilidini aç' : 'Plakayı kilitle');
  kilitli(k) ? durum.plakaKilit.delete(k) : durum.plakaKilit.add(k);
  plakaRenkleri();
  parcaListeYaz();
  bilgiGoster(kilitli(k) ? `Plaka ${k} kilitlendi: sığdırma, sürükleme ve döndürme bu plakadaki parçalara dokunmaz.` : `Plaka ${k} kilidi açıldı.`);
}

// plakaSil: plakayı kaldırır; sağındaki plakalar bir sola kayar. Üstündeki parçalar silinmez
// (model analiz içindir): son kilitsiz plakaya alınıp o plaka yeniden dizilir.
function plakaSil(k) {
  if (durum.plakaSayisi <= 1) { bilgiGoster('Tek plaka silinemez.'); return; }
  if (kilitli(k)) { bilgiGoster(`Plaka ${k} kilitli; silmek için önce kilidi açın.`); return; }
  kaydet('Plakayı sil');
  const adim = durum.tabla.w + plakaAraligi();
  const yetim = [], kayan = [];
  durum.yerlesim.forEach((y, i) => {
    if (y.plaka === k) yetim.push(i);
    else if (y.plaka > k) { y.plaka--; y.x -= adim; kayan.push(i); }
  });
  durum.plakaKilit = new Set([...durum.plakaKilit].map((x) => (x > k ? x - 1 : x)));
  durum.plakaSayisi--;
  if (kayan.length) parcalariYerlestir(kayan);
  if (yetim.length) {
    let hedef = durum.plakaSayisi;
    while (hedef >= 1 && kilitli(hedef)) hedef--;
    if (hedef < 1) hedef = ++durum.plakaSayisi;
    const [cx, cy] = plakaMerkez(hedef);
    for (const i of yetim) Object.assign(durum.yerlesim[i], { plaka: hedef, x: cx, y: cy });
    parcalariYerlestir(yetim);
    plakalaraSigdir(hedef, { kayitsiz: true, sessiz: true });
    bilgiGoster(`Plaka ${k} silindi; üstündeki ${yetim.length} parça Plaka ${hedef}'ye alındı ve dizildi.`);
  } else {
    bilgiGoster(`Plaka ${k} silindi.`);
  }
  tablaGuncelle();
  parcaListeYaz();
  kameraSifirla();
}
// Plaka Araç Düğmeleri Bitir
// Plakalar Bitir


function boyutla() {
  const k = tuval.parentElement.getBoundingClientRect();
  renderer.setSize(k.width, k.height, false);
  kamera.aspect = k.width / Math.max(k.height, 1);
  kamera.updateProjectionMatrix();
}
new ResizeObserver(() => { boyutla(); kirlet(); }).observe(tuval.parentElement);

// === Sağ Panel Boyutu Başla ===
// Sürükleyerek genişlet / daralt (240–720 px), çift tık varsayılan; Ctrl+B ya da × ile gizle / göster.
(() => {
  const duzen = document.querySelector('.duzen');
  const t = $('sagTutamak');
  const kaydet = () => localStorage.setItem('sagPanel', JSON.stringify({ gen: parseInt(duzen.style.getPropertyValue('--sag-gen'), 10) || 360, kapali: duzen.classList.contains('sag-kapali') }));
  const ayar = JSON.parse(localStorage.getItem('sagPanel') || '{}');
  if (ayar.gen) duzen.style.setProperty('--sag-gen', `${ayar.gen}px`);
  if (ayar.kapali) duzen.classList.add('sag-kapali');
  t.addEventListener('pointerdown', (e) => {
    e.preventDefault();
    t.setPointerCapture(e.pointerId);
    t.classList.add('aktif');
    const sag = duzen.getBoundingClientRect().right;
    const hareket = (ev) => duzen.style.setProperty('--sag-gen', `${Math.round(Math.min(720, Math.max(240, sag - ev.clientX)))}px`);
    const bitir = () => { t.classList.remove('aktif'); t.removeEventListener('pointermove', hareket); t.removeEventListener('pointerup', bitir); kaydet(); };
    t.addEventListener('pointermove', hareket);
    t.addEventListener('pointerup', bitir);
  });
  t.addEventListener('dblclick', () => { duzen.style.setProperty('--sag-gen', '360px'); kaydet(); });
  window.sagPanelDegistir = () => { duzen.classList.toggle('sag-kapali'); kaydet(); };
  $('sagKapat').addEventListener('click', sagPanelDegistir);
  $('sagAc').addEventListener('click', sagPanelDegistir);
  window.addEventListener('keydown', (e) => {
    if ((e.ctrlKey || e.metaKey) && e.code === 'KeyB' && !e.target.closest?.('input, textarea, select')) { e.preventDefault(); sagPanelDegistir(); }
  });
})();
// Sağ Panel Boyutu Bitir
boyutla();

// Sahne yalnız gerektiğinde çizilir: kamera hareket ederken (damping dahil) ya da
// kirlet() çağrısından sonraki kısa süre içinde. Boştayken GPU/CPU harcanmaz.
let kirliBitis = 0;
function kirlet(ms = 250) { kirliBitis = Math.max(kirliBitis, performance.now() + ms); }
// Kamera hareket ederken çözünürlük düşürülür (CAD programlarındaki gibi); durunca tam
// kalitede bir kez daha çizilir. Milyonlarca üçgende pan/döndürme akıcı kalır.
const tamCozunurluk = Math.min(window.devicePixelRatio, 2);
const hareketCozunurlugu = tamCozunurluk > 1 ? 1 : 0.6;
let hareketKipi = false, sonHareket = 0;
function ciz() {
  const hareket = kontrol.update() || !!tasima;
  const simdi = performance.now();
  if (hareket) {
    sonHareket = simdi;
    if (!hareketKipi) { hareketKipi = true; renderer.setPixelRatio(hareketCozunurlugu); boyutla(); }
  } else if (hareketKipi && simdi - sonHareket > 180) {
    hareketKipi = false;
    renderer.setPixelRatio(tamCozunurluk);
    boyutla();
    kirlet();
  }
  if (hareket || simdi < kirliBitis) { renderer.render(sahne, kamera); plakaAraclariKonumla(); }
  requestAnimationFrame(ciz);
}
requestAnimationFrame(ciz);
// Kullanıcı etkileşimi ve pencere değişikliği sonrası çiz
for (const ad of ['pointerdown', 'pointerup', 'wheel', 'keydown', 'click', 'change', 'input']) window.addEventListener(ad, () => kirlet(400), { capture: true, passive: true });
window.addEventListener('pointermove', (e) => { if (e.buttons) kirlet(150); }, { capture: true, passive: true });
// Sahne Kurulumu Bitir

// === Yardımcılar Başla ===
const fmt = (v, b = 2) => Number(v).toLocaleString('tr-TR', { minimumFractionDigits: b, maximumFractionDigits: b });
const tamSayi = (v) => Number(v).toLocaleString('tr-TR');
const kacis = (s) => String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

// bildirim: sol altta yığılan, kendiliğinden kapanan bildirim (en çok 4 tane)
function bildirim(mesaj, tur, sure) {
  const kap = $('bildirimler');
  const d = document.createElement('div');
  d.className = `bildirim ${tur}`;
  d.innerHTML = `<span></span><button title="Kapat">×</button>`;
  d.firstChild.textContent = mesaj;
  const kapat = () => d.remove();
  d.querySelector('button').onclick = kapat;
  kap.prepend(d);
  while (kap.children.length > 4) kap.lastChild.remove();
  setTimeout(kapat, sure);
}
const hataGoster = (mesaj) => bildirim(mesaj, 'hata', 8000);
const bilgiGoster = (mesaj) => bildirim(mesaj, 'bilgi', 6000);

// Durum çubuğu: süren işler sayılır; hepsi bitince "Hazır"
const isler = new Map();
let isNo = 0;
function isBaslat(metin) {
  const id = ++isNo;
  isler.set(id, metin);
  durumCubuguYaz();
  return () => { isler.delete(id); durumCubuguYaz(); };
}
function isGuncelle(metin) {
  const son = [...isler.keys()].pop();
  if (son) { isler.set(son, metin); durumCubuguYaz(); }
}
function durumCubuguYaz() {
  const m = [...isler.values()];
  $('sbDurum').classList.toggle('mesgul', m.length > 0);
  $('sbDurumMetin').textContent = m.length ? m[m.length - 1] + (m.length > 1 ? ` (+${m.length - 1})` : '') : 'Hazır';
}

// Sekme rozeti: sayı 0 ise gizlenir
function rozetYaz(id, sayi, tur = '') {
  const r = $(id);
  r.hidden = !sayi;
  r.textContent = typeof sayi === 'string' ? sayi : sayi > 99 ? '99+' : sayi;
  r.className = `sekme-rozet ${tur}`;
}

function geciktir(fn, ms) {
  let z;
  return (...a) => { clearTimeout(z); z = setTimeout(() => fn(...a), ms); };
}

async function jsonAl(url, govde, yontem) {
  try { return await jsonAlIc(url, govde, yontem); } finally { kirlet(); }
}
async function jsonAlIc(url, govde, yontem) {
  const secenek = govde === undefined ? {} : {
    method: yontem || 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(govde),
  };
  const r = await fetch(url, secenek);
  const j = await r.json().catch(() => ({ hata: r.statusText }));
  if (!r.ok) throw new Error(j.hata || r.statusText);
  return j;
}

const v3 = (a) => new THREE.Vector3(a[0], a[1], a[2]);
const kosegen = (tumu = false) => {
  if (!durum.model) return 100;
  if (tumu) { const [a, b] = [durum.model.min, durum.model.max]; return Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]); }
  // Parça seçiliyse onun boyutu: ok, işaret ve kamera mesafeleri parçaya göre ölçeklenir
  const sp = durum.model.parcalar?.[durum.seciliParca];
  const [x0, y0, z0] = sp ? sp.min : durum.model.min, [x1, y1, z1] = sp ? sp.max : durum.model.max;
  return Math.hypot(x1 - x0, y1 - y0, z1 - z0);
};

function yonAdi(u) {
  const ad = ['X', 'Y', 'Z'];
  for (let i = 0; i < 3; i++) {
    if (Math.abs(u[i]) > 0.999) return `${u[i] > 0 ? '+' : '−'}${ad[i]}`;
  }
  return `(${u.map((x) => fmt(x, 2)).join('; ')})`;
}

// Sunucu isteklerinde ortak gövde
// yonIcin: yön hesabında otomatik bulunan (tahmini) zayıf noktalar kullanılmaz; yönü yalnız
// kullanıcının işaretlediği kırılma ve yükler belirler (tahmin yanlışsa yönü bozmasın)
function ortakIstek(yonIcin = false) {
  return {
    esik: durum.esik,
    koseAci: durum.aci,
    parca: durum.seciliParca,
    // Her yük, bulunduğu parçanın kendi baskı yönüyle değerlendirilir
    yukler: durum.yukler.filter((y) => !(yonIcin && y.oto)).map((y) => ({
      ad: y.ad, uc: y.uc, kok: y.kok, yon: yukYonu(y), kuvvet: y.kuvvet, kirik: !!y.kirik,
      baskiYonu: durum.yerlesim?.[y.parca ?? parcaBul(y.uc || y.kok)]?.yon,
    })),
    baskiYonu: durum.baskiYonu,
    malzeme: durum.malzeme,
    kullanimIsi: durum.kullanimIsi,
  };
}
// Yardımcılar Bitir

// === Son Açılanlar ve Oturum Başla ===
// Açılan dosyalar (en son 6) tarayıcının IndexedDB deposunda dosyanın kendisiyle birlikte saklanır:
// yol bilgisine gerek kalmadan tek tıkla yeniden açılır. Her dosyanın yanında son oturum durumu
// (plakalar, yön ve konumlar, gizli parçalar, kilitler, işaretli kırılma/yükler, malzeme) tutulur;
// dosya yeniden açılınca kaldığı yerden devam eder. Diskteki dosyaya hiçbir şey yazılmaz.
const oturumDB = (() => {
  let db = null;
  const ac = () => db || (db = new Promise((ok, red) => {
    const r = indexedDB.open('fdm-analizor', 1);
    r.onupgradeneeded = () => r.result.createObjectStore('son', { keyPath: 'anahtar' });
    r.onsuccess = () => ok(r.result);
    r.onerror = () => red(r.error);
  }));
  const is = async (kip, fn) => {
    const d = await ac();
    return new Promise((ok, red) => {
      const t = d.transaction('son', kip);
      const sonuc = fn(t.objectStore('son'));
      t.oncomplete = () => ok(sonuc?.result);
      t.onerror = () => red(t.error);
    });
  };
  return {
    hepsi: () => is('readonly', (s) => s.getAll()),
    al: (k) => is('readonly', (s) => s.get(k)),
    koy: (v) => is('readwrite', (s) => s.put(v)),
    sil: (k) => is('readwrite', (s) => s.delete(k)),
  };
})();
const SON_SAYI = 6;
const dosyaAnahtari = (f) => `${f.name}|${f.size}|${f.lastModified}`;

async function sonAcilanEkle(dosya) {
  try {
    const anahtar = dosyaAnahtari(dosya);
    const eski = await oturumDB.al(anahtar);
    await oturumDB.koy({ anahtar, ad: dosya.name, boyut: dosya.size, zaman: Date.now(), dosya, oturum: eski?.oturum || null });
    const hepsi = (await oturumDB.hepsi()).sort((a, b) => b.zaman - a.zaman);
    for (const x of hepsi.slice(SON_SAYI)) await oturumDB.sil(x.anahtar);
  } catch (err) { console.warn('son açılanlar kaydedilemedi', err); }
  sonAcilanYaz();
}

// oturumAnlik: kalıcı saklanabilir (Three nesnesi içermeyen) oturum durumu
function oturumAnlik() {
  if (!durum.model || !durum.yerlesim) return null;
  return {
    parcaSayisi: durum.model.parcalar.length,
    yerlesim: durum.yerlesim.map((y) => ({ q: [y.q.x, y.q.y, y.q.z, y.q.w], x: y.x, y: y.y, plaka: y.plaka, z: y.z || 0, s: y.s, rol: y.rol, ayar: y.ayar })),
    plakaSayisi: durum.plakaSayisi,
    kilit: [...durum.plakaKilit],
    gorunur: durum.parcaGorunur.slice(),
    agac: durum.model.agac ? structuredClone(durum.model.agac) : null,
    yukler: structuredClone(durum.yukler),
    malzeme: durum.malzeme,
  };
}

let oturumZamanlayici = 0;
function oturumKaydetZamanla() {
  clearTimeout(oturumZamanlayici);
  oturumZamanlayici = setTimeout(oturumKaydet, 1200);
}
async function oturumKaydet() {
  clearTimeout(oturumZamanlayici);
  const k = durum.dosyaAnahtar;
  // Obje ekleme gibi gövde sayısını değiştiren işlemlerden sonra eski dosyaya uymaz: kaydedilmez
  if (!k || !durum.model || durum.model.parcalar.length !== durum.dosyaParcaSayisi) return;
  try {
    const x = await oturumDB.al(k);
    if (!x) return;
    x.oturum = oturumAnlik();
    x.zaman = Date.now();
    await oturumDB.koy(x);
  } catch (err) { console.warn('oturum kaydedilemedi', err); }
}
window.addEventListener('beforeunload', () => { oturumKaydet(); });

async function sonAcilanYaz() {
  let hepsi = [];
  try { hepsi = (await oturumDB.hepsi()).sort((a, b) => b.zaman - a.zaman); } catch { /* depo yok */ }
  const kap = $('sonAcilanListe');
  kap.innerHTML = '';
  $('sonAcilanlar').hidden = !hepsi.length;
  for (const x of hepsi) {
    const b = document.createElement('button');
    b.className = 'son-oge';
    b.innerHTML = `<span>${kacis(x.ad)}<small>${new Date(x.zaman).toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' })} · ${fmt(x.boyut / 1048576, 1)} MB${x.oturum ? ' · kaldığın yerden devam' : ''}</small></span>${simge('ac')}`;
    b.onclick = () => sonAcilanAc(x.anahtar);
    kap.appendChild(b);
  }
  durum.sonAcilanlar = hepsi;
}

async function sonAcilanAc(anahtar) {
  const x = await oturumDB.al(anahtar);
  if (!x) { hataGoster('Dosya listede yok.'); sonAcilanYaz(); return; }
  if (durum.model && !(await kapatOnay())) return;
  dosyaYukle(x.dosya, x.oturum);
}

function sonAcilanMenu(xk, yk) {
  const liste = durum.sonAcilanlar || [];
  const o = [{ baslik: 'Son açılanlar', alt: liste.length ? 'Kaldığın yerden devam eder' : 'Henüz dosya açılmadı' }];
  if (durum.model) o.push({ ad: 'Projeyi kaydet', alt: '.fdmproje: düzenlemeler dahil her şey', kisayol: 'Ctrl+S', simge: 'indir', eylem: projeKaydet }, '-');
  for (const x of liste) o.push({ ad: x.ad, alt: `${new Date(x.zaman).toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' })}${x.oturum ? ' · oturum kayıtlı' : ''}`, simge: 'ac', eylem: () => sonAcilanAc(x.anahtar) });
  if (liste.length) o.push('-', { ad: 'Listeyi temizle', simge: 'carpi', tehlike: true, eylem: async () => { for (const x of liste) await oturumDB.sil(x.anahtar); sonAcilanYaz(); } });
  menuGoster($('baglamMenu'), xk, yk, o);
}
$('sonAcilanDugme').addEventListener('click', (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); sonAcilanMenu(r.left, r.bottom + 4); });

// onayIste: tarayıcı confirm'i yerine uygulama içi onay (WebView'i kilitlemez)
function onayIste(baslik, metin, evet = 'Tamam') {
  return new Promise((ok) => {
    $('onayBaslik').textContent = baslik;
    $('onayMetin').textContent = metin;
    $('onayEvet').textContent = evet;
    $('onayPencere').hidden = false;
    const bitir = (v) => { $('onayPencere').hidden = true; $('onayEvet').onclick = $('onayHayir').onclick = null; ok(v); };
    $('onayEvet').onclick = () => bitir(true);
    $('onayHayir').onclick = () => bitir(false);
    $('onayEvet').focus();
  });
}

// kapatOnay: sunucudaki düzenlemeler (kaburga, kalınlaştırma, silme…) dışa aktarılmadıysa kaybolur
async function kapatOnay() {
  const modelAdimi = durum.geri.slice(durum.kayitAdim || 0).some((a) => a.tur === 'model');
  if (!modelAdimi) return true;
  return onayIste('Model kapatılsın mı?', 'Yerleşim ve işaretler saklandı; dosyayı yeniden açınca geri gelir. Ama son geometri düzenlemeleri (kaburga, kalınlaştırma, silme, çoğaltma) kaydedilmedi. Saklamak için önce Ctrl+S ile projeyi kaydedin.', 'Kapat');
}

async function modelKapat() {
  if (!durum.model) return;
  if (!(await kapatOnay())) return;
  await oturumKaydet();
  // Uygulama sıfırdan başlar (tüm paneller, sahne, geri al geçmişi temizlenir)
  history.replaceState(null, '', location.pathname);
  location.reload();
}
$('modelKapat').addEventListener('click', modelKapat);
sonAcilanYaz();
// Son Açılanlar ve Oturum Bitir

// === Dosya Yükleme Başla ===
for (const id of ['dosyaGirdi', 'dosyaGirdi2']) {
  $(id).addEventListener('change', (e) => {
    const f = e.target.files[0];
    if (f) dosyaYukle(f);
    e.target.value = '';
  });
}

let surukleSayac = 0;
window.addEventListener('dragenter', (e) => { e.preventDefault(); surukleSayac++; $('surukle').hidden = false; });
window.addEventListener('dragleave', () => { if (--surukleSayac <= 0) { surukleSayac = 0; $('surukle').hidden = true; } });
window.addEventListener('dragover', (e) => e.preventDefault());
window.addEventListener('drop', (e) => {
  e.preventDefault();
  surukleSayac = 0;
  $('surukle').hidden = true;
  const f = e.dataTransfer.files[0];
  // Model açıkken bırakılan dosya sahneye eklenir (dilimleyicideki gibi); yeni dosya için "Aç"
  if (f) (durum.model ? objeEkle(f) : dosyaYukle(f));
});

function yukGoster(metin, oran) {
  $('yukleniyor').hidden = false;
  $('yukMetin').textContent = metin;
  $('yukCubuk').style.width = oran == null ? '100%' : `${Math.round(oran * 100)}%`;
}

function dosyaYukle(dosya, oturum = null) {
  if (durum.akis) { durum.akis.close(); durum.akis = null; }
  oturumKaydet(); // açık dosyanın son durumu saklansın
  sonAcilanEkle(dosya);
  yukGoster(`Gönderiliyor: ${dosya.name}`, 0);
  const bitir = isBaslat(`Açılıyor: ${dosya.name}`);
  const xhr = new XMLHttpRequest();
  xhr.onloadend = bitir;
  xhr.open('POST', `/api/model?ad=${encodeURIComponent(dosya.name)}`);
  xhr.upload.onprogress = (e) => {
    if (e.lengthComputable) yukGoster(`Gönderiliyor: ${dosya.name}`, e.loaded / e.total);
    if (e.loaded === e.total) yukGoster(/\.(gcode|gco)$/i.test(dosya.name) ? 'G-code basılan hacme çevriliyor…' : 'Model çözülüyor, parçalar ayrıştırılıyor…', null);
  };
  xhr.onerror = () => { $('yukleniyor').hidden = true; hataGoster('Sunucuya ulaşılamadı.'); };
  xhr.onload = async () => {
    let j;
    try { j = JSON.parse(xhr.responseText); } catch { j = { hata: xhr.statusText }; }
    if (xhr.status !== 200) { $('yukleniyor').hidden = true; hataGoster(`Yüklenemedi: ${j.hata}`); return; }
    // Yeni dosya: oturum durumunu sıfırla
    durum.geri = [];
    durum.ileri = [];
    durum.bekleyenGizli = new Set();
    durum.duzenlemeler = [];
    durum.yukler = [];
    durum.yukDegerlendirme = null;
    durum.baskiYonu = [0, 0, 1];
    durum.yonAday = null;
    durum.yonOnerileri = [];
    durum.dosyaAnahtar = dosyaAnahtari(dosya);
    durum.dosyaParcaSayisi = j.parcalar?.length || 1;
    // Kaldığın yerden devam: gövde sayısı aynıysa yerleşim, işaretler ve malzeme geri gelir
    // (.fdmproje dosyası kendi oturumunu taşır)
    if (j.oturum && (!oturum || /\.fdmproje$/i.test(dosya.name))) oturum = j.oturum;
    durum.kayitAdim = 0;
    const devam = oturum && oturum.parcaSayisi === durum.dosyaParcaSayisi;
    if (devam) {
      const d = oturum.yerlesim.map((o) => ({ q: new THREE.Quaternion(...o.q), x: o.x, y: o.y, plaka: o.plaka, z: o.z || 0, s: o.s, rol: o.rol, ayar: o.ayar }));
      durum.yerlesimDevral = Object.assign(d, { gorunur: oturum.gorunur, plakaSayisi: oturum.plakaSayisi, kilit: oturum.kilit, agac: oturum.agac });
      durum.yukler = oturum.yukler || [];
      if (oturum.malzeme) { durum.malzeme = oturum.malzeme; $('malzemeSec').value = oturum.malzeme; }
    }
    await modelYukle(j);
    if (devam) { kameraSifirla(); bilgiGoster('Kaldığın yerden devam: yerleşim ve işaretler geri yüklendi.'); }
  };
  xhr.send(dosya);
}

// modelYukle, bir model özetinin geometrisini alıp sahneyi kurar ve analizleri başlatır.
async function modelYukle(ozet) {
  // Düzenleme / geri al: yerleşim ve seçim korunur
  const secDevral = durum.yerlesimDevral ? [...durum.secim] : [];
  history.replaceState(null, "", `#model=${ozet.id}`);
  try {
    // Düzenleme / nesne işlemi / geri al: perde yok, iş durum çubuğunda görünür
    if (!durum.yerlesimDevral) yukGoster('Geometri alınıyor…', null);
    await modelAc(ozet);
  } catch (err) {
    hataGoster(`Model açılamadı: ${err.message}`);
    return;
  } finally {
    $('yukleniyor').hidden = true;
  }
  if (secDevral.length) secimAyarla(secDevral.filter((i) => i < durum.model.parcalar.length));
  kalinlikCalistir();
  koseleriGetir();
  yukleriCiz();
  yukListeYaz();
  gecmisYaz();
  yonListeYaz();
}
// Dosya Yükleme Bitir

// === Model Oluşturma Başla ===
// Her gövde (parça) ayrı bir Mesh ve kendi Group'unda durur: dilimleyicideki gibi her
// parçanın kendi baskı yönü ve tabla konumu olur. Grubun yerel koordinatı = model koordinatı;
// köşe çizgileri, yük okları ve seçim kutusu da ilgili parçanın grubuna eklenir.
let parcaGruplari = [];
let parcaMeshleri = [];
let koseCizgileri = [];
let anaMalzeme = null;
const Z = new THREE.Vector3(0, 0, 1);

async function modelAc(ozet) {
  const r = await fetch(`/api/model/${ozet.id}/geometri`);
  if (!r.ok) throw new Error('geometri alınamadı (model sunucu belleğinden düşmüş olabilir)');
  const tampon = await r.arrayBuffer();
  const g = new DataView(tampon);
  const nv = g.getUint32(0, true), nt = g.getUint32(4, true);
  const konum = new Float32Array(tampon, 8, nv * 3);
  const indeks = new Uint32Array(tampon, 8 + nv * 12, nt * 3);

  // İndekssiz geometri: her üçgen kendi rengini alır (yüz başına keskin ısı haritası).
  const poz = new Float32Array(nt * 9);
  const alan = new Float32Array(nt);
  const nrm = new Float32Array(nt * 3);
  const nAttr = new Float32Array(nt * 9);
  for (let t = 0; t < nt; t++) {
    const a = indeks[t * 3] * 3, b = indeks[t * 3 + 1] * 3, c = indeks[t * 3 + 2] * 3;
    const o = t * 9;
    poz[o] = konum[a]; poz[o + 1] = konum[a + 1]; poz[o + 2] = konum[a + 2];
    poz[o + 3] = konum[b]; poz[o + 4] = konum[b + 1]; poz[o + 5] = konum[b + 2];
    poz[o + 6] = konum[c]; poz[o + 7] = konum[c + 1]; poz[o + 8] = konum[c + 2];
    const ux = poz[o + 3] - poz[o], uy = poz[o + 4] - poz[o + 1], uz = poz[o + 5] - poz[o + 2];
    const vx = poz[o + 6] - poz[o], vy = poz[o + 7] - poz[o + 1], vz = poz[o + 8] - poz[o + 2];
    const cx = uy * vz - uz * vy, cy = uz * vx - ux * vz, cz = ux * vy - uy * vx;
    const l = Math.hypot(cx, cy, cz);
    alan[t] = 0.5 * l;
    if (l > 0) {
      const x = cx / l, y = cy / l, z = cz / l;
      nrm[t * 3] = x; nrm[t * 3 + 1] = y; nrm[t * 3 + 2] = z;
      // Yüz normalleri doğrudan yazılır (computeVertexNormals milyonlarca üçgende yavaş)
      nAttr[o] = nAttr[o + 3] = nAttr[o + 6] = x;
      nAttr[o + 1] = nAttr[o + 4] = nAttr[o + 7] = y;
      nAttr[o + 2] = nAttr[o + 5] = nAttr[o + 8] = z;
    }
  }

  // Parça listesi boşsa tüm model tek parça sayılır
  if (!ozet.parcalar?.length) {
    ozet.parcalar = [{ no: 1, bas: 0, son: nt, min: ozet.min, max: ozet.max, hacimMM3: ozet.topo.hacimMM3, ucgenSayisi: nt, kabukSayisi: 1, kapali: ozet.topo.kapali }];
  }
  const parcalar = ozet.parcalar;
  const ucgenParca = parcalar.length > 65535 ? new Uint32Array(nt) : new Uint16Array(nt);
  parcalar.forEach((p, i) => ucgenParca.fill(i, p.bas, p.son));

  const devral = durum.yerlesimDevral;
  durum.yerlesimDevral = null;
  modelTemizle();
  durum.model = ozet;
  durum.ucgenSayisi = nt;
  durum.alanlar = alan;
  durum.normaller = nrm;
  durum.pozisyon = poz;
  // Nesne işleminde gövdeler aynen taşındıysa kalınlık hemen boyanır (sunucudan gelen beklenmez)
  durum.kalinlik = durum.kalinlikTasinan?.length === nt ? durum.kalinlikTasinan : null;
  durum.zayif = [];
  if (typeof zayifCiz === 'function') { zayifCiz(); $('zayifListe').innerHTML = ''; $('ozetZayif').textContent = ''; }
  durum.kalinlikTasinan = null;
  durum.tepeKonum = konum;
  durum.ucgenParca = ucgenParca;
  // Tepe → parça (sınır kutusu, köşe çizgileri ve sarkma için)
  const tepeParca = new Uint16Array(nv);
  for (let t = 0; t < nt; t++) {
    const pi = ucgenParca[t];
    tepeParca[indeks[t * 3]] = pi; tepeParca[indeks[t * 3 + 1]] = pi; tepeParca[indeks[t * 3 + 2]] = pi;
  }
  durum.tepeParca = tepeParca;
  durum.parcaGorunur = parcalar.map(() => true);
  durum.seciliParca = -1;
  durum.secim = new Set();
  durum.seciliInce = durum.seciliKose = -1;

  // Lambert: PBR'a göre piksel başına çok daha ucuz; yüz normalleriyle CAD görünümü için yeterli
  anaMalzeme = new THREE.MeshLambertMaterial({
    vertexColors: true, side: THREE.DoubleSide,
    polygonOffset: true, polygonOffsetFactor: 1, polygonOffsetUnits: 1,
    wireframe: $('telKafes').checked,
  });
  const renk = new Float32Array(nt * 9);
  durum.renkDizi = renk;
  parcalar.forEach((p, i) => {
    const a = p.bas * 9, b = p.son * 9;
    const geo = new THREE.BufferGeometry();
    geo.setAttribute('position', new THREE.BufferAttribute(poz.subarray(a, b), 3));
    geo.setAttribute('normal', new THREE.BufferAttribute(nAttr.subarray(a, b), 3));
    geo.setAttribute('color', new THREE.BufferAttribute(renk.subarray(a, b), 3));
    geo.computeBoundingSphere();
    const m = new THREE.Mesh(geo, anaMalzeme);
    m.userData.parca = i;
    const grp = new THREE.Group();
    grp.add(m);
    modelGrup.add(grp);
    parcaGruplari.push(grp);
    parcaMeshleri.push(m);
  });

  yerlesimKur(ozet, devral);
  if (!devral) kameraSifirla();
  renkle();
  rolGorunum();
  modelBilgiYaz(ozet);
  document.body.classList.remove('modelsiz');
  $('dosyaAdi').textContent = ozet.ad || 'model.stl';
  $('dosyaBicim').hidden = false;
  $('dosyaBicim').textContent = /\.(gcode|gco)/i.test(ozet.ad || '') ? 'G-code' : ({ ikili: 'STL', ascii: 'STL ASCII', '3mf': '3MF' }[ozet.bicim] || ozet.bicim);
  {
    const [x0, y0, z0] = ozet.min, [x1, y1, z1] = ozet.max;
    $('sbModel').textContent = `${tamSayi(nt)} üçgen · ${fmt(x1 - x0, 1)} × ${fmt(y1 - y0, 1)} × ${fmt(z1 - z0, 1)} · ${fmt(ozet.topo.hacimMM3 / 1000, 1)} cm³`;
  }
  secimDurumYaz();
  for (const id of ['zayifBul', 'dusmeSim', 'kalinlikDugme', 'yonOner', 'yukEkle', 'kirikIsaretle', 'dusmeHesapla', 'disaAktar', 'otomatikAc', 'guclendirDugme']) $(id).disabled = false;
  profilGetir();
  geriDurumYaz();
}

function modelTemizle() {
  isaretTemizle();
  for (const c of koseCizgileri) { c.parent?.remove(c); c.geometry.dispose(); c.material.dispose(); }
  for (const g of parcaGruplari) {
    modelGrup.remove(g);
    g.traverse((x) => { x.geometry?.dispose(); x.userData.secim?.dispose(); });
  }
  anaMalzeme?.dispose();
  parcaGruplari = [];
  parcaMeshleri = [];
  koseCizgileri = [];
  yukNesneleri = [];
  anaMalzeme = null;
  $('kalinlikOzet').hidden = true;
  $('lejant').hidden = true;
  $('inceBaslik').hidden = true;
  $('inceListe').innerHTML = '';
  $('koseListe').innerHTML = '';
  $('koseOzet').hidden = true;
  $('yukSonuc').innerHTML = '';
  for (const id of ['kalinlastirSecili', 'kalinlastirTumu', 'takviyeSecili', 'takviyeTumu']) $(id).disabled = true;
}

// kameraSifirla: tabladaki görünür parçaların tümünü çerçeveler
function kameraSifirla() {
  kirlet();
  if (!durum.model) return;
  const s = durum.sahneSinir || { x0: -50, x1: 50, y0: -50, y1: 50, h: 50 };
  const cx = (s.x0 + s.x1) / 2, cy = (s.y0 + s.y1) / 2, h = s.h / 2;
  const boy = Math.max(Math.hypot(s.x1 - s.x0, s.y1 - s.y0, s.h), 10);
  kontrol.target.set(cx, cy, h);
  kamera.near = boy / 500;
  kamera.far = boy * 50;
  kamera.updateProjectionMatrix();
  kamera.position.set(cx + boy * 0.75, cy - boy * 1.0, h + boy * 0.7);
  kontrol.update();
}
// Model Oluşturma Bitir

// === Tabla Yerleşimi Başla ===
// durum.yerlesim[i] = { q: model→sahne dönüşü, x, y: sahnedeki merkez, plaka, yon: katman normali (model koord.), kutu, sigmiyor }
function yerlesimKur(ozet, devral) {
  const p = ozet.parcalar;
  // Tabla: projede varsa oradan (yeni dosya), yoksa son kullanılan / varsayılan
  if (!devral) {
    if (ozet.tabla) durum.tabla = { w: ozet.tabla.w, d: ozet.tabla.d, h: ozet.tabla.h, ad: ozet.tabla.yazici || 'Projeden' , proje: true };
    else if (durum.tabla?.proje) durum.tabla = tablaVarsayilan();
  }
  durum.projeTabla = ozet.tabla || null;
  if (!devral) durum.plakaKilit = new Set();
  tablaFormYaz();

  let yeniler = [];
  if (devral?.length === p.length) {
    // Nesne işlemleri (sil/çoğalt/ekle) ve geri al: ağaç, görünürlük ve kilitler de taşınır.
    // null ya da yeni işaretli girdiler (eklenen dosya, kopyalar) sonra boş yere yerleştirilir.
    if ('agac' in devral) ozet.agac = devral.agac;
    durum.yerlesim = devral.map((o, i) => (o
      ? yerKopya(o)
      : { q: new THREE.Quaternion(), x: (p[i].min[0] + p[i].max[0]) / 2, y: (p[i].min[1] + p[i].max[1]) / 2, plaka: 0 }));
    yeniler = p.map((_, i) => i).filter((i) => !devral[i] || devral[i].yeni);
    if (devral.kilit) durum.plakaKilit = new Set(devral.kilit);
    if (devral.gorunur?.length === p.length) {
      durum.parcaGorunur = devral.gorunur.slice();
      parcaGruplari.forEach((g, i) => { g.visible = durum.parcaGorunur[i] !== false && !durum.bekleyenGizli.has(i); });
    }
  } else {
    // Dosyadaki plaka ataması (3MF) ve plaka içindeki göreli konumlar korunur; her plaka kendi tablasına ortalanır
    const plaka = p.map(() => 1);
    for (const n of ozet.agac?.nesneler || []) {
      for (const i of [...n.parcalar, ...(n.altlar || []).flatMap((a) => a.parcalar)]) plaka[i] = Math.max(1, n.plaka || 1);
    }
    durum.yerlesim = p.map((x, i) => ({ q: new THREE.Quaternion(), x: (x.min[0] + x.max[0]) / 2, y: (x.min[1] + x.max[1]) / 2, plaka: plaka[i] }));
  }
  durum.plakaSayisi = Math.max(1, ...durum.yerlesim.map((y) => y.plaka), devral ? devral.plakaSayisi || durum.plakaSayisi || 1 : 1);
  if (devral?.length !== p.length) {
    for (let k = 1; k <= durum.plakaSayisi; k++) {
      const liste = p.map((_, i) => i).filter((i) => durum.yerlesim[i].plaka === k);
      if (!liste.length) continue;
      let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
      for (const i of liste) {
        x0 = Math.min(x0, p[i].min[0]); y0 = Math.min(y0, p[i].min[1]);
        x1 = Math.max(x1, p[i].max[0]); y1 = Math.max(y1, p[i].max[1]);
      }
      const [cx, cy] = plakaMerkez(k);
      for (const i of liste) { durum.yerlesim[i].x += cx - (x0 + x1) / 2; durum.yerlesim[i].y += cy - (y0 + y1) / 2; }
    }
  }
  parcalariYerlestir(p.map((_, i) => i));
  if (yeniler.length) {
    // Kopyalar kaynaklarının plakasına, eklenen dosya hedef plakaya; her küme tek blok halinde
    // (kendi aralarındaki düzen korunarak) en yakın boş yere konur
    const kumeler = new Map();
    for (const i of yeniler) {
      const kopya = !!devral[i];
      let k = kopya ? durum.yerlesim[i].plaka : devral.hedefPlaka || 1;
      const anahtar = `${kopya ? 'k' : 'e'}${k}`;
      if (!kumeler.has(anahtar)) kumeler.set(anahtar, { k, kopya, liste: [] });
      kumeler.get(anahtar).liste.push(i);
    }
    for (const { k, kopya, liste } of kumeler.values()) blokYerlestir(liste, k, kopya);
    parcalariYerlestir(yeniler);
  }
  yonDurumYaz();
}

// blokYerlestir: parça kümesini (göreli düzeniyle) k plakasında başka parçalarla çakışmayan,
// referansa (kopyada kaynağın yeri, eklemede plaka ortası) en yakın yere taşır; yer yoksa yeni plaka.
function blokYerlestir(liste, k, kopya) {
  const Y = durum.yerlesim, { w: W, d: D } = durum.tabla, bosluk = 4;
  while (k <= durum.plakaSayisi && kilitli(k)) k++;
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const i of liste) {
    const y = Y[i];
    x0 = Math.min(x0, y.x - y.kutu.w / 2); x1 = Math.max(x1, y.x + y.kutu.w / 2);
    y0 = Math.min(y0, y.y - y.kutu.d / 2); y1 = Math.max(y1, y.y + y.kutu.d / 2);
  }
  const bw = x1 - x0, bd = y1 - y0, bx = (x0 + x1) / 2, by = (y0 + y1) / 2;
  const icinde = new Set(liste);
  const yerBul = (k) => {
    const [cx, cy] = plakaMerkez(k);
    if (bw > W || bd > D) return [cx, cy];
    const digerleri = Y.map((_, j) => j).filter((j) => !icinde.has(j) && Y[j].plaka === k && Y[j].kutu && durum.parcaGorunur[j] !== false);
    const ref = kopya ? [bx, by] : [cx, cy];
    const adim = Math.max(2, Math.min(W, D) / 60);
    let en = null, enD = Infinity;
    for (let mx = cx - W / 2 + bw / 2; mx <= cx + W / 2 - bw / 2 + 1e-6; mx += adim) {
      for (let my = cy - D / 2 + bd / 2; my <= cy + D / 2 - bd / 2 + 1e-6; my += adim) {
        const dd = Math.hypot(mx - ref[0], my - ref[1]);
        if (dd >= enD) continue;
        if (digerleri.some((j) => Math.abs(Y[j].x - mx) * 2 < Y[j].kutu.w + bw + 2 * bosluk && Math.abs(Y[j].y - my) * 2 < Y[j].kutu.d + bd + 2 * bosluk)) continue;
        en = [mx, my]; enD = dd;
      }
    }
    return en;
  };
  let yer = k <= durum.plakaSayisi ? yerBul(k) : null;
  if (!yer) {
    k = durum.plakaSayisi + 1;
    durum.plakaSayisi = k;
    durum.plakaKilit.delete(k);
    yer = yerBul(k);
  }
  for (const i of liste) { Y[i].x += yer[0] - bx; Y[i].y += yer[1] - by; Y[i].plaka = k; }
}

// parcalariYerlestir: verilen parçaları kendi dönüşleriyle tablaya oturtur (en alt nokta z = 0)
// ve x,y merkezine taşır. Tüm tepeler tek geçişte taranır.
function parcalariYerlestir(liste) {
  kirlet();
  if (!liste.length) return;
  const n = durum.model.parcalar.length;
  const sec = new Uint8Array(n);
  const sinir = new Float64Array(n * 6);
  for (const i of liste) {
    sec[i] = 1;
    sinir.set([Infinity, Infinity, Infinity, -Infinity, -Infinity, -Infinity], i * 6);
  }
  const P = durum.tepeKonum, tp = durum.tepeParca;
  const m = durum.yerlesim.map((y) => new THREE.Matrix3().setFromMatrix4(new THREE.Matrix4().makeRotationFromQuaternion(y.q)).elements);
  const olc = durum.yerlesim.map((y) => y.s || [1, 1, 1]);
  for (let v = 0, k = 0; k < P.length; v++, k += 3) {
    const i = tp[v];
    if (!sec[i]) continue;
    const s = olc[i];
    const e = m[i], x = P[k] * s[0], y = P[k + 1] * s[1], z = P[k + 2] * s[2];
    // Matrix3 sütun-öncelikli: sahne = M · model
    const sx = e[0] * x + e[3] * y + e[6] * z, sy = e[1] * x + e[4] * y + e[7] * z, sz = e[2] * x + e[5] * y + e[8] * z;
    const o = i * 6;
    if (sx < sinir[o]) sinir[o] = sx; if (sx > sinir[o + 3]) sinir[o + 3] = sx;
    if (sy < sinir[o + 1]) sinir[o + 1] = sy; if (sy > sinir[o + 4]) sinir[o + 4] = sy;
    if (sz < sinir[o + 2]) sinir[o + 2] = sz; if (sz > sinir[o + 5]) sinir[o + 5] = sz;
  }
  for (const i of liste) {
    const y = durum.yerlesim[i], o = i * 6, g = parcaGruplari[i];
    let [x0, y0, z0, x1, y1, z1] = sinir.subarray(o, o + 6);
    if (!isFinite(x0)) { x0 = y0 = z0 = x1 = y1 = z1 = 0; }
    g.quaternion.copy(y.q);
    g.scale.set(...(y.s || [1, 1, 1]));
    // z: tabladan yükseklik (kesici / ayar kutusu bir modelin üstüne bindirilebilsin)
    g.position.set(y.x - (x0 + x1) / 2, y.y - (y0 + y1) / 2, -z0 + (y.z || 0));
    y.kutu = { w: x1 - x0, d: y1 - y0, h: z1 - z0 };
    const u = Z.clone().applyQuaternion(y.q.clone().invert());
    y.yon = [u.x, u.y, u.z].map((a) => (Math.abs(a) < 1e-9 ? 0 : a));
  }
  tablaGuncelle();
}

// tablaGuncelle: plakaları çizer, her parçanın plakasına sığıp sığmadığını denetler,
// kamera için sahne sınırını hesaplar.
function tablaGuncelle() {
  if (!durum.yerlesim) return;
  plakalariCiz();
  const { w: W, d: D, h: H } = durum.tabla;
  const tol = 0.05;
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity, h = 0, imza = '';
  durum.yerlesim.forEach((y, i) => {
    if (!y.kutu) return;
    const [cx, cy] = plakaMerkez(y.plaka);
    const disari = Math.abs(y.x - cx) + y.kutu.w / 2 > W / 2 + tol || Math.abs(y.y - cy) + y.kutu.d / 2 > D / 2 + tol;
    const sigar = (y.kutu.w <= W + tol && y.kutu.d <= D + tol) || (y.kutu.d <= W + tol && y.kutu.w <= D + tol);
    const sigmazAlan = !sigar;
    y.sigmiyor = y.kutu.h > H + tol ? `${fmt(y.kutu.h, 0)} mm yükseklik tabla sınırını (${fmt(H, 0)} mm) aşıyor`
      : sigmazAlan ? `${fmt(y.kutu.w, 0)} × ${fmt(y.kutu.d, 0)} mm, ${fmt(W, 0)} × ${fmt(D, 0)} tablaya sığmaz`
      : disari ? 'tablanın dışına taşıyor' : '';
    imza += y.sigmiyor ? i + ',' : '';
    if (!durum.parcaGorunur[i]) return;
    x0 = Math.min(x0, y.x - y.kutu.w / 2); x1 = Math.max(x1, y.x + y.kutu.w / 2);
    y0 = Math.min(y0, y.y - y.kutu.d / 2); y1 = Math.max(y1, y.y + y.kutu.d / 2);
    h = Math.max(h, y.kutu.h);
  });
  // Plakalar da kadraja dahil
  const [ax] = plakaMerkez(1), [bx] = plakaMerkez(durum.plakaSayisi);
  x0 = Math.min(x0, ax - W / 2); x1 = Math.max(x1, bx + W / 2);
  y0 = Math.min(y0, -D / 2); y1 = Math.max(y1, D / 2);
  durum.sahneSinir = { x0, x1, y0, y1, h: Math.max(h, 10) };
  plakaRenkleri();
  if (imza !== tablaGuncelle.imza) { tablaGuncelle.imza = imza; if (durum.model) parcaListeYaz(); }
  tablaDurumYaz();
}

// plakalaraSigdir: parçaları plakalarına raf düzeniyle dizer; sığmayanlar sonraki plakaya,
// o da yetmezse yeni plakalara aktarılır. Tek plaka verilirse yalnız o (taşanlar yeni plakaya).
function plakalaraSigdir(tek, { kayitsiz = false, sessiz = false } = {}) {
  if (!durum.model) return;
  if (tek && kilitli(tek)) { bilgiGoster(`Plaka ${tek} kilitli; dizmek için önce kilidi açın.`); return; }
  if (!kayitsiz) kaydet('Plakalara sığdır');
  const { w: W, d: D } = durum.tabla;
  const kenar = 3, bosluk = 4;
  const kW = W - 2 * kenar, kD = D - 2 * kenar; // kullanılabilir alan
  const gorunur = (i) => durum.parcaGorunur[i] && !durum.yerlesim[i].rol; // kesici / ayar kutusu yerinde kalır
  const sira = tek ? [tek] : Array.from({ length: durum.plakaSayisi }, (_, k) => k + 1).filter((k) => !kilitli(k));
  const degisen = [];
  let tasan = [], sigmayan = 0;
  const yerlestir = (liste, k) => {
    // Gerekirse 90° çevir: yalnız döndürülünce sığıyorsa ya da daha az yer kaplıyorsa
    for (const i of liste) {
      const y = durum.yerlesim[i];
      if ((y.kutu.w > kW || y.kutu.d > kD) && y.kutu.d <= kW && y.kutu.w <= kD) {
        y.q.premultiply(new THREE.Quaternion().setFromAxisAngle(Z, Math.PI / 2));
        parcalariYerlestir([i]);
      }
    }
    liste.sort((a, b) => durum.yerlesim[b].kutu.d - durum.yerlesim[a].kutu.d || durum.yerlesim[b].kutu.w - durum.yerlesim[a].kutu.w);
    const [cx, cy] = plakaMerkez(k);
    const kalan = [];
    // Önce raflar (satırlar) yerel koordinatta kurulur, sonra bütün blok ve her satır
    // plakanın ortasına hizalanır: kenarlardaki parçalar (tabla ısısı/hava akımı) daha kötü basılır.
    const satirlar = [];
    let satir = null, yy = 0;
    for (const i of liste) {
      const y = durum.yerlesim[i], { w, d } = y.kutu;
      if (w > kW || d > kD) {
        // Boş tablaya bile sığmaz: plakasında ortalanır ve işaretli kalır
        if (!satirlar.length || tek) { y.plaka = k; y.x = cx; y.y = cy; degisen.push(i); sigmayan++; } else kalan.push(i);
        continue;
      }
      if (!satir || satir.w + bosluk + w > kW) {
        const yeniY = satir ? yy + satir.d + bosluk : 0;
        if (yeniY + d > kD) { kalan.push(i); continue; }
        if (satir) yy = yeniY;
        satir = { y: yy, w: -bosluk, d: 0, parcalar: [] };
        satirlar.push(satir);
      }
      if (satir.y + d > kD) { kalan.push(i); continue; }
      satir.parcalar.push({ i, x: satir.w + bosluk + w / 2, d });
      satir.w += bosluk + w;
      satir.d = Math.max(satir.d, d);
    }
    const blokD = satirlar.length ? satirlar[satirlar.length - 1].y + satirlar[satirlar.length - 1].d : 0;
    for (const sr of satirlar) {
      const ox = cx - sr.w / 2;                   // satır yatayda ortada
      const oy = cy + blokD / 2 - sr.y;           // blok dikeyde ortada (arka satır +Y)
      for (const p of sr.parcalar) {
        const y = durum.yerlesim[p.i];
        y.plaka = k;
        y.x = ox + p.x;
        y.y = oy - sr.d / 2;                      // satır içinde dikey ortalı
        degisen.push(p.i);
      }
    }
    return kalan;
  };
  for (const k of sira) {
    const liste = [...tasan, ...durum.yerlesim.map((_, i) => i).filter((i) => gorunur(i) && durum.yerlesim[i].plaka === k && !tasan.includes(i))];
    tasan = yerlestir(liste, k);
  }
  // Taşanlar için yeni plakalar
  let guvenlik = 50;
  while (tasan.length && guvenlik--) {
    durum.plakaSayisi++;
    durum.plakaKilit.delete(durum.plakaSayisi);
    const once = tasan.length;
    tasan = yerlestir(tasan, durum.plakaSayisi);
    if (tasan.length === once) break;
  }
  // Sondaki boş plakaları kaldır
  while (durum.plakaSayisi > 1 && !kilitli(durum.plakaSayisi) && !durum.yerlesim.some((y) => y.plaka === durum.plakaSayisi)) durum.plakaSayisi--;
  parcalariYerlestir(degisen);
  if (sessiz) return;
  kameraSifirla();
  const kilitSay = tek ? 0 : durum.plakaKilit.size;
  const plakalar = new Set(degisen.map((i) => durum.yerlesim[i].plaka)).size;
  bilgiGoster(`${degisen.length} parça ${plakalar} plakaya yerleştirildi${sigmayan ? `; ${sigmayan} parça ${fmt(W, 0)} × ${fmt(D, 0)} tablaya hiçbir yönde sığmıyor` : ''}${kilitSay ? `; ${kilitSay} kilitli plakaya dokunulmadı` : ''}.`);
}

// plakayaTasi: parçayı başka bir plakaya (k > plakaSayisi ise yeni plakaya) götürür ve ortalar
function plakayaTasi(liste, k) {
  liste = [].concat(liste);
  if (kilitli(k)) { bilgiGoster(`Plaka ${k} kilitli.`); return; }
  const tasinan = hareketli(liste);
  if (!tasinan.length) { bilgiGoster('Seçili parçalar kilitli plakada.'); return; }
  kaydet('Plakaya taşı');
  if (k > durum.plakaSayisi) { durum.plakaSayisi = k; durum.plakaKilit.delete(k); }
  for (const i of tasinan) {
    const y = durum.yerlesim[i];
    [y.x, y.y] = plakaMerkez(k);
    y.plaka = k;
  }
  parcalariYerlestir(tasinan);
  // Birden çok parça üst üste binmesin: hedef plaka yeniden dizilir
  if (tasinan.length > 1) plakalaraSigdir(k, { kayitsiz: true, sessiz: true });
  parcaListeYaz();
  kameraSifirla();
}

// parcaTasi: parçayı tabla düzleminde dx, dy kadar kaydırır (dönüş ve yükseklik değişmez)
function parcaTasi(i, dx, dy) {
  kirlet();
  const y = durum.yerlesim[i], g = parcaGruplari[i];
  y.x += dx; y.y += dy;
  g.position.x += dx; g.position.y += dy;
}

// plakaOdaklan: kamerayı bir plakanın üstüne getirir
function plakaOdaklan(k) {
  const [cx, cy] = plakaMerkez(k);
  const { w, d } = durum.tabla;
  const boy = Math.hypot(w, d);
  kontrol.target.set(cx, cy, 10);
  kamera.position.set(cx + boy * 0.6, cy - boy * 0.85, boy * 0.65);
  kontrol.update();
}
// Tabla Yerleşimi Bitir

// === Tabla Ayarı Başla ===
function tablaVarsayilan() {
  try {
    const t = JSON.parse(localStorage.getItem('tabla') || 'null');
    if (t?.w > 0 && t?.d > 0 && t?.h > 0) return t;
  } catch { /* yok say */ }
  return { w: 256, d: 256, h: 256, ad: 'Bambu Lab X1 / P1 / A1' };
}

function tablaFormYaz() {
  const s = $('yaziciSec'), t = durum.tabla, pt = durum.projeTabla;
  const secenekler = [];
  if (pt) secenekler.push(['proje', `Projeden: ${pt.yazici || 'yazıcı'} (${fmt(pt.w, 0)} × ${fmt(pt.d, 0)} × ${fmt(pt.h, 0)})`]);
  YAZICILAR.forEach(([ad, w, d, h], i) => secenekler.push([`y${i}`, `${ad} — ${w} × ${d} × ${h}`]));
  secenekler.push(['ozel', 'Özel ölçü']);
  s.innerHTML = secenekler.map(([v, m]) => `<option value="${v}">${kacis(m)}</option>`).join('');
  let deger = 'ozel';
  if (t.proje && pt) deger = 'proje';
  else {
    const i = YAZICILAR.findIndex(([ad, w, d, h]) => w === t.w && d === t.d && h === t.h && ad === t.ad);
    if (i >= 0) deger = `y${i}`;
  }
  s.value = deger;
  $('tablaW').value = t.w; $('tablaD').value = t.d; $('tablaH').value = t.h;
  $('ozetTabla').textContent = `${fmt(t.w, 0)} × ${fmt(t.d, 0)} × ${fmt(t.h, 0)}`;
}

function tablaAyarla(t) {
  kaydet('Tabla ölçüsü');
  durum.tabla = t;
  if (!t.proje) localStorage.setItem('tabla', JSON.stringify(t));
  tablaFormYaz();
  if (durum.model) { tablaGuncelle(); kameraSifirla(); }
}

$('yaziciSec').addEventListener('change', (e) => {
  const v = e.target.value;
  if (v === 'proje' && durum.projeTabla) {
    const p = durum.projeTabla;
    tablaAyarla({ w: p.w, d: p.d, h: p.h, ad: p.yazici || 'Projeden', proje: true });
  } else if (v.startsWith('y')) {
    const [ad, w, d, h] = YAZICILAR[+v.slice(1)];
    tablaAyarla({ w, d, h, ad });
  }
});
for (const id of ['tablaW', 'tablaD', 'tablaH']) {
  $(id).addEventListener('change', () => {
    const w = Number($('tablaW').value), d = Number($('tablaD').value), h = Number($('tablaH').value);
    if (w >= 20 && d >= 20 && h >= 10) tablaAyarla({ w, d, h, ad: 'Özel' });
    else tablaFormYaz();
  });
}
$('plakaSigdir').addEventListener('click', () => plakalaraSigdir());
$('plakaEkle').addEventListener('click', plakaEkle);

function tablaDurumYaz() {
  const tasan = durum.yerlesim.filter((y, i) => y.sigmiyor && durum.parcaGorunur[i]).length;
  $('tablaDurum').innerHTML = `${durum.plakaSayisi} plaka · ${durum.yerlesim.length} parça` +
    (tasan ? ` · <span class="kirmizi-metin">${tasan} parça tablaya sığmıyor / taşıyor</span>` : ' · <span class="iyi-metin">hepsi tablada</span>');
}
// Tabla Ayarı Bitir

// === Model Bilgi ve Parçalar Başla ===
function modelBilgiYaz(o) {
  const t = o.topo;
  const [x0, y0, z0] = o.min, [x1, y1, z1] = o.max;
  const satirlar = [
    ['Biçim', { ikili: 'İkili STL', ascii: 'ASCII STL', '3mf': '3MF' }[o.bicim] || o.bicim],
    ['Üçgen', tamSayi(t.ucgenSayisi)],
    ['Boyut', `${fmt(x1 - x0, 0)} × ${fmt(y1 - y0, 0)} × ${fmt(z1 - z0, 0)} mm`],
    ['Hacim', `${fmt(t.hacimMM3 / 1000, 2)} cm³`],
    ['Gövde / kabuk', `${t.parcaSayisi} / ${t.kabukSayisi}`],
    ['Kapalı (watertight)', t.kapali ? '<span class="rozet iyi">Evet</span>' : '<span class="rozet kotu">Hayır</span>'],
  ];
  if (!t.kapali) {
    satirlar.push(['Açık kenar', tamSayi(t.acikKenar)]);
    satirlar.push(['Manifold dışı kenar', tamSayi(t.manifoldDisiKenar)]);
    satirlar.push(['Yönü tutarsız kenar', tamSayi(t.yonTutarsizKenar)]);
  }
  const dl = $('modelBilgi');
  dl.innerHTML = satirlar.map(([a, b]) => `<dt>${a}</dt><dd>${b}</dd>`).join('');
  dl.hidden = false;
  $('modelBos').hidden = true;

  const u = [];
  if (!t.kapali) u.push('Mesh kapalı değil: açık yüzeylerde kalınlık ölçülemeyebilir (gri). Dilimleyicide de sorun çıkarabilir; onarım önerilir.');
  if (t.tersCevrildi) u.push(['bilgi-not', 'Bazı kabukların normalleri ters bakıyordu; otomatik düzeltildi.']);
  if (t.dejenereUcgen > 0) u.push(['bilgi-not', `${tamSayi(t.dejenereUcgen)} dejenere üçgen atıldı.`]);
  if (t.kabukSayisi > t.parcaSayisi) u.push(['bilgi-not', `${t.kabukSayisi - t.parcaSayisi} iç boşluk / gömülü kabuk ilgili parçaya bağlandı.`]);
  $('modelUyari').innerHTML = u.map((x) => Array.isArray(x) ? `<li class="${x[0]}">${x[1]}</li>` : `<li>${x}</li>`).join('');
  // Kök ve plakalar açık başlar; nesneler kapalı
  durum.agacAcik = new Set(['k', ...Array.from({ length: 32 }, (_, i) => `pl${i + 1}`)]);
  parcaListeYaz();
}

const simge = (ad, sinif = '') => `<svg class="ik ${sinif}"><use href="#i-${ad}"/></svg>`;

// parcaAdi: gövdenin ağaçtaki adı (nesne / alt parça adı; birden çok gövdesi varsa "Gövde k")
function parcaAdi(i) {
  return durum.parcaAdlari?.[i] || `Parça ${i + 1}`;
}

// agacDugumleri: Model → Plaka → nesne (→ alt parça) → gövde ağacını kurar. Nesne yapısı
// sunucudan (3MF) gelir; plaka ataması kullanıcının yerleşimidir (parça başka plakaya taşınabilir).
// Düğüm: { anahtar, ad, simge, parcalar, cocuklar, plaka? } — yaprak: { anahtar, parca, ad }
function agacDugumleri() {
  const m = durum.model, p = m.parcalar;
  const adlar = p.map((_, i) => `Parça ${i + 1}`);
  const yaprak = (i, ad) => { adlar[i] = ad; return { anahtar: `p${i}`, parca: i, ad }; };
  const grup = (anahtar, ad, ikon, cocuklar, ek = {}) => ({ anahtar, ad, simge: ikon, cocuklar, parcalar: cocuklar.flatMap((c) => c.parca != null ? [c.parca] : c.parcalar), ...ek });
  const kume = (anahtar, ad, ikon, govdeler) => govdeler.length === 1
    ? yaprak(govdeler[0], ad)
    : grup(anahtar, ad, ikon, govdeler.map((g, k) => yaprak(g, `${ad} · gövde ${k + 1}`)));

  let nesneler;
  const a = m.agac;
  if (a?.nesneler?.length) {
    const nesneDugum = (n, ni) => {
      if (n.grup) return n.parcalar.length === 1 ? yaprak(n.parcalar[0], n.adlar?.[0] || n.ad)
        : grup(`n${ni}`, n.ad, 'kupler', n.parcalar.map((g, k) => yaprak(g, n.adlar?.[k] || `Parça ${g + 1}`)), { kullaniciGrubu: true });
      if (!n.altlar?.length) return kume(`n${ni}`, n.ad, 'kupler', n.parcalar);
      const cocuklar = [];
      if (n.parcalar.length) cocuklar.push(kume(`n${ni}g`, n.ad, 'kup', n.parcalar));
      n.altlar.forEach((alt, ai) => { if (alt.parcalar.length) cocuklar.push(kume(`n${ni}a${ai}`, alt.ad, 'kup', alt.parcalar)); });
      if (cocuklar.length > 1) return grup(`n${ni}`, n.ad, 'kupler', cocuklar);
      const c = cocuklar[0];
      return c.parca != null ? yaprak(c.parca, n.ad) : { ...c, ad: n.ad, anahtar: `n${ni}` };
    };
    nesneler = a.nesneler.filter((n) => n.parcalar.length || n.altlar?.some((x) => x.parcalar.length)).map(nesneDugum);
  } else {
    nesneler = p.map((_, i) => yaprak(i, `Parça ${i + 1}`));
  }
  durum.parcaAdlari = adlar;

  // Plakaya göre buda: düğümün yalnız o plakadaki gövdeleri kalır
  const buda = (d, k) => {
    if (d.parca != null) return durum.yerlesim[d.parca].plaka === k ? d : null;
    const c = d.cocuklar.map((x) => buda(x, k)).filter(Boolean);
    if (!c.length) return null;
    return grup(`${d.anahtar}@${k}`, d.ad, d.simge, c);
  };
  const plakalar = [];
  for (let k = 1; k <= durum.plakaSayisi; k++) {
    plakalar.push(grup(`pl${k}`, `Plaka ${k}`, 'izgara', nesneler.map((d) => buda(d, k)).filter(Boolean), { plaka: k }));
  }
  return grup('k', m.ad || 'Model', 'ac', plakalar);
}

function parcaListeYaz() {
  const p = durum.model?.parcalar || [];
  $('parcaBaslik').textContent = p.length ? `${p.length} gövde` : '';
  const ol = $('parcaListe');
  ol.innerHTML = '';
  if (!p.length || !durum.yerlesim) { ol.innerHTML = '<li class="agac-bos">Model yok</li>'; return; }
  const acik = durum.agacAcik || (durum.agacAcik = new Set(['k']));
  const kok = agacDugumleri();
  // Seçili gövdenin üst düğümleri açık olsun
  const yolBul = (d, yol, i) => {
    if (d.parca === i) return yol;
    for (const c of d.cocuklar || []) { const r = yolBul(c, [...yol, d.anahtar], i); if (r) return r; }
    return null;
  };
  // Seçim değiştiyse seçili gövdelerin üst düğümleri açılır (kullanıcının kapattıkları kapalı kalır)
  const secImza = [...durum.secim].join(',');
  if (secImza !== parcaListeYaz.secImza) {
    parcaListeYaz.secImza = secImza;
    for (const i of [...durum.secim].slice(0, 50)) for (const k of yolBul(kok, [], i) || []) acik.add(k);
  }

  const satir = (d, derinlik) => {
    const li = document.createElement('li');
    li.style.setProperty('--girinti', `${derinlik * 14}px`);
    const yaprakMi = d.parca != null;
    const govdeler = yaprakMi ? [d.parca] : d.parcalar;
    const gorunen = govdeler.filter((i) => durum.parcaGorunur[i]).length;
    const acikMi = acik.has(d.anahtar);
    const bos = !yaprakMi && !govdeler.length;
    li.classList.toggle('gizli', gorunen === 0 && !bos);
    li.classList.toggle('secili', yaprakMi ? durum.secim.has(d.parca) : (d.anahtar === 'k' && !durum.secim.size));
    let yan, rozet = '';
    if (yaprakMi) {
      const x = p[d.parca], y = durum.yerlesim[d.parca];
      yan = `${fmt(x.hacimMM3 / 1000, 1)} cm³`;
      const [a, b] = [x.min, x.max];
      li.title = `Parça ${x.no} · ${fmt(b[0] - a[0], 1)} × ${fmt(b[1] - a[1], 1)} × ${fmt(b[2] - a[2], 1)} mm · ${tamSayi(x.ucgenSayisi)} üçgen${x.kabukSayisi > 1 ? ` · ${x.kabukSayisi} kabuk` : ''}${y.sigmiyor ? ` · ${y.sigmiyor}` : ''}`;
      if (y.sigmiyor) rozet = ' <span class="rozet kotu" title="' + kacis(y.sigmiyor) + '">taşıyor</span>';
      else if (!x.kapali) rozet = ' <span class="rozet orta" title="Mesh kapalı değil">açık</span>';
    } else {
      yan = bos ? 'boş' : `${govdeler.length}`;
      if (d.plaka && kilitli(d.plaka)) rozet += ' <span class="rozet orta" title="Kilitli plaka">kilitli</span>';
      if (d.plaka && govdeler.some((i) => durum.yerlesim[i].sigmiyor && durum.parcaGorunur[i])) rozet = ' <span class="rozet kotu">taşan var</span>';
    }
    li.innerHTML =
      `<span class="ok ${yaprakMi || bos ? 'yok' : acikMi ? 'acik' : ''}">${yaprakMi || bos ? '' : simge('asagi')}</span>` +
      `${simge(yaprakMi ? 'kup' : d.simge)}<span class="ad">${kacis(d.ad)}${rozet}</span>` +
      `<span class="yan">${yan}</span>` +
      (bos ? '<span></span>' : `<button class="goz" title="Göster / gizle">${simge(gorunen ? 'goz' : 'goz-kapali')}</button>`);
    li.querySelector('.goz')?.addEventListener('click', (e) => {
      e.stopPropagation();
      const goster = gorunen === 0;
      kaydet(goster ? 'Göster' : 'Gizle');
      for (const i of govdeler) durum.parcaGorunur[i] = goster;
      parcaGorunurluk();
      gizlileriSecimdenCikar();
      parcaListeYaz();
    });
    li.querySelector('.ok').onclick = (e) => {
      if (yaprakMi || bos) return;
      e.stopPropagation();
      acikMi ? acik.delete(d.anahtar) : acik.add(d.anahtar);
      parcaListeYaz();
    };
    li.onclick = (e) => {
      const ek = e.ctrlKey || e.metaKey || e.shiftKey;
      if (yaprakMi) parcaSec(d.parca, ek ? 'ekle' : undefined);
      else if (ek && govdeler.length) secimAyarla([...durum.secim, ...govdeler.filter((i) => durum.parcaGorunur[i])]);
      else if (d.anahtar === 'k') parcaSec(-1);
      else if (!bos) { acikMi ? acik.delete(d.anahtar) : acik.add(d.anahtar); parcaListeYaz(); }
    };
    li.ondblclick = () => { if (yaprakMi) parcaOdaklan(d.parca); else if (d.plaka) plakaOdaklan(d.plaka); };
    li.oncontextmenu = (e) => {
      e.preventDefault();
      if (yaprakMi) { if (!durum.secim.has(d.parca)) parcaSec(d.parca); baglamMenuAc(e.clientX, e.clientY, { parca: d.parca }); }
      else grupMenuAc(e.clientX, e.clientY, d);
    };
    ol.appendChild(li);
    if (!yaprakMi && acikMi) for (const c of d.cocuklar) satir(c, derinlik + 1);
  };
  satir(kok, 0);
}

// grupMenuAc: ağaçtaki model / plaka / nesne düğümü için menü
function grupMenuAc(x, y, d) {
  const o = [{ baslik: d.ad, alt: d.parcalar.length ? `${d.parcalar.length} gövde` : 'boş plaka' }];
  const goster = (secim) => { kaydet('Yalnız bunları göster'); durum.parcaGorunur = durum.parcaGorunur.map((_, i) => secim.includes(i)); parcaGorunurluk(); parcaListeYaz(); };
  if (d.parcalar.length) {
    o.push({ ad: 'Bunları seç', simge: 'kupler', kisayol: d.anahtar === 'k' ? 'Ctrl+A' : undefined, eylem: () => secimAyarla(d.parcalar.filter((i) => durum.parcaGorunur[i])) });
    o.push({ ad: 'Yalnız bunları göster', simge: 'yalniz', eylem: () => goster(d.parcalar) });
    o.push({ ad: 'Gizle', simge: 'goz-kapali', eylem: () => { kaydet('Gizle'); for (const i of d.parcalar) durum.parcaGorunur[i] = false; parcaGorunurluk(); parcaListeYaz(); } });
  }
  if (durum.parcaGorunur.some((g) => !g)) o.push({ ad: 'Tümünü göster', simge: 'goz', kisayol: 'Alt+H', eylem: tumunuGoster });
  if (d.parcalar.length && !d.plaka && d.anahtar !== 'k') {
    o.push('-', { grup: 'Nesne' });
    o.push({ ad: 'Çoğalt', simge: 'kupler', kisayol: 'Ctrl+D', eylem: () => nesneIslem('cogalt', d.parcalar) });
    if (d.parcalar.length > 1) o.push({ ad: d.kullaniciGrubu ? 'Grubu çöz' : 'Gövdelere ayır', alt: 'Her gövde ayrı nesne olur', simge: 'kup', kisayol: 'Ctrl+Shift+G', eylem: () => grubuCoz(d.parcalar) });
    o.push({ ad: 'Yalnız bunu tut, gerisini sil', simge: 'yalniz', eylem: () => nesneIslem('tut', d.parcalar) });
    o.push({ ad: 'Sil', alt: 'Dosyaya dokunmaz · Ctrl+Z ile geri alınır', simge: 'carpi', kisayol: 'Del', tehlike: true, eylem: () => nesneIslem('sil', d.parcalar) });
  }
  if (d.plaka) {
    const k = d.plaka;
    o.push('-', { grup: `Plaka ${k}` });
    o.push({ ad: 'Bu plakayı otomatik diz', alt: 'Parçaları ortadan dizer; taşanlar yeni plakaya', simge: 'izgara', devre: kilitli(k), eylem: () => plakalaraSigdir(k) });
    o.push({ ad: kilitli(k) ? 'Plaka kilidini aç' : 'Plakayı kilitle', alt: kilitli(k) ? '' : 'Sığdırma, sürükleme ve döndürme dokunmaz', simge: kilitli(k) ? 'kilit-acik' : 'kilit', eylem: () => plakaKilitle(k) });
    o.push({ ad: 'Plakaya odaklan', simge: 'hedef', eylem: () => plakaOdaklan(k) });
    if (d.parcalar.length) o.push({ ad: `Plaka ${k} → dilimleyici (3MF)`, alt: 'Yerleşim + dayanım ayarları, dilimlemeye hazır', simge: 'indir', eylem: () => projeIndir(gorunenPlaka(k)) });
    if (d.parcalar.length) o.push({ ad: `Plaka ${k} → STL indir`, alt: 'Tabladaki yerleşimiyle, yalnız geometri', simge: 'kup', eylem: () => plakaStlIndir(k) });
    if (durum.plakaSayisi > 1) o.push({ ad: 'Plakayı sil', alt: d.parcalar.length ? 'Parçaları başka plakaya alınır' : '', simge: 'carpi', tehlike: true, devre: kilitli(k), eylem: () => plakaSil(k) });
  } else {
    o.push('-', { ad: 'Tüm plakalara sığdır', alt: `${fmt(durum.tabla.w, 0)} × ${fmt(durum.tabla.d, 0)} mm tablaya göre`, simge: 'izgara', kisayol: 'A', eylem: () => plakalaraSigdir() });
    o.push({ ad: 'Yeni boş plaka ekle', simge: 'arti', eylem: plakaEkle });
    o.push({ ad: 'Obje ekle…', alt: 'STL / 3MF / G-code sahneye eklenir', simge: 'ac', kisayol: 'Ctrl+I', eylem: () => $('ekleGirdi').click() });
  }
  menuGoster($('baglamMenu'), x, y, o);
}

function parcaGizle(i, gizle) {
  kaydet(gizle ? 'Gizle' : 'Göster');
  for (const j of [].concat(i)) durum.parcaGorunur[j] = !gizle;
  parcaListeYaz();
  parcaGorunurluk();
  gizlileriSecimdenCikar();
}

// gizlileriSecimdenCikar: gizlenen parçalar seçimde kalmaz
function gizlileriSecimdenCikar() {
  const s = [...durum.secim].filter((i) => durum.parcaGorunur[i]);
  if (s.length !== durum.secim.size) secimAyarla(s);
}

function yalnizGoster(i) {
  kaydet('Yalnız bunu göster');
  const l = [].concat(i);
  durum.parcaGorunur = durum.parcaGorunur.map((_, j) => l.includes(j));
  parcaListeYaz();
  parcaGorunurluk();
  gizlileriSecimdenCikar();
}

function tumunuGoster() {
  kaydet('Tümünü göster');
  durum.parcaGorunur = durum.parcaGorunur.map(() => true);
  parcaListeYaz();
  parcaGorunurluk();
}

function secimDurumYaz() {
  const p = durum.model?.parcalar?.[durum.seciliParca];
  const n = durum.secim.size;
  const hacim = () => [...durum.secim].reduce((t, i) => t + durum.model.parcalar[i].hacimMM3, 0);
  $('sbSecim').textContent = p ? `Seçili: ${parcaAdi(durum.seciliParca)} · ${fmt(p.hacimMM3 / 1000, 1)} cm³ · sürükle: taşı`
    : n > 1 ? `Seçili: ${n} parça · ${fmt(hacim() / 1000, 1)} cm³ · sürükle: hepsini taşı · Ctrl+tık: ekle/çıkar`
    : (durum.model?.parcalar?.length > 1 ? 'Seçim yok · Ctrl+A: tümünü seç' : '');
}

// parcaSec: parçayı seçer (i < 0: seçimi kaldır). mod 'ekle': Ctrl/Shift+tık gibi seçime
// ekler ya da çıkarır. Kamera yerinde kalır; seçili parçalar çerçevelenir.
// Baskı yönü, döndürme ve taşıma seçili parçalara; sunucu analizleri tek seçimde o parçaya uygulanır.
function parcaSec(i, mod) {
  if (mod === 'ekle' && i >= 0) {
    const s = new Set(durum.secim);
    s.has(i) ? s.delete(i) : s.add(i);
    secimAyarla([...s]);
  } else {
    secimAyarla(i >= 0 ? [i] : []);
  }
}

// secimAyarla: seçimi verilen parça listesi yapar
function secimAyarla(liste) {
  durum.secim = new Set(liste);
  durum.seciliParca = durum.secim.size === 1 ? liste.find((i) => durum.secim.has(i)) : -1;
  parcaListeYaz();
  secimDurumYaz();
  yonDurumYaz();
  plakaRenkleri();
  cokluIsaretTemizle();
  const p = durum.model?.parcalar?.[durum.seciliParca];
  if (p) {
    const [a, b] = [p.min, p.max];
    bolgeyeOdaklan({ merkez: [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2], min: a, max: b }, 0x3b9eff, false, durum.seciliParca);
  } else {
    isaretTemizle();
    // Çoklu seçim: her parçanın etrafında ince kutu
    for (const i of durum.secim) {
      const q = durum.model.parcalar[i];
      const pay = Math.max(Math.hypot(q.max[0] - q.min[0], q.max[1] - q.min[1], q.max[2] - q.min[2]) * 0.006, 0.3);
      const k = new THREE.Box3Helper(new THREE.Box3(v3(q.min).subScalar(pay), v3(q.max).addScalar(pay)), 0x3b9eff);
      k.material.depthTest = false;
      k.material.transparent = true;
      k.material.opacity = 0.75;
      k.renderOrder = 3;
      parcaGruplari[i].add(k);
      cokluIsaretler.push(k);
    }
  }
  yukAnaliziniTetikle();
}

let cokluIsaretler = [];
function cokluIsaretTemizle() {
  kirlet();
  for (const k of cokluIsaretler) { k.parent?.remove(k); k.geometry.dispose(); k.material.dispose(); }
  cokluIsaretler = [];
}

// secimOdaklan: seçili parçaların (yoksa sahnenin) tamamını kadraja alır
function secimOdaklan() {
  if (durum.secim.size <= 1) { parcaOdaklan(durum.seciliParca); return; }
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity, h = 0;
  for (const i of durum.secim) {
    const y = durum.yerlesim[i];
    x0 = Math.min(x0, y.x - y.kutu.w / 2); x1 = Math.max(x1, y.x + y.kutu.w / 2);
    y0 = Math.min(y0, y.y - y.kutu.d / 2); y1 = Math.max(y1, y.y + y.kutu.d / 2);
    h = Math.max(h, y.kutu.h);
  }
  const boy = Math.hypot(x1 - x0, y1 - y0, h);
  const hedef = new THREE.Vector3((x0 + x1) / 2, (y0 + y1) / 2, h / 2);
  const yon = kamera.position.clone().sub(kontrol.target).normalize();
  kontrol.target.copy(hedef);
  kamera.position.copy(hedef).addScaledVector(yon, Math.max(boy * 1.6, 20));
  kirlet();
}

function parcaGorunurluk() {
  kirlet();
  parcaGruplari.forEach((g, i) => { g.visible = durum.parcaGorunur[i] !== false && !durum.bekleyenGizli.has(i); });
  tablaGuncelle();
}
// Model Bilgi ve Parçalar Bitir

// === Baskı Yönü Başla ===
// Hedef: seçili parça; seçim yoksa görünen tüm parçalar (her biri kendi yerinde döner)
const hedefParcalar = () => durum.secim.size ? [...durum.secim] : durum.parcaGorunur.map((g, i) => (g ? i : -1)).filter((i) => i >= 0);

function yonDurumYaz() {
  if (!durum.yerlesim) return;
  const i = durum.secim.size ? hedefParcalar()[0] : Math.max(0, durum.parcaGorunur.indexOf(true));
  const u = durum.yerlesim[i].yon;
  durum.baskiYonu = u;
  const ayni = hedefParcalar().every((j) => {
    const w = durum.yerlesim[j].yon;
    return w[0] * u[0] + w[1] * u[1] + w[2] * u[2] > 0.9999;
  });
  $('yonMetin').textContent = ayni ? `${yonAdi(u)}${u[2] > 0.9999 ? ' · varsayılan' : ''}` : 'parçaya göre değişir';
}

// yonUygula: katman normali u'yu hedef parçalarda +Z'ye çevirir ve tablaya oturtur.
function yonUygula(u, kameraYenile = true, hedef = hedefParcalar()) {
  hedef = hareketli(hedef);
  if (!hedef.length) { bilgiGoster('Parçalar kilitli plakada; önce plaka kilidini açın.'); return; }
  kaydet('Baskı yönü');
  const l = Math.hypot(...u) || 1;
  u = u.map((x) => x / l);
  const q = new THREE.Quaternion().setFromUnitVectors(v3(u), Z);
  for (const i of hedef) durum.yerlesim[i].q.copy(q);
  yonSonrasi(hedef, kameraYenile);
}

function yonSonrasi(hedef, kameraYenile) {
  parcalariYerlestir(hedef);
  yonDurumYaz();
  if (durum.renkModu === 'sarkma') renkle();
  if (kameraYenile) {
    if (durum.seciliParca >= 0) parcaOdaklan(durum.seciliParca);
    else kameraSifirla();
  }
  yukAnaliziniTetikle();
}

// dondur90: hedef parçaları sahne ekseni etrafında 90° çevirir
function dondur90(eksenAd) {
  const eksen = eksenAd === 'x' ? new THREE.Vector3(1, 0, 0) : eksenAd === 'y' ? new THREE.Vector3(0, 1, 0) : Z;
  const r = new THREE.Quaternion().setFromAxisAngle(eksen, Math.PI / 2);
  const hedef = hareketli(hedefParcalar());
  if (!hedef.length) { bilgiGoster('Parçalar kilitli plakada; önce plaka kilidini açın.'); return; }
  kaydet('Döndür');
  for (const i of hedef) durum.yerlesim[i].q.premultiply(r);
  durum.yonAday = null;
  yonSonrasi(hedef, false);
}

$('kartYon').addEventListener('click', (e) => {
  const b = e.target.closest('[data-dondur]');
  if (b && durum.model) dondur90(b.dataset.dondur);
});
$('yonSifirla').addEventListener('click', () => { durum.yonAday = null; yonUygula([0, 0, 1]); });
$('tablayaYatir').addEventListener('click', () => secimBaslat('tabla'));

async function yonOner() {
  if (!durum.model) return;
  sekmeAc('baski');
  const b = $('yonOner');
  b.disabled = true;
  const bitir = isBaslat('Baskı yönü adayları puanlanıyor…');
  try {
    const onceki = durum.baskiYonu.slice();
    const j = await jsonAl(`/api/model/${durum.model.id}/yon-oneri`, ortakIstek(true));
    durum.yonOnerileri = j.enIyi || [];
    yonListeYaz();
    const en = durum.yonOnerileri[0];
    if (!en) return;
    // En iyi yön doğrudan uygulanır; listeden diğerleri seçilebilir
    const ayni = en.yon[0] * onceki[0] + en.yon[1] * onceki[1] + en.yon[2] * onceki[2] > 0.995;
    durum.yonAday = en;
    yonUygula(en.yon);
    $('yonListe').firstElementChild?.classList.add('secili');
    const kim = durum.seciliParca >= 0 ? `Parça ${durum.seciliParca + 1}` : durum.secim.size ? `${durum.secim.size} parça` : 'tüm plaka';
    const neden = [];
    if (durum.yukler.some((y) => y.kirik)) neden.push(`kırılma ekseni katmanlara ${en.kirik < 0.05 ? 'paralel: katman ayrılması önlendi' : 'kısmen dik (' + fmt(en.kirik * 100, 0) + '% pay)'}`);
    else if (durum.yukler.length) neden.push(`yük ekseni katmanlara ${en.yuk < 0.05 ? 'paralel (iyi)' : 'kısmen dik'}`);
    if (en.kose > 0.01) neden.push(`iç köşe cezası ${fmt(en.kose, 2)}`);
    neden.push(`destek ${fmt(en.destekAlanMM2, 0)} mm²`, `tabla teması ${fmt(en.tabanAlanMM2, 0)} mm²`);
    bilgiGoster(ayni
      ? `Mevcut yön zaten en iyisi (${kim}, ${j.adaySayisi} aday). ${durum.yukler.length ? '' : 'Kırılan yeri işaretlerseniz öneri ona göre değişir.'}`
      : `${kim} için yeni yön: ${yonAdi(en.yon)} — ${neden.join(', ')}.`);
  } catch (err) {
    hataGoster(`Yön önerisi: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
}

$('yonOner').addEventListener('click', yonOner);

function yonListeYaz() {
  const ol = $('yonListe');
  ol.innerHTML = '';
  $('yonBaslik').hidden = !durum.yonOnerileri.length;
  durum.yonOnerileri.forEach((a, i) => {
    const li = document.createElement('li');
    const bil = [];
    if (a.yuk > 0.01) bil.push(`yük ${fmt(a.yuk, 2)}`);
    if (a.kose > 0.01) bil.push(`köşe ${fmt(a.kose, 2)}`);
    if (a.ince > 0.01) bil.push(`ince ${fmt(a.ince, 2)}`);
    bil.push(`destek ${fmt(a.destekAlanMM2, 0)} mm²`);
    li.innerHTML = `<span class="no">${i + 1}</span><span class="ana">${yonAdi(a.yon)} <span class="yan">· ${fmt(a.yukseklikMM, 0)} mm</span></span>` +
      `<span class="yan">skor ${fmt(a.skor, 2)}</span><span></span><span class="yan" style="grid-column: 2 / 4; text-align:left">${bil.join(' · ')}</span>`;
    li.onclick = () => { listeSec(ol, li); durum.yonAday = a; yonUygula(a.yon); };
    ol.appendChild(li);
  });
}
// Baskı Yönü Bitir

// === Isı Haritası Renklendirme Başla ===
// Renk durakları eşiğin katı cinsinden; CSS'teki .lejant-serit ile aynı.
const DURAKLAR = [
  [0, [0x7f, 0x1d, 0x1d]],
  [1, [0xef, 0x44, 0x44]],
  [1, [0xf9, 0x73, 0x16]],
  [1.5, [0xfa, 0xcc, 0x15]],
  [2, [0x22, 0xc5, 0x5e]],
  [4, [0x0e, 0xa5, 0xe9]],
];
const DUZ_RENK = [0xb9, 0xc2, 0xcf];
const GRI = [0x6b, 0x72, 0x80];
const SARKMA = [0xd9, 0x46, 0xef];
const TABAN = [0x3b, 0x82, 0xf6];

function renkBul(v, esik, cikti) {
  if (v < 0) { cikti[0] = GRI[0]; cikti[1] = GRI[1]; cikti[2] = GRI[2]; return; }
  const x = v / esik;
  if (x < 1) {
    const a = DURAKLAR[0][1], b = DURAKLAR[1][1];
    for (let i = 0; i < 3; i++) cikti[i] = a[i] + (b[i] - a[i]) * x;
    return;
  }
  for (let k = 2; k < DURAKLAR.length - 1; k++) {
    const [x0, a] = DURAKLAR[k], [x1, b] = DURAKLAR[k + 1];
    if (x <= x1) {
      const s = (x - x0) / (x1 - x0);
      for (let i = 0; i < 3; i++) cikti[i] = a[i] + (b[i] - a[i]) * s;
      return;
    }
  }
  const son = DURAKLAR[DURAKLAR.length - 1][1];
  cikti[0] = son[0]; cikti[1] = son[1]; cikti[2] = son[2];
}

// Three.js vertex renklerini doğrusal (linear) uzayda bekler; sRGB baytları çevrilir.
const DOGRUSAL = Float32Array.from({ length: 256 }, (_, i) => new THREE.Color().setRGB(i / 255, 0, 0, THREE.SRGBColorSpace).r);
const dogrusal = (x) => DOGRUSAL[Math.max(0, Math.min(255, Math.round(x)))];

function renkle() {
  kirlet();
  if (!parcaMeshleri.length) return;
  const d = durum.renkDizi;
  const k = durum.kalinlik;
  const tmp = [0, 0, 0];
  const mod = durum.renkModu === 'kalinlik' && !k ? 'duz' : durum.renkModu;

  // Sarkma modu: n·u < -cos(45°) destek ister; tabla üstündekiler mavi.
  // Her parçanın kendi baskı yönü (u) ve en alt yüksekliği (hmin) vardır.
  let yonler, hmin, esikCos, tol;
  if (mod === 'sarkma') {
    yonler = durum.yerlesim.map((y) => y.yon);
    hmin = new Float64Array(yonler.length).fill(Infinity);
    const p = durum.tepeKonum, tp = durum.tepeParca;
    for (let v = 0, i = 0; i < p.length; v++, i += 3) {
      const u = yonler[tp[v]], h = p[i] * u[0] + p[i + 1] * u[1] + p[i + 2] * u[2];
      if (h < hmin[tp[v]]) hmin[tp[v]] = h;
    }
    esikCos = Math.cos(Math.PI / 4);
    tol = Math.max(0.05, kosegen(true) * 1e-4);
  }
  const n = durum.normaller, P = durum.pozisyon, up = durum.ucgenParca;
  for (let t = 0; t < durum.ucgenSayisi; t++) {
    let c = DUZ_RENK;
    if (mod === 'kalinlik') { renkBul(k[t], durum.esik, tmp); c = tmp; }
    else if (mod === 'sarkma') {
      const u = yonler[up[t]];
      const nd = n[t * 3] * u[0] + n[t * 3 + 1] * u[1] + n[t * 3 + 2] * u[2];
      if (nd < -esikCos) {
        const o = t * 9;
        const h = ((P[o] + P[o + 3] + P[o + 6]) * u[0] + (P[o + 1] + P[o + 4] + P[o + 7]) * u[1] + (P[o + 2] + P[o + 5] + P[o + 8]) * u[2]) / 3;
        c = nd < -0.999 && h - hmin[up[t]] < tol ? TABAN : SARKMA;
      }
    }
    const o = t * 9, r = dogrusal(c[0]), g = dogrusal(c[1]), b = dogrusal(c[2]);
    d[o] = d[o + 3] = d[o + 6] = r;
    d[o + 1] = d[o + 4] = d[o + 7] = g;
    d[o + 2] = d[o + 5] = d[o + 8] = b;
  }
  for (const m of parcaMeshleri) m.geometry.attributes.color.needsUpdate = true;
  if (k) kalinlikOzetYaz();
}

function lejantYaz() {
  const e = durum.esik;
  const etiketler = [[0, '0'], [25, fmt(e, 1)], [37.5, fmt(e * 1.5, 1)], [50, fmt(e * 2, 1)], [100, `≥${fmt(e * 4, 1)} mm`]];
  $('lejantEtiket').innerHTML = etiketler.map(([p, m]) => `<span style="left:${p}%">${m}</span>`).join('');
  $('lejant').hidden = durum.renkModu !== 'kalinlik';
}
// Isı Haritası Renklendirme Bitir

// === Kalınlık Analizi Başla ===
$('kalinlikDugme').addEventListener('click', kalinlikCalistir);

function kalinlikCalistir() {
  if (!durum.model) return;
  if (durum.akis) durum.akis.close();
  const id = durum.model.id;
  $('kalinlikDugme').disabled = true;
  $('kalinlikIlerleme').hidden = false;
  $('kalinlikCubuk').style.width = '0%';
  $('kalinlikMetin').textContent = 'Başlatılıyor…';
  const bas = performance.now();
  $('ozetKalinlik').textContent = 'ölçülüyor…';
  kalinlikCalistir.bitir?.();
  const isBitir = isBaslat('Duvar kalınlığı ölçülüyor…');
  kalinlikCalistir.bitir = isBitir;

  const es = new EventSource(`/api/model/${id}/kalinlik`);
  durum.akis = es;
  let bitti = false;
  es.addEventListener('ilerleme', (e) => {
    const v = JSON.parse(e.data);
    $('kalinlikCubuk').style.width = `${Math.round(v.oran * 100)}%`;
    $('kalinlikMetin').textContent = `${v.asama} · %${Math.round(v.oran * 100)}`;
    isGuncelle(`Duvar kalınlığı: ${v.asama} %${Math.round(v.oran * 100)}`);
  });
  es.addEventListener('bitti', async (e) => {
    bitti = true;
    isBitir();
    es.close();
    durum.akis = null;
    const v = JSON.parse(e.data);
    if (durum.model?.id !== id) return;
    try {
      const r = await fetch(`/api/model/${id}/kalinlik/veri`);
      if (!r.ok) throw new Error('veri alınamadı');
      durum.kalinlik = new Float32Array(await r.arrayBuffer());
      durum.analizBilgi = v;
      $('kalinlikIlerleme').hidden = true;
      $('kalinlikMetin').textContent = '';
      $('kalinlikDugme').title = `Son ölçüm: BVH ${v.bvhMs} ms + ışın ${v.isinMs} ms · toplam ${Math.round(performance.now() - bas)} ms`;
      lejantYaz();
      renkle();
      inceBolgeleriGetir();
      yukAnaliziniTetikle();
    } catch (err) {
      hataGoster(`Kalınlık verisi alınamadı: ${err.message}`);
    } finally {
      $('kalinlikDugme').disabled = false;
    }
  });
  es.addEventListener('hata', (e) => {
    bitti = true;
    isBitir();
    $('ozetKalinlik').textContent = 'hata';
    es.close();
    durum.akis = null;
    $('kalinlikDugme').disabled = false;
    hataGoster(`Analiz hatası: ${JSON.parse(e.data).mesaj}`);
  });
  es.onerror = () => {
    if (bitti) return;
    isBitir();
    es.close();
    durum.akis = null;
    $('kalinlikDugme').disabled = false;
    $('kalinlikMetin').textContent = 'Bağlantı kesildi.';
  };
}

function kalinlikOzetYaz() {
  const k = durum.kalinlik, a = durum.alanlar, e = durum.esik;
  let toplam = 0, ince = 0, olcmeyen = 0;
  for (let t = 0; t < k.length; t++) {
    if (k[t] === -2) continue; // iç yüz (gömülü / çakışan gövde)
    toplam += a[t];
    if (k[t] < 0) olcmeyen++;
    else if (k[t] < e) ince += a[t];
  }
  const v = durum.analizBilgi || {};
  const oran = toplam > 0 ? (ince / toplam) * 100 : 0;
  durum.inceOran = oran;
  analizRozeti();
  const satirlar = [
    ['En ince', `${fmt(v.minMM ?? 0)} mm`],
    ['Ortalama (alan ağırlıklı)', `${fmt(v.ortalamaMM ?? 0)} mm`],
    [`< ${fmt(e, 1)} mm alan`, `<span class="${oran > 0 ? 'kirmizi-metin' : ''}">${fmt(ince / 100, 2)} cm² (%${fmt(oran, 1)})</span>`],
    ['Ölçülemeyen üçgen', tamSayi(olcmeyen)],
  ];
  const dl = $('kalinlikOzet');
  dl.innerHTML = satirlar.map(([x, y]) => `<dt>${x}</dt><dd>${y}</dd>`).join('');
  dl.hidden = false;
  $('ozetKalinlik').innerHTML = oran > 0.05
    ? `<span class="kirmizi-metin">%${fmt(oran, 1)} ince</span> · min ${fmt(v.minMM ?? 0)} mm`
    : `<span class="iyi-metin">yeterli</span> · min ${fmt(v.minMM ?? 0)} mm`;
}

const inceBolgeleriGetir = geciktir(async () => {
  if (!durum.model || !durum.kalinlik) return;
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/kalinlik/bolgeler?esik=${durum.esik}`);
    $('inceBaslik').hidden = false;
    $('inceBaslik').textContent = `İnce bölgeler · ${tamSayi(j.toplam)}`;
    durum.inceBolgeler = j.bolgeler || [];
    durum.inceToplam = j.toplam;
    analizRozeti();
    durum.seciliInce = -1;
    $('kalinlastirSecili').disabled = true;
    $('kalinlastirTumu').disabled = !j.toplam;
    const ol = $('inceListe');
    if (!j.bolgeler?.length) {
      ol.innerHTML = `<li class="bos">${fmt(durum.esik, 1)} mm altında bölge yok.</li>`;
      return;
    }
    ol.innerHTML = '';
    j.bolgeler.forEach((b, i) => {
      const li = document.createElement('li');
      li.innerHTML = `<span class="no">${i + 1}</span><span class="ana">min ${fmt(b.minMM)} mm</span><span class="yan">${fmt(b.alanMM2, 1)} mm²</span>`;
      li.onclick = () => inceSec(i);
      ol.appendChild(li);
    });
  } catch (err) {
    hataGoster(err.message);
  }
}, 250);

function inceSec(i, odaklan = true) {
  const b = durum.inceBolgeler?.[i];
  if (!b) return;
  const ol = $('inceListe');
  if (ol.children[i]) { listeSec(ol, ol.children[i]); ol.children[i].scrollIntoView({ block: 'nearest' }); }
  durum.seciliInce = i;
  $('kalinlastirSecili').disabled = false;
  if (odaklan) bolgeyeOdaklan(b, 0xef4444);
}

function analizRozeti() {
  // Sayı yerine anlam: yüzeyin %1'inden fazlası inceyse kırmızı, yalnız köşe varsa sarı
  const o = durum.inceOran || 0;
  rozetYaz('rozetAnaliz', o > 1 ? '!' : durum.koseToplam ? '!' : '', o > 1 ? '' : 'uyari');
}
// Kalınlık Analizi Bitir

// === Eşik Kontrolleri Başla ===
function esikAyarla(v) {
  v = Math.max(0.1, Math.min(50, Number(v) || 1.6));
  durum.esik = v;
  $('esikAralik').value = v;
  $('esikSayi').value = v;
  $('hedefKalinlik').value = v;
  if (durum.kalinlik) { lejantYaz(); renkle(); inceBolgeleriGetir(); }
  yukAnaliziniTetikle();
}
$('esikAralik').addEventListener('input', (e) => esikAyarla(e.target.value));

// esikOnerisi: bir duvarın dayanıklı sayılması için iki yandan en az 2'şer çevre (4 çizgi) sığmalı.
// Çizgi genişliği dilimleyici ayarından (iç duvar çizgisi, yoksa nozul × 1,125); ayar yoksa 0,45 mm.
function esikOnerisi() {
  const o = durum.profilOzet || {};
  const sayi = (k) => parseFloat(String(o[k] ?? '').split(/[,;]/)[0]);
  const nozul = sayi('nozzle_diameter') || 0.4;
  const w = sayi('inner_wall_line_width') || sayi('line_width') || nozul * 1.125;
  return { mm: Math.round(4 * w * 10) / 10, nozul, w };
}
function esikOneriYaz() {
  const r = esikOnerisi();
  $('esikOneriMetin').textContent = `${fmt(r.nozul, 1)} mm nozul, ${fmt(r.w, 2)} mm çizgi: iki yandan 2'şer çevre ≈ ${fmt(r.mm, 1)} mm`;
  $('esikOneri').textContent = `Öneriye çek (${fmt(r.mm, 1)} mm)`;
}
$('esikOneri').addEventListener('click', () => { const r = esikOnerisi(); esikAyarla(r.mm); bilgiGoster(`Asgari duvar ${fmt(r.mm, 1)} mm: bundan ince yerler kırmızı görünür.`); });
esikOneriYaz();
$('esikSayi').addEventListener('change', (e) => esikAyarla(e.target.value));

function aciAyarla(v) {
  v = Math.max(1, Math.min(179, Number(v) || 150));
  durum.aci = v;
  $('aciAralik').value = v;
  $('aciSayi').value = v;
  koseleriGetir();
}
$('aciAralik').addEventListener('input', (e) => aciAyarla(e.target.value));
$('aciSayi').addEventListener('change', (e) => aciAyarla(e.target.value));
// Eşik Kontrolleri Bitir

// === Keskin İç Köşeler Başla ===
const koseleriGetir = geciktir(async () => {
  if (!durum.model) return;
  const id = durum.model.id;
  try {
    const j = await jsonAl(`/api/model/${id}/koseler?aci=${durum.aci}`);
    if (durum.model?.id !== id) return;
    koseCiz(j);
    const dl = $('koseOzet');
    dl.innerHTML = [
      ['Kenar', tamSayi(j.acilar.length) + (j.kesildi ? '+' : '')],
      ['Toplam uzunluk', `${fmt(j.uzunlukMM, 1)} mm`],
      ['Bölge', tamSayi(j.toplamBolge)],
    ].map(([a, b]) => `<dt>${a}</dt><dd>${b}</dd>`).join('');
    dl.hidden = false;
    durum.koseToplam = j.toplamBolge;
    analizRozeti();
    $('ozetKose').textContent = j.toplamBolge ? `${tamSayi(j.toplamBolge)} bölge · ${fmt(j.uzunlukMM, 0)} mm` : 'yok';
    durum.seciliKose = -1;
    $('takviyeSecili').disabled = true;
    $('takviyeTumu').disabled = !j.toplamBolge;
    const ol = $('koseListe');
    if (!j.bolgeler?.length) {
      ol.innerHTML = `<li class="bos">${durum.aci}° ve altında iç köşe yok.</li>`;
      return;
    }
    ol.innerHTML = '';
    j.bolgeler.forEach((b, i) => {
      const li = document.createElement('li');
      li.innerHTML = `<span class="no">${i + 1}</span><span class="ana">${fmt(b.minAci, 0)}°</span><span class="yan">${fmt(b.uzunlukMM, 1)} mm · ${b.kenarSayisi} kenar</span>`;
      li.onclick = () => koseSec(i);
      ol.appendChild(li);
    });
  } catch (err) {
    hataGoster(`İç köşe analizi: ${err.message}`);
  }
}, 200);

function koseSec(i, odaklan = true) {
  const b = durum.koseVeri?.bolgeler?.[i];
  if (!b) return;
  const ol = $('koseListe');
  if (ol.children[i]) { listeSec(ol, ol.children[i]); ol.children[i].scrollIntoView({ block: 'nearest' }); }
  durum.seciliKose = i;
  $('takviyeSecili').disabled = false;
  if (odaklan) bolgeyeOdaklan(b, 0xf97316);
}

function koseCiz(j) {
  kirlet();
  for (const c of koseCizgileri) { c.parent?.remove(c); c.geometry.dispose(); c.material.dispose(); }
  koseCizgileri = [];
  durum.koseVeri = j;
  const n = j.acilar.length;
  if (!n || !parcaGruplari.length) return;
  const p = durum.tepeKonum, tp = durum.tepeParca;
  // Kenarlar parçalarına göre ayrılır: her parçanın çizgisi kendi grubunda döner/taşınır
  const kovalar = new Map();
  const keskin = new THREE.Color(0xff2d55), yumusak = new THREE.Color(0xffb020), c = new THREE.Color();
  for (let i = 0; i < n; i++) {
    const va = j.kenarlar[i * 2], vb = j.kenarlar[i * 2 + 1];
    const pi = tp[va];
    let k = kovalar.get(pi);
    if (!k) kovalar.set(pi, (k = { poz: [], renk: [] }));
    const a = va * 3, b = vb * 3;
    k.poz.push(p[a], p[a + 1], p[a + 2], p[b], p[b + 1], p[b + 2]);
    const s = Math.max(0, Math.min(1, (j.acilar[i] - 90) / Math.max(1, durum.aci - 90)));
    c.copy(keskin).lerp(yumusak, s);
    k.renk.push(c.r, c.g, c.b, c.r, c.g, c.b);
  }
  for (const [pi, k] of kovalar) {
    const geo = new THREE.BufferGeometry();
    geo.setAttribute('position', new THREE.Float32BufferAttribute(k.poz, 3));
    geo.setAttribute('color', new THREE.Float32BufferAttribute(k.renk, 3));
    const cizgi = new THREE.LineSegments(geo, new THREE.LineBasicMaterial({ vertexColors: true }));
    cizgi.visible = $('koseGoster').checked;
    cizgi.renderOrder = 2;
    parcaGruplari[pi]?.add(cizgi);
    koseCizgileri.push(cizgi);
  }
}
// Keskin İç Köşeler Bitir

// === Bölgeye Odaklanma Başla ===
function listeSec(ol, li) {
  for (const x of ol.children) x.classList.remove('secili');
  li.classList.add('secili');
}

function isaretTemizle() {
  kirlet();
  if (!durum.seciliIsaret) return;
  durum.seciliIsaret.parent?.remove(durum.seciliIsaret);
  durum.seciliIsaret.geometry.dispose();
  durum.seciliIsaret.material.dispose();
  durum.seciliIsaret = null;
}

// bolgeyeOdaklan: bölgenin etrafına ince bir sınır kutusu çizer ve kamerayı oraya yaklaştırır.
// parcaBul: model koordinatındaki noktayı içeren (en küçük) parça
function parcaBul(nokta) {
  const p = durum.model?.parcalar || [];
  let en = 0, enH = Infinity;
  p.forEach((x, i) => {
    const pay = 0.5;
    for (let k = 0; k < 3; k++) if (nokta[k] < x.min[k] - pay || nokta[k] > x.max[k] + pay) return;
    const h = (x.max[0] - x.min[0]) * (x.max[1] - x.min[1]) * (x.max[2] - x.min[2]);
    if (h < enH) { enH = h; en = i; }
  });
  return en;
}

function bolgeyeOdaklan(b, renk, tasi = true, parca = parcaBul(b.merkez)) {
  kirlet();
  isaretTemizle();
  const grp = parcaGruplari[parca] || modelGrup;
  const pay = Math.max(kosegen() * 0.006, 0.3);
  const kutu = new THREE.Box3(v3(b.min).subScalar(pay), v3(b.max).addScalar(pay));
  const isaret = new THREE.Box3Helper(kutu, renk);
  isaret.material.depthTest = false;
  isaret.material.transparent = true;
  isaret.material.opacity = 0.9;
  isaret.renderOrder = 3;
  grp.add(isaret);
  durum.seciliIsaret = isaret;
  if (!tasi) return;

  // Kamerayı bölgeye yaklaştır (bakış yönünü koru)
  const boyut = kutu.getSize(new THREE.Vector3()).length();
  grp.updateMatrixWorld(true);
  const hedef = grp.localToWorld(v3(b.merkez));
  const yon = kamera.position.clone().sub(kontrol.target).normalize();
  const mesafe = Math.max(boyut * 2.2, kosegen() * 0.12);
  kontrol.target.copy(hedef);
  kamera.position.copy(hedef).addScaledVector(yon, mesafe);
}
// Bölgeye Odaklanma Bitir

// === Seçim Modları ve Tıklama Başla ===
const isinci = new THREE.Raycaster();
let basmaKonum = null;

function secimBaslat(mod) {
  if (!durum.model) return;
  durum.secMod = mod;
  const metin = {
    tabla: 'Tablaya oturacak yüzeye tıklayın',
    yukUc: 'Yükün uygulandığı noktaya (ör. klips ucu) tıklayın',
    yukKok: 'Çıkıntının köküne (gövdeye bağlandığı yer) tıklayın — kiriş hesabı için',
    kirikKok: 'Parçanın koptuğu / çatladığı yere bir kez tıklayın',
    kirikUc: 'İşaretlendi ✓ — İstersen kopan parçanın en uç noktasına da tıkla (kuvvetin yönünü anlarız). Bilmiyorsan "Atla" de',
  }[mod];
  $('secimMetin').textContent = metin;
  $('secimAtla').hidden = mod !== 'yukKok' && mod !== 'kirikUc';
  $('secimCubugu').hidden = false;
  $('tablayaYatir').classList.toggle('aktif', mod === 'tabla');
  tuval.style.cursor = 'crosshair';
}

function secimBitir() {
  durum.secMod = null;
  $('secimCubugu').hidden = true;
  $('tablayaYatir').classList.remove('aktif');
  tuval.style.cursor = '';
}

$('secimIptal').addEventListener('click', () => { durum.bekleyenYuk = null; secimBitir(); yukleriCiz(); });
$('secimAtla').addEventListener('click', () => {
  const y = durum.bekleyenYuk;
  if (y?.kirik && !y.uc) {
    // Uç verilmedi: kopan parça yüzeyin dışına doğru ~8 mm kabul edilir
    y.uc = y.kok.map((v, k) => v + y.yuzeyN[k] * 8);
    yukTamamla(y);
    bilgiGoster('Kırılma yeri eklendi. Yön önerisi, güçlendirme ve 3MF aktarma artık bu noktayı dikkate alır.');
  } else if (y) yukTamamla(y);
  secimBitir();
});
window.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape') return;
  menuKapat();
  if (durum.secMod) { durum.bekleyenYuk = null; secimBitir(); yukleriCiz(); }
  for (const p of ['otomatikPencere', 'malzemePencere', 'kisayolPencere', 'projePencere', 'boyutPencere']) $(p).hidden = true;
  if (!$('onayPencere').hidden) $('onayHayir').click();
});

// GPU ile seçim: imlecin altındaki tek piksel, her üçgenin numarasını renk olarak
// yazan bir malzemeyle 1×1 hedefe çizilir ve okunur. Milyonlarca üçgende JS ışın
// taramasının (yüzlerce ms) yerine birkaç ms sürer. Tam nokta, bulunan üçgenle ışının kesişimidir.
const secimHedef = new THREE.WebGLRenderTarget(1, 1);
const secimPiksel = new Uint8Array(4);
function secimMalzemesi(bas) {
  return new THREE.ShaderMaterial({
    // glslVersion verilmez: Three.js WebGL2'de zaten '#version 300 es' ekler ve çıktıyı
    // (pc_fragColor ← gl_FragColor) yalnız bu durumda tanımlar. GLSL3 verilirse çıktı tanımsız kalır.
    side: THREE.DoubleSide,
    uniforms: { uBas: { value: bas } },
    vertexShader: `uniform int uBas;
flat out int vNo;
void main() {
  vNo = gl_VertexID / 3 + uBas;
  gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
}`,
    fragmentShader: `flat in int vNo;
void main() {
  int i = vNo + 1;
  gl_FragColor = vec4(float(i & 255), float((i >> 8) & 255), float((i >> 16) & 255), 255.0) / 255.0;
}`,
  });
}

function gpuSec(e) {
  if (!parcaMeshleri.length) return -1;
  const r = tuval.getBoundingClientRect();
  const x = e.clientX - r.left, y = e.clientY - r.top;
  if (x < 0 || y < 0 || x >= r.width || y >= r.height) return -1;
  const eski = parcaMeshleri.map((m) => m.material);
  for (const m of parcaMeshleri) m.material = m.userData.secim || (m.userData.secim = secimMalzemesi(durum.model.parcalar[m.userData.parca].bas));
  const gizlenen = [];
  for (const o of [plakaGrup, ...koseCizgileri, ...yukNesneleri, durum.seciliIsaret, ...cokluIsaretler]) if (o?.visible) { o.visible = false; gizlenen.push(o); }
  const renkEski = renderer.getClearColor(new THREE.Color()), alfaEski = renderer.getClearAlpha();
  kamera.setViewOffset(r.width, r.height, x, y, 1, 1);
  renderer.setRenderTarget(secimHedef);
  renderer.setClearColor(0x000000, 0);
  renderer.clear();
  renderer.render(sahne, kamera);
  renderer.readRenderTargetPixels(secimHedef, 0, 0, 1, 1, secimPiksel);
  renderer.setRenderTarget(null);
  renderer.setClearColor(renkEski, alfaEski);
  kamera.clearViewOffset();
  parcaMeshleri.forEach((m, i) => { m.material = eski[i]; });
  for (const o of gizlenen) o.visible = true;
  kirlet();
  return secimPiksel[0] + secimPiksel[1] * 256 + secimPiksel[2] * 65536 - 1;
}

function modelIsin(e) {
  const t = gpuSec(e);
  if (t < 0 || t >= durum.ucgenSayisi) return null;
  const pi = durum.ucgenParca[t];
  if (durum.parcaGorunur[pi] === false || durum.bekleyenGizli.has(pi)) return null;
  const r = tuval.getBoundingClientRect();
  isinci.setFromCamera(new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1), kamera);
  const grp = parcaGruplari[pi];
  grp.updateMatrixWorld(true);
  const P = durum.pozisyon, o = t * 9;
  const a = new THREE.Vector3(P[o], P[o + 1], P[o + 2]).applyMatrix4(grp.matrixWorld);
  const b = new THREE.Vector3(P[o + 3], P[o + 4], P[o + 5]).applyMatrix4(grp.matrixWorld);
  const c = new THREE.Vector3(P[o + 6], P[o + 7], P[o + 8]).applyMatrix4(grp.matrixWorld);
  const point = new THREE.Vector3();
  if (!isinci.ray.intersectTriangle(a, b, c, false, point)) {
    // Kenar üstünde sayısal kaçırma: üçgen merkezine en yakın ışın noktası
    isinci.ray.closestPointToPoint(a.clone().add(b).add(c).divideScalar(3), point);
  }
  return { point, faceIndex: t, object: parcaMeshleri[pi] };
}

// isabetBilgi: ışın isabetinden üçgen, model koordinatında nokta, normal ve parça
function isabetBilgi(isabet) {
  const t = isabet.faceIndex;
  const grp = parcaGruplari[durum.ucgenParca[t]];
  grp.updateMatrixWorld(true);
  const y = grp.worldToLocal(isabet.point.clone());
  return {
    t,
    nokta: [y.x, y.y, y.z],
    n: [durum.normaller[t * 3], durum.normaller[t * 3 + 1], durum.normaller[t * 3 + 2]],
    parca: durum.ucgenParca[t],
  };
}

// secimUygula: seçim modundaki bir tıklamayı (ya da bağlam menüsünden gelen noktayı) işler
function secimUygula(mod, b) {
  const { nokta, n } = b;
  if (mod === 'tabla') {
    secimBitir();
    durum.yonAday = null;
    yonUygula(n.map((x) => -x), true, [b.parca]);
    return;
  }
  if (mod === 'yukUc') {
    sekmeAc('dayanim');
    durum.bekleyenYuk = { ad: `Yük ${durum.yukler.filter((y) => !y.kirik).length + 1}`, uc: nokta, kok: null, yonTip: 'bastir', kuvvet: 10, yuzeyN: n, parca: b.parca };
    yukleriCiz();
    secimBaslat('yukKok');
    return;
  }
  if (mod === 'yukKok') {
    if (durum.bekleyenYuk) {
      durum.bekleyenYuk.kok = nokta;
      yukTamamla(durum.bekleyenYuk);
    }
    secimBitir();
    return;
  }
  // Kırılma noktası: önce çatlak (kök), sonra kopan ucun yeri. Kırılma, en önemli
  // yük olarak eklenir: yön önerisi kiriş eksenini katmanlara paralel getirmeye çalışır.
  if (mod === 'kirikKok') {
    sekmeAc('dayanim');
    const sayi = durum.yukler.filter((y) => y.kirik).length + 1;
    durum.bekleyenYuk = { ad: `Kırılma ${sayi}`, kirik: true, kok: nokta, uc: null, yonTip: 'bastir', kuvvet: 30, yuzeyN: n, parca: b.parca };
    if (durum.model.parcalar?.length > 1 && durum.seciliParca !== b.parca) parcaSec(b.parca);
    secimBaslat('kirikUc');
    return;
  }
  if (mod === 'kirikUc') {
    if (durum.bekleyenYuk) {
      durum.bekleyenYuk.uc = nokta;
      durum.bekleyenYuk.yuzeyN = n;
      yukTamamla(durum.bekleyenYuk);
      bilgiGoster('Kırılma yeri eklendi. Yön önerisi, güçlendirme ve 3MF aktarma artık bu noktayı dikkate alır.');
    }
    secimBitir();
  }
}

tuval.addEventListener('pointerdown', (e) => { basmaKonum = [e.clientX, e.clientY]; menuKapat(); });
tuval.addEventListener('contextmenu', (e) => e.preventDefault());
tuval.addEventListener('pointerup', (e) => {
  if (!basmaKonum) return;
  const surukleme = Math.hypot(e.clientX - basmaKonum[0], e.clientY - basmaKonum[1]);
  basmaKonum = null;
  const kutu = $('ipucuKutu');
  if (surukleme > 4) return;

  // Sağ tık (sürüklemeden): tıklanan noktaya özel bağlam menüsü
  if (e.button === 2) {
    kutu.hidden = true;
    if (durum.secMod) { durum.bekleyenYuk = null; secimBitir(); yukleriCiz(); return; }
    const isabet = parcaMeshleri.length ? modelIsin(e) : null;
    baglamMenuAc(e.clientX, e.clientY, isabet ? isabetBilgi(isabet) : null);
    return;
  }
  if (e.button !== 0 || !parcaMeshleri.length) return;
  const isabet = modelIsin(e);
  const ek = e.ctrlKey || e.metaKey || e.shiftKey;
  if (!isabet) {
    kutu.hidden = true;
    // Boşluğa tıklama seçimi kaldırır (Ctrl/Shift basılıyken korunur)
    if (!durum.secMod && !ek && durum.secim.size) parcaSec(-1);
    return;
  }
  const b = isabetBilgi(isabet);
  if (durum.secMod) { secimUygula(durum.secMod, b); return; }

  // Normal mod: tıklanan parçayı seç (Ctrl/Shift: seçime ekle/çıkar) ve değeri oku
  if (durum.model?.parcalar?.length > 1) {
    const uyeler = e.altKey ? [b.parca] : grupUyeleri(b.parca);
    if (ek) {
      const s2 = new Set(durum.secim), hepsi = uyeler.every((i) => s2.has(i));
      for (const i of uyeler) hepsi ? s2.delete(i) : s2.add(i);
      secimAyarla([...s2]);
      if (!durum.secim.has(b.parca)) { kutu.hidden = true; return; }
    } else if (!(durum.secim.size === uyeler.length && uyeler.every((i) => durum.secim.has(i)))) secimAyarla(uyeler);
  }
  const r = tuval.getBoundingClientRect();
  let metin = `Parça ${b.parca + 1}`;
  if (durum.kalinlik) {
    const v = durum.kalinlik[b.t];
    metin += ' · ' + (v === -2 ? 'iç yüz (gömülü)' : v < 0 ? 'kalınlık ölçülemedi' : `duvar <b class="${v < durum.esik ? 'kirmizi-metin' : ''}">${fmt(v)} mm</b>`);
  }
  kutu.innerHTML = metin;
  kutu.style.left = `${e.clientX - r.left}px`;
  kutu.style.top = `${e.clientY - r.top}px`;
  kutu.hidden = false;
});
tuval.addEventListener('wheel', () => menuKapat(), { passive: true });
kontrol.addEventListener('start', () => { $('ipucuKutu').hidden = true; });
// Seçim Modları ve Tıklama Bitir

// === Parça Taşıma Başla ===
// Seçili parçanın üstünde sol tuşla sürükleme parçayı tabla düzleminde taşır; başka yerde
// sürükleme kamerayı döndürür. Yakalama aşamasında dinlenir ki OrbitControls başlamasın.
let tasima = null;
const tasimaDuzlem = new THREE.Plane();
$('sahne').addEventListener('pointerdown', (e) => {
  if (e.button !== 0 || e.target !== tuval || durum.secMod || !durum.secim.size || e.ctrlKey || e.metaKey || e.shiftKey) return;
  const h = modelIsin(e);
  if (!h || !durum.secim.has(durum.ucgenParca[h.faceIndex])) return;
  const liste = hareketli([...durum.secim]);
  if (!liste.length) return; // kilitli plakada: sürükleme kamerayı döndürür
  tasimaDuzlem.set(Z, -h.point.z);
  tasima = { liste, ilk: liste.map((i) => [durum.yerlesim[i].x, durum.yerlesim[i].y]), son: h.point.clone(), bas: [e.clientX, e.clientY], oynadi: false };
  kontrol.enabled = false;
  tuval.setPointerCapture(e.pointerId);
}, true);
tuval.addEventListener('pointermove', (e) => {
  if (!tasima) return;
  if (!tasima.oynadi && Math.hypot(e.clientX - tasima.bas[0], e.clientY - tasima.bas[1]) < 4) return;
  const r = tuval.getBoundingClientRect();
  isinci.setFromCamera(new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1), kamera);
  const p = new THREE.Vector3();
  if (!isinci.ray.intersectPlane(tasimaDuzlem, p)) return;
  if (!tasima.oynadi) { kaydet('Taşı'); tasima.oynadi = true; tuval.style.cursor = 'grabbing'; $('ipucuKutu').hidden = true; }
  for (const i of tasima.liste) parcaTasi(i, p.x - tasima.son.x, p.y - tasima.son.y);
  tasima.son.copy(p);
});
function tasimaBitir() {
  if (!tasima) return;
  const t = tasima;
  tasima = null;
  kontrol.enabled = true;
  tuval.style.cursor = '';
  if (t.oynadi) {
    // Başka bir plakanın üstüne bırakılan parça o plakaya geçer; kilitli plakaya bırakılamaz
    const hedefler = t.liste.map((i) => plakaBul(durum.yerlesim[i].x, durum.yerlesim[i].y));
    if (hedefler.some((k, j) => k && k !== durum.yerlesim[t.liste[j]].plaka && kilitli(k))) {
      t.liste.forEach((i, j) => parcaTasi(i, t.ilk[j][0] - durum.yerlesim[i].x, t.ilk[j][1] - durum.yerlesim[i].y));
      bilgiGoster('Kilitli plakaya parça bırakılamaz; parçalar geri alındı.');
    } else {
      let degisti = false;
      t.liste.forEach((i, j) => { const k = hedefler[j]; if (k && k !== durum.yerlesim[i].plaka) { durum.yerlesim[i].plaka = k; degisti = true; } });
      if (degisti) parcaListeYaz();
    }
    tablaGuncelle();
    plakaRenkleri();
  }
}
tuval.addEventListener('pointerup', tasimaBitir);
tuval.addEventListener('pointercancel', tasimaBitir);
// Parça Taşıma Bitir

// === Kutu Seçimi Başla ===
// Sol tuşla boşlukta sürükleme dikdörtgen çizer; merkezi içinde kalan görünür parçalar seçilir
// (Ctrl/Shift: seçime eklenir). Seçili parçanın üstünden sürükleme taşımadır (yukarıda).
let kutuSecim = null;
const kutuEl = document.createElement('div');
kutuEl.className = 'kutu-secim';
kutuEl.hidden = true;
tuval.parentElement.appendChild(kutuEl);
tuval.addEventListener('pointerdown', (e) => {
  if (e.button !== 0 || tasima || durum.secMod || !durum.model) return;
  const r = tuval.getBoundingClientRect();
  kutuSecim = { x: e.clientX - r.left, y: e.clientY - r.top, ek: e.ctrlKey || e.metaKey || e.shiftKey, oynadi: false };
});
tuval.addEventListener('pointermove', (e) => {
  if (!kutuSecim || !(e.buttons & 1)) return;
  const r = tuval.getBoundingClientRect();
  const x = e.clientX - r.left, y = e.clientY - r.top;
  if (!kutuSecim.oynadi && Math.hypot(x - kutuSecim.x, y - kutuSecim.y) < 5) return;
  kutuSecim.oynadi = true;
  Object.assign(kutuSecim, { x2: x, y2: y });
  Object.assign(kutuEl.style, {
    left: `${Math.min(x, kutuSecim.x)}px`, top: `${Math.min(y, kutuSecim.y)}px`,
    width: `${Math.abs(x - kutuSecim.x)}px`, height: `${Math.abs(y - kutuSecim.y)}px`,
  });
  kutuEl.hidden = false;
});
window.addEventListener('pointerup', () => {
  const k = kutuSecim;
  kutuSecim = null;
  kutuEl.hidden = true;
  if (!k?.oynadi) return;
  const r = tuval.getBoundingClientRect();
  const [x0, x1] = [Math.min(k.x, k.x2), Math.max(k.x, k.x2)], [y0, y1] = [Math.min(k.y, k.y2), Math.max(k.y, k.y2)];
  const p = new THREE.Vector3(), bulunan = [];
  durum.yerlesim.forEach((y, i) => {
    if (durum.parcaGorunur[i] === false || !y.kutu) return;
    p.set(y.x, y.y, y.kutu.h / 2).project(kamera);
    const sx = (p.x + 1) / 2 * r.width, sy = (1 - p.y) / 2 * r.height;
    if (p.z < 1 && sx >= x0 && sx <= x1 && sy >= y0 && sy <= y1) bulunan.push(...grupUyeleri(i));
  });
  secimAyarla(k.ek ? [...durum.secim, ...bulunan] : bulunan);
  if (bulunan.length) bilgiGoster(`Kutu seçimi: ${new Set(bulunan).size} parça.`);
});
// Kutu Seçimi Bitir

// === Bağlam Menüsü Başla ===
const isaretBolge = (r, renk) => bolgeyeOdaklan(r, renk, false);

function parcaOdaklan(i) {
  const p = durum.model?.parcalar?.[i];
  if (!p) { kameraSifirla(); return; }
  const [a, c] = [p.min, p.max];
  bolgeyeOdaklan({ merkez: [(a[0] + c[0]) / 2, (a[1] + c[1]) / 2, (a[2] + c[2]) / 2], min: a, max: c }, 0x3b9eff);
}

// baglamMenuAc: b = isabet bilgisi (nokta, normal, üçgen, parça), {parca} (ağaçtan) ya da null (boşluk)
async function baglamMenuAc(x, y, b) {
  const o = [];
  if (!durum.model) {
    o.push({ ad: 'Model aç…', simge: 'ac', kisayol: 'Ctrl+O', eylem: () => $('dosyaGirdi').click() });
    menuGoster($('baglamMenu'), x, y, o);
    return;
  }
  const parcalar = durum.model.parcalar || [];
  const cok = parcalar.length > 1;
  const pi = b?.parca ?? -1;
  const p = parcalar[pi];
  const nokta = b?.nokta;
  // Tıklanan parça çoklu seçimin içindeyse seçim korunur (işlemler hepsine uygulanır)
  const coklu = p && durum.secim.size > 1 && durum.secim.has(pi);
  const parcayaGec = () => { if (cok && p && !durum.secim.has(pi)) parcaSec(pi); };

  // Başlık: neye tıklandı, o noktadaki değer
  let alt = '';
  if (b?.t != null) {
    const v = durum.kalinlik?.[b.t];
    alt = v == null ? 'kalınlık ölçülüyor…' : v === -2 ? 'iç yüz (gömülü gövde)' : v < 0 ? 'kalınlık ölçülemedi'
      : `duvar ${fmt(v)} mm${v < durum.esik ? ' · eşiğin altında' : ''}`;
  } else if (p) alt = `${fmt(p.hacimMM3 / 1000, 1)} cm³ · ${tamSayi(p.ucgenSayisi)} üçgen`;
  else alt = cok ? `${parcalar.length} parça` : '';
  o.push({ baslik: coklu ? `${durum.secim.size} parça seçili` : p ? `Parça ${p.no}` : (durum.model.ad || 'Model'), alt: coklu ? `tıklanan: Parça ${p.no} · ${alt}` : alt });

  if (p && cok) {
    const sl = [...durum.secim];
    if (coklu) {
      o.push({ ad: 'Seçimi kaldır', simge: 'kupler', kisayol: 'Esc', eylem: () => parcaSec(-1) });
      o.push({ ad: 'Bunu seçimden çıkar', simge: 'kup', kisayol: 'Ctrl+tık', eylem: () => parcaSec(pi, 'ekle') });
      o.push({ ad: 'Yalnız seçilenleri göster', simge: 'yalniz', eylem: () => yalnizGoster(sl) });
      o.push({ ad: 'Seçilenleri gizle', simge: 'goz-kapali', kisayol: 'H', eylem: () => parcaGizle(sl, true) });
    } else {
      o.push(durum.secim.has(pi)
        ? { ad: 'Seçimi kaldır', simge: 'kupler', kisayol: 'Esc', eylem: () => parcaSec(-1) }
        : { ad: 'Parçayı seç', simge: 'kup', eylem: () => parcaSec(pi) });
      if (durum.secim.size && !durum.secim.has(pi)) o.push({ ad: 'Seçime ekle', simge: 'arti', kisayol: 'Ctrl+tık', eylem: () => parcaSec(pi, 'ekle') });
      o.push({ ad: 'Yalnız bunu göster', simge: 'yalniz', eylem: () => yalnizGoster(pi) });
      o.push({ ad: 'Gizle', simge: 'goz-kapali', kisayol: 'H', eylem: () => parcaGizle(pi, true) });
    }
  }
  if (cok && durum.secim.size < durum.parcaGorunur.filter(Boolean).length) o.push({ ad: 'Tümünü seç', simge: 'kupler', kisayol: 'Ctrl+A', eylem: tumunuSec });
  if (p) o.push({ ad: 'Odaklan', simge: 'hedef', kisayol: 'F', eylem: () => (coklu ? secimOdaklan() : parcaOdaklan(pi)) });
  if (p) o.push({ ad: 'Bu parçayı güçlendir…', kisayol: 'G', alt: 'İnce duvar + köşe kaburgası + yön, dış ölçü korunur', simge: 'sihir', eylem: () => { parcayaGec(); guclendirAc(); } });
  if (p) o.push({ ad: coklu ? 'Seçilenleri 90° çevir' : 'Tabla üzerinde 90° çevir', simge: 'dondur', kisayol: 'R', eylem: () => { parcayaGec(); dondur90('z'); } });
  if (durum.parcaGorunur.some((g) => !g)) o.push({ ad: 'Tümünü göster', simge: 'goz', kisayol: 'Alt+H', eylem: tumunuGoster });

  o.push('-', { grup: 'Nesne' });
  if (p) {
    const liste = coklu ? [...durum.secim] : [pi];
    const ek = liste.length > 1 ? ` (${liste.length})` : '';
    o.push({ ad: `Çoğalt${ek}`, simge: 'kupler', kisayol: 'Ctrl+D', eylem: () => nesneIslem('cogalt', liste) });
    if (liste.length > 1) o.push({ ad: 'Birleştir (grupla)', alt: 'Birlikte taşınır; dilimleyiciye tek nesne olarak gider', simge: 'kupler', kisayol: 'Ctrl+G', eylem: () => grupla(liste) });
    if (cok && grupUyeleri(pi).length > 1) o.push({ ad: 'Grubu çöz', simge: 'kup', kisayol: 'Ctrl+Shift+G', eylem: () => grubuCoz(liste) });
    if (cok) o.push({ ad: liste.length > 1 ? 'Yalnız seçilenleri tut' : 'Yalnız bunu tut, gerisini sil', simge: 'yalniz', eylem: () => nesneIslem('tut', liste) });
    if (cok) o.push({ ad: `Sil${ek}`, alt: 'Dosyaya dokunmaz · Ctrl+Z ile geri alınır', simge: 'carpi', kisayol: 'Del', tehlike: true, eylem: () => nesneIslem('sil', liste) });
    o.push('-', { grup: 'Dilimleyici' });
    const rol = durum.yerlesim[pi]?.rol;
    if (rol) o.push({ ad: 'Normal parça yap', alt: `Şu an: ${ROLLER[rol].ad.toLowerCase()}`, simge: 'kup', eylem: () => rolAyarla(liste, null) });
    if (rol !== 'negatif') o.push({ ad: 'Kesici yap (bindiği modelden çıkar)', alt: 'Delik, kanal, kesme · dilimleyici çıkarır', simge: 'carpi', eylem: () => rolAyarla(liste, 'negatif') });
    if (rol !== 'ayar') o.push({ ad: 'Ayar kutusu yap', alt: 'İçinde kalan bölge %100 dolgu + 6 duvar', simge: 'kalkan', eylem: () => rolAyarla(liste, 'ayar') });
    if (rol === 'ayar') for (const [k, v] of Object.entries(AYAR_HAZIR)) o.push({ ad: `Ayar: ${v.ad}`, simge: 'kalkan', eylem: () => rolAyarla(liste, 'ayar', k) });
    o.push({ ad: 'Boyut / ölçek…', simge: 'izgara', eylem: () => boyutAc(liste) });
    if (liste.some((i) => !yonDosyadaki(i))) o.push({ ad: 'Dosyadaki yöne döndür', alt: 'Açtığın dosyadaki duruşu geri getirir', simge: 'dondur', eylem: () => yonUygula([0, 0, 1], false, liste) });
    o.push({ ad: 'Yükselt 1 mm', alt: 'Shift+PgUp: 10 mm', kisayol: 'PgUp', simge: 'dondur', eylem: () => zKaydir(liste, 1) });
    o.push({ ad: 'Alçalt 1 mm', kisayol: 'PgDn', simge: 'dondur', eylem: () => zKaydir(liste, -1) });
    if (liste.some((i) => durum.yerlesim[i].z)) o.push({ ad: 'Tablaya indir', simge: 'tabla', eylem: () => tablayaIndir(liste) });
    o.push('-', { grup: 'Dışa aktar' });
    o.push({ ad: `${liste.length > 1 ? 'Seçilenleri' : 'Bunu'} dilimleyiciye aktar (3MF)`, alt: 'Yön, konum ve dayanım ayarları içinde', simge: 'indir', kisayol: 'Ctrl+Shift+E', eylem: () => projeIndir(liste) });
    if (liste.some((i) => kritikBolgeler(i).length)) o.push({ ad: 'Kırılan bölgeden test parçası (3MF)', alt: 'Yalnız işaretli bölge basılır: ayarları ucuza dene', simge: 'hedef', eylem: () => projeIndir(liste, true) });
    o.push({ ad: `${liste.length > 1 ? 'Seçilenleri' : 'Bunu'} STL olarak indir`, alt: 'Tabladaki yön ve konumuyla, yalnız geometri', simge: 'kup', eylem: () => stlIndir(true, null, liste) });
  }
  o.push({ ad: 'Obje ekle…', alt: 'STL / 3MF / G-code sahneye eklenir', simge: 'ac', kisayol: 'Ctrl+I', eylem: () => $('ekleGirdi').click() });

  o.push('-', { grup: 'Baskı' });
  if (nokta) o.push({ ad: 'Bu yüzeyi tablaya yatır', simge: 'tabla', eylem: () => { parcayaGec(); secimUygula('tabla', b); } });
  o.push({ ad: p && cok ? 'Bu parça için yön öner' : 'Otomatik yön öner', kisayol: 'P', simge: 'pusula', eylem: () => { parcayaGec(); yonOner(); } });
  o.push({ ad: 'Plakalara sığdır', alt: `${fmt(durum.tabla.w, 0)} × ${fmt(durum.tabla.d, 0)} mm tablaya; taşanlar yeni plakaya`, simge: 'izgara', kisayol: 'A', eylem: () => plakalaraSigdir() });
  if (p) {
    const liste = coklu ? [...durum.secim] : [pi];
    const simdiki = durum.yerlesim[pi].plaka;
    const ek = coklu ? ` (${liste.length} parça)` : '';
    for (let k = 1; k <= Math.min(durum.plakaSayisi, 6); k++) {
      if (k !== simdiki || coklu) o.push({ ad: `Plaka ${k}'ye taşı${ek}`, simge: kilitli(k) ? 'kilit' : 'izgara', devre: kilitli(k), eylem: () => plakayaTasi(liste, k) });
    }
    o.push({ ad: `Yeni plakaya taşı${ek}`, simge: 'arti', eylem: () => plakayaTasi(liste, durum.plakaSayisi + 1) });
  }

  o.push('-', { grup: 'Dayanım' });
  if (nokta) {
    o.push({ ad: 'Burası kırıldı', alt: 'Tıkladığın yer işaretlenir; kopan ucu göstermek isteğe bağlı', simge: 'catlak', tehlike: true, eylem: () => secimUygula('kirikKok', b) });
    o.push({ ad: 'Buraya yük uygula', alt: 'Sonra çıkıntının köküne tıklayın', simge: 'kuvvet', eylem: () => { parcayaGec(); secimUygula('yukUc', b); } });
  }
  o.push({ ad: 'Düşme testini çalıştır', simge: 'dusme', eylem: () => { parcayaGec(); sekmeAc('dayanim'); dusmeHesapla(); } });

  // Tıklanan noktanın ince bölgesi ve yakındaki iç köşe (sunucu önbelleğinden, kısaltılmış listede olmasa da)
  let ince = -1, kose = -1, inceB = null, koseB = null;
  if (nokta) {
    try {
      const q = new URLSearchParams({ ucgen: b.t, x: nokta[0], y: nokta[1], z: nokta[2], esik: durum.esik, aci: durum.aci });
      const j = await jsonAl(`/api/model/${durum.model.id}/bolge-bul?${q}`);
      if (j.ince) { ince = j.ince.indeks; inceB = j.ince.bolge; }
      if (j.kose) { kose = j.kose.indeks; koseB = j.kose.bolge; }
    } catch { /* menü bölgesiz açılır */ }
  }
  if (ince >= 0 || kose >= 0) {
    o.push('-', { grup: 'Düzenle' });
    if (ince >= 0) {
      const r = inceB;
      o.push({
        ad: `Bu bölgeyi ${fmt(hedefKalinlik(), 1)} mm'ye kalınlaştır`, alt: `İnce bölge ${ince + 1} · en ince ${fmt(r.minMM)} mm · ${fmt(r.alanMM2, 0)} mm²`, simge: 'kalin',
        eylem: () => { inceSec(ince, false); isaretBolge(r, 0xef4444); sekmeAc('duzenle'); duzenle({ islem: 'kalinlastir', esik: durum.esik, hedef: hedefKalinlik(), bolgeler: [ince], koru: $('disKoru').checked }); },
      });
    }
    if (kose >= 0) {
      const r = koseB;
      o.push({
        ad: 'Bu köşeye takviye kaburgası ekle', alt: `İç köşe ${kose + 1} · ${fmt(r.minAci, 0)}° · ${fmt(r.uzunlukMM, 1)} mm`, simge: 'kaburga',
        eylem: () => { koseSec(kose, false); isaretBolge(r, 0xf97316); sekmeAc('duzenle'); duzenle({ islem: 'takviye', koseAci: durum.aci, boyut: takviyeBoyut(), bolgeler: [kose] }); },
      });
    }
  }
  o.push('-', { ad: 'Kamerayı sıfırla', simge: 'kamera', kisayol: 'Home', eylem: kameraSifirla });
  o.push({ ad: 'Klavye kısayolları', simge: 'anahtar', kisayol: '?', eylem: () => { $('kisayolPencere').hidden = false; } });
  menuGoster($('baglamMenu'), x, y, o);
}

// menuGoster: öğe listesinden menüyü kurar; imlecin sağ altına açar, ekrana sığmazsa çevirir
function menuGoster(el, x, y, ogeler) {
  el.innerHTML = '';
  for (const g of ogeler) {
    if (g === '-') { if (el.lastChild && !el.lastChild.classList.contains('menu-ayrac')) el.insertAdjacentHTML('beforeend', '<div class="menu-ayrac"></div>'); continue; }
    if (g.baslik != null) { el.insertAdjacentHTML('beforeend', `<div class="menu-baslik"><b>${kacis(g.baslik)}</b>${g.alt ? `<span>${kacis(g.alt)}</span>` : ''}</div><div class="menu-ayrac"></div>`); continue; }
    if (g.grup) { el.insertAdjacentHTML('beforeend', `<div class="menu-grup">${kacis(g.grup)}</div>`); continue; }
    const d = document.createElement('button');
    d.setAttribute('role', 'menuitem');
    if (g.tehlike) d.className = 'tehlike';
    d.disabled = !!g.devre;
    d.innerHTML = `${simge(g.simge || 'kup')}<span>${kacis(g.ad)}${g.alt ? `<small>${kacis(g.alt)}</small>` : ''}</span>${g.kisayol ? `<kbd>${g.kisayol}</kbd>` : ''}`;
    d.onclick = () => { menuKapat(); g.eylem(); };
    el.appendChild(d);
  }
  el.hidden = false;
  el.scrollTop = 0;
  const w = el.offsetWidth, h = el.offsetHeight;
  const sx = x + 4 + w > innerWidth - 8 ? Math.max(8, x - w - 4) : x + 4;
  const sy = Math.max(8, Math.min(y, innerHeight - h - 8));
  el.style.left = `${sx}px`;
  el.style.top = `${sy}px`;
}

function menuKapat() {
  $('baglamMenu').hidden = true;
  $('disaAktarMenu').hidden = true;
}

document.addEventListener('pointerdown', (e) => { if (!e.target.closest('.menu, #disaAktar')) menuKapat(); });
window.addEventListener('blur', menuKapat);
window.addEventListener('resize', menuKapat);
// Menüde ok tuşlarıyla gezinme
document.addEventListener('keydown', (e) => {
  const m = [$('baglamMenu'), $('disaAktarMenu')].find((x) => !x.hidden);
  if (!m || !['ArrowDown', 'ArrowUp'].includes(e.key)) return;
  e.preventDefault();
  const d = [...m.querySelectorAll('button:not(:disabled)')];
  const i = d.indexOf(document.activeElement);
  d[(i + (e.key === 'ArrowDown' ? 1 : -1) + d.length) % d.length]?.focus();
});
// Uygulama içinde tarayıcının kendi sağ tık menüsü çıkmasın (metin girdileri hariç)
document.addEventListener('contextmenu', (e) => { if (!e.target.closest('input, textarea')) e.preventDefault(); });
// Bağlam Menüsü Bitir

// === Yükler Başla ===
const YON_SECENEK = [
  ['bastir', 'Yüzeye bastır (−normal)'],
  ['cek', 'Yüzeyden çek (+normal)'],
  ['+x', 'Model +X'], ['-x', 'Model −X'],
  ['+y', 'Model +Y'], ['-y', 'Model −Y'],
  ['+z', 'Model +Z'], ['-z', 'Model −Z'],
];

function yukYonu(y) {
  switch (y.yonTip) {
    case 'bastir': return y.yuzeyN.map((x) => -x);
    case 'cek': return y.yuzeyN.slice();
    default: {
      const i = { x: 0, y: 1, z: 2 }[y.yonTip[1]];
      const v = [0, 0, 0];
      v[i] = y.yonTip[0] === '+' ? 1 : -1;
      return v;
    }
  }
}

$('yukEkle').addEventListener('click', () => secimBaslat('yukUc'));

function yukTamamla(y) {
  oturumKaydetZamanla();
  durum.yukler.push(y);
  durum.bekleyenYuk = null;
  durum.seciliYuk = durum.yukler.length - 1;
  yukleriCiz();
  yukListeYaz();
  yukAnaliziniTetikle();
}

function yukListeYaz() {
  const kap = $('yukListe');
  kap.innerHTML = '';
  durum.yukler.forEach((y, i) => {
    const d = document.createElement('div');
    d.className = 'yuk' + (i === durum.seciliYuk ? ' secili' : '') + (y.kirik ? ' kirik' : '');
    const uz = y.kok ? Math.hypot(y.uc[0] - y.kok[0], y.uc[1] - y.kok[1], y.uc[2] - y.kok[2]) : 0;
    d.innerHTML =
      `<div class="yuk-ust"><input value="${kacis(y.ad)}" aria-label="Yük adı">${y.kirik && y.kok ? '<button class="dugme kucuk birincil" data-e="guclendir">Güçlendir ▾</button>' : ''}<button class="dugme kucuk tehlike" title="Sil">Sil</button></div>` +
      `<div class="yuk-alt"><select aria-label="Kuvvet yönü">${YON_SECENEK.map(([k, a]) => `<option value="${k}" ${k === y.yonTip ? 'selected' : ''}>${a}</option>`).join('')}</select>` +
      `<div class="sayi-girdi"><input type="number" min="0.1" step="1" value="${y.kuvvet}" aria-label="Kuvvet"><span>N</span></div></div>` +
      `<div class="yuk-not">${y.kok ? `Konsol kiriş: uç → kök ${fmt(uz, 1)} mm` : 'Kök yok: yalnız yön temelli risk'}</div>`;
    const ad = d.querySelector('.yuk-ust input');
    const sil = d.querySelector('.yuk-ust button.tehlike');
    const gb = d.querySelector('[data-e=guclendir]');
    if (gb) gb.onclick = (e) => { e.stopPropagation(); const r = gb.getBoundingClientRect(); kirikGuclendirMenu(i, r.left, r.bottom + 4); };
    const sec = d.querySelector('select');
    const kuv = d.querySelector('input[type=number]');
    ad.onchange = () => { y.ad = ad.value || `Yük ${i + 1}`; yukAnaliziniTetikle(); };
    sil.onclick = () => { durum.yukler.splice(i, 1); durum.seciliYuk = -1; yukleriCiz(); yukListeYaz(); yukAnaliziniTetikle(); };
    sec.onchange = () => { y.yonTip = sec.value; yukleriCiz(); yukAnaliziniTetikle(); };
    kuv.onchange = () => { y.kuvvet = Math.max(0.1, Number(kuv.value) || 1); yukAnaliziniTetikle(); };
    d.onclick = (e) => {
      if (e.target.closest('input,select,button')) return;
      durum.seciliYuk = i;
      yukListeYaz();
      bolgeyeOdaklan({ merkez: y.uc, min: y.uc, max: y.uc }, 0x4f8cff);
    };
    kap.appendChild(d);
  });
}

// kirikGuclendirMenu: elle işaretlenen kırılma yeri için güçlendirme seçenekleri
function kirikGuclendirMenu(i, x, y) {
  const k = durum.yukler[i];
  if (!k?.kok) return;
  const parca = k.parca ?? parcaBul(k.kok);
  const kapali = durum.model.parcalar[parca]?.kapali;
  const L = Math.hypot(k.uc[0] - k.kok[0], k.uc[1] - k.kok[1], k.uc[2] - k.kok[2]);
  const nokta = { parca, kok: k.kok, uc: k.uc, kalinlikMM: 1.5, uzunlukMM: L };
  menuGoster($('baglamMenu'), x, y, [
    { baslik: k.ad, alt: 'Elle işaretlenen kırılma yeri' },
    { ad: 'Baskıda güçlendir: açık', alt: "Bu işaret varken 3MF'te bölge %100 dolgu, +2 duvar, yavaş basılır", simge: 'kalkan', devre: true, eylem: () => {} },
    { ad: 'Köküne 1 mm kaburga ekle', alt: kapali ? 'Şekil değişir: kökteki keskin köşe dolar · Ctrl+Z' : 'Parça kapalı değil (watertight): güvenli değil', simge: 'sihir', devre: !kapali, eylem: () => duzenle({ islem: 'kok-takviye', parca, kok: k.kok, yaricap: 6, boyut: 1 }) },
    { ad: 'Buradan test parçası (3MF)', alt: 'Yalnız bu bölge basılır, ayarları ucuza dene', simge: 'hedef', eylem: () => projeIndir([parca], true) },
    { ad: 'Bu noktaya düşme testi', alt: '6 eksende tek düşüş hesabı', simge: 'dusme', eylem: () => { sekmeAc('dayanim'); dusmeHesapla(); } },
    '-',
    { ad: 'Göster', simge: 'hedef', eylem: () => { bolgeyeOdaklan({ merkez: k.kok, min: k.kok, max: k.kok }, 0xef4444); zayifParlat(nokta); } },
  ]);
}

// yukleriCiz: her yük için ok, kök işareti, kiriş ekseni ve (varsa) ölçülen kesit
function yukleriCiz() {
  kirlet();
  for (const c of yukNesneleri) {
    c.parent?.remove(c);
    c.traverse((x) => { x.geometry?.dispose(); x.material?.dispose?.(); });
  }
  yukNesneleri = [];
  const L = kosegen() * 0.14;
  const liste = (durum.bekleyenYuk ? [...durum.yukler, durum.bekleyenYuk] : durum.yukler).filter((y) => y.uc);
  const sonuclar = durum.yukDegerlendirme?.sonuclar || [];
  liste.forEach((y, i) => {
    const yon = v3(yukYonu(y)).normalize();
    const uc = v3(y.uc);
    // Ok, uç noktasına doğru gelir (kuvvetin etki ettiği yer)
    const ok = new THREE.ArrowHelper(yon, uc.clone().addScaledVector(yon, -L), L, y.kirik ? 0xef4444 : 0x4f8cff, L * 0.28, L * 0.14);
    ok.line.material.depthTest = false;
    ok.cone.material.depthTest = false;
    ok.traverse((x) => { x.renderOrder = 5; });
    const grp = parcaGruplari[y.parca ?? parcaBul(y.uc)] || modelGrup;
    const ekle = (x) => { grp.add(x); yukNesneleri.push(x); };
    ekle(ok);
    const nokta = new THREE.Mesh(new THREE.SphereGeometry(L * 0.05, 12, 8), new THREE.MeshBasicMaterial({ color: y.kirik ? 0xef4444 : 0x4f8cff, depthTest: false }));
    nokta.position.copy(uc);
    nokta.renderOrder = 5;
    ekle(nokta);
    if (y.kok) {
      const kok = new THREE.Mesh(new THREE.SphereGeometry(L * 0.05, 12, 8), new THREE.MeshBasicMaterial({ color: 0x22d3ee, depthTest: false }));
      kok.position.copy(v3(y.kok));
      kok.renderOrder = 5;
      ekle(kok);
      const eksen = new THREE.Line(new THREE.BufferGeometry().setFromPoints([uc, v3(y.kok)]),
        new THREE.LineDashedMaterial({ color: 0x22d3ee, dashSize: L * 0.06, gapSize: L * 0.04, depthTest: false }));
      eksen.computeLineDistances();
      eksen.renderOrder = 5;
      ekle(eksen);
    }
    const kesit = sonuclar[i]?.kiris?.kesit;
    if (kesit?.length > 2) {
      const cizgi = new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints(kesit.map(v3)),
        new THREE.LineBasicMaterial({ color: 0x22d3ee, depthTest: false }));
      cizgi.renderOrder = 5;
      ekle(cizgi);
    }
  });
}
// Yükler Bitir

// === Dayanım Analizi Başla ===
const yukAnaliziniTetikle = geciktir(async () => {
  if (!durum.model || !durum.kalinlik) return;
  const id = durum.model.id;
  // Yük yoksa sonuç yalnız model, eşikler ve malzemeye bağlıdır: seçim/yön değişince yeniden istenmez
  const anahtar = durum.yukler.length ? null : [id, durum.esik, durum.aci, durum.malzeme, durum.kullanimIsi].join('|');
  if (anahtar && anahtar === yukAnaliziniTetikle.son) return;
  yukAnaliziniTetikle.son = anahtar;
  try {
    const d = await jsonAl(`/api/model/${id}/yuk-analiz`, ortakIstek());
    if (durum.model?.id !== id) return;
    durum.yukDegerlendirme = d;
    dayanimYaz(d);
    yukleriCiz();
  } catch (err) {
    yukAnaliziniTetikle.son = null;
    hataGoster(`Dayanım analizi: ${err.message}`);
  }
}, 300);

const rozet = (seviye, metin) => {
  const s = { 'kırılır': 'kotu', 'yüksek': 'kotu', 'riskli': 'orta', 'orta': 'orta' }[seviye] || 'iyi';
  return `<span class="rozet ${s}">${metin}</span>`;
};

function dayanimYaz(d) {
  let h = '';
  for (const r of d.sonuclar || []) {
    const k = r.kiris;
    h += `<div class="sonuc-kart"><h4>${kacis(r.ad)} ${k ? rozet(r.guvenlikSeviye, `SF ${fmt(r.guvenlik, 2)} · ${r.guvenlikSeviye}`) : ''}</h4><dl class="bilgi">` +
      `<dt>Gerilme – katman açısı</dt><dd>${fmt(r.katmanAcisi, 0)}°</dd>` +
      `<dt>Katman ayrılma riski</dt><dd>${rozet(r.riskSeviye, `${fmt(r.risk, 0)} · ${r.riskSeviye}`)}</dd>` +
      `<dt>Etkin dayanım</dt><dd>${fmt(r.etkinDayanimMPa, 1)} MPa</dd>`;
    if (k) {
      h += `<dt>Kesit (yük yönü × genişlik)</dt><dd>${fmt(k.kalinlikMM, 2)} × ${fmt(k.genislikMM, 2)} mm</dd>` +
        `<dt>Konsol boyu</dt><dd>${fmt(k.uzunlukMM, 1)} mm</dd>` +
        `<dt>Eğilme / toplam gerilme</dt><dd>${fmt(k.egilmeMPa, 1)} / ${fmt(k.toplamMPa, 1)} MPa</dd>` +
        `<dt>Sehim (izin ≈)</dt><dd>${fmt(k.sehimMM, 2)} (${fmt(k.izinSehimMM, 2)}) mm</dd>`;
    }
    h += '</dl>';
    if (r.uyarilar?.length) h += `<ul>${r.uyarilar.map((u) => `<li>${kacis(u)}</li>`).join('')}</ul>`;
    h += '</div>';
  }
  const a = d.ayar;
  if (a) {
    h += `<div class="sonuc-kart"><h4>Önerilen dilimleyici ayarı</h4><dl class="bilgi">` +
      `<dt>Duvar (çevre)</dt><dd>${a.duvarSayisi}</dd><dt>Üst / alt katman</dt><dd>${a.ustKatman} / ${a.altKatman}</dd>` +
      `<dt>Dolgu</dt><dd>%${a.dolguYuzde} ${a.dolguDeseni}</dd><dt>Katman yüksekliği</dt><dd>${fmt(a.katmanYuksekligiMM, 2)} mm</dd></dl>` +
      `<ul>${a.gerekce.map((g) => `<li>${kacis(g)}</li>`).join('')}</ul></div>`;
  }
  if (d.malzemeler?.length) {
    h += `<div class="sonuc-kart"><h4>Malzeme karşılaştırması</h4><table class="mini-tablo"><tr><th>Malzeme</th><th class="s">En kötü SF</th><th class="s">Isı</th><th></th></tr>` +
      d.malzemeler.map((m) => `<tr class="${m.uygun ? '' : 'uygunsuz'}"><td>${kacis(m.ad)}</td><td class="s">${m.enKotuSF > 0 ? fmt(m.enKotuSF, 2) : '—'}</td><td class="s">${fmt(m.isiC, 0)}°C</td><td>${m.uygun ? rozet('', 'uygun') : ''}</td></tr>`).join('') +
      '</table></div>';
  }
  $('yukSonuc').innerHTML = h;
  // Bölüm özeti ve sekme rozeti: güvenlik katsayısı 1'in altındaki yükler
  const sf = (d.sonuclar || []).filter((r) => r.kiris).map((r) => r.guvenlik);
  const zayif = sf.filter((x) => x < 1).length;
  rozetYaz('rozetDayanim', zayif);
  $('ozetYuk').innerHTML = !durum.yukler.length ? '' : sf.length
    ? `en düşük SF <span class="${zayif ? 'kirmizi-metin' : 'iyi-metin'}">${fmt(Math.min(...sf), 2)}</span>`
    : `${durum.yukler.length} nokta`;
}

const malzemeOzetYaz = () => { $('ozetMalzeme').textContent = `${durum.malzeme} · ${durum.kullanimIsi} °C`; };
$('kullanimIsi').addEventListener('change', (e) => { durum.kullanimIsi = Number(e.target.value) || 0; malzemeOzetYaz(); yukAnaliziniTetikle(); });
$('malzemeSec').addEventListener('change', (e) => { durum.malzeme = e.target.value; malzemeOzetYaz(); yukAnaliziniTetikle(); });
// Dayanım Analizi Bitir

// === Malzeme Tablosu Düzenleyici Başla ===
const MZ_ALANLAR = [
  ['ad', 'Ad', 'metin'], ['cekmeXY_MPa', 'Çekme XY (MPa)'], ['cekmeZ_MPa', 'Çekme Z (MPa)'], ['elastisite_MPa', 'E (MPa)'],
  ['uzamaXY_yuzde', 'Uzama XY %'], ['uzamaZ_yuzde', 'Uzama Z %'], ['isiDayanimi_C', 'Isı °C'], ['yogunluk_gcm3', 'g/cm³'],
  ['baskiZorlugu', 'Zorluk 1-5'], ['not', 'Not', 'metin'],
];
let mzTablo = null;

async function malzemeleriYukle() {
  try {
    const j = await jsonAl('/api/malzemeler');
    mzTablo = j.tablo;
    $('mzDosya').textContent = `Dosya: ${j.dosya} — metin editörüyle de düzenlenebilir.`;
    if (!mzTablo.malzemeler.some((m) => m.ad === durum.malzeme)) durum.malzeme = mzTablo.malzemeler[0].ad;
    $('malzemeSec').innerHTML = mzTablo.malzemeler.map((m) => `<option>${kacis(m.ad)}</option>`).join('');
    $('malzemeSec').value = durum.malzeme;
    malzemeOzetYaz();
  } catch (err) {
    hataGoster(`Malzeme tablosu: ${err.message}`);
  }
}
malzemeleriYukle();

function mzTabloYaz() {
  $('mzTablo').innerHTML = `<tr>${MZ_ALANLAR.map(([, b]) => `<th>${b}</th>`).join('')}<th></th></tr>` +
    mzTablo.malzemeler.map((m, i) => `<tr>${MZ_ALANLAR.map(([k, , tip]) =>
      `<td class="${k === 'not' ? 'not' : k === 'ad' ? 'ad' : ''}"><input data-i="${i}" data-k="${k}" ${tip ? '' : 'type="number" step="any"'} value="${kacis(m[k] ?? '')}"></td>`).join('')}` +
      `<td><button class="dugme kucuk tehlike" data-sil="${i}">Sil</button></td></tr>`).join('');
}
$('malzemeDuzenle').addEventListener('click', async () => {
  await malzemeleriYukle();
  if (mzTablo) { mzTabloYaz(); $('malzemePencere').hidden = false; }
});
$('mzTablo').addEventListener('input', (e) => {
  const x = e.target;
  if (!x.dataset.k) return;
  const tip = MZ_ALANLAR.find(([k]) => k === x.dataset.k)[2];
  mzTablo.malzemeler[+x.dataset.i][x.dataset.k] = tip ? x.value : Number(x.value);
});
$('mzTablo').addEventListener('click', (e) => {
  const b = e.target.closest('[data-sil]');
  if (!b) return;
  mzTablo.malzemeler.splice(+b.dataset.sil, 1);
  mzTabloYaz();
});
$('mzSatirEkle').addEventListener('click', () => {
  mzTablo.malzemeler.push({ ad: 'Yeni', cekmeXY_MPa: 40, cekmeZ_MPa: 20, elastisite_MPa: 2000, uzamaXY_yuzde: 5, uzamaZ_yuzde: 2, isiDayanimi_C: 60, yogunluk_gcm3: 1.2, baskiZorlugu: 2, not: '' });
  mzTabloYaz();
});
$('mzKapat').addEventListener('click', () => { $('malzemePencere').hidden = true; });
$('mzKaydet').addEventListener('click', async () => {
  try {
    await jsonAl('/api/malzemeler', mzTablo, 'PUT');
    $('malzemePencere').hidden = true;
    await malzemeleriYukle();
    bilgiGoster('Malzeme tablosu kaydedildi.');
    yukAnaliziniTetikle();
  } catch (err) {
    hataGoster(`Kaydedilemedi: ${err.message}`);
  }
});
// Malzeme Tablosu Düzenleyici Bitir

// === Düzenleme ve Geçmiş Başla ===
async function duzenle(govde) {
  if (!durum.model) return;
  yukGoster('Düzenleme uygulanıyor…', null);
  const bitir = isBaslat('Düzenleme uygulanıyor…');
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/duzenle`, govde);
    geriEkle({ tur: 'model', ad: govde.islem === 'takviye' ? 'Takviye kaburgası' : 'Kalınlaştırma', model: durum.model, aciklama: j.aciklama });
    durum.duzenlemeler.push(j.aciklama);
    durum.yerlesimDevral = durum.yerlesim;
    await modelYukle(j);
    bilgiGoster(j.aciklama);
  } catch (err) {
    $('yukleniyor').hidden = true;
    hataGoster(`Düzenleme: ${err.message}`);
  } finally {
    bitir();
  }
}

const hedefKalinlik = () => Number($('hedefKalinlik').value) || durum.esik;
const takviyeBoyut = () => Number($('takviyeBoyut').value) || 2.5;
$('kalinlastirSecili').addEventListener('click', () => duzenle({ islem: 'kalinlastir', esik: durum.esik, hedef: hedefKalinlik(), bolgeler: [durum.seciliInce], koru: $('disKoru').checked }));
$('kalinlastirTumu').addEventListener('click', () => duzenle({ islem: 'kalinlastir', esik: durum.esik, hedef: hedefKalinlik(), bolgeler: [], koru: $('disKoru').checked }));
$('takviyeSecili').addEventListener('click', () => duzenle({ islem: 'takviye', koseAci: durum.aci, boyut: takviyeBoyut(), bolgeler: [durum.seciliKose] }));
$('takviyeTumu').addEventListener('click', () => duzenle({ islem: 'takviye', koseAci: durum.aci, boyut: takviyeBoyut(), bolgeler: [] }));

// --- Geri al / yinele ---
// İki tür adım: 'yerlesim' (yön, konum, plaka, görünürlük, tabla ölçüsü: anlık görüntü)
// ve 'model' (kalınlaştırma, takviye, otomatik güçlendirme: önceki model sürümü).
function yerlesimAnlik() {
  return {
    yerlesim: durum.yerlesim.map((y) => yerKopya(y)),
    plakaSayisi: durum.plakaSayisi,
    kilit: [...durum.plakaKilit],
    agac: durum.model?.agac ? structuredClone(durum.model.agac) : null,
    gorunur: durum.parcaGorunur.slice(),
    tabla: { ...durum.tabla },
  };
}

function geriEkle(adim) {
  oturumKaydetZamanla();
  adim.zaman = Date.now();
  durum.geri.push(adim);
  if (durum.geri.length > 200) durum.geri.shift();
  durum.ileri = [];
  geriDurumYaz();
}

// kaydet: yerleşimi değiştirecek bir işlemden hemen önce çağrılır. birlestir: aynı adlı
// art arda adımlar (ok tuşuyla kaydırma) tek adım sayılır.
function kaydet(ad, birlestir = false) {
  if (!durum.yerlesim || geriUygulaniyor) return;
  const son = durum.geri[durum.geri.length - 1];
  if (birlestir && son?.tur === 'yerlesim' && son.ad === ad && Date.now() - son.zaman < 1500) { son.zaman = Date.now(); return; }
  geriEkle({ tur: 'yerlesim', ad, anlik: yerlesimAnlik() });
}

let geriUygulaniyor = false;
function anlikUygula(a) {
  if (a.yerlesim.length !== durum.yerlesim.length) return false;
  geriUygulaniyor = true;
  try {
    a.yerlesim.forEach((o, i) => Object.assign(durum.yerlesim[i], yerKopya(o)));
    durum.plakaSayisi = a.plakaSayisi;
    durum.plakaKilit = new Set(a.kilit || []);
    if ('agac' in a) durum.model.agac = a.agac ? structuredClone(a.agac) : null;
    durum.parcaGorunur = a.gorunur.slice();
    durum.tabla = { ...a.tabla };
    tablaFormYaz();
    parcaGruplari.forEach((g, i) => { g.visible = durum.parcaGorunur[i] !== false && !durum.bekleyenGizli.has(i); });
    parcalariYerlestir(durum.yerlesim.map((_, i) => i));
    gizlileriSecimdenCikar();
    parcaListeYaz();
    yonDurumYaz();
    plakaRenkleri();
    if (durum.renkModu === 'sarkma') renkle();
    yukAnaliziniTetikle();
  } finally {
    geriUygulaniyor = false;
  }
  return true;
}

// anlikDevral: model adımının anlık görüntüsünü yerlesimKur'un devralma biçimine çevirir
function anlikDevral(a) {
  const d = a.yerlesim.map((o) => yerKopya(o));
  Object.assign(d, { gorunur: a.gorunur, plakaSayisi: a.plakaSayisi, kilit: a.kilit, agac: a.agac ? structuredClone(a.agac) : null });
  return d;
}

async function geriAl() {
  await nesneZinciri;
  const a = durum.geri.pop();
  if (!a) return;
  if (a.tur === 'yerlesim') {
    durum.ileri.push({ tur: 'yerlesim', ad: a.ad, anlik: yerlesimAnlik() });
    if (!anlikUygula(a.anlik)) { geriDurumYaz(); return geriAl(); }
  } else {
    durum.ileri.push({ tur: 'model', ad: a.ad, model: durum.model, aciklama: a.aciklama, anlik: a.anlik ? yerlesimAnlik() : undefined });
    if (a.aciklama) durum.duzenlemeler.pop();
    durum.yerlesimDevral = a.anlik ? anlikDevral(a.anlik) : durum.yerlesim;
    if (a.anlik) durum.secim = new Set();
    await modelYukle(a.model);
  }
  bilgiGoster(`Geri alındı: ${a.ad}`);
  geriDurumYaz();
}

async function ileriAl() {
  await nesneZinciri;
  const a = durum.ileri.pop();
  if (!a) return;
  if (a.tur === 'yerlesim') {
    durum.geri.push({ tur: 'yerlesim', ad: a.ad, anlik: yerlesimAnlik(), zaman: 0 });
    anlikUygula(a.anlik);
  } else {
    durum.geri.push({ tur: 'model', ad: a.ad, model: durum.model, aciklama: a.aciklama, anlik: a.anlik ? yerlesimAnlik() : undefined, zaman: 0 });
    if (a.aciklama) durum.duzenlemeler.push(a.aciklama);
    durum.yerlesimDevral = a.anlik ? anlikDevral(a.anlik) : durum.yerlesim;
    if (a.anlik) durum.secim = new Set();
    await modelYukle(a.model);
  }
  bilgiGoster(`Yinelendi: ${a.ad}`);
  geriDurumYaz();
}

function geriDurumYaz() {
  const g = durum.geri[durum.geri.length - 1], i = durum.ileri[durum.ileri.length - 1];
  $('geriAl').disabled = !g;
  $('ileriAl').disabled = !i;
  $('geriAl').title = g ? `Geri al: ${g.ad} (Ctrl+Z)` : 'Geri alınacak adım yok (Ctrl+Z)';
  $('ileriAl').title = i ? `Yinele: ${i.ad} (Ctrl+Y)` : 'Yinelenecek adım yok (Ctrl+Y)';
}

$('geriAl').addEventListener('click', geriAl);
$('ileriAl').addEventListener('click', ileriAl);

function gecmisYaz() {
  $('gecmisBaslik').hidden = durum.duzenlemeler.length > 0;
  $('ozetGecmis').textContent = durum.duzenlemeler.length ? `${durum.duzenlemeler.length} adım` : '';
  $('gecmisListe').innerHTML = durum.duzenlemeler.map((d) => `<li>${kacis(d)}</li>`).join('');
  geriDurumYaz();
}
// Düzenleme ve Geçmiş Bitir

// === Otomatik En Sağlam Başla ===
// guclendirAc: otomatik güçlendirme penceresini açar; parça seçiliyse yalnız o parça işlenir
function guclendirAc() {
  if (!durum.model) return;
  const p = durum.seciliParca, n = durum.secim.size;
  $('otoBaslik').textContent = p >= 0 ? `${parcaAdi(p)} parçasını güçlendir` : n > 1 ? `Seçili ${n} parçayı güçlendir` : 'Tüm modeli güçlendir';
  const kim = n > 1 ? `Seçili ${n} parça` : p >= 0 ? 'Bu parça' : 'Tüm parçalar';
  $('otoHedefMetin').textContent = `${kim} için en iyi baskı yönü ve dilimleyici ayarı önerilir; modelin şekli değişmez. ` +
    'Kalınlaştırma ve kaburga isteğe bağlıdır ve yalnız kapalı (watertight) parçalara uygulanır; diğer parçalara dokunulmaz.' +
    (n > 1 || p >= 0 ? '' : ' Tek bir parça için önce onu seçin.');
  $('otoHedef').value = durum.esik;
  // Dilimleyici projesinden (3MF) gelen parçalar zaten kullanıcının seçtiği yönde durur: varsayılan korunur
  const projeden = !!durum.projeTabla;
  $('otoYon').checked = !projeden;
  $('otoYonNot').textContent = projeden
    ? 'Dosya bir dilimleyici projesi: parçalar zaten senin seçtiğin yönde, varsayılan olarak korunur. İşaretlersen her parça yeniden yönlendirilir.'
    : 'Modelin şekli değişmez; yalnız tablada nasıl duracağı. İşaretlenen kırılma ve yükler dahil edilir.';
  $('otoSecenek').hidden = false;
  $('otoSonuc').hidden = true;
  $('otoSonuc').innerHTML = '';
  $('otoAktar').hidden = true;
  $('otoUygula').hidden = false;
  $('otoUygula').disabled = false;
  $('otomatikPencere').hidden = false;
}
$('otomatikAc').addEventListener('click', guclendirAc);
$('guclendirDugme').addEventListener('click', guclendirAc);
$('otoKapat').addEventListener('click', () => { $('otomatikPencere').hidden = true; });
// Güçlendirmeden sonra tek tıkla: yön + ayarlar dilimleyici projesine
$('otoAktar').addEventListener('click', () => {
  $('otomatikPencere').hidden = true;
  projeIndir(durum.secim.size ? [...durum.secim] : durum.yerlesim.map((y, i) => i));
});

$('otoUygula').addEventListener('click', async () => {
  if (!durum.model) return;
  // Zayıf noktalar yön seçiminden ÖNCE işaretlenir: yön, tırnakları katmanlara paralel getirecek
  // şekilde seçilsin (önceden sonra işaretleniyordu; yön en düz duruşu seçip dişleri dik bırakıyordu)
  const onNot = $('otoZayifIsaret').checked ? await zayifIsaretleAdim([...durum.secim]) : [];
  const govde = {
    ...ortakIstek(true),
    parcalar: [...durum.secim],
    kalinlastir: $('otoKalinlastir').checked,
    koru: $('otoKoru').checked,
    takviye: $('otoTakviye').checked,
    yon: $('otoYon').checked,
    hedef: Number($('otoHedef').value) || durum.esik,
    boyut: Number($('otoBoyut').value) || 2.5,
  };
  $('otoUygula').disabled = true;
  $('otoSecenek').hidden = true;
  const sonuc = $('otoSonuc');
  sonuc.hidden = false;
  sonuc.innerHTML = '<div class="yukleniyor-satir"><div class="donen"></div>Kalınlaştırma, takviye, yön taraması ve malzeme karşılaştırması yapılıyor…</div>';
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/otomatik`, govde);
    if (j.degisti) {
      geriEkle({ tur: 'model', ad: 'Otomatik güçlendirme', model: durum.model, aciklama: 'Otomatik güçlendirme' });
      durum.duzenlemeler.push('Otomatik: ' + j.aciklamalar.filter((a) => /eklendi|getirildi/.test(a)).join(' '));
    }
    durum.yonOnerileri = j.yonlar || [];
    durum.yonAday = durum.yonOnerileri[0] || null;
    if (j.malzeme) { durum.malzeme = j.malzeme; $('malzemeSec').value = j.malzeme; }
    if (j.degisti) {
      durum.yerlesimDevral = durum.yerlesim;
      durum.secim = new Set();
      await modelYukle(j.model);
      // Düzenleme parça sırasını değiştirmiş olabilir: işlenen gövdelerin yeni indeksleri
      if (govde.parcalar.length && j.parcalar?.length) secimAyarla(j.parcalar);
    }
    if (govde.yon && j.parcaYonlari?.length) {
      // Her parça kendi en iyi yönüne çevrilir (tek geri al adımı); kilitli plakadakiler hariç
      kaydet('Baskı yönü');
      const liste = [];
      for (const { parca, yon } of j.parcaYonlari) {
        if (!durum.yerlesim[parca] || kilitli(durum.yerlesim[parca].plaka)) continue;
        durum.yerlesim[parca].q.copy(new THREE.Quaternion().setFromUnitVectors(v3(yon).normalize(), Z));
        liste.push(parca);
      }
      yonSonrasi(liste, false);
    } else if (govde.yon) yonUygula(j.baskiYonu);
    yonListeYaz();
    sonuc.innerHTML = otoSonucYaz(j);
    // Zayıf noktalar: dirsek (şekil) ve baskıda güçlendirme (işaret)
    const ekNot = [...onNot, ...(await otoZayifAdim(govde.parcalar))];
    if (ekNot.length) sonuc.insertAdjacentHTML('beforeend', `<ul class="gecmis">${ekNot.map((a) => `<li>${kacis(a)}</li>`).join('')}</ul>`);
    $('otoUygula').hidden = true;
    $('otoAktar').hidden = false;
  } catch (err) {
    sonuc.innerHTML = `<p class="kirmizi-metin">Hata: ${kacis(err.message)}</p>`;
    $('otoUygula').disabled = false;
    $('otoSecenek').hidden = false;
  }
});

// zayifHedef: güçlendirilecek parçalar (seçim; yoksa görünen normal parçalar)
function zayifHedef(parcalar) {
  return parcalar?.length ? parcalar : durum.parcaGorunur.map((g, i) => (g && !durum.yerlesim[i].rol ? i : -1)).filter((i) => i >= 0);
}

// zayifIsaretleAdim: zayıf noktaları bulup kırılma yeri olarak işaretler (şekle dokunmaz). Kolay kopan
// çıkıntının kuvveti büyük tutulur: yön önerisi en çok onu korur.
async function zayifIsaretleAdim(parcalar) {
  try {
    const noktalar = (await jsonAl(`/api/model/${durum.model.id}/zayif`, { ...ortakIstek(), parcalar: zayifHedef(parcalar), yonler: zayifYonler(), maks: 15 })).noktalar || [];
    let n = 0;
    for (const z of noktalar.filter((x) => x.kuvvetN < 150)) {
      if (durum.yukler.some((y) => y.kirik && y.kok && Math.hypot(y.kok[0] - z.kok[0], y.kok[1] - z.kok[1], y.kok[2] - z.kok[2]) < 4)) continue;
      durum.yukler.push({ ad: `Zayıf nokta (oto) ${++n}`, kirik: true, oto: true, kok: z.kok, uc: z.uc, yonTip: 'bastir', kuvvet: Math.round(Math.min(100, Math.max(10, 1500 / z.kuvvetN))), yuzeyN: z.yanal, parca: z.parca });
    }
    if (n) { yukleriCiz(); yukListeYaz(); oturumKaydetZamanla(); }
    return [n ? `${n} zayıf nokta işaretlendi: 3MF'te bu bölgeler %100 dolgu, +2 duvar, yavaş basılır. (Tahmin oldukları için yönü değiştirmezler; yönü yalnız senin işaretlediğin kırılmalar belirler.)` : 'İşaretlenecek yeni zayıf nokta yok.'];
  } catch (err) {
    return [`Zayıf noktalar: ${err.message}`];
  }
}

// otoZayifAdim: zayıf noktaların köküne dirsek (isteğe bağlı, şekli değiştirir)
async function otoZayifAdim(parcalar) {
  const notlar = [];
  if (!$('otoDirsek').checked) return notlar;
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/duzenle`, { islem: 'zayif-dirsek', parcalar: zayifHedef(parcalar), yonler: zayifYonler(), malzeme: durum.malzeme, maksN: 150 });
    geriEkle({ tur: 'model', ad: 'Zayıf noktalara dirsek', model: durum.model, aciklama: j.aciklama });
    durum.duzenlemeler.push(j.aciklama);
    durum.yerlesimDevral = durum.yerlesim;
    await modelYukle(j);
    notlar.push(j.aciklama);
  } catch (err) {
    notlar.push(`Dirsek: ${err.message}`);
  }
  return notlar;
}

function otoSonucYaz(j) {
  const o = j.once, s = j.sonra;
  const satir = (ad, a, b, iyiAz, bicim) => {
    const ia = a == null ? '—' : bicim(a), ib = b == null ? '—' : bicim(b);
    const iyi = a != null && b != null && (iyiAz ? b < a : b > a);
    return `<tr><td>${ad}</td><td class="s">${ia}</td><td class="s ${iyi ? 'iyi-metin' : ''}">${ib}</td></tr>`;
  };
  const sf = (d) => (d.enKotuSF > 0 ? d.enKotuSF : null);
  return `<table class="karsilastir"><tr><th></th><th class="s">Önce</th><th class="s">Sonra</th></tr>` +
    satir('En ince duvar', o.kalinlik.MinMM, s.kalinlik.MinMM, false, (v) => `${fmt(v)} mm`) +
    satir(`İnce alan (&lt; ${fmt(durum.esik, 1)} mm)`, o.kalinlik.InceAlan, s.kalinlik.InceAlan, true, (v) => `${fmt(v, 0)} mm²`) +
    satir('Keskin iç köşe bölgesi', o.koseToplam, s.koseToplam, true, (v) => tamSayi(v)) +
    satir('En kötü güvenlik katsayısı', sf(o), sf(s), false, (v) => fmt(v, 2)) +
    satir('En yüksek katman riski', o.enYuksekRisk, s.enYuksekRisk, true, (v) => fmt(v, 0)) +
    `<tr><td>Malzeme</td><td class="s">${kacis(o.malzeme.ad)}</td><td class="s">${kacis(s.malzeme.ad)}</td></tr>` +
    `<tr><td>Baskı yönü</td><td></td><td class="s">${yonAdi(j.baskiYonu)}</td></tr></table>` +
    `<ul class="gecmis" style="margin-top:12px">${j.aciklamalar.map((a) => `<li>${kacis(a)}</li>`).join('')}</ul>` +
    `<p class="ipucu">${j.sureMs} ms · Yaklaşık tahmindir; kritik parçayı deneme baskısıyla doğrulayın.</p>`;
}
// Otomatik En Sağlam Bitir

// === Rapor ve İndirme Başla ===
$('disaAktar').addEventListener('click', () => {
  const m = $('disaAktarMenu');
  const ac = m.hidden;
  menuKapat();
  if (ac) disaPlakalarYaz();
  m.hidden = !ac;
});

// disaPlakalarYaz: dışa aktar menüsünde her dolu plaka için bir STL satırı
function disaPlakalarYaz() {
  const kap = $('disaPlakalar');
  kap.innerHTML = '';
  const tumu = durum.yerlesim.map((y, i) => i).filter((i) => durum.parcaGorunur[i]);
  const dolu = new Set(tumu.map((i) => durum.yerlesim[i].plaka)).size;
  const dugme = (html, eylem) => {
    const b = document.createElement('button');
    b.setAttribute('role', 'menuitem');
    b.innerHTML = html;
    b.onclick = () => { menuKapat(); eylem(); };
    kap.appendChild(b);
  };
  dugme(`${simge('kup')}<span>Projeyi kaydet (.fdmproje)<small>Düzenlemeler, yerleşim ve işaretler · Ctrl+S</small></span>`, () => projeKaydet());
  dugme(`${simge('indir')}<span>Dilimleyici projesi (3MF) — önerilen<small>${dolu} plaka, ${tumu.length} parça · yön, konum ve dayanım ayarları içinde</small></span>`, () => projeIndir(tumu));
  if (durum.yukler.length) dugme(`${simge('hedef')}<span>Kırılan bölgeden test parçası (3MF)<small>Yalnız işaretli bölgeler, tabladan itibaren</small></span>`, () => projeIndir(tumu, true));
  if (durum.secim.size) dugme(`${simge('kup')}<span>Yalnız seçilenler → 3MF<small>${durum.secim.size} parça · Ctrl+Shift+E</small></span>`, () => projeIndir([...durum.secim]));
  const ay = document.createElement('div');
  ay.className = 'menu-ayrac';
  kap.appendChild(ay);
  for (let k = 1; k <= durum.plakaSayisi; k++) {
    const liste = durum.yerlesim.map((y, i) => i).filter((i) => durum.yerlesim[i].plaka === k && durum.parcaGorunur[i]);
    if (!liste.length) continue;
    const tasan = liste.filter((i) => durum.yerlesim[i].sigmiyor).length;
    const b = document.createElement('button');
    b.setAttribute('role', 'menuitem');
    b.innerHTML = `${simge('izgara')}<span>Plaka ${k} → STL<small>${liste.length} parça, tabladaki yön ve konumuyla${tasan ? ` · ${tasan} parça taşıyor` : ''}</small></span>`;
    b.onclick = () => { menuKapat(); plakaStlIndir(k); };
    kap.appendChild(b);
  }
}
$('stlIndirHam').addEventListener('click', () => { menuKapat(); stlIndir(false); });

// stlIndir: yonlu = tabladaki yerleşim (görünen parçalar, her biri kendi yönü ve konumuyla);
// değilse model dosyadaki koordinatlarıyla (düzenlemeler dahil) indirilir.
// plakaStlIndir: plakanın görünen parçalarını tabla koordinatıyla (sol ön köşe 0,0) indirir
function plakaStlIndir(k) { return stlIndir(true, k); }

// gorunenPlaka: plakadaki görünen parçalar
function gorunenPlaka(k) {
  return durum.yerlesim.map((y, i) => i).filter((i) => durum.yerlesim[i].plaka === k && durum.parcaGorunur[i]);
}

// tablaMatrisi: parçanın kendi plakasına göre tabla koordinatı (sol ön köşe 0,0)
function tablaMatrisi(i) {
  const [cx, cy] = plakaMerkez(durum.yerlesim[i].plaka);
  return new THREE.Matrix4().makeTranslation(durum.tabla.w / 2 - cx, durum.tabla.d / 2 - cy, 0).multiply(parcaGruplari[i].matrixWorld);
}

function dosyaKaydet(href, ad) {
  const a = document.createElement('a');
  a.href = href;
  a.download = ad || '';
  document.body.appendChild(a);
  a.click();
  a.remove();
}

// projeIndir: parçaları plakalarıyla dilimleyici projesi (3MF) olarak indirir; sunucu
// dilimleyici ayarlarını (fan, sıcaklık, duvar, dolgu, hız, dikiş) dayanım için düzeltir.
// kritikBolgeler: parçadaki işaretli kırılma / yük noktalarını saran kutular (tabla koordinatı)
function kritikBolgeler(i) {
  const m = tablaMatrisi(i);
  const out = [];
  for (const y of durum.yukler) {
    if ((y.parca ?? parcaBul(y.uc || y.kok)) !== i) continue;
    const pts = [y.uc, y.kok].filter(Boolean).map((p) => new THREE.Vector3(...p).applyMatrix4(m));
    const mn = [0, 1, 2].map((k) => Math.min(...pts.map((p) => p.getComponent(k))) - 4);
    const mx = [0, 1, 2].map((k) => Math.max(...pts.map((p) => p.getComponent(k))) + 4);
    out.push([mn, mx]);
  }
  return out;
}

// Dışa aktarma seçenekleri: tarayıcıda saklanır, bir kez seçilir
const projeSec = Object.assign({ filament: '', kritik: true, hiz: false, destek: true }, JSON.parse(localStorage.getItem('projeSec') || '{}'));

// projeIndir: seçenek penceresini açar (test = yalnız kırılan bölgeyi içeren deneme parçası)
async function projeIndir(liste, test = false) {
  if (!durum.model) return;
  await nesneZinciri;
  liste = liste.filter((i) => durum.parcaGorunur[i] && !durum.bekleyenGizli.has(i));
  // Seçime giren modelin üstündeki kesici / ayar kutuları da gider
  const sl = new Set(liste);
  durum.yerlesim.forEach((y, i) => { if (y.rol && durum.parcaGorunur[i] && liste.some((j) => durum.yerlesim[j].plaka === y.plaka)) sl.add(i); });
  liste = [...sl];
  // Yalnız kesici / ayar kutusu seçiliyse: bulundukları plakaların modelleri de gider
  if (!liste.some((i) => !durum.yerlesim[i].rol)) {
    const plk = new Set(liste.map((i) => durum.yerlesim[i].plaka));
    liste = durum.yerlesim.map((y, i) => i).filter((i) => durum.parcaGorunur[i] && plk.has(durum.yerlesim[i].plaka));
  }
  if (!liste.some((i) => !durum.yerlesim[i].rol)) { hataGoster('Dışa aktarılacak görünür parça yok.'); return; }
  modelGrup.updateMatrixWorld(true);
  const bolge = liste.reduce((t, i) => t + kritikBolgeler(i).length, 0);
  $('projeBaslik').textContent = test ? 'Test parçası (3MF)' : 'Dilimleyiciye aktar (3MF)';
  $('projeAlt').textContent = test
    ? 'Yalnız işaretli kırılma / yük bölgesi, tabladan itibaren basılır: tüm parçayı basmadan ayarları denersiniz.'
    : `${liste.length} parça · yön, konum ve dayanım ayarları dosyanın içinde.`;
  $('projeFilament').value = projeSec.filament;
  $('projeKritik').checked = projeSec.kritik && bolge > 0;
  $('projeKritik').disabled = !bolge;
  $('projeKritikMetin').textContent = bolge
    ? `${bolge} işaretli bölge %100 dolgu, +2 duvar ve yavaş basılır; parçanın geri kalanı normal.`
    : 'İşaretli kırılma / yük yok. Dayanım sekmesinde "Kırıldığı yeri işaretle" ile ekleyin.';
  $('projeHiz').checked = projeSec.hiz;
  $('projeDestek').checked = projeSec.destek;
  $('projeSecenek').hidden = false;
  $('projeIcerik').hidden = true;
  $('projeIndirDugme').hidden = false;
  $('projeIndirDugme').disabled = test && !bolge;
  $('projeIndirDugme').onclick = () => {
    projeSec.filament = $('projeFilament').value;
    if (bolge) projeSec.kritik = $('projeKritik').checked;
    projeSec.hiz = $('projeHiz').checked;
    projeSec.destek = $('projeDestek').checked;
    localStorage.setItem('projeSec', JSON.stringify(projeSec));
    projeCalistir(liste, test);
  };
  if (test && !bolge) $('projeKritikMetin').textContent = 'Test parçası için önce kırıldığı yeri işaretleyin (Dayanım sekmesi → Kırıldığı yeri işaretle).';
  $('projePencere').hidden = false;
}

async function projeCalistir(liste, test) {
  $('projeIndirDugme').disabled = true;
  const bitir = isBaslat('3MF hazırlanıyor…');
  try {
    modelGrup.updateMatrixWorld(true);
    const plakalar = new Map();
    const { anaListe, ekler, sahipsiz } = nesneKur(liste);
    for (const i of anaListe) {
      const k = durum.yerlesim[i].plaka;
      if (!plakalar.has(k)) plakalar.set(k, []);
      plakalar.get(k).push({
        indeks: i, m: Array.from(tablaMatrisi(i).elements), bolgeler: kritikBolgeler(i),
        ekler: (ekler.get(i) || []).map((e) => ({ indeks: e, m: Array.from(tablaMatrisi(e).elements), rol: durum.yerlesim[e].rol || 'normal', ayar: durum.yerlesim[e].ayar })),
      });
    }
    if (sahipsiz.length) hataGoster(`${sahipsiz.length} kesici / ayar kutusu hiçbir modelin üstünde değil; dışa aktarılmadı.`);
    const sirali = [...plakalar.keys()].sort((a, b) => a - b);
    const hepsi = liste.length === durum.parcaGorunur.filter(Boolean).length;
    const ek = test ? 'test' : !hepsi && liste.length <= 3 ? `secim${liste.length}` : sirali.length === 1 ? `plaka${sirali[0]}` : 'plakalar';
    const r = await fetch(`/api/model/${durum.model.id}/3mf`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ...ortakIstek(), plakalar: sirali.map((k) => plakalar.get(k)), tablaW: durum.tabla.w, tablaD: durum.tabla.d, ek,
        filament: projeSec.filament, kritik: projeSec.kritik, hizOptimize: projeSec.hiz, kolayDestek: projeSec.destek, test,
      }),
    });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).hata || r.statusText);
    const cd = r.headers.get('Content-Disposition') || '';
    const ad = decodeURIComponent((cd.match(/filename\*=UTF-8''([^;]+)/) || [])[1] || 'model.3mf');
    let degisim = [];
    try { degisim = JSON.parse(decodeURIComponent((r.headers.get('X-Ayar-Degisim') || '').replace(/\+/g, ' ')) || '[]') || []; } catch { /* başlık yok */ }
    const url = URL.createObjectURL(await r.blob());
    dosyaKaydet(url, ad);
    setTimeout(() => URL.revokeObjectURL(url), 20000);
    durum.yonUyari = anaListeYonFarki(liste);
    projeSonucGoster(ad, Number(r.headers.get('X-Parca-Sayisi')) || liste.length, Number(r.headers.get('X-Plaka-Sayisi')) || sirali.length, degisim, r.headers.get('X-Ayar-Kaynak'), Number(r.headers.get('X-Kritik-Kutu')) || 0, test);
  } catch (err) {
    hataGoster(`3MF: ${err.message}`);
    $('projeIndirDugme').disabled = false;
  } finally {
    bitir();
  }
}

function anaListeYonFarki(liste) {
  return liste.filter((i) => !durum.yerlesim[i].rol && !yonDosyadaki(i)).length;
}

// yonDosyadaki: parça açılan dosyadaki yönünde mi (yalnız Z etrafında çevrilmiş olabilir)
function yonDosyadaki(i) {
  const q = durum.yerlesim[i]?.q;
  if (!q) return true;
  return Z.clone().applyQuaternion(q).z > 0.9999;
}

// nesneKur: dışa aktarılacak dilimleyici nesneleri. Aynı nesnede (3MF nesnesi ya da kullanıcı
// grubu) ve aynı plakadaki gövdeler tek nesne olur (ilk gövde ana, diğerleri parça). Kesici ve
// ayar kutuları en çok üst üste bindikleri modele bağlanır.
function nesneKur(liste) {
  modelGrup.updateMatrixWorld(true);
  const normal = liste.filter((i) => !durum.yerlesim[i].rol);
  const rollu = liste.filter((i) => durum.yerlesim[i].rol);
  const ekler = new Map();
  const ekle = (ana, i) => { if (!ekler.has(ana)) ekler.set(ana, []); ekler.get(ana).push(i); };
  const anaOf = new Map();
  const sec = new Set(normal);
  for (const n of durum.model.agac?.nesneler || []) {
    const tum = [...n.parcalar, ...(n.altlar || []).flatMap((a) => a.parcalar)].filter((i) => sec.has(i));
    const plk = new Map();
    for (const i of tum) { const k = durum.yerlesim[i].plaka; if (!plk.has(k)) plk.set(k, []); plk.get(k).push(i); }
    for (const g of plk.values()) for (const i of g.slice(1)) { anaOf.set(i, g[0]); ekle(g[0], i); }
  }
  const anaListe = normal.filter((i) => !anaOf.has(i));
  const kutu = (i) => new THREE.Box3().setFromObject(parcaGruplari[i]);
  const sahipsiz = [];
  for (const r of rollu) {
    const b = kutu(r);
    let en = -1, enH = 0;
    for (const i of normal) {
      if (durum.yerlesim[i].plaka !== durum.yerlesim[r].plaka) continue;
      const k = kutu(i).intersect(b);
      if (k.isEmpty()) continue;
      const s = k.getSize(new THREE.Vector3());
      const h = s.x * s.y * s.z;
      if (h > enH) { enH = h; en = i; }
    }
    if (en < 0) { sahipsiz.push(r); continue; }
    ekle(anaOf.get(en) ?? en, r);
  }
  return { anaListe, ekler, sahipsiz };
}

// projeSonucGoster: hangi ayarların değiştiğini pencerede gösterir
function projeSonucGoster(ad, n, plaka, degisim, kaynak, kutu, test) {
  const satir = degisim.map((d) => `<tr${d.anahtar ? '' : ' class="uyari-satir"'}><td>${d.anahtar ? '' : '⚠ '}${kacis(d.ad)}</td><td class="s soluk">${kacis(d.eski)}</td><td class="s iyi-metin">${kacis(d.yeni)}</td></tr>`).join('');
  const not = kaynak === 'yok'
    ? '<p class="dipnot kirmizi-metin">Bu model STL / G-code ile açıldı ve daha önce dilimleyici projesi (3MF) hiç açılmadı: duvar, dolgu, hız ve dikiş nesneye yazıldı; <b>sıcaklık ve fanı</b> dilimleyicide elle girin. Bir kez 3MF proje açarsanız sonraki aktarımlarda bunlar da otomatik olur.</p>'
    : kaynak === 'sablon' ? '<p class="dipnot">Yazıcı ve filament profili son açtığınız dilimleyici projesinden alındı.</p>' : '';
  const ekNot = [
    durum.yonUyari ? `<b class="kirmizi-metin">${durum.yonUyari} parçanın yönü açtığın dosyadakinden farklı</b> (En sağlam hale getir / yön önerisi çevirdi). İstemiyorsan parçaya sağ tık → "Dosyadaki yöne döndür", sonra yeniden aktar.` : '',
    kutu ? `${kutu} kritik bölgeye ayar kutusu (modifier) kondu: %100 dolgu, fazla duvar, yavaş.` : '',
    projeSec.hiz ? 'Hız optimize: parçanın geneli hızlı, yalnız kritik bölgeler yavaş basılır.' : '',
    test ? 'Test parçası: dilimleyici, işaretli bölgenin dışını "negatif hacim" ile keser; yalnız o kısım tabladan itibaren basılır.' : '',
    /^(PETG|ABS|ASA)/.test(projeSec.filament) ? `<b class="kirmizi-metin">${projeSec.filament}: tablaya önce ince bir kat yapıştırıcı stick (glue stick) sür.</b> Düz PEI tablaya çıplak basılırsa fazla yapışır, sökerken tablanın kaplamasını koparır. Baskı bitince tabla tamamen soğumadan sökme.` : '',
  ].filter(Boolean).map((x) => `<li>${x}</li>`).join('');
  $('projeSecenek').hidden = true;
  $('projeIndirDugme').hidden = true;
  $('projeIcerik').hidden = false;
  $('projeIcerik').innerHTML = `
    <p><b>${kacis(ad)}</b> indirildi: ${n} parça, ${plaka} plaka.</p>
    ${ekNot ? `<ul class="gecmis">${ekNot}</ul>` : ''}
    <p>Dilimleyicide (Creality Print / Orca / Bambu) açın. "Proje ayarları yüklensin mi" sorulursa <b>Evet</b> deyin, sonra yalnız <b>Dilimle</b>.</p>
    ${degisim.length ? `<table class="karsilastir"><tr><th>Dayanım için değişen ayar</th><th class="s">Eski</th><th class="s">Yeni</th></tr>${satir}</table>` : '<p>Ayarlar zaten dayanım için uygundu; değişiklik gerekmedi.</p>'}
    ${not}`;
  $('projeBaslik').textContent = 'Dilimleyici projesi hazır';
  $('projeAlt').textContent = '';
}
$('projeKapat').addEventListener('click', () => { $('projePencere').hidden = true; });

async function stlIndir(yonlu, plaka = 1, liste = null) {
  if (!durum.model) return;
  const indir = (href, ad) => {
    const a = document.createElement('a');
    a.href = href;
    a.download = ad || '';
    document.body.appendChild(a);
    a.click();
    a.remove();
  };
  if (!yonlu) { indir(`/api/model/${durum.model.id}/stl`); return; }
  const bitir = isBaslat('STL hazırlanıyor…');
  try {
    modelGrup.updateMatrixWorld(true);
    const secilen = (liste || gorunenPlaka(plaka)).filter((i) => durum.parcaGorunur[i] && !durum.yerlesim[i].rol);
    const parcalar = secilen.map((i) => ({ indeks: i, m: Array.from(tablaMatrisi(i).elements) }));
    const r = await fetch(`/api/model/${durum.model.id}/stl?ek=${liste ? `secim${liste.length}` : `plaka${plaka}`}`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parcalar }),
    });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).hata || r.statusText);
    const cd = r.headers.get('Content-Disposition') || '';
    const ad = decodeURIComponent((cd.match(/filename\*=UTF-8''([^;]+)/) || [])[1] || 'tabla.stl');
    const url = URL.createObjectURL(await r.blob());
    indir(url, ad);
    setTimeout(() => URL.revokeObjectURL(url), 10000);
    bilgiGoster(`${liste ? 'Seçim' : `Plaka ${plaka}`}: ${parcalar.length} parça indirildi (${ad}).`);
  } catch (err) {
    hataGoster(`STL: ${err.message}`);
  } finally {
    bitir();
  }
}

function ekranGoruntusu() {
  try {
    renderer.render(sahne, kamera);
    return tuval.toDataURL('image/jpeg', 0.85);
  } catch {
    return '';
  }
}

$('raporIndir').addEventListener('click', async () => {
  if (!durum.model) return;
  menuKapat();
  const b = $('raporIndir');
  b.disabled = true;
  const bitir = isBaslat('Rapor hazırlanıyor…');
  try {
    const govde = {
      ...ortakIstek(),
      gorsel: ekranGoruntusu(),
      yonAday: durum.yonAday,
      alternatifler: durum.yonOnerileri,
      duzenlemeler: durum.duzenlemeler,
    };
    const r = await fetch(`/api/model/${durum.model.id}/rapor`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(govde),
    });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).hata || r.statusText);
    const url = URL.createObjectURL(new Blob([await r.text()], { type: 'text/html' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = `${(durum.model.ad || 'model').replace(/\.stl$/i, '')}_rapor.html`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 10000);
    bilgiGoster('Rapor indirildi. Açıp "PDF olarak kaydet" ile PDF alabilirsiniz.');
  } catch (err) {
    hataGoster(`Rapor: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
});
// Rapor ve İndirme Bitir

// === Görünüm Ayarları Başla ===
$('renkModu').addEventListener('click', (e) => {
  const b = e.target.closest('button');
  if (!b) return;
  for (const x of $('renkModu').children) x.classList.toggle('secili', x === b);
  durum.renkModu = b.dataset.mod;
  $('lejant').hidden = durum.renkModu !== 'kalinlik' || !durum.kalinlik;
  renkle();
});
$('koseGoster').addEventListener('change', (e) => { for (const c of koseCizgileri) c.visible = e.target.checked; });
$('telKafes').addEventListener('change', (e) => { if (anaMalzeme) anaMalzeme.wireframe = e.target.checked; });
$('tablaGoster').addEventListener('change', (e) => { plakaGrup.visible = e.target.checked; kirlet(); });
$('kameraSifirla').addEventListener('click', kameraSifirla);

// kameraGorunum: hazır bakış açıları (sahne +Z yukarı, -Y ön)
function kameraGorunum(ad) {
  if (!durum.model) return;
  if (ad === 'izo') { kameraSifirla(); return; }
  const s = durum.sahneSinir;
  const cx = (s.x0 + s.x1) / 2, cy = (s.y0 + s.y1) / 2, h = s.h / 2;
  const boy = Math.max(Math.hypot(s.x1 - s.x0, s.y1 - s.y0, s.h), 10);
  const m = boy * 1.5;
  kontrol.target.set(cx, cy, h);
  const p = { ust: [0, -m * 0.001, m], on: [0, -m, 0], sag: [m, 0, 0] }[ad];
  kamera.position.set(cx + p[0], cy + p[1], h + p[2]);
  kontrol.update();
}
$('kameraGorunum').addEventListener('click', (e) => {
  const b = e.target.closest('[data-gorunum]');
  if (b) kameraGorunum(b.dataset.gorunum);
});
// Görünüm Ayarları Bitir

// === Denetçi Sekmeleri Başla ===
function sekmeAc(ad) {
  for (const b of $('sekmeler').children) b.classList.toggle('secili', b.dataset.sekme === ad);
  for (const s of document.querySelectorAll('.sekme-icerik')) s.hidden = s.dataset.sekme !== ad;
}
$('sekmeler').addEventListener('click', (e) => {
  const b = e.target.closest('[data-sekme]');
  if (b) sekmeAc(b.dataset.sekme);
});
// Denetçi Sekmeleri Bitir

// === Nesne İşlemleri Başla ===
// Sil, yalnız seçilenleri tut, çoğalt ve obje ekle sunucuda bellekte yeni bir model sürümü
// kurar (diskteki dosyaya yazılmaz). Gruplama yalnız arayüzdeki nesne ağacını değiştirir.
// Hepsi geri alınabilir.

// agacKopya: nesne ağacının düzenlenebilir kopyası; ağaçsız modelde her gövde ayrı nesnedir
function agacKopya() {
  const a = durum.model.agac;
  if (a?.nesneler?.length) return structuredClone(a);
  return { plakaSayisi: 1, nesneler: durum.model.parcalar.map((_, i) => ({ ad: parcaAdi(i), plaka: 1, parcalar: [i] })) };
}

// nesneSuz: nesnenin gövdelerini f(i) (yeni indeks ya da null) ile eşler; boş kalırsa null
function nesneSuz(n, f) {
  const parcalar = [], adlar = [];
  n.parcalar.forEach((i, k) => { const j = f(i); if (j != null) { parcalar.push(j); if (n.adlar) adlar.push(n.adlar[k]); } });
  const altlar = (n.altlar || []).map((a) => ({ ...a, parcalar: a.parcalar.map(f).filter((j) => j != null) })).filter((a) => a.parcalar.length);
  if (!parcalar.length && !altlar.length) return null;
  const y = { ...n, parcalar, altlar };
  if (n.adlar) y.adlar = adlar;
  return y;
}

// grupUyeleri: gövde bir kullanıcı grubundaysa grubun tüm gövdeleri, değilse yalnız kendisi
function grupUyeleri(i) {
  const n = durum.model?.agac?.nesneler?.find((x) => x.grup && x.parcalar.includes(i));
  return n ? n.parcalar.slice() : [i];
}

function aktifPlaka() {
  let k = durum.yerlesim[[...durum.secim][0]]?.plaka || 1;
  while (k <= durum.plakaSayisi && kilitli(k)) k++;
  return k;
}

function grupla(liste) {
  liste = [...new Set(liste)].sort((a, b) => a - b);
  if (!durum.model || liste.length < 2) { bilgiGoster('Gruplamak için en az iki parça seçin (Ctrl+tık).'); return; }
  kaydet('Grupla');
  const ag = agacKopya(), s2 = new Set(liste);
  const adlar = liste.map(parcaAdi);
  ag.nesneler = ag.nesneler.map((n) => nesneSuz(n, (i) => (s2.has(i) ? null : i))).filter(Boolean);
  const no = 1 + Math.max(0, ...ag.nesneler.map((n) => +(/^Grup (\d+)$/.exec(n.ad)?.[1] || 0)));
  ag.nesneler.push({ ad: `Grup ${no}`, plaka: durum.yerlesim[liste[0]].plaka, parcalar: liste, adlar, grup: true });
  durum.model.agac = ag;
  secimAyarla(liste);
  bilgiGoster(`${liste.length} parça "Grup ${no}" olarak gruplandı: tıklayınca birlikte seçilir ve taşınır (tek gövde için Alt+tık).`);
}

function grubuCoz(liste) {
  if (!durum.model || !liste.length) return;
  const s2 = new Set(liste);
  const ag = agacKopya();
  let cozulen = 0;
  const yeni = ag.nesneler.flatMap((n) => {
    const tum = [...n.parcalar, ...(n.altlar || []).flatMap((a) => a.parcalar)];
    if (tum.length < 2 || !tum.some((i) => s2.has(i))) return [n];
    cozulen++;
    return tum.map((i) => ({ ad: parcaAdi(i), plaka: n.plaka, parcalar: [i] }));
  });
  if (!cozulen) { bilgiGoster('Seçimde çözülecek grup ya da çok gövdeli nesne yok.'); return; }
  kaydet('Grubu çöz');
  ag.nesneler = yeni;
  durum.model.agac = ag;
  parcaListeYaz();
  secimAyarla(liste);
  bilgiGoster(`${cozulen} nesne gövdelerine ayrıldı.`);
}

// agacEsle: sunucunun gövde eşlemesine göre nesne ağacını yeni sürüme taşır; kopyalar ve
// eklenen dosyanın nesneleri yeni düğüm olur
function agacEsle(j) {
  const inv = new Map(), kopya = new Map();
  j.eslem.forEach((o, i) => { if (o >= 0) inv.set(o, i); });
  j.kaynak.forEach((o, i) => { if (o >= 0) kopya.set(o, i); });
  const ag = agacKopya();
  const nesneler = ag.nesneler.map((n) => nesneSuz(n, (i) => inv.get(i) ?? null)).filter(Boolean);
  for (const n of ag.nesneler) {
    const k = nesneSuz(n, (i) => kopya.get(i) ?? null);
    if (k) nesneler.push({ ...k, ad: `${n.ad} (kopya)` });
  }
  for (const n of j.ekNesneler || []) nesneler.push(n);
  return { plakaSayisi: ag.plakaSayisi || 1, nesneler };
}

// nesneSonucu: sunucunun döndürdüğü yeni sürümü yerleşim, görünürlük ve ağaç taşınarak açar
async function nesneSonucu(j, ad, hedefPlaka) {
  const Y = durum.yerlesim;
  const devral = j.eslem.map((o, i) => {
    if (o >= 0) return yerKopya(Y[o]);
    const k = j.kaynak[i];
    if (k >= 0) return yerKopya(Y[k], { yeni: true });
    return null;
  });
  Object.assign(devral, {
    gorunur: j.eslem.map((o) => (o >= 0 ? durum.parcaGorunur[o] !== false : true)),
    plakaSayisi: durum.plakaSayisi,
    kilit: [...durum.plakaKilit],
    hedefPlaka,
    agac: agacEsle(j),
  });
  // Yükler ve kırılma işaretleri gövdeleriyle taşınır; silinen gövdedekiler kalkar
  const inv = new Map();
  j.eslem.forEach((o, i) => { if (o >= 0) inv.set(o, i); });
  durum.yukler = durum.yukler.filter((y) => y.parca == null || inv.has(y.parca)).map((y) => (y.parca == null ? y : { ...y, parca: inv.get(y.parca) }));
  geriEkle({ tur: 'model', ad, model: durum.model, anlik: yerlesimAnlik() });
  const yeniler = j.eslem.map((o, i) => (o < 0 ? i : -1)).filter((i) => i >= 0);
  durum.sonEklenen = yeniler;
  durum.kalinlikTasinan = kalinlikEsle(j);
  // Bu sırada yapılan seçim ve sırada bekleyen silmeler yeni indekslere taşınır
  const tasi = (l) => l.map((i) => inv.get(i)).filter((i) => i != null);
  const secimSonra = yeniler.length ? yeniler : tasi([...durum.secim]);
  ileriEslem.set(durum.model.id, { id: j.id, inv });
  durum.bekleyenGizli = new Set(tasi([...durum.bekleyenGizli]));
  durum.secim = new Set();
  durum.yerlesimDevral = devral;
  await modelYukle(j);
  if (secimSonra.length) secimAyarla(secimSonra.filter((i) => !durum.bekleyenGizli.has(i)));
  return yeniler.length;
}

// Nesne işlemleri sıraya girer: art arda silmede her biri öncekinin sonucuna uygulanır
// (eskiden ikinci istek eski sürüme gidip ilk silineni geri getiriyordu)
let nesneZinciri = Promise.resolve();
const ileriEslem = new Map(); // eski model id → { id: yeni id, inv: eski indeks → yeni indeks }
function indeksTasi(liste, id) {
  let l = liste;
  while (durum.model && id !== durum.model.id) {
    const e = ileriEslem.get(id);
    if (!e) return [];
    l = l.map((i) => e.inv.get(i)).filter((i) => i != null);
    id = e.id;
  }
  return l;
}

// kalinlikEsle: eski kalınlık değerlerini yeni sürümün gövdelerine kopyalar (her gövde eşli
// ve aynı üçgen sayısındaysa); yoksa null ve kalınlık sunucudan gelir
function kalinlikEsle(j) {
  const eski = durum.kalinlik, ep = durum.model.parcalar;
  if (!eski || !j.kalinlikTasindi) return null; // sunucu üçgen sırasının aynı kaldığını doğruladı
  const son = j.parcalar.reduce((m, p) => Math.max(m, p.son), 0);
  const d = new Float32Array(son);
  for (let i = 0; i < j.parcalar.length; i++) {
    const o = j.eslem[i] >= 0 ? j.eslem[i] : j.kaynak[i];
    const p = j.parcalar[i], q = ep[o];
    if (!q || q.son - q.bas !== p.son - p.bas) return null;
    d.set(eski.subarray(q.bas, q.son), p.bas);
  }
  return d;
}

function nesneIslem(islem, liste) {
  if (!durum.model || !liste.length) return;
  liste = [...new Set(liste)].filter((i) => !durum.bekleyenGizli.has(i));
  if (!liste.length) return;
  const n = durum.model.parcalar.length, kalan = n - durum.bekleyenGizli.size;
  if (islem === 'sil' && liste.length >= kalan) { bilgiGoster('Tüm parçalar silinemez; en az bir parça kalmalı.'); return; }
  if (islem === 'tut' && liste.length >= kalan) return;
  // Anında: kalkacak gövdeler gizlenir, seçimden çıkar; sunucu işi sırayla arka planda yapar
  const id0 = durum.model.id;
  const s2 = new Set(liste);
  const gizle = islem === 'sil' ? liste : islem === 'tut' ? durum.model.parcalar.map((_, i) => i).filter((i) => !s2.has(i)) : [];
  if (gizle.length) {
    for (const i of gizle) durum.bekleyenGizli.add(i);
    parcaGorunurluk();
    secimAyarla([...durum.secim].filter((i) => !durum.bekleyenGizli.has(i)));
  }
  const is = nesneZinciri.then(() => nesneCalistir(islem, liste, id0, gizle));
  nesneZinciri = is.catch(() => {});
  return is;
}

async function nesneCalistir(islem, liste, id0, gizle) {
  const l = indeksTasi(liste, id0);
  const ad = { sil: `Sil (${l.length} parça)`, tut: `Yalnız ${l.length} parçayı tut`, cogalt: `Çoğalt (${l.length} parça)` }[islem];
  if (!l.length) return;
  const bitir = isBaslat(`${ad}…`);
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/nesne`, { islem, parcalar: l });
    await nesneSonucu(j, ad);
  } catch (err) {
    for (const i of indeksTasi(gizle, id0)) durum.bekleyenGizli.delete(i);
    parcaGorunurluk();
    hataGoster(`${ad}: ${err.message}`);
  } finally {
    bitir();
  }
}

// objeEkle: başka bir dosyayı mevcut sahneye ekler (seçili parçanın plakasına)
async function objeEkle(dosya) {
  if (!durum.model) { dosyaYukle(dosya); return; }
  await nesneZinciri; // sıradaki silmeler önce bitsin
  const bitir = isBaslat(`Ekleniyor: ${dosya.name}`);
  yukGoster(`Ekleniyor: ${dosya.name}`, null);
  try {
    const r = await fetch(`/api/model/${durum.model.id}/nesne-ekle?ad=${encodeURIComponent(dosya.name)}`, { method: 'POST', body: dosya });
    const j = await r.json().catch(() => ({ hata: r.statusText }));
    if (!r.ok) throw new Error(j.hata || r.statusText);
    const sayi = await nesneSonucu(j, `Obje ekle: ${dosya.name}`, aktifPlaka());
    bilgiGoster(`${dosya.name} eklendi (${sayi} gövde). Dosyalara bir şey yazılmadı; Dışa aktar ile STL alabilirsiniz.`);
  } catch (err) {
    $('yukleniyor').hidden = true;
    hataGoster(`Obje eklenemedi: ${err.message}`);
  } finally {
    bitir();
  }
}
$('ekleGirdi').addEventListener('change', (e) => {
  const f = e.target.files[0];
  if (f) objeEkle(f);
  e.target.value = '';
});
// Nesne İşlemleri Bitir

// === Parça Rolleri ve Şekiller Başla ===
// Dilimleyicideki gibi: bir gövde "kesici" (negatif hacim: bindiği modelden çıkarılır) ya da
// "ayar kutusu" (modifier: içinde kalan bölge farklı ayarla basılır) yapılabilir. Kesme işini
// dilimleyici yapar; 3MF'te kesici bindiği nesnenin parçası olarak yazılır. Analizler kesilmemiş
// geometri üzerindedir.
const ROLLER = {
  negatif: { ad: 'Kesici', renk: 0xef4444 },
  ayar: { ad: 'Ayar kutusu', renk: 0x3b82f6 },
};
const AYAR_HAZIR = {
  saglam: { ad: '%100 dolgu + 6 duvar', ayar: { sparse_infill_density: '100%', wall_loops: '6' } },
  yavas: { ad: 'Yavaş ve sağlam (dış 40 mm/s, %50 dolgu)', ayar: { outer_wall_speed: '40', inner_wall_speed: '60', sparse_infill_density: '50%', wall_loops: '5' } },
  destekYok: { ad: 'Destek yok', ayar: { enable_support: '0' } },
};
const rolMalzeme = {};
function rolGorunum() {
  if (!durum.yerlesim) return;
  parcaMeshleri.forEach((m, i) => {
    const r = durum.yerlesim[i]?.rol;
    if (!r) { if (m.material !== anaMalzeme && !m.userData.secimGecici) m.material = anaMalzeme; return; }
    m.material = rolMalzeme[r] || (rolMalzeme[r] = new THREE.MeshLambertMaterial({ color: ROLLER[r].renk, transparent: true, opacity: 0.38, depthWrite: false, side: THREE.DoubleSide }));
    m.renderOrder = 3;
  });
  kirlet();
}

function rolAyarla(liste, rol, hazir = 'saglam') {
  liste = hareketli(liste);
  if (!liste.length) return;
  kaydet(rol ? `${ROLLER[rol].ad} yap` : 'Normal parça yap');
  for (const i of liste) {
    const y = durum.yerlesim[i];
    y.rol = rol || undefined;
    y.ayar = rol === 'ayar' ? { ...AYAR_HAZIR[hazir].ayar } : undefined;
  }
  rolGorunum();
  parcaListeYaz();
  if (rol === 'negatif') bilgiGoster('Kesici: bindiği modelden çıkarılır (dilimleyicide). Sürükleyerek konumla, PgUp / PgDn ile yükselt / alçalt.');
  else if (rol === 'ayar') bilgiGoster(`Ayar kutusu (${AYAR_HAZIR[hazir].ad}): içinde kalan bölge bu ayarla basılır.`);
  else bilgiGoster('Normal parça yapıldı.');
}

// zKaydir: seçili parçaları tabladan yukarı / aşağı kaydırır (kesiciyi modelin üstüne bindirmek için)
function zKaydir(liste, dz) {
  liste = hareketli(liste);
  if (!liste.length) return;
  kaydet('Yükseklik', true);
  for (const i of liste) durum.yerlesim[i].z = Math.max(-500, Math.min(1000, (durum.yerlesim[i].z || 0) + dz));
  parcalariYerlestir(liste);
  kirlet();
  const z = durum.yerlesim[liste[0]].z;
  $('sbSecim').textContent = `Yükseklik: ${fmt(z, 1)} mm · PgUp / PgDn (Shift: 10 mm) · Home: tablaya indir`;
}
function tablayaIndir(liste) {
  liste = hareketli(liste).filter((i) => durum.yerlesim[i].z);
  if (!liste.length) return;
  kaydet('Tablaya indir');
  for (const i of liste) durum.yerlesim[i].z = 0;
  parcalariYerlestir(liste);
  kirlet();
}

// --- Boyut / ölçek penceresi ---
function boyutAc(liste) {
  liste = hareketli(liste);
  if (!liste.length) return;
  const i = liste[0], p = durum.model.parcalar[i], s = durum.yerlesim[i].s || [1, 1, 1];
  const ham = [0, 1, 2].map((k) => p.max[k] - p.min[k]);
  $('boyutBaslik').textContent = liste.length > 1 ? `${liste.length} parçayı ölçekle` : `${parcaAdi(i)} · boyut`;
  ['boyX', 'boyY', 'boyZ'].forEach((id, k) => { $(id).value = (ham[k] * s[k]).toFixed(2); $(id).dataset.ham = ham[k]; });
  $('boyYuzde').value = Math.round(s[0] * 100);
  $('boyutPencere').hidden = false;
  const oran = () => $('boyOran').checked;
  const guncelle = (k) => {
    const yeni = Number($(['boyX', 'boyY', 'boyZ'][k]).value) / ham[k];
    if (!(yeni > 0)) return;
    if (oran()) {
      ['boyX', 'boyY', 'boyZ'].forEach((id, j) => { if (j !== k) $(id).value = (ham[j] * yeni).toFixed(2); });
      $('boyYuzde').value = Math.round(yeni * 100);
    }
  };
  ['boyX', 'boyY', 'boyZ'].forEach((id, k) => { $(id).oninput = () => guncelle(k); });
  $('boyYuzde').oninput = () => { const f = Number($('boyYuzde').value) / 100; if (f > 0) ['boyX', 'boyY', 'boyZ'].forEach((id, j) => { $(id).value = (ham[j] * f).toFixed(2); }); };
  $('boyUygula').onclick = () => {
    const yeni = ['boyX', 'boyY', 'boyZ'].map((id, k) => Number($(id).value) / ham[k]);
    if (!yeni.every((x) => x > 0.001 && x < 1000)) { hataGoster('Geçersiz boyut.'); return; }
    kaydet('Ölçekle');
    // Birden çok parçada oran aynı uygulanır
    for (const j of liste) durum.yerlesim[j].s = Math.abs(yeni[0] - 1) + Math.abs(yeni[1] - 1) + Math.abs(yeni[2] - 1) < 1e-6 ? undefined : yeni.slice();
    parcalariYerlestir(liste);
    $('boyutPencere').hidden = true;
    kirlet();
    bilgiGoster('Ölçeklendi. Analizler (kalınlık, zayıf nokta) ölçeksiz geometriye göredir; dışa aktarma ölçekli yazar.');
  };
}
$('boyIptal').addEventListener('click', () => { $('boyutPencere').hidden = true; });

// --- Hazır şekiller: STL tarayıcıda üretilip "Obje ekle" ile sahneye girer ---
function stlUret(ucgenler) {
  const b = new ArrayBuffer(84 + ucgenler.length * 50);
  const d = new DataView(b);
  d.setUint32(80, ucgenler.length, true);
  let o = 84;
  for (const t of ucgenler) {
    o += 12; // normal: dilimleyici sarım sırasından hesaplar
    for (const v of t) { d.setFloat32(o, v[0], true); d.setFloat32(o + 4, v[1], true); d.setFloat32(o + 8, v[2], true); o += 12; }
    o += 2;
  }
  return b;
}
function sekilUcgenleri(tur, a) {
  const u = [];
  const dortgen = (p, q, r, s) => { u.push([p, q, r], [p, r, s]); };
  if (tur === 'kutu') {
    const k = (i) => [i & 1 ? a : 0, i & 2 ? a : 0, i & 4 ? a : 0];
    for (const [p, q, r, s] of [[0, 2, 3, 1], [4, 5, 7, 6], [0, 1, 5, 4], [2, 6, 7, 3], [0, 4, 6, 2], [1, 3, 7, 5]]) dortgen(k(p), k(q), k(r), k(s));
  } else if (tur === 'silindir' || tur === 'koni') {
    const n = 48, r0 = a / 2, r1 = tur === 'koni' ? 0.001 : a / 2;
    const c = (r, i, z) => [r0 + r * Math.cos((i / n) * 2 * Math.PI), r0 + r * Math.sin((i / n) * 2 * Math.PI), z];
    for (let i = 0; i < n; i++) {
      u.push([[r0, r0, 0], c(r0, i + 1, 0), c(r0, i, 0)]);
      u.push([[r0, r0, a], c(r1, i, a), c(r1, i + 1, a)]);
      dortgen(c(r0, i, 0), c(r0, i + 1, 0), c(r1, i + 1, a), c(r1, i, a));
    }
  } else {
    const n = 32, m = 16, r = a / 2;
    const k = (i, j) => { const t = (j / m) * Math.PI, f = (i / n) * 2 * Math.PI; return [r + r * Math.sin(t) * Math.cos(f), r + r * Math.sin(t) * Math.sin(f), r + r * Math.cos(t)]; };
    for (let j = 0; j < m; j++) for (let i = 0; i < n; i++) {
      if (j > 0) u.push([k(i, j), k(i, j + 1), k(i + 1, j + 1)].reverse());
      if (j < m - 1) u.push([k(i, j), k(i + 1, j + 1), k(i + 1, j)].reverse());
    }
  }
  return u;
}
const SEKIL_AD = { kutu: 'Kutu', silindir: 'Silindir', koni: 'Koni', kure: 'Küre' };
async function sekilEkle(tur, rol) {
  if (!durum.model) { hataGoster('Önce bir model açın.'); return; }
  const a = 20;
  const dosya = new File([stlUret(sekilUcgenleri(tur, a))], `${SEKIL_AD[tur]} ${a} mm.stl`, { type: 'model/stl' });
  durum.sonEklenen = [];
  await objeEkle(dosya);
  const yeni = durum.sonEklenen || [];
  if (yeni.length) { secimAyarla(yeni); if (rol) rolAyarla(yeni, rol); }
}
function sekilMenu(x, y) {
  const o = [{ baslik: 'Şekil ekle', alt: '20 mm; sonra Boyut ile ölçekle, sürükleyerek konumla' }];
  for (const t of ['kutu', 'silindir', 'koni', 'kure']) o.push({ ad: SEKIL_AD[t], simge: 'kup', eylem: () => sekilEkle(t) });
  o.push('-', { grup: 'Dilimleyici araçları' });
  o.push({ ad: 'Kesici kutu', alt: 'Bindiği modelden çıkarılır (delik, kanal, kesme)', simge: 'carpi', eylem: () => sekilEkle('kutu', 'negatif') });
  o.push({ ad: 'Kesici silindir', alt: 'Delik açmak için', simge: 'carpi', eylem: () => sekilEkle('silindir', 'negatif') });
  o.push({ ad: 'Ayar kutusu', alt: 'İçindeki bölge %100 dolgu + 6 duvar', simge: 'kalkan', eylem: () => sekilEkle('kutu', 'ayar') });
  menuGoster($('baglamMenu'), x, y, o);
}
$('sekilDugme').addEventListener('click', (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); sekilMenu(r.left, r.bottom + 4); });

// --- Proje dosyası (.fdmproje) ---
async function projeKaydet() {
  if (!durum.model) return;
  await nesneZinciri;
  const bitir = isBaslat('Proje kaydediliyor…');
  try {
    const oturum = { ...oturumAnlik(), duzenlemeler: durum.duzenlemeler, baskiYonu: durum.baskiYonu };
    const r = await fetch(`/api/model/${durum.model.id}/proje-kaydet`, { method: 'POST', body: JSON.stringify(oturum) });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).hata || r.statusText);
    const cd = r.headers.get('Content-Disposition') || '';
    const ad = decodeURIComponent((cd.match(/filename\*=UTF-8''([^;]+)/) || [])[1] || 'model.fdmproje');
    const url = URL.createObjectURL(await r.blob());
    dosyaKaydet(url, ad);
    setTimeout(() => URL.revokeObjectURL(url), 30000);
    durum.kayitAdim = durum.geri.length;
    bilgiGoster(`Proje kaydedildi: ${ad}. Aç ile açınca düzenlemeler, yerleşim ve işaretler olduğu gibi gelir.`);
  } catch (err) {
    hataGoster(`Proje kaydedilemedi: ${err.message}`);
  } finally {
    bitir();
  }
}
// Parça Rolleri ve Şekiller Bitir

// === Klavye Kısayolları Başla ===
window.addEventListener('keydown', (e) => {
  if (e.target.closest?.('input, select, textarea')) return;
  const k = e.key.toLowerCase();
  if (e.ctrlKey && k === 'o') { e.preventDefault(); $('dosyaGirdi').click(); return; }
  if (e.ctrlKey && (k === 'w' || e.code === 'KeyW')) { e.preventDefault(); modelKapat(); return; }
  if ((e.ctrlKey || e.metaKey) && (k === 's' || e.code === 'KeyS')) { e.preventDefault(); projeKaydet(); return; }
  if ((e.key === 'PageUp' || e.key === 'PageDown') && durum.secim.size) { e.preventDefault(); zKaydir([...durum.secim], (e.key === 'PageUp' ? 1 : -1) * (e.shiftKey ? 10 : 1)); return; }
  // Geri al / yinele: Ctrl+Z, Ctrl+Y, Ctrl+Shift+Z (Türkçe klavyede de e.code ile)
  if ((e.ctrlKey || e.metaKey) && (k === 'z' || e.code === 'KeyZ')) { e.preventDefault(); e.shiftKey ? ileriAl() : geriAl(); return; }
  if ((e.ctrlKey || e.metaKey) && (k === 'y' || e.code === 'KeyY')) { e.preventDefault(); ileriAl(); return; }
  if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.code === 'KeyE') { e.preventDefault(); if (durum.model) projeIndir(durum.secim.size ? [...durum.secim] : durum.yerlesim.map((y, i) => i)); return; }
  if ((e.ctrlKey || e.metaKey) && (k === 'e' || e.code === 'KeyE')) { e.preventDefault(); if (!$('disaAktar').disabled) $('disaAktar').click(); return; }
  if (e.key === '?' || e.key === 'F1') { e.preventDefault(); $('kisayolPencere').hidden = false; return; }
  if ((e.ctrlKey || e.metaKey) && (k === 'a' || e.code === 'KeyA') && durum.model) { e.preventDefault(); tumunuSec(); return; }
  if ((e.ctrlKey || e.metaKey) && (k === 'i' || e.code === 'KeyI')) { e.preventDefault(); $('ekleGirdi').click(); return; }
  if ((e.ctrlKey || e.metaKey) && (k === 'd' || e.code === 'KeyD') && durum.model) { e.preventDefault(); if (durum.secim.size) nesneIslem('cogalt', [...durum.secim]); else bilgiGoster('Çoğaltmak için önce parça seçin.'); return; }
  if ((e.ctrlKey || e.metaKey) && (k === 'g' || e.code === 'KeyG') && durum.model) { e.preventDefault(); e.shiftKey ? grubuCoz([...durum.secim]) : grupla([...durum.secim]); return; }
  if ((e.key === 'Delete' || e.key === 'Backspace') && durum.model && durum.secim.size && !e.ctrlKey) { e.preventDefault(); nesneIslem('sil', [...durum.secim]); return; }
  if (e.ctrlKey || e.metaKey || !durum.model) return;
  if (e.key === 'Escape' && !durum.secMod && $('baglamMenu').hidden && durum.secim.size) { parcaSec(-1); return; }
  if (k === 'f') secimOdaklan();
  else if (k === 'h' && e.altKey) { e.preventDefault(); tumunuGoster(); }
  else if (k === 'h' && durum.secim.size) parcaGizle([...durum.secim], true);
  else if (e.key === 'Home' || k === '0') kameraSifirla();
  else if (['1', '2', '3'].includes(k)) $('renkModu').children[+k - 1].click();
  else if (k === 'a') plakalaraSigdir();
  else if (k === 'r') dondur90('z');
  else if (e.key.startsWith('Arrow') && durum.secim.size) {
    // Seçili parçaları tablada kaydır: 1 mm (Shift: 10 mm); kilitli plakadakiler kımıldamaz
    e.preventDefault();
    const liste = hareketli([...durum.secim]);
    if (!liste.length) return;
    const a = e.shiftKey ? 10 : 1;
    const d = { ArrowLeft: [-a, 0], ArrowRight: [a, 0], ArrowUp: [0, a], ArrowDown: [0, -a] }[e.key];
    kaydet('Kaydır', true);
    for (const i of liste) parcaTasi(i, d[0], d[1]);
    tablaGuncelle();
  } else if (k === 'g') guclendirAc();
  else if (k === 'p') yonOner();
});
$('kisayolKapat').addEventListener('click', () => { $('kisayolPencere').hidden = true; });

// tumunuSec: görünen tüm parçaları seçer (Ctrl+A)
function tumunuSec() {
  if (!durum.model) return;
  secimAyarla(durum.parcaGorunur.map((g, i) => (g ? i : -1)).filter((i) => i >= 0));
}
// Klavye Kısayolları Bitir

// === Kırılma İşaretleme Başla ===
$('kirikIsaretle').addEventListener('click', () => secimBaslat('kirikKok'));
// Kırılma İşaretleme Bitir

// === Düşme Testi Başla ===
$('temasZemin').addEventListener('change', (e) => {
  const v = Number(e.target.value);
  $('temasOzel').hidden = v !== 0;
  if (v) $('temasK').value = v;
});

async function dusmeHesapla() {
  if (!durum.model) return;
  const b = $('dusmeHesapla');
  b.disabled = true;
  const bitir = isBaslat('Düşme simüle ediliyor…');
  try {
    const d = await jsonAl(`/api/model/${durum.model.id}/dusme`, {
      ...ortakIstek(),
      yukseklikM: (Number($('dusmeYukseklik').value) || 100) / 100,
      ekKutleG: Number($('ekKutle').value) || 0,
      temasK: Number($('temasK').value) || 2000,
    });
    dusmeYaz(d);
    $('dusmeSonuc').scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  } catch (err) {
    hataGoster(`Düşme testi: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
}
$('dusmeHesapla').addEventListener('click', dusmeHesapla);

function dusmeYaz(d) {
  const k = d.kutle;
  // Özet: en zayıf noktanın dayanabileceği en fazla yükseklik
  const enKotu = (d.noktalar || []).map((n) => n.enKotu).sort((a, b) => a.hMaksCM - b.hMaksCM)[0];
  let h = '';
  if (enKotu) {
    const H = d.yukseklikM * 100, kirilir = enKotu.sf < 1;
    $('ozetDusme').innerHTML = `<span class="${kirilir ? 'kirmizi-metin' : 'iyi-metin'}">${kirilir ? 'kırılır' : 'dayanır'}</span> · maks ${fmt(enKotu.hMaksCM, 0)} cm`;
    h += `<div class="sonuc-kart"><h4>${fmt(H, 0)} cm düşme ${rozet(kirilir ? 'kırılır' : enKotu.sf < 2 ? 'riskli' : '', kirilir ? 'kırılır' : enKotu.sf < 2 ? 'sınırda' : 'dayanır')}</h4>` +
      `<p>En zayıf nokta en fazla <span class="buyuk-sayi">${fmt(enKotu.hMaksCM, 0)} cm</span> yükseklikten düşmeye dayanır (en kötü yön: ${kacis(enKotu.yon)}).</p></div>`;
  } else $('ozetDusme').textContent = `${fmt(k.toplamG, 0)} g`;
  h += `<div class="sonuc-kart"><h4>Kütle ve darbe</h4><dl class="bilgi">` +
    `<dt>Baskı kütlesi (tahmini)</dt><dd>${fmt(k.baskiG, 0)} g</dd>` +
    `<dt>Ek kütle</dt><dd>${fmt(k.ekG, 0)} g</dd>` +
    `<dt>Toplam</dt><dd><b>${fmt(k.toplamG, 0)} g</b></dd>` +
    `<dt>Varsayım</dt><dd>${fmt(k.kabukMM, 2)} mm duvar, %${fmt(k.dolguOran * 100, 0)} dolgu</dd>` +
    `<dt>Çarpma hızı</dt><dd>${fmt(d.hizMS, 2)} m/s</dd>` +
    `<dt>Enerji</dt><dd>${fmt(d.enerjiJ, 2)} J</dd></dl></div>`;
  for (const n of d.noktalar || []) {
    const e = n.enKotu;
    const sev = e.sf < 1 ? 'kırılır' : e.sf < 2 ? 'riskli' : 'güvenli';
    h += `<div class="sonuc-kart"><h4>${kacis(n.ad)} ${rozet(sev, `${fmt(d.yukseklikM * 100, 0)} cm: SF ${fmt(e.sf, 2)}`)}</h4>` +
      `<p class="ipucu">En kötü düşme yönü <b>${e.yon}</b>: bu çıkıntı en fazla <span class="buyuk-sayi">${fmt(e.hMaksCM, 0)} cm</span> yükseklikten düşmeye dayanır.</p>` +
      `<table class="mini-tablo"><tr><th>Yön</th><th class="s">Kuvvet</th><th class="s">Gerilme</th><th class="s">SF</th><th class="s">Maks. H</th></tr>` +
      n.yonler.map((y) => `<tr class="${y.sf < 1 ? 'zayif' : ''}"><td>${y.yon}</td><td class="s">${fmt(y.kuvvetN, 0)} N</td><td class="s">${fmt(y.gerilmeMPa, 1)} MPa</td><td class="s">${fmt(y.sf, 2)}</td><td class="s">${fmt(y.hMaksCM, 0)} cm</td></tr>`).join('') +
      `</table>${n.uyarilar?.length ? `<ul>${n.uyarilar.map((u) => `<li>${kacis(u)}</li>`).join('')}</ul>` : ''}</div>`;
  }
  h += `<div class="sonuc-kart"><ul>${(d.notlar || []).map((x) => `<li>${kacis(x)}</li>`).join('')}</ul></div>`;
  $('dusmeSonuc').innerHTML = h;
}
// Düşme Testi Bitir

// === Zayıf Noktalar ve Düşme Simülasyonu Başla ===
let zayifNesneleri = [];
durum.zayif = [];

// zayifYonler: her parçanın baskı yönü (katman normali, model koordinatı)
function zayifYonler() {
  const y = {};
  (durum.yerlesim || []).forEach((x, i) => { if (x?.yon) y[i] = x.yon; });
  return y;
}

// kgYazi: kuvveti "≈ X kg" olarak (ucuna asılan ağırlık gibi) anlatır
const kgYazi = (N) => `${fmt(N / 9.81, N < 98 ? 1 : 0)} kg`;

async function zayifBul() {
  if (!durum.model) return;
  const b = $('zayifBul');
  b.disabled = true;
  const bitir = isBaslat('Zayıf noktalar aranıyor…');
  try {
    const parcalar = durum.secim.size ? [...durum.secim] : durum.parcaGorunur.map((g, i) => (g ? i : -1)).filter((i) => i >= 0);
    const j = await jsonAl(`/api/model/${durum.model.id}/zayif`, { ...ortakIstek(), parcalar, yonler: zayifYonler(), maks: 15 });
    durum.zayif = j.noktalar || [];
    zayifYaz();
    zayifCiz();
    if (!durum.zayif.length) bilgiGoster('Belirgin ince çıkıntı bulunamadı.');
  } catch (err) {
    hataGoster(`Zayıf noktalar: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
}
$('zayifBul').addEventListener('click', zayifBul);

function zayifYaz() {
  const kap = $('zayifListe');
  kap.innerHTML = '';
  $('ozetZayif').textContent = durum.zayif.length ? `${durum.zayif.length} aday` : '';
  durum.zayif.forEach((z, i) => {
    const d = document.createElement('div');
    d.className = 'yuk zayif-oge';
    const sev = z.kuvvetN < 60 ? 'kırılır' : z.kuvvetN < 150 ? 'riskli' : '';
    d.innerHTML = `<div class="yuk-ust"><b>${i + 1}. ${kacis(parcaAdi(z.parca))}</b>${rozet(sev, z.kuvvetN < 60 ? 'yüksek risk' : z.kuvvetN < 150 ? 'orta' : 'düşük')}</div>
      <div class="yuk-not">Ucuna yandan yaklaşık <b>${kgYazi(z.kuvvetN)}</b> yük gelirse kopar (${fmt(z.kuvvetN, 0)} N). ${kacis(z.neden)}.</div>
      <div class="risk-cubuk"><i style="width:${Math.round(z.risk)}%"></i></div>
      <div class="dugme-satir"><button class="dugme kucuk" data-e="goster">Göster</button><button class="dugme kucuk birincil" data-e="guclendir">Güçlendir ▾</button></div>`;
    d.querySelector('[data-e=goster]').onclick = (e) => { e.stopPropagation(); zayifGoster(i); };
    d.querySelector('[data-e=guclendir]').onclick = (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); zayifGuclendirMenu(i, r.left, r.bottom + 4); };
    d.onclick = () => zayifGoster(i);
    kap.appendChild(d);
  });
}

// zayifCiz: her adayı kökten uca turuncu çubuk + numaralı nokta olarak gösterir
let zayifIsaretler = [];
function zayifCiz() {
  zayifParlamaDurdur();
  for (const c of zayifNesneleri) { c.parent?.remove(c); c.geometry?.dispose(); c.material?.dispose(); }
  zayifNesneleri = [];
  zayifIsaretler = [];
  durum.zayif.forEach((z, i) => {
    const grp = parcaGruplari[z.parca];
    if (!grp) return;
    const renk = z.kuvvetN < 60 ? 0xef4444 : z.kuvvetN < 150 ? 0xf59e0b : 0xeab308;
    const r = Math.max(0.8, Math.min(3, z.kalinlikMM));
    const top = new THREE.Mesh(new THREE.SphereGeometry(r, 14, 10), new THREE.MeshBasicMaterial({ color: renk, depthTest: false, transparent: true, opacity: 0.9 }));
    top.position.copy(v3(z.kok));
    top.renderOrder = 6;
    const cizgi = new THREE.Line(new THREE.BufferGeometry().setFromPoints([v3(z.kok), v3(z.uc)]), new THREE.LineBasicMaterial({ color: renk, depthTest: false }));
    cizgi.renderOrder = 6;
    grp.add(top, cizgi);
    zayifNesneleri.push(top, cizgi);
    zayifIsaretler[i] = { top, cizgi };
  });
  kirlet();
}

function zayifGoster(i) {
  const z = durum.zayif[i];
  if (!z) return;
  const grp = parcaGruplari[z.parca];
  grp.updateMatrixWorld(true);
  const p = v3(z.kok).applyMatrix4(grp.matrixWorld);
  const uz = Math.max(40, z.uzunlukMM * 6);
  const yon = kamera.position.clone().sub(kontrol.target).normalize();
  kontrol.target.copy(p);
  kamera.position.copy(p).addScaledVector(yon, uz);
  kontrol.update();
  kirlet();
  [...$('zayifListe').children].forEach((d, j) => d.classList.toggle('secili', j === i));
  zayifParlat(i);
}

// zayifParlat: seçilen zayıf noktayı ~4 sn yanıp söndürür: çıkıntı boyunca kalın bir çubuk ve
// kökte büyüyüp küçülen hale; diğer işaretler soluklaşır.
let zayifParlama = null;
function zayifParlamaDurdur() {
  if (!zayifParlama) return;
  zayifParlama.bitir();
  zayifParlama = null;
}
function zayifParlat(i) {
  zayifParlamaDurdur();
  const z = typeof i === 'object' ? i : durum.zayif[i], grp = parcaGruplari[z?.parca];
  if (!grp) return;
  const kok = v3(z.kok), uc = v3(z.uc);
  const L = Math.max(1, kok.distanceTo(uc));
  const r = Math.max(0.6, z.kalinlikMM * 0.7);
  const cubuk = new THREE.Mesh(new THREE.CylinderGeometry(r, r, L, 16), new THREE.MeshBasicMaterial({ color: 0xff3b3b, transparent: true, depthTest: false }));
  cubuk.position.copy(kok).add(uc).multiplyScalar(0.5);
  cubuk.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), uc.clone().sub(kok).normalize());
  const haleR = Math.max(4, L * 0.45);
  const hale = new THREE.Mesh(new THREE.SphereGeometry(haleR, 24, 16), new THREE.MeshBasicMaterial({ color: 0xff3b3b, transparent: true, depthTest: false, depthWrite: false }));
  hale.position.copy(kok);
  for (const x of [cubuk, hale]) x.renderOrder = 8;
  grp.add(cubuk, hale);
  const digerleri = zayifIsaretler.filter((x, j) => x && j !== i);
  for (const x of digerleri) { x.top.material.opacity = 0.2; x.cizgi.visible = false; }
  const bas = performance.now();
  let bitti = false;
  const adim = () => {
    if (bitti) return;
    const t = (performance.now() - bas) / 1000;
    const dalga = 0.5 + 0.5 * Math.sin(t * Math.PI * 2 * 1.6);
    cubuk.material.opacity = 0.35 + 0.65 * dalga;
    cubuk.material.color.setHex(dalga > 0.5 ? 0xffffff : 0xff3b3b);
    hale.scale.setScalar(0.6 + 0.8 * dalga);
    hale.material.opacity = 0.35 * (1 - dalga) + 0.05;
    kirlet(60);
    if (t > 4.5) { zayifParlamaDurdur(); return; }
    requestAnimationFrame(adim);
  };
  zayifParlama = {
    bitir() {
      bitti = true;
      for (const x of [cubuk, hale]) { x.parent?.remove(x); x.geometry.dispose(); x.material.dispose(); }
      for (const x of digerleri) { x.top.material.opacity = 0.9; x.cizgi.visible = true; }
      kirlet();
    },
  };
  requestAnimationFrame(adim);
}

// zayifGuclendirMenu: tek bir zayıf nokta için güçlendirme seçenekleri
function zayifGuclendirMenu(i, x, y) {
  const z = durum.zayif[i];
  if (!z) return;
  const kapali = durum.model.parcalar[z.parca]?.kapali;
  const boyut = Math.max(0.6, Math.min(1.5, z.kalinlikMM * 0.6));
  menuGoster($('baglamMenu'), x, y, [
    { baslik: `${i + 1}. zayıf nokta`, alt: `${fmt(z.kalinlikMM, 1)} mm kalınlık · ${fmt(z.uzunlukMM, 0)} mm boy` },
    { ad: 'Baskıda güçlendir (önerilen)', alt: "Şekle dokunmaz: 3MF'te bu bölge %100 dolgu, +2 duvar, yavaş basılır", simge: 'kalkan', eylem: () => zayifIsaretle(i) },
    { ad: `Köküne ${fmt(boyut, 1)} mm kaburga ekle`, alt: kapali ? 'Şekil değişir: kökteki keskin köşe dolar, çatlak başlangıcı kalkar · Ctrl+Z' : 'Parça kapalı değil (watertight): güvenli değil', simge: 'sihir', devre: !kapali, eylem: () => zayifKokTakviye(i, boyut) },
    { ad: 'İkisini birden', alt: 'Kaburga + baskıda güçlendirme', simge: 'kupler', devre: !kapali, eylem: async () => { zayifIsaretle(i); await zayifKokTakviye(i, boyut); } },
    '-',
    { ad: 'Göster', simge: 'hedef', eylem: () => zayifGoster(i) },
  ]);
}

async function zayifKokTakviye(i, boyut) {
  const z = durum.zayif[i];
  if (!z) return;
  await duzenle({ islem: 'kok-takviye', parca: z.parca, kok: z.kok, yaricap: Math.max(3.5, z.kalinlikMM * 1.5 + 2), boyut });
}

// zayifIsaretle: adayı gerçek kırılma noktası olarak ekler (3MF ayar kutusu, test parçası, yön önerisi kullanır)
function zayifIsaretle(i) {
  const z = durum.zayif[i];
  if (!z) return;
  const sayi = durum.yukler.filter((y) => y.kirik).length + 1;
  yukTamamla({ ad: `Kırılma ${sayi} (otomatik ${i + 1})`, kirik: true, kok: z.kok, uc: z.uc, yonTip: 'bastir', kuvvet: 30, yuzeyN: z.yanal, parca: z.parca });
  bilgiGoster(`Zayıf nokta ${i + 1} kırılma olarak işaretlendi: 3MF aktarımında güçlendirilir, test parçası buradan çıkar.`);
}

// --- Monte Carlo düşme ---
async function dusmeSim() {
  if (!durum.model) return;
  // Hedef: seçili parça; yoksa en büyük görünen parça
  let hedef = durum.seciliParca;
  if (!(hedef >= 0)) {
    const p = durum.model.parcalar;
    hedef = p.map((x, i) => i).filter((i) => durum.parcaGorunur[i]).sort((a, b) => p[b].hacimMM3 - p[a].hacimMM3)[0];
  }
  if (hedef == null) return;
  const b = $('dusmeSim');
  b.disabled = true;
  const bitir = isBaslat('500 düşüş simüle ediliyor…');
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/dusme-sim`, {
      ...ortakIstek(), hedef, yonler: zayifYonler(), sayi: 500,
      yukseklikM: (Number($('dusmeYukseklik').value) || 100) / 100,
      ekKutleG: Number($('ekKutle').value) || 0,
      temasK: Number($('temasK').value) || 2000,
    });
    durum.zayif = j.noktalar || [];
    zayifYaz();
    zayifCiz();
    dusmeSimYaz(j, hedef);
    if (j.sim?.ornekler?.length) dusmeAnimasyon(hedef, j.sim.ornekler, Number($('dusmeYukseklik').value) || 100);
  } catch (err) {
    hataGoster(`Düşme simülasyonu: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
}
$('dusmeSim').addEventListener('click', dusmeSim);

function dusmeSimYaz(j, hedef) {
  const s = j.sim;
  const H = Number($('dusmeYukseklik').value) || 100;
  const secili = s.malzemeler.find((m) => m.ad === j.malzeme) || s.malzemeler[0];
  const yuzde = (x) => `%${fmt(x * 100, 0)}`;
  $('ozetDusme').innerHTML = `${kacis(j.malzeme)}: <span class="${secili.oran > 0.2 ? 'kirmizi-metin' : 'iyi-metin'}">${yuzde(secili.oran)} kırılır</span>`;
  let h = `<div class="sonuc-kart"><h4>${kacis(parcaAdi(hedef))} · ${fmt(H, 0)} cm · ${s.sayi} rastgele düşüş</h4>`;
  if (!j.noktalar.length) h += '<p>Bu parçada ince çıkıntı bulunamadı; düşmede kırılacak belirgin bir tırnak yok.</p>';
  h += `<p>${kacis(j.malzeme)} ile ${s.sayi} düşüşün <span class="buyuk-sayi">${yuzde(secili.oran)}</span>'inde en az bir çıkıntı kırılır. Neredeyse hiç kırılmadığı (%0,5 altı) yükseklik: <b>${fmt(secili.guvenliCM, 0)} cm</b>. Toplam kütle ≈ ${fmt(s.kutleG, 0)} g.</p></div>`;
  h += `<div class="sonuc-kart"><h4>Malzeme karşılaştırması (aynı ${s.sayi} düşüş)</h4><p>100 düşüşte kaçında kırılır, yüksekliğe göre:</p><table class="mini-tablo"><tr><th>Malzeme</th><th class="s">30 cm</th><th class="s">60 cm</th><th class="s">1 m</th><th class="s">1,5 m</th><th class="s">Güvenli</th></tr>` +
    s.malzemeler.map((m) => `<tr${m.ad === j.malzeme ? ' class="secili"' : ''}><td>${kacis(m.ad)}</td>${(m.kademe || []).map((x) => `<td class="s ${x > 0.1 ? 'kirmizi-metin' : x < 0.01 ? 'iyi-metin' : ''}">${fmt(x * 100, x < 0.1 && x > 0 ? 1 : 0)}</td>`).join('')}<td class="s">${m.guvenliCM >= 500 ? '> 5 m' : `${fmt(m.guvenliCM, 0)} cm`}</td></tr>`).join('') +
    '</table><p class="ipucu">Güvenli: 500 düşüşte neredeyse hiç kırılmadığı en büyük yükseklik. Yüksekten düşüşte tırnağa doğrudan çarpma her malzemede kırar; fark, alçak ve orta yüksekliklerde ve tekrarlı düşüşlerde ortaya çıkar.</p></div>';
  if (j.noktalar.length) {
    h += `<div class="sonuc-kart"><h4>Hangi çıkıntı ne sıklıkla kırılır (${kacis(j.malzeme)})</h4><table class="mini-tablo"><tr><th>Zayıf nokta</th><th>Kırılma</th></tr>` +
      j.noktalar.map((z, i) => `<tr><td>${i + 1}. ${fmt(z.uzunlukMM, 0)} mm çıkıntı</td><td><span class="oran-cubuk"><i style="width:${Math.round(secili.noktaOran[i] * 100)}%"></i></span>${yuzde(secili.noktaOran[i])}</td></tr>`).join('') + '</table></div>';
  }
  h += `<div class="sonuc-kart"><ul>${s.notlar.map((x) => `<li>${kacis(x)}</li>`).join('')}</ul><p class="ipucu">${j.sureMs} ms · animasyon: ilk ${s.ornekler.length} düşüş (kırmızı = kırıldı).</p></div>`;
  $('dusmeSimSonuc').innerHTML = h;
  $('dusmeSimSonuc').scrollIntoView({ block: 'nearest', behavior: 'smooth' });
}

// dusmeAnimasyon: parçanın kopyası, parçanın yanında rastgele açılarla zemine düşer;
// kırılan düşüşte çarpma noktası kırmızı parlar. Gerçek hız değil, görsel anlatım.
let dusmeAnim = null;
function dusmeAnimasyon(hedef, ornekler, Hcm) {
  if (dusmeAnim) { dusmeAnim.bitir(); }
  const kaynak = parcaGruplari[hedef];
  const p = durum.model.parcalar[hedef];
  const boy = Math.max(p.max[0] - p.min[0], p.max[1] - p.min[1], p.max[2] - p.min[2]);
  const merkez = new THREE.Vector3((p.min[0] + p.max[0]) / 2, (p.min[1] + p.max[1]) / 2, (p.min[2] + p.max[2]) / 2);
  kaynak.updateMatrixWorld(true);
  const dunyaKutu = new THREE.Box3().setFromObject(kaynak);
  const yer = new THREE.Vector3(dunyaKutu.max.x + boy * 0.9, (dunyaKutu.min.y + dunyaKutu.max.y) / 2, 0);
  const kok = new THREE.Group();
  const govde = new THREE.Group();
  kaynak.traverse((x) => {
    if (x.isMesh && x.geometry && !zayifNesneleri.includes(x) && !yukNesneleri.includes(x)) {
      const m = new THREE.Mesh(x.geometry, new THREE.MeshStandardMaterial({ color: 0x9aa4b2, roughness: 0.6, transparent: true, opacity: 0.95 }));
      govde.add(m);
    }
  });
  govde.position.copy(merkez).multiplyScalar(-1); // parça merkezi döner
  const don = new THREE.Group();
  don.add(govde);
  kok.add(don);
  const isik = new THREE.Mesh(new THREE.SphereGeometry(boy * 0.06, 16, 12), new THREE.MeshBasicMaterial({ color: 0xef4444, transparent: true, opacity: 0, depthTest: false }));
  isik.renderOrder = 7;
  kok.add(isik);
  sahne.add(kok);
  const yukseklik = Math.min(boy * 1.6, 30 + Hcm);
  let i = 0, bas = performance.now(), bitti = false;
  const sure = 1100;
  const q = new THREE.Quaternion();
  const adim = () => {
    if (bitti) return;
    const o = ornekler[i];
    q.set(o.q[0], o.q[1], o.q[2], o.q[3]);
    don.quaternion.copy(q);
    // Temas noktasının dünya yüksekliği sıfıra gelince durur
    const temas = v3(o.temas).sub(merkez).applyQuaternion(q);
    const t = Math.min(1, (performance.now() - bas) / sure);
    const dus = Math.min(1, t / 0.7);
    const z = -temas.z + yukseklik * (1 - dus * dus);
    kok.position.set(yer.x, yer.y, z);
    // Çarpma anı: kırıldıysa kırmızı parlama, değilse küçük sekme
    if (t >= 0.7) {
      const k = (t - 0.7) / 0.3;
      isik.position.copy(temas);
      isik.material.opacity = o.kirilan?.length ? 0.85 * (1 - k) : 0;
      if (!o.kirilan?.length) kok.position.z += Math.sin(k * Math.PI) * boy * 0.08;
    } else isik.material.opacity = 0;
    kirlet(60);
    if (t >= 1) {
      i++;
      bas = performance.now();
      if (i >= ornekler.length) { dusmeAnim.bitir(); return; }
    }
    requestAnimationFrame(adim);
  };
  dusmeAnim = {
    bitir() {
      bitti = true;
      sahne.remove(kok);
      isik.geometry.dispose();
      govde.children.forEach((m) => m.material.dispose());
      kirlet();
      dusmeAnim = null;
    },
  };
  requestAnimationFrame(adim);
}
// Zayıf Noktalar ve Düşme Simülasyonu Bitir

// === Profil Denetimi Başla ===
async function profilGetir() {
  if (!durum.model) return;
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/profil`);
    $('kartProfil').hidden = !j.var;
    if (!j.var) { durum.profilOzet = null; esikOneriYaz(); rozetYaz('rozetBaski', 0); return; }
    const o = j.ozet || {};
    durum.profilOzet = o;
    esikOneriYaz();
    $('profilKaynak').textContent = `${j.kaynak === 'gcode' ? 'G-code' : '3MF projesi'}: ${o.print_settings_id || ''} · ${o.filament_settings_id || o.filament_type || ''}`;
    const sira = { kritik: 0, uyari: 1, bilgi: 2 };
    const bul = (j.bulgular || []).sort((a, b) => sira[a.seviye] - sira[b.seviye]);
    const kritik = bul.filter((x) => x.seviye === 'kritik').length, uyari = bul.filter((x) => x.seviye === 'uyari').length;
    rozetYaz('rozetBaski', kritik || uyari, kritik ? '' : 'uyari');
    $('ozetProfil').innerHTML = kritik ? `<span class="kirmizi-metin">${kritik} kritik</span>${uyari ? ` · ${uyari} uyarı` : ''}` : uyari ? `${uyari} uyarı` : '<span class="iyi-metin">sorun yok</span>';
    if (kritik && profilGetir.son !== durum.model?.ad) bilgiGoster(`Dilimleyici profilinde ${kritik} kritik sorun bulundu (Baskı sekmesi).`);
    profilGetir.son = durum.model?.ad;
    $('profilSonuc').innerHTML = bul.length
      ? bul.map((x) => `<div class="bulgu ${x.seviye}"><h4><span>${kacis(x.baslik)}</span><span class="deger">${kacis(x.deger)}</span></h4>` +
        `<p>${kacis(x.aciklama)}</p><p class="oneri">→ ${kacis(x.oneri)}</p></div>`).join('')
      : '<p class="ipucu">Belirgin bir profil sorunu bulunmadı.</p>';
  } catch {
    $('kartProfil').hidden = true;
    rozetYaz('rozetBaski', 0);
  }
}
// Profil Denetimi Bitir

// === Adresten Model Açma Başla ===
// #model=<id>: sunucuda zaten yüklü modeli açar (pencere yenilemesi ve test için)
async function adrestenAc() {
  const m = location.hash.match(/model=([0-9a-f]+)/);
  if (!m) return;
  try {
    await modelYukle(await jsonAl(`/api/model/${m[1]}`));
  } catch (err) {
    hataGoster(`Model açılamadı: ${err.message}`);
  }
}
adrestenAc();
// Adresten Model Açma Bitir
