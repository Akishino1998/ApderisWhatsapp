# Audit keamanan gateway — 17 Desember 2026

## Kesimpulan

Layak untuk staging terisolasi setelah pembatasan akses jaringan. Tunda peluncuran produksi sampai risiko callback dan konfigurasi perlindungan data ditangani serta diuji di lingkungan tujuan. Audit ini mencakup repositori gateway, bukan server produksi atau kode APDERIS di luar repositori.

## Temuan

| Prioritas | Temuan dan dampak | Tindakan |
|---|---|---|
| Tinggi, bergantung akses jaringan | URL webhook, introspeksi, dan otorisasi pengiriman dapat diatur oleh pemegang API key aplikasi. Validasi menerima HTTP loopback dan HTTPS ke alamat privat. Callback dapat diarahkan ke layanan internal yang dapat dijangkau gateway. Pengujian sintetis membuktikan penerimaan URL privat pada validator webhook dan introspeksi. | Batasi tujuan callback dengan daftar host dan port yang disetujui. Validasi hasil DNS saat koneksi, cegah akses ke alamat privat dan metadata, dan batasi egress. Izinkan tujuan internal hanya melalui konfigurasi eksplisit yang terkontrol. Uji pengalihan DNS dan alamat IPv6. |
| Sedang | Autentikasi API menahan transaksi pool ketika sebagian handler membuka transaksi kedua melalui pool yang sama. Saat pool penuh, permintaan dapat menunggu hingga tenggat dan gagal. Uji lokal dengan pool satu koneksi menghasilkan HTTP 503 setelah sekitar lima detik. | Gunakan transaksi yang sama atau lepaskan koneksi autentikasi sebelum menjalankan handler yang membuka transaksi sendiri. Tambahkan uji konkurensi dan pantau waktu tunggu pool. |
| Sedang | Unduhan media ditulis dalam bentuk terbuka ke berkas sementara. Penghapusan normal berjalan setelah respons, tetapi penghentian proses mendadak dapat meninggalkan berkas. | Gunakan penyimpanan sementara terenkripsi atau streaming jika memungkinkan. Batasi izin, kapasitas, dan umur berkas sementara serta bersihkan sisa saat startup. |
| Sedang | Koneksi PostgreSQL memakai `sslmode=disable`. Lalu lintas database dapat terbaca jika melewati jaringan yang tidak tepercaya. | Untuk produksi lintas jaringan gunakan TLS dengan verifikasi sertifikat dan batasi akses database. Compose saat ini ditujukan untuk lokal. |
| Sedang | WebSocket menerima koneksi sebelum memeriksa tiket dan asal. Batas waktu autentikasi lima detik membatasi durasi tiap koneksi, tetapi belum membatasi jumlah koneksi anonim secara global. | Terapkan batas koneksi dan laju pada reverse proxy, serta pertimbangkan validasi Origin sebelum upgrade. Pertahankan validasi tiket sekali pakai. |
| Sedang | Jika kunci media tidak diisi, kunci diturunkan dari sandi database. Rotasi sandi dapat membuat cache lama tidak dapat dibaca. | Atur `OWAFS_MEDIA_KEY` independen melalui pengelola rahasia dan siapkan prosedur rotasi serta pemulihan kunci. |
| Rendah | Workflow CI menjalankan tes dan build, tetapi belum menjalankan pemindaian kerentanan dan image secara otomatis. | Tambahkan pemindaian dependensi dan image pada CI, serta pemutakhiran berkala untuk action dan image dasar. |

## Lokasi kode

- Callback [webhook](../internal/webhook/webhook.go#L26), [introspeksi](../internal/access/introspection.go#L85), dan [pengiriman](../internal/chat/dispatch.go#L36).
- Transaksi [autentikasi](../internal/httpapi/tenants.go#L41) dan [scope](../internal/access/access.go#L62).
- [Media sementara](../internal/httpapi/media.go#L60), [WebSocket](../internal/httpapi/chat.go#L184), [konfigurasi database dan kunci](../cmd/gateway/main.go#L54).
- [Workflow CI](../.github/workflows/foundation.yml).

## Pemeriksaan dan batasan

- Penelusuran manual mencakup autentikasi API dan JWT, pembatasan tenant, MFA admin, tiket WebSocket, callback, media, retensi, konfigurasi container, dan CI.
- `govulncheck` untuk Windows dan Linux amd64 tidak melaporkan kerentanan. Hasil bergantung pada database kerentanan dan jalur kode yang dianalisis.
- `gosec` memeriksa paket Go aplikasi. Temuan ditinjau manual, termasuk penggunaan SHA-1 untuk TOTP dan cookie lokal. Peringatan jalur cache memakai UUID yang divalidasi sebelum membentuk nama berkas.
- Pengujian terisolasi memverifikasi penerimaan URL privat dan kegagalan saat pool koneksi habis. Tidak ada permintaan ke layanan produksi.
- Introspeksi izin browser bersifat opsional. Jika tidak dipasang, pencabutan bergantung pada pembaruan versi izin atau kedaluwarsa JWT. Validasi konfigurasi ini sebelum peluncuran.
- TLS reverse proxy, aturan firewall, enkripsi disk dan cadangan, serta integrasi APDERIS perlu diverifikasi di lingkungan tujuan. Audit ini tidak memberikan sertifikasi kepatuhan.

Tidak ada perbaikan kode aplikasi yang diterapkan dalam audit ini.
