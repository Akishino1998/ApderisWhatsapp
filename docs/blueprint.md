# OWAFS WhatsApp Gateway — blueprint implementasi

Keputusan Q1–Q75 telah dicatat. Q75 menetapkan tahap dokumentasi sebelum coding. Lihat [indeks teknis](README.md) dan [default yang disetujui](kebijakan.md). [Rancangan](rancangan.md) dan [operasional](operasional.md) mencatat keputusan produk. Nama tabel, kontrak, dan rincian implementasi di luar keputusan tersebut masih berupa usulan.

## Alur pertama yang perlu dibuktikan

Pemilik toko menghubungkan nomor lewat APDERIS. Dua pengguna berizin membuka percakapan yang sama. Pesan pelanggan muncul di kedua browser, satu pengguna membalas, dan keduanya melihat status kirim. Saat pemilik mencabut akses pengguna kedua, aliran event berhenti dan permintaan berikutnya ditolak. Pengguna toko lain tidak dapat menemukan percakapan itu melalui pencarian, media, atau URL langsung.

## Pembagian tanggung jawab

| Komponen | Data dan tugas |
|---|---|
| APDERISv2 | Pengguna, izin efektif, pelanggan, relasi kontak, paket, templat, persetujuan promosi, segmentasi dan pemicu bisnis |
| Gateway | Akun, sesi, riwayat, media, status baca per pengguna, antrean, audit pengiriman, jadwal dan status kirim |
| [Modul layanan pelanggan di APDERIS](adr/0006-layanan-pelanggan-apderis.md) | Penugasan, catatan internal, label bisnis, status penanganan, statistik respons berdasarkan ID percakapan dan waktu event |
| Dashboard gateway | Statistik dan kondisi teknis tanpa isi chat, lampiran, atau catatan internal |

## Model data konseptual

```mermaid
erDiagram
    APPLICATION ||--o{ TENANT : menaungi
    APPLICATION ||--o{ WEBHOOK_ENDPOINT : memiliki
    APPLICATION ||--o{ QUEUE_POLICY : mengatur
    TENANT ||--|| ENTITLEMENT : memiliki
    TENANT ||--o{ ACCOUNT : memiliki
    ACCOUNT ||--o{ CONTACT : menyimpan
    ACCOUNT ||--o{ CONVERSATION : memiliki
    ACCOUNT ||--o{ AUDIT_ENTRY : mencatat
    CONVERSATION ||--o{ READ_CURSOR : menyimpan
    CONVERSATION ||--o{ MESSAGE : memuat
    MESSAGE ||--o{ MEDIA : melampirkan
    MESSAGE ||--o| SEND_JOB : menjadwalkan
    ACCOUNT ||--o{ OUTBOX_EVENT : menghasilkan
    OUTBOX_EVENT ||--o{ DELIVERY : dikirim
    WEBHOOK_ENDPOINT ||--o{ DELIVERY : menerima
```

| Entitas | Kunci dan batas integritas |
|---|---|
| Tenant | UUID internal, unik pada pasangan `application_id, external_id`. Simpan ID toko sebagai teks |
| Entitlement | Satu versi kebijakan aktif per tenant. Simpan batas akun, media, retensi, tenggat downgrade dan pilihan akun |
| Account | UUID tetap, tenant, identitas nomor terverifikasi, status arsip, status koneksi dan referensi sesi. Satu nomor yang masih terikat hanya untuk satu toko meski koneksi terputus |
| Contact dan conversation | Unik per akun dan identitas WhatsApp. Bedakan grup dan pribadi. Hubungkan pelanggan melalui referensi di APDERIS |
| Message | UUID, percakapan, ID pesan WhatsApp, pengirim, sumber, waktu, versi terbaru, status dan kedaluwarsa. Deduplicasi per akun, chat, pengirim dan ID pesan WhatsApp |
| Media | Referensi pesan, ukuran, tipe dan lokasi opsional. Periksa izin serta kedaluwarsa sebelum unduhan |
| Read cursor | Posisi terakhir per percakapan dan pengguna eksternal. Jangan mundurkan posisi ketika event tiba terlambat |
| Send job | Satu pekerjaan per pesan keluar. Simpan waktu kirim UTC, batas berlaku, percobaan, dan batas penguncian pekerja |
| Outbox dan delivery | Perubahan data dan event dicatat dalam transaksi yang sama. Satu pengiriman per pasangan event dan tujuan |
| Audit | Waktu, aktor, aksi, objek dan hasil. Hindari isi pesan, riwayat teks lama dan rahasia |

Batasi setiap kueri berdasarkan rantai aplikasi, tenant, dan akun. Gunakan foreign key gabungan saat menyimpan referensi lintas tabel agar relasi lintas tenant ditolak. Pisahkan tabel sesi milik whatsmeow dari tabel bisnis. Periksa kuota dan reservasi akun dalam satu transaksi untuk mencegah dua proses pairing mengambil slot terakhir.

