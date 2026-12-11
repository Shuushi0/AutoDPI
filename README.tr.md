# AutoDPI

**AutoDPI, ağınızın engellediği siteleri macOS ve Windows'ta açar. Ayarlanacak bir şey ve VPN hesabı yok:
kurarsınız, hangi sitelerin engelli olduğunu ve nasıl açılacağını kendisi bulur.**

**[AutoDPI'ı indir](https://github.com/Shuushi0/AutoDPI/releases)**: macOS için dmg, Windows için zip.

macOS ve Windows'ta çalışan küçük bir arka plan servisi: **SNI tabanlı DPI engelini ve DNS zehirlemesini**
tüm sistem için, VPN hesabı olmadan aşar. Engellenen bağlantıyı fark eder, o bağlantıyı hemen onarır,
siteyi bulunduğunuz ağ için hatırlar, sonraki bağlantıları çalışan yoldan geçirir. Tarayıcılar,
her uygulama: ağ katmanında çalıştığı için hepsini kapsar.

English: [README.md](README.md)

## Kurulum

[Sürümler sayfasından](https://github.com/Shuushi0/AutoDPI/releases) indirin.

**macOS (Apple Silicon, macOS 13+)**

1. `AutoDPI-<sürüm>.dmg` dosyasını açın ve AutoDPI'ı Applications'a sürükleyin.
2. AutoDPI'ı Uygulamalar klasöründen açın. İlk açılışta macOS uygulamayı doğrulayamadığını söyler (Apple
   geliştirici hesabıyla imzalı değildir). O uyarıda **Bitti**'ye basın (öteki düğme uygulamayı Çöp
   Sepeti'ne atar), sonra Sistem Ayarları → Gizlilik ve Güvenlik'i açın, en alta kaydırın, AutoDPI ile
   ilgili satırı bulun ve **Yine de Aç**'a basın.
3. AutoDPI penceresi açılır. **Kur**'a basın; yönetici parolanız bir kez sorulur. Parola penceresinde
   Apple'ın betiği doğrulayamadığı yazabilir: AutoDPI Apple imzalı olmadığı için bu beklenir. Kurmadan
   denemek için **5 dakika dene**'ye basın (parola bunda da sorulur); deneme kartında **Şimdi kur** ve
   **Denemeyi durdur** vardır.

Pencerede "Aktif" yazar; AutoDPI bundan sonra menü çubuğunda, saatin yanındaki tikli kalkanda durur.
Engelli bir siteyi açın: ilk deneme bir saniye kadar uzun sürebilir, sonra site listeye girer.

Kaldırmak için: kalkan → güç düğmesi → **AutoDPI'ı kaldır…**. "Kaldır, listeler kalsın" öğrenilen
listeleri, günlükleri ve uygulamayı sonraki bir kurulum için bırakır; "Kaldır ve her şeyi sil" hepsini,
uygulamanın ayarları ve önbelleğiyle birlikte siler. Uygulamayı Çöp Sepeti'ne sürüklerseniz AutoDPI
bunu birkaç dakika içinde fark eder ve servisin de kaldırılıp kaldırılmayacağını sorar.

**Windows 10 (1803 ve sonrası) ya da 11, 64 bit**

1. Zip'in tamamını bir klasöre çıkarın (sağ tık → Tümünü ayıkla) ve içindeki **AutoDPI Setup**'a çift
   tıklayın. Programlar imzalı değildir; SmartScreen "Windows bilgisayarınızı korudu" diyebilir:
   **Ek bilgi**, sonra **Yine de çalıştır**.
2. Açılan pencerede **Kur**'a basın (yönetici izni bir kez sorulur) ya da kurmadan görmek için **5 dakika
   dene**'ye basın (izin bunda da sorulur); deneme kartında **Şimdi kur** ve **Denemeyi durdur** vardır.

Kurulumdan sonra AutoDPI bildirim alanında ve Başlat menüsünde durur; klasörü silebilirsiniz. Simgenin
nerede olduğunu bir bildirim söyler. Kaldırmak için: tepsi penceresi → güç düğmesi → **AutoDPI'ı
kaldır…**, ya da Ayarlar → Uygulamalar → AutoDPI → Kaldır. İkisi de öğrenilen listelerin, günlüklerin
ve ayarların sonraki bir kurulum için kalmasını mı, her şeyin silinmesini mi istediğinizi sorar. Servis,
güvenlik duvarı kuralları ve açılış kaydı iki durumda da gider; her şey silinirken kullanıcı klasörünüzde
AutoDPI'a ait olanlar da silinir. Wintun sürücüsü kalır, çünkü bazı VPN programları da onu kullanır.
Antivirüsünüz dosyalardan birini karantinaya alırsa antivirüsü kapatmayın: AutoDPI klasörüne izin verin
ya da bir sorun (issue) açın. Pencere Edge WebView2 çalışma ortamını kullanır (Windows 11'de ve güncel
Windows 10'da vardır); yoksa pencere AutoDPI'ı kuramaz ve ayar sayfası tarayıcıda açılır.

Başka bir VPN'i (ör. Cloudflare WARP) önce kapatın: bir tünel trafiği sahiplenirken servis kendiliğinden
beklemede kalır, tünel kalkınca devreye girer. Windows'ta GoodbyeDPI ve zapret için de aynısı geçerli:
aynı paketleri değiştirdikleri için servis onlar kapanana kadar bekler. AutoDPI penceresi bunu kırmızıyla
söyler ve onları durduran bir düğme gösterir. Proxy ayarlayan bir araçtan geliyorsanız (macOS'ta
SpoofDPI; Windows'ta Psiphon, Ultrasurf ya da ByeDPI'ın proxy kipi) aracı kapatın. Proxy ayarı hâlâ bu
bilgisayarı (`127.0.0.1`) gösteriyorsa AutoDPI penceresi bunu kırmızıyla söyler ve ayarı kapatan bir
düğme gösterir; öyle kalırsa AutoDPI olsa da olmasa da hiçbir site açılmaz.

## Uygulamalar

- **macOS menü çubuğu uygulaması** (`AutoDPI.app`): menü çubuğunda macOS'un kendi simgeleri gibi tek
  renk bir kalkan; durumu şeklinden anlaşılır (çalışırken dolu, çalışmazken içi boş; duraklatılınca
  duraklatma işareti, bağlantı yokken üstü çizili Wi-Fi). Eski sürümlerdeki gibi durumun rengini alan
  kalkan, ayar sayfasında Seçenekler'den açılır. Durum aynı yerden simgenin yanına yazıyla da
  yazdırılabilir ("Aktif", "Duraklatıldı"). Tıklayınca açılan pencerede durum ve duraklat düğmesi, şu
  anki ağ, sayaçlar (liste, direkt, yedek motor), son olaylar ve arama kutulu öğrenilen liste var.
  "Ayarları Aç" ayar sayfasını açar; fincan AutoDPI'a nasıl destek olunacağını gösterir; güç düğmesi
  servisi kapatıp çıkar (servis bilgisayar yeniden açılınca yine başlar; servis yoksa yalnızca çıkar), AutoDPI çalışırken simgeyi gizler, destek raporu
  yazar, acil freni çalıştırır ya da AutoDPI'ı kaldırır. Servis kapalıysa pencere onu başlatmayı, kurulu
  değilse kurmayı önerir (yönetici parolası).
- **Windows tepsi uygulaması**: bildirim alanında aynı kalkan, renkli. Tıklayınca macOS penceresiyle
  aynı içerikte küçük bir pencere ve aynı güç düğmesi açılır. Sağ tık AutoDPI'ı aç, duraklat ve sürdür,
  ayar sayfası, servisi başlat ve AutoDPI'dan çık (servis kapalıyken) ya da servisi kapat seçeneklerini
  verir. Her oturum açılışında başlar.
- **Simgeyi gizlemek** (güç düğmesi → **Simgeyi gizle, arka planda çalışsın**): servis simgesiz
  çalışmaya devam eder; AutoDPI yeniden açılınca (Uygulamalar ya da Başlat menüsü) simge geri gelir.
  Aynı sorudaki "Bir sonraki oturum açılışında geri gelsin" kutusu işaretlenirse simge yalnızca o zamana
  kadar gider. Simge gizliyken AutoDPI birkaç saniyeden uzun süren bir hataya düşerse simge
  kendiliğinden gelir, hata geçince yine gider.
- **Ayar sayfası** (iki uygulamada da "Ayarları Aç"): tarayıcıda, yalnızca bu bilgisayardan erişilen
  yerel bir sayfa. Sekmeleri:
  - *Genel bakış*: durum ve trafik için anlamı, trafik çubuğu (direkt, motor ile, geçiş), ağ, motor
    sırası, servis, en son liste kayıtları ve olaylar.
  - *Liste*: bu ağın ya da bütün ağların öğrenilen siteleri; arama, kaynak süzgeci ve sıralama; elle
    site ekleme ve çıkarma. **Siteyi denetle** bir siteye şimdi bakar ve bu ağda engelli olup olmadığını,
    hangi motorun açtığını sade bir dille söyler; hangi tekniğin geçtiğini ayrıntılı da ölçebilir.
    **Açılamayanlar** AutoDPI'ın deneyip açamadığı siteleri listeler.
  - *Ayarlar*: motor sırası, sahte SNI, dil, yeniden test aralığı, yedek motor gecikmesi, QUIC
    engelleme, sessiz engelde tüm motorlar, yerel alan adları, dokunulmayacak siteler, DNS
    sunucuları ve güncelleme denetimi sıklığı. Kaydetmek yönetici izni ister; gereken ayarlarda servis
    kendiliğinden yeniden başlar, dil ve güncelleme sıklığı hemen uygulanır. macOS'ta ayrıca DNS
    devralma ile menü çubuğu simgesinin renkli olması ve durumun yanına yazılması; son ikisi hemen
    uygulanır.
  - *Bakım*: yakalamayı yenile, DNS önbelleğini temizle, listeyi yeniden sına, açık alan adlarını
    sıfırla, servisi yeniden başlat, denetimleri çalıştır, destek raporu oluştur, durumları dene (seçilen
    durum 20 saniye simgede, pencerede ve sayfada görünür), günlükleri temizle, bu ağın ya da bütün
    ağların listesini sıfırla (elle eklenenler kalır). Windows'ta ayrıca GoodbyeDPI ve zapret denetimi
    ile kalmış proxy ayarı denetimi.
  - *Günlük*: olay kaydı; türe göre süzülür, aranabilir.
  - *Kahve ısmarla*: AutoDPI'a nasıl destek olunacağı.

## Acil fren

İnternet çalışmıyorsa ve nedeni AutoDPI olabilirse: menü çubuğu uygulamasının ya da tepsi penceresinin
güç düğmesi → **Acil fren: ağı eski hâline getir**. Yönetici izni ister, her şeyi durdurur ve ağ
ayarlarınızı eski hâline getirir. Servis, bilgisayar yeniden açılana ya da siz uygulamadan yeniden
başlatana kadar kapalı kalır.

## Yardım almak

<https://github.com/Shuushi0/AutoDPI/issues> adresinde bir sorun (issue) açın. Destek raporu işe yarar
(güç düğmesi → Destek raporu oluştur, ya da ayar sayfasında Bakım → Destek raporu oluştur; masaüstünüze
`autodpi-rapor.zip` olarak yazılır), ama açtığınız sitelerin adlarını içerir ve sorunlar herkese açıktır:
raporu oraya eklemeyin. Elinizde olduğunu yazın; sizden özel olarak istenir.

## Destek olmak

AutoDPI ücretsizdir ve ücretsiz kalacak. İşinize yarıyorsa ve sürmesine katkı vermek isterseniz
[GitHub Sponsors](https://github.com/sponsors/Shuushi0) üzerinden destek olabilirsiniz. Bitcoin
ve USDT (TRON) adresleri yakında AutoDPI penceresindeki fincan düğmesine ve ayar sayfasının **Kahve
ısmarla** sekmesine eklenecek.

## Nasıl çalışır

```
uygulama ─► sing-box TUN ─┬─ bu ağda engelli site ─► motor ─► internet
           (tüm trafik)    └─ diğer TCP/443 ─► gözlemci ─ önce gerçek yolu dener;
                                                          RST ya da sahte cevap gelirse aynı ClientHello'yu
                                                          bir motordan tekrarlar (ilk deneme açılır),
                                                          sonra doğrular ve siteyi listeler
```

- **Motorlar**, sırayla: `tlsrec` (ClientHello'yu iki TLS kaydına böler), `ciadpi` (byedpi desync
  zinciri), `tlsspoof` (sahte ClientHello, yalnızca root).
- **Öğrenme ağa özeldir** (ISS'nin AS numarasına göre) ve kaydedilebilir alan adı olarak tutulur. Art
  arda birkaç kez direkt açılan site bellekte tutulur ve hafif yoldan geçer; sonradan
  engellenirse yeniden denemede açılır ve listeye girer. Yalnızca RST ya da enjekte edilmiş cevap engel
  sayılır; hat takılması hiçbir şeyi listeye sokmaz.
- **DNS**: servis aktifken DNS soruları TUN'da yakalanır ve DoH ile yanıtlanır (iki çözücü, yedekli).
  macOS'ta ayrıca sistem çözücüsü 1.1.1.1'e bakar; asıl ayarınız kaydedilir ve durunca geri yüklenir.
  Windows'ta bu ayar değişmez. QUIC yalnızca listedeki siteler için reddedilir ki o uygulamalar TCP'ye
  insin. IPv6 yalnızca ağda varsa yakalanır.
- **Fail-open**: yardımcı süreçler daemon'la birlikte ölür, sağlık denetimi kalıcı düşerse yakalama
  bırakılır, yeniden devreye girme geri çekilmeyle yapılır. Gerçek kullanım 100 MB'ın altında ve tek
  çekirdeğin ~%2'si.

## Güncellemeler

Yeni bir sürüm çıkınca menü çubuğu uygulaması, tepsi penceresi ve ayar sayfası bunu söyler;
**Güncelle**'ye basınca indirilip kurulur. Kendiliğinden hiçbir şey kurulmaz. Kurulmadan önce imzası
denetlenir ve bu bilgisayarda kendini dener; yeni sürüm çalışmazsa önceki geri gelir. Listeleriniz ve
ayarlarınız kalır.

Elle indirdiyseniz: Windows'ta yeni klasördeki **AutoDPI Setup**'ı açıp **Güncelle**'ye basın; macOS'ta
yeni uygulamayı Uygulamalar'a koyup açın ve **Servisi güncelle**'ye basın (parolanız sorulur).

## Ayarlar

Aşağıdakilerin hepsi ayar sayfasından (Ayarlar sekmesi) yapılır; gereken ayarlarda kaydedince servis
kendiliğinden yeniden başlar. Sayfa, servisin klasöründeki `config.json` dosyasını yazar (macOS'ta
`/Library/Application Support/AutoDPI/`, Windows'ta `%ProgramData%\AutoDPI\`); son satırdaki anahtarlar
yalnızca o dosyada bulunur ve geliştiriciler içindir.

| anahtar | varsayılan | anlamı |
|---|---|---|
| `engines` | `["tlsrec","ciadpi","tlsspoof"]` | motor sırası |
| `doh_servers` | `["1.1.1.1","1.0.0.1"]` | alan adlarının şifreli olarak (DoH) sorulduğu DNS sunucuları; yalnızca IP adresi (ör. `9.9.9.9` ya da `94.140.14.14`) |
| `direct_domains` | `[]` | AutoDPI'ın dokunmadığı siteler: bunlara ve alt adlarına giden bağlantılar olduğu gibi çıkar |
| `dns_takeover` | `true` | sistem çözücüsünü TUN'a yönlendir (macOS) |
| `block_quic` | `true` | listedeki siteler için QUIC'i reddet |
| `escalate_on_silence` | `false` | yalnız zaman aşımı alan bağlantıda tüm motorları dene (paketleri sessizce düşüren ağlar) |
| `local_domains` | `[]` | ağın kendi DNS'inin cevaplayacağı ek alan adları (şirket, okul ağları); `.local`, `.lan`, `.corp`, `.internal` ve tek kelimelik adlar her zaman öyle |
| `retest_hours` | `3` | listedeki sitelerin yeniden kontrol sıklığı |
| `spoof_sni` | `www.google.com` | `tlsspoof` için sahte ad |
| `update_check_hours` | `24` | yeni sürüme ne sıklıkla bakılacağı; `0`: yalnızca istenince |
| `language` | (sistemin dili) | `"tr"` ya da `"en"`: uygulamaların ve sayfanın dili |
| `hedge_ms` | `1200` | gerçek yol bu süreden yavaşsa sıradaki motor da paralel başlar |
| `first_byte_ms`, `max_conn`, `ciadpi_args`, `ipv4_only`, `warp_profile` | | ileri düzey, geliştiriciler için |

AutoDPI etkinken sistemin kendi DNS ayarı kullanılmaz: yönlendiricideki bir DNS süzgeci, Pi-hole ya da
sağlayıcının aile filtresi, siz duraklatana ya da durdurana kadar uygulanmaz. Kendi IP adresinde DoH
yanıtlayan bir süzgeç (ör. AdGuard'ın `94.140.14.14`'ü) Ayarlar sekmesinde DNS sunucularına yazılabilir.
Onu tek başına yazın: birden çok sunucu varsa hangisinden gelirse gelsin ilk yanıt kullanılır. Yalnızca
bir adla ya da kişisel bir bağlantıyla ulaşılan süzgeç kullanılamaz.

## Bilgisayarınızda neyi değiştirir, neyi saklar

**macOS.** Servis (`/Library/LaunchDaemons/com.autodpi.daemon.plist`), menü çubuğu uygulamasını oturum
açılışında açan kayıt (`/Library/LaunchAgents/com.autodpi.menubar.plist`), `/usr/local/bin/autodpi` komutu,
`/Applications/AutoDPI.app` ve `/Library/Application Support/AutoDPI/` klasörü: program, iki yardımcı
programı, ayarlarınız ve öğrenilen listeler. Etkinken bağlantınızın DNS sunucusunu 1.1.1.1 yapar (kendi
ayarınız saklanır ve geri konur) ve trafiğin geçtiği bir ağ arayüzü (`utun`) ekler.

**Windows.** AutoDPI adlı bir servis, aynı içerikle ve tepsi uygulamasıyla `%ProgramData%\AutoDPI\`
klasörü, tepsi uygulamasını oturum açılışında başlatan bir kayıt, Başlat menüsünde bir kısayol ve
Ayarlar → Uygulamalar'da bir kayıt, ve yakalama programının kendisi için eklediği bir güvenlik duvarı
kuralı. Etkinken bir ağ bağdaştırıcısı (Wintun) ekler; `tlsspoof` WinDivert paket sürücüsünü yükler.

**Saklananlar.** Öğrenilen listeler: bulduğu engelli siteler, ağ başına (ağ, internet sağlayıcınızın
adıyla anılır). Günlük (macOS'ta `/var/log/autodpi.log`, yanında `autodpi.crash.log`; Windows'ta
klasördeki `autodpi.log`): onardığı, açamadığı ya da daha yakından baktığı sitelerin adları ve zamanı; en
çok 5 MB'lık iki dosya. Sayfada Bakım'dan temizlenir; "Kaldır ve her şeyi sil" siler.

**Bilgisayardan çıkanlar.** Projeye hiçbir şey gitmez (sunucusu yoktur). AutoDPI alan adlarını
Cloudflare'e (ya da seçtiğiniz DNS sunucularına) sorar; Cloudflare'e hangi açık adresle çıktığınızı ve,
içinde o adres geçen bir DNS sorusuyla, bu adresin hangi sağlayıcıya ait olduğunu sorar (Team Cymru'nun
herkese açık dizini): bir ağı ötekinden böyle ayırır. Zehirli cevabı fark etmek için birkaç adı ağınızın
kendi DNS sunucularına da sorar. Öğrenilen listedeki sitelere, hâlâ engelli olup olmadıklarını görmek için
arada bir bağlanır. GitHub'a yeni sürüm olup olmadığını sorar.

**İndirdiğinizi doğrulamak.** Her sürümde, indirilen her dosyanın SHA-256 özetini içeren bir `SHA256SUMS`
dosyası ve projenin bu dosya üzerindeki imzası `SHA256SUMS.sig` vardır. Kurulu bir AutoDPI güncellemeden
önce ikisini de kendisi denetler.

## Kaynaktan derleme

Apple Silicon bir Mac'te Go 1.27.5 ya da yenisi, Xcode Command Line Tools (clang ve swiftc), curl, zip,
ağ bağlantısı ve Windows programları için mingw-w64 gerekir (`scripts/release.sh` testleri ve
`govulncheck`'i de çalıştırır; bir test düşerse ya da yayımlanmış bir açık bulunursa durur). Daemon'ın
içine gömdüğü her şey sabitlenmiş ve sağlama toplamıyla doğrulanır: sing-box 1.14.4 yalnızca AutoDPI'ın
kullandığı parçalarla ve kendi düzeltmelerimizle kaynaktan derlenir (`tools/singbox`,
`tools/singbox/patches`), byedpi 0.17.3 sürüm arşivinden, o da kendi düzeltmemizle
(`tools/byedpi/patches`).

```bash
scripts/release.sh              # dist/release: AutoDPI-dev.dmg, macOS ve Windows zip'leri, SHA256SUMS
go test -race ./...             # testler; scripts/dev/e2e-notun.sh bütün hattı root'suz çalıştırır
```

`scripts/fetch-bins.sh`, `build.sh`, `build-app.sh`, `build-dmg.sh` ve `*-windows.sh` adımları ayrı ayrı
yapar; `build-dmg.sh` ilk çalışmada Finder'ı yönetmek için izin ister.

## Sınırlar

Yalnızca TCP/443 (ses görüşmeleri gibi yalnızca-UDP engeller ele alınmaz); yalnızca-IPv6 ağlar
desteklenmez; ECH ile SNI görünmez; macOS sürümü yalnızca Apple Silicon, Windows sürümü yalnızca amd64.
Bu bir root servisi: çalıştırmadan önce kodu okuyun.

## Yasal uyarı ve sorumluluk reddi

**Sunucu ve veri.** AutoDPI kendi cihazınızda çalışır. Projenin işlettiği bir sunucu yoktur: trafiğiniz
projeden geçmez; gezinme bilgileriniz, site listeleriniz ve kullanım verileriniz projeye gönderilmez.
Uygulama, açtığınız sitelere, DNS ve hangi ağda olduğunu öğrenmek için Cloudflare'e (1.1.1.1, 1.0.0.1; ya
da seçtiğiniz DNS sunucularına), bağlantı denetimi için ağınızın DNS sunucularına ve güncellemeler için
GitHub'a bağlanır ("Bilgisayarınızda neyi değiştirir, neyi saklar" bölümü). Destek raporu yalnızca
bilgisayarınızda oluşturulur ve kendiliğinden gönderilmez. Alan adları, DNS kuralları, hosts kayıtları ve
yerel ağ adresleri içerebilir; paylaşmadan önce içine bakın.

**Amaç.** Kişisel kullanım ve yasal içeriğe yönelik ağ düzeyindeki sansürü aşmak için tasarlandı. Yasalara
aykırı amaçlarla, başkalarının hesaplarına veya sistemlerine yetkisiz erişim için, ağ altyapısına zarar
vermek ya da aşırı yük bindirmek için kullanmayın. AutoDPI hesap bilgisi istemez ve sizin adınıza hiçbir
ağa veya hizmete giriş yapmaz.

**Riskler.** Filtreleri aşmak; yurt, kampüs, iş yeri veya kamusal Wi-Fi gibi bağlandığınız ağın kullanım
koşullarına aykırı olabilir. Bu, erişimin kısıtlanması, hesabın askıya alınması veya disiplin işlemi gibi
sonuçlar doğurabilir. Bir içeriğe erişim mahkeme veya idari kararla engellenmiş olabilir. Bulunduğunuz
yerin yasalarını ve bağlandığınız ağın koşullarını kontrol etmek size aittir.

**VPN değildir.** AutoDPI trafiğinizi şifrelemez, IP adresinizi gizlemez ve anonimlik sağlamaz. Ağınız ve
internet sağlayıcınız hangi sunuculara bağlandığınızı görmeye devam edebilir.

**Sorumluluk reddi.** Kullanım tümüyle kendi kararınız ve sorumluluğunuzdadır. Yazılım "olduğu gibi" ve
garantisiz sunulur; bir sitenin açılacağı, bağlantının kesintisiz veya güvenli olacağı garanti edilmez.
Geliştiricileri, yasaların izin verdiği ölçüde, kullanımından doğan doğrudan veya dolaylı zararlardan,
veri kaybından, hizmet kesintisinden ve yaptırımlardan sorumlu değildir (GPL-3.0, 15. ve 16. bölümler). Bu
metin hukuki danışmanlık değildir.

## Lisans

Copyright (C) 2026 Shuushi0.

GPL-3.0-or-later, bkz. [LICENSE](LICENSE). Sürüm dosyaları sing-box (GPL-3.0-or-later), byedpi (MIT) ve
birkaç Go modülü içerir; bkz. [THIRD_PARTY.md](THIRD_PARTY.md).
