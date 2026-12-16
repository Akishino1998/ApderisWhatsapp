# Rancangan OWAFS WhatsApp Gateway

APDERIS menjadi aplikasi pertama yang menggunakan gateway. UI chat berada di APDERISv2 dan dashboard operasional berada di gateway.

Lihat [blueprint implementasi untuk ditinjau](blueprint.md) dan [pemetaan identitas toko](adr/0005-identitas-tenant.md).

Pengembangan dimulai dari gateway minimal, lalu dilanjutkan bersama integrasi APDERISv2. Lihat [target operasional dan rencana uji kapasitas](operasional.md).

## Fondasi teknis

- Gateway menggunakan Go, router Chi, dan whatsmeow. [Modular monolith dengan satu instance awal](adr/0004-proses-dan-antrean.md) memisahkan tanggung jawab tiap modul dalam satu aplikasi.
- PostgreSQL menjadi basis data utama. Kode aplikasi menggunakan sqlc untuk menghasilkan kode Go dari kueri SQL dan pgx untuk mengakses PostgreSQL.
- Dashboard pengelola menggunakan Go HTML Template, HTMX, dan Tailwind CSS.
- Caddy berjalan langsung di host VPS dan meneruskan HTTPS serta WebSocket ke gateway. Docker Compose menjalankan gateway dan PostgreSQL. Data PostgreSQL dan media harus bertahan saat container diganti.
- Cadangan terenkripsi di luar VPS mencakup database, sesi WhatsApp, dan media tersimpan. Terapkan masa simpan cadangan, pantau keberhasilan pencadangan, dan uji pemulihan secara berkala.
- Gunakan dashboard internal, log terstruktur, pemeriksaan kesehatan layanan, dan notifikasi Telegram. Hindari isi chat, token, kode pairing, dan kunci sesi di log maupun notifikasi.

## Peran layanan

- Di apderis.com, pengguna yang memiliki akses cabang dan izin WhatsApp dapat membaca serta membalas chat bersama. Indikator mengetik membantu tim menghindari balasan ganda tanpa mengunci percakapan.
- APDERIS juga dapat mengirim notifikasi otomatis melalui gateway.
- Di whatsapp.apderis.com, layanan Go menggunakan whatsmeow untuk mengelola koneksi. Caddy menangani reverse proxy dan HTTPS.
- Dashboard internal di `https://whatsapp.apderis.com/admin` hanya menampilkan kondisi teknis dan statistik. Isi chat, pratinjau pesan, dan lampiran tidak ditampilkan, termasuk dalam rincian kesalahan. Pengguna toko mengakses chat melalui APDERIS.
- Gateway menyimpan [riwayat percakapan](adr/0001-riwayat-percakapan-di-gateway.md). Nomor yang diganti meninggalkan arsip terpisah yang hanya bisa dibaca.
- Setiap toko, termasuk pusat dan masing-masing cabang, mendapat kuota awal satu nomor. Rancangan mendukung beberapa akun per toko untuk fitur penambahan akun berbayar di masa depan.

## Integrasi dan penyimpanan

- Gateway dan APDERIS berjalan di VPS terpisah. [Browser mengakses gateway secara langsung](adr/0002-akses-langsung-browser.md) dengan token sementara dari APDERIS.
- Saat APDERIS tidak tersedia, gateway tetap menerima dan menyimpan pesan. Gateway menyimpan webhook yang belum berhasil dikirim dalam antrean persisten dan mencoba lagi. APDERIS perlu mengenali pengiriman ulang agar satu peristiwa hanya diproses sekali.
- Media masuk diunduh saat pengguna membukanya. Pada tahap awal, media disimpan di disk VPS gateway dengan dukungan migrasi ke object storage. Jika sumber media sudah tidak tersedia, tampilkan status tersebut kepada pengguna.
- [Setiap aplikasi memiliki ruang data sendiri](adr/0003-isolasi-aplikasi.md).

## Pengiriman dari APDERIS

- Setiap toko dapat memilih gateway atau pengiriman manual melalui `wa.me`. Pemilik toko mengatur mode pengiriman per jenis notifikasi.
- Penjadwalan mencakup chat manual dan notifikasi otomatis. Pengiriman lewat `wa.me` tetap membutuhkan tindakan pengguna.
- Kampanye mendukung segmentasi pelanggan yang menyetujui promosi, penjadwalan, serta laporan hasil pengiriman.

## Paket dan penyimpanan

