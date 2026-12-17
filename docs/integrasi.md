# Integrasi APDERISv2 dan gateway

[Indeks](README.md) · [Kontrak](kontrak.md) · [Kebijakan](kebijakan.md)

Bagian berikut mendokumentasikan rancangan awal. Implementasi APDERIS tersedia
di `docs/whatsapp-notifikasi-otomatis.md` pada repositori APDERISv2, termasuk
pemicu servis, laporan progres publik, dan pengingat berkala.

## Dari servisan menjadi pesan

Di APDERISv2, `app/Services/WhatsAppService.php` memiliki `eventForServisan` dan `buildPayloadForServisan`. Metode pertama memetakan status 3 dan 4 ke selesai, 2 dan 5 ke progres, dan lainnya ke masuk. Metode kedua menghasilkan nomor dan teks mentah dari templat toko. Gunakan kembali pemetaan ini setelah transaksi bisnis berhasil disimpan.

1. Bentuk ID per kejadian bisnis, bukan hanya per status. Dua perubahan berbeda dapat sama-sama berjenis progres. Simpan referensi kejadian dan tugas pengiriman di APDERIS secara atomik.
2. Periksa mode toko dan jenis notifikasi. Untuk `wa.me`, tampilkan tindakan manual dengan satu kali encoding URL. Untuk gateway, kirim teks mentah dan nomor yang sudah dinormalisasi. Mode nonaktif tidak membuat pekerjaan.
3. Untuk pelanggan baru, gunakan `recipient` sebagai pengganti `conversation_id`. Gateway mencari atau membuat percakapan dalam akun yang benar. Backend mengirim kategori transaksi atau invoice. Browser tidak boleh mengubah kategori manual untuk memperpanjang masa antrean.
4. Simpan ID pesan dan status hasil 202 di APDERIS. Jika gateway tidak bisa dijangkau, gunakan kunci idempotensi dan batas waktu asli pada setiap percobaan ulang. Setelah diterima, gateway bertanggung jawab atas pengiriman. Jangan buat pekerjaan kedua saat webhook terlambat.

## Identitas pelanggan

Model `app/Models/TokoPelanggan.php` memuat `id_toko`, `no_wa`, dan `no_hp`. Batasi pencarian pada toko aktif dan pelanggan yang belum dihapus. Utamakan nomor WhatsApp, gunakan nomor HP jika nomor WhatsApp kosong. Normalisasi kedua sisi ke format yang sama. Tautkan otomatis hanya jika ada satu kandidat pasti. Jika tidak ada nomor terverifikasi atau ada beberapa kandidat, sediakan pilihan manual. Tautan manual tetap diutamakan sampai dilepaskan. Jangan tautkan grup ke satu pelanggan berdasarkan nomor anggota.

## Usulan tabel di APDERIS

| Tabel | Identitas dan batas |
|---|---|
| wa_account_links | Pasangan toko dan UUID akun, UUID tenant gateway, penanda akun utama. Satu akun utama per toko yang memiliki akun aktif |
| wa_customer_links | Toko, akun, UUID kontak, ID pelanggan, sumber pencocokan, waktu dan pelaku. Satu relasi aktif per kontak |
| wa_cases | Toko, akun, UUID percakapan, siklus, status, penanggung jawab, versi. Maksimal satu siklus terbuka per percakapan |
| wa_case_notes | ID kasus, penulis, teks internal dan waktu. Hanya tersedia di APDERIS |
| wa_customer_labels | Toko, pelanggan, label. Kombinasi unik dan dibatasi oleh toko |
| wa_response_metrics | ID siklus, ID pesan masuk pertama, waktu masuk, ID dan waktu balasan manusia, durasi dalam detik |
| wa_event_inbox | Aplikasi dan ID event unik, referensi objek, waktu kejadian, status pemrosesan |
| wa_dispatches | Kejadian bisnis, tujuan, akun, kunci idempotensi, batas waktu, ID pesan gateway, hasil |