## Identitas dan akses

1. Backend APDERIS memakai API key khusus aplikasi untuk sinkronisasi toko, kebijakan, dan pencabutan. Browser memperoleh JWT bertanda tangan dari APDERIS setelah pemeriksaan akses toko, role, dan pengecualian individu.
2. Gateway memeriksa penerbit, penerima, tanda tangan, masa berlaku, identitas pengguna, tenant, akun, versi izin, dan cakupan operasi. Masa token default lima menit. Periksa juga izin arsip dan grup pada hasil pencarian, jumlah pesan, media, dan event.
3. Browser meminta tiket WebSocket sekali pakai melalui HTTPS. Kirim tiket melalui frame autentikasi pertama dan tahan seluruh data sampai lolos. Batasi origin per aplikasi. Tutup koneksi saat izin dicabut atau token kedaluwarsa.
4. Ketika izin berubah, APDERIS menaikkan versi izin dan mengirim pencabutan ke gateway. Tolak versi lama dan hentikan koneksi terkait. Jika pemberitahuan gagal, APDERIS mengulang pengiriman dan menghentikan penerbitan token lama. Sisa umur token membatasi jeda pencabutan saat kedua VPS terputus.
5. Panel `/admin` memakai sesi terpisah, MFA dan daftar IP yang diizinkan. Lindungi juga API dashboard. Sesi admin tidak memberi hak membaca chat.

Lihat [kontrak REST, WebSocket dan webhook](kontrak.md).

## Kebijakan operasional

- Ketika kuota akun turun, beri waktu tiga hari. Tanpa pilihan pemilik, pertahankan akun utama. Untuk sisa slot, urutan akun aktif terlama masih berupa usulan. Hentikan sesi dan batalkan jadwal akun yang diarsipkan. Jangan alihkan pesan ke nomor lain.
- Setelan awal tanda dibaca mengikuti pesan yang benar-benar terlihat oleh pengguna. Setelan ini hanya mengatur tindakan gateway. Aktivitas dari HP bisa mengubah status melalui WhatsApp.
- Antrean mengikuti kebijakan aplikasi dan jenis pesan. Batas default chat manual 15 menit, transaksi dan invoice 24 jam. Untuk reminder dan kampanye, gunakan batas relevansi sebagai usulan. Hitung dari waktu kirim yang direncanakan. Periksa izin dan persetujuan promosi kembali sebelum eksekusi.
- Jika kuota penuh, gunakan aliran sementara dengan batas ukuran dan pembersihan saat dibatalkan. Jika media tidak dapat dibuka, tampilkan alasannya. Dahulukan pembatasan sekali lihat dan masa berlaku pesan atas kebijakan penyimpanan biasa.

## Struktur repository yang diusulkan

```text
cmd/gateway/                titik masuk
internal/
  auth/ tenant/ account/    aplikasi, akses dan kuota
  whatsapp/                 adaptor whatsmeow dan sesi
  chat/ media/              pesan, pencarian dan penyimpanan
  httpapi/ realtime/        REST dan WebSocket
  jobs/ webhook/            penjadwalan dan pengiriman ulang
  audit/ dashboard/         aktivitas dan operasional
  storage/                  pgx dan hasil sqlc
db/migrations/ db/queries/  perubahan skema dan SQL
web/                        template HTMX dan Tailwind
api/                        OpenAPI, Postman dan kontrak event
deployments/                Compose dan Caddyfile
docs/                       rancangan dan ADR
```

## Milestone dan syarat selesai

| Tahap | Hasil yang harus dapat diuji |
|---|---|
| 1. Fondasi lokal | Go, Chi, PostgreSQL, migrasi, pemeriksaan kesehatan, dua aplikasi dengan ID toko sama tetap terisolasi |
| 2. Akun dan sesi | Pairing, restart tanpa kehilangan sesi valid, pembatasan akun ganda dan kuota, logout serta arsip |
| 3. Integrasi pertama | Alur dua pengguna di atas berjalan di APDERISv2, termasuk pencabutan saat WebSocket aktif |
| 4. Keandalan | Uji webhook berulang, jaringan terputus, status kirim ambigu, pembatalan, kedaluwarsa dan pengalihan manual |
| 5. Fitur chat | Uji matriks Advanced, grup, indeks pencarian, unduhan saat dibuka, privasi penghapusan serta kuota penuh |
| 6. Layanan pelanggan | Relasi pelanggan, catatan internal, penugasan, notifikasi dan kampanye dengan persetujuan |
| 7. Kesiapan rilis | Dokumentasi API, dashboard, MFA, alert, uji isolasi, [benchmark dan latihan pemulihan](operasional.md), staging dan persetujuan produksi |

Tahap pertama sampai ketiga membentuk versi uji internal. Fitur yang bergantung pada dukungan WhatsApp perlu diuji menggunakan nomor khusus sebelum dinyatakan siap.