- Terapkan mekanisme kuota sejak awal. APDERIS menentukan batas paket dan gateway menegakkannya. Kuota awal satu akun per toko. Kapasitas media, durasi retensi, dan nilai paket lanjutan ditentukan kemudian.
- Saat kuota penuh, teks tetap masuk. Beri tahu pemilik toko dan tawarkan peningkatan kapasitas. Media baru dapat dibuka melalui streaming sementara tanpa penyimpanan permanen jika sumber dan format mendukungnya.
- Jika kuota akun turun, pemilik toko mendapat tiga hari untuk memilih nomor yang dipertahankan. Setelah itu, akun tambahan menjadi arsip hanya-baca. Jika pemilik tidak memilih, pertahankan akun utama. Batalkan semua pesan terjadwal pada akun yang diarsipkan.

## Pengelolaan dan audit

- Akses WhatsApp memerlukan akses toko dan izin dari pemilik toko berdasarkan peran dengan pengecualian per individu.
- API antarservice menggunakan API key. APDERIS menandatangani JWT sementara dengan kunci privat dan gateway memverifikasinya dengan kunci publik. API key dan kunci privat tetap di server.
- Saat akses dicabut, APDERIS segera memberi tahu gateway untuk menolak token lama dan memutus koneksi WebSocket pengguna dalam lingkup yang dicabut. Jika komunikasi antar-VPS gagal, pencabutan di gateway dapat tertunda. Token berlaku lima menit secara default. Lihat [alur pencabutan](kebijakan.md) untuk penanganan gangguan.
- Pemilik toko dan pengguna dengan izin khusus dapat menghubungkan dan memutuskan akun.
- Catat identitas pengirim internal dan jejak audit. Bedakan pesan pengguna APDERIS, notifikasi otomatis, dan pesan dari luar APDERIS tanpa menebak identitas pengirim.

## Koneksi dan pengiriman

- Satu nomor hanya boleh terhubung ke satu toko pada satu waktu, termasuk untuk toko dengan pemilik yang sama.
- Gateway mencoba menyambung kembali selama sesi masih valid. Pemilik toko menerima pemberitahuan jika penyambungan gagal atau sesi keluar.
- Kebijakan antrean dapat diatur per aplikasi dan jenis pesan. Batas awal adalah 15 menit untuk chat manual dan 24 jam untuk transaksi serta invoice. Lihat [aturan antrean](kebijakan.md).

## Target fitur chat dan layanan pelanggan

Cakupan Advanced berikut merupakan target produk. Dukungan tiap fitur perlu diuji saat implementasi.

- Chat mencakup teks, emoji, gambar, video, dokumen, pesan suara, stiker, lokasi, kontak, dan polling. Pengguna dapat membalas pesan tertentu, meneruskan, memberi reaksi, mengedit, menghapus, serta memberi bintang pada pesan. Percakapan dapat disematkan, diarsipkan, dan diberi label.
- Izin grup memberikan akses ke seluruh grup akun terkait, termasuk grup baru. Cakupan fitur mencakup menyebut anggota, mengelola anggota, dan mengubah nama, deskripsi, serta foto grup sesuai kewenangan akun.
- APDERIS mencocokkan kontak dengan pelanggan toko, menyediakan pembuatan pelanggan dari chat, serta mendukung penautan dan pelepasan manual. Jika ada beberapa kandidat, pengguna memilih pelanggan.
- Tampilkan juga pesan yang disinkronkan dari HP atau perangkat tertaut. Tandai sumbernya tanpa mengatribusikan pesan kepada pengguna APDERIS tertentu jika identitasnya tidak diketahui.
- Tampilkan versi terbaru pesan yang diedit atau penanda penghapusan. Simpan hanya metadata perubahan. Hapus isi lama dari indeks pencarian dan jangan menyalinnya ke jejak audit.
- Ikuti masa berlaku pesan sementara dan pembatasan media sekali lihat. Gunakan penanda jika pembatasan tidak dapat dipenuhi. Jangan arsipkan media sekali lihat.
- Pisahkan centang terkirim dan dibaca di WhatsApp, status baca internal per pengguna, serta status penanganan bersama. Secara default gateway mengirim tanda dibaca ketika pengguna melihat pesan. Pemilik toko dapat mengubahnya sesuai kemampuan WhatsApp.
- APDERIS menyimpan data layanan pelanggan di database sendiri. Tim memiliki catatan internal, templat balasan cepat, label pelanggan, filter belum dibalas, status menunggu pelanggan dan selesai, penugasan karyawan, serta statistik waktu respons. Sesuai keputusan tentang kotak masuk bersama, penugasan diartikan sebagai tanggung jawab tindak lanjut tanpa mengunci hak balas.
- Pencarian mencakup nama, nomor, isi pesan, dokumen, media, tanggal, dan pengirim internal. Batasi hasil dan pratinjau sesuai toko, akun, izin grup, izin arsip, serta masa simpan.