Hubungkan akun melalui pemetaan toko setempat. Jangan membuat foreign key antar-VPS. Untuk penugasan bersamaan, cocokkan versi kasus dan kembalikan konflik bila sudah berubah. Penugasan tidak mengunci hak balas.

## Usulan perhitungan waktu respons

Mulai satu siklus dari pesan pelanggan pertama yang belum ditangani. Pesan masuk berikutnya tidak mereset waktu. Akhiri hitungan saat balasan manusia pertama terkonfirmasi terkirim. Abaikan notifikasi otomatis, catatan, indikator mengetik, dan sinkronisasi percakapan lama. Balasan dari HP boleh dihitung sebagai respons tim jika sumber manusia dapat dipastikan. Jangan atribusikan kepada karyawan tertentu tanpa bukti.

Contoh dalam WITA. Pesan masuk pukul 09.00, balasan otomatis 09.01, pesan masuk kedua 09.02, balasan karyawan terkirim 09.04. Waktu respons adalah 240 detik. Jika webhook 09.00 datang terakhir, hitung ulang menggunakan waktu kejadian. Setelah kasus selesai, pesan pelanggan baru membuka siklus baru.

## Usulan protokol event

```mermaid
sequenceDiagram
    participant W as WhatsApp
    participant G as Gateway
    participant A as APDERIS
    participant B as Browser
    W->>G: Pesan masuk
    G->>G: Simpan pesan dan event dalam transaksi
    par Pembaruan chat
        G-->>B: message.created setelah pemeriksaan izin
        B->>G: Muat pesan dengan JWT
    and Pencatatan layanan pelanggan
        G->>A: Webhook bertanda tangan
        A->>A: Simpan ID unik dan tugas pemrosesan
        A-->>G: 202 setelah commit
        A->>A: Perbarui kasus dan metrik
    end
```

- Header `X-OWAFS-Timestamp` berisi detik Unix waktu pengiriman. `X-OWAFS-Signature` berisi `v1=` diikuti HMAC-SHA256 heksadesimal huruf kecil atas timestamp ASCII, satu titik, lalu byte mentah body. Gunakan rahasia per tujuan, perbandingan waktu konstan dan usulan toleransi 300 detik. Gunakan timestamp baru dan ID tetap ketika mencoba ulang.
- Verifikasi aplikasi tujuan, relasi akun dan tenant sebelum memproses. Jika ID pernah diterima, kembalikan 2xx setelah memastikan penerimaan awal tersimpan. Jika penyimpanan gagal, balas 5xx. Jangan masukkan isi chat ke webhook operasional atau log.
- Untuk `message.created` dan `message.status`, sertakan `conversation_id`, `message_id`, `source`, `direction`, `is_history`, `revision`, waktu bisnis `business_at`, serta `actor_ref` jika diketahui. Status menyertakan `status`. Tolak revisi lebih lama untuk perubahan keadaan. Rekonsiliasi metrik menurut waktu bisnis.
- Setelah WebSocket terputus, buka koneksi baru, tampung event langsung, lalu panggil `GET /accounts/{account}/changes` dari cursor tersimpan. Gabungkan berdasarkan ID event dan revisi. Cursor harus terikat pada akun, pengguna dan versi izin. Cursor tidak berlaku memicu pemuatan ulang yang disaring ulang.
- QR, kode pairing dan indikator mengetik tidak masuk riwayat sinkronisasi. Jika pairing terputus, minta sesi baru sesuai izin.

## Batas pengiriman ulang

Sebelum panggilan WhatsApp, simpan identitas pengiriman dan tandai pekerjaan sedang dikirim. Jika pekerja mati setelah panggilan dimulai, cari bukti penerimaan berdasarkan identitas itu. Bila bukti belum cukup, pertahankan status tidak pasti. Jangan otomatis mencoba ulang atau memindahkannya ke jalur manual. Keunikan kunci HTTP hanya mencegah pembuatan pekerjaan ganda di gateway.
