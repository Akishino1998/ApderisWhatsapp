# Operasional OWAFS WhatsApp Gateway

## Keputusan Q54–Q62

| Aspek | Keputusan |
|---|---|
| Kapasitas | 11–50 nomor terhubung bersamaan saat peluncuran, 51–100 dalam satu tahun |
| VPS | Mulai lokal dan ukur kebutuhan sebelum membeli. Kandidat awal 2 vCPU dan RAM 4 GB |
| Pertumbuhan | Tambah sumber daya VPS dahulu, lalu gunakan beberapa instance jika diperlukan |
| Pemeliharaan | Jendela terjadwal dengan waktu henti maksimal 30 menit |
| Pemulihan bencana | Maksimal satu jam data hilang (RPO) dan dua jam hingga layanan pulih (RTO) |
| Lingkungan | Lokal, staging dengan nomor uji tersendiri, dan produksi |
| Rilis | GitHub Actions menjalankan pengujian, build, dan deployment otomatis ke staging. Produksi memerlukan persetujuan |
| Dashboard | https://whatsapp.apderis.com/admin |
| Pengembangan | Gateway minimal terlebih dahulu, kemudian integrasi bertahap dengan APDERISv2 |

Dashboard menggunakan username, password, MFA melalui aplikasi autentikator, serta daftar IP yang diizinkan dan dapat dikonfigurasi. Autentikasi pengelola terpisah dari pengguna APDERIS.

## Usulan uji kapasitas

Belum ada hasil pengukuran. Batasi seluruh lingkungan uji pada 2 vCPU dan RAM 4 GB termasuk PostgreSQL, gateway, Caddy, dan sistem operasi. Jalankan pembangkit beban di luar lingkungan tersebut.

1. Ukur kondisi tanpa sesi, lalu naikkan beban bertahap ke 10, 25, dan 50 nomor. Ulangi pada 75 dan 100 untuk evaluasi pertumbuhan. Catat jumlah sesi nyata dan simulasi secara terpisah. Simulasi event menguji aplikasi, tetapi tidak membuktikan kapasitas koneksi WhatsApp.
2. Uji chat dua arah, beberapa browser per toko, pencarian, unduhan media saat dibuka, dan notifikasi terjadwal. Catat volume pesan per menit, jumlah browser, ukuran media, serta ukuran riwayat agar hasil dapat diulang.
3. Uji sinkronisasi riwayat awal, restart seluruh gateway, penyambungan kembali bertahap, dan pemrosesan antrean setelah APDERIS pulih. Ulangi saat pencadangan berjalan.
4. Catat CPU, puncak RAM, swap, sisa disk, latensi persentil ke-95 dari penerimaan event hingga tampil di browser, umur pekerjaan tertua, waktu pemulihan sesi, dan jumlah pesan hilang atau ganda.
5. Gunakan tingkat beban tertinggi yang stabil dengan ruang untuk lonjakan sebagai batas peluncuran. Jika antrean terus bertambah, proses kehabisan memori, atau pesan hilang maupun terduplikasi, selidiki penyebabnya dan ulangi pengujian sebelum menambah toko.

## Usulan latihan pemulihan

Pulihkan cadangan terenkripsi dari luar VPS ke lingkungan terisolasi. Nonaktifkan koneksi keluar ke WhatsApp dan webhook produksi selama latihan. Bandingkan waktu data terakhir yang berhasil dipulihkan dengan waktu insiden simulasi. Ukur waktu hingga database, media, antrean, dan layanan kembali siap. Uji pengiriman dua arah dengan akun uji. Catat terpisah akun yang memerlukan pairing ulang oleh pemilik toko.
