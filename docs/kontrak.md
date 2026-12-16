# Draf kontrak integrasi v1

Bagian dari [blueprint](blueprint.md). Rute dan payload di bawah adalah usulan untuk review. Lihat [OpenAPI](api/openapi.json), [koleksi Postman](api/owafs.postman_collection.json), dan [aturan pengiriman event](integrasi.md). Swagger UI terbatas akan dipasang saat implementasi.

## REST

Basis gateway `https://whatsapp.apderis.com/v1`. ID internal memakai UUID. Semua waktu dalam UTC dengan format RFC 3339. Kunci aplikasi hanya berada di backend. Aplikasi ditentukan dari kredensial. Setiap operasi wajib memeriksa bahwa tenant dan akun memang berada dalam lingkup kredensial.

| Metode dan rute | Akses | Hasil |
|---|---|---|
| PUT /tenants/by-external-id/{external_id} | Backend | Buat atau perbarui toko, kembalikan UUID tenant |
| GET /tenants/{tenant} | Backend | Baca satu toko berdasarkan UUID dalam aplikasi peminta |
| PUT /tenants/{tenant}/entitlements | Backend | Terapkan versi paket yang lebih baru beserta batas dan tanggal efektif |
| POST /tenants/{tenant}/accounts | Backend | Reservasi slot akun setelah pemeriksaan izin pemilik atau pengelola |
| POST /tenants/{tenant}/revocations | Backend | Naikkan versi minimal izin pengguna untuk lingkup yang dicabut |
| POST /accounts/{account}/pairings | Pengelola akun | Buat sesi pairing singkat, kirim QR atau kode hanya ke peminta |
| POST /accounts/{account}/disconnect | Pengelola akun | Putuskan sesi tanpa menghapus riwayat |
| GET /accounts/{account}/conversations | Pengguna | Daftar percakapan dengan cursor |
| GET /accounts/{account}/conversations/{chat}/messages | Pengguna | Halaman riwayat terbaru yang masih berlaku |
| POST /accounts/{account}/messages | Pengirim atau backend | Terima pesan dan masukkan ke antrean |
| GET /accounts/{account}/messages/{message} | Pengguna atau backend | Ambil status dan sumber pengiriman |
| POST /accounts/{account}/messages/{message}/cancel | Pengirim berizin atau backend | Batalkan pekerjaan yang belum mulai dikirim |
| PUT /accounts/{account}/conversations/{chat}/read | Pengguna | Perbarui posisi baca internal dan evaluasi aturan tanda dibaca |
| GET /accounts/{account}/media/{media} | Pengguna | Periksa izin sebelum mengambil media |
| GET /accounts/{account}/search | Pengguna | Cari dalam data yang dapat diakses, dengan cursor dan filter |
| GET /accounts/{account}/changes | Pengguna | Sinkronisasi event setelah cursor terakhir |
| POST /realtime/tickets | Pengguna | Terbitkan tiket sekali pakai dengan lingkup JWT saat ini |

### Operasi tenant Tahap 1D

Gunakan satu header `X-API-Key` dari backend. PUT menerima badan JSON hingga 8192 byte dengan satu properti `name`. Nama dan ID eksternal berupa teks 1–255 karakter dan tidak boleh hanya berisi spasi. ID eksternal dipertahankan sebagai teks, termasuk nol di depan. Gunakan encoding URL untuk satu segmen path.

Kedua operasi mengembalikan HTTP 200 dengan `tenant_id`, `external_id` dan `name`. PUT untuk pasangan aplikasi dan ID eksternal yang sama memperbarui nama dan mempertahankan UUID. Kesalahan memuat `code` serta `request_id` yang sesuai dengan header respons `X-Request-ID`. Kunci hilang, salah atau nonaktif menghasilkan 401, UUID di luar aplikasi atau tidak ditemukan menghasilkan 404, input tidak valid menghasilkan 422, dan kegagalan database menghasilkan 503.

### Entitlement Tahap 2A

`PUT /tenants/{tenant}/entitlements` memakai API key backend dan menerima versi positif, `max_accounts` minimal 1 serta `effective_at` dalam RFC 3339. `media_bytes`, `message_days` dan `media_days` bersifat opsional. Nilai yang belum ditetapkan disimpan sebagai NULL. Satuan byte dapat bernilai nol. Durasi hari minimal satu.

Versi baru harus lebih tinggi dan waktu efektifnya tidak boleh mendahului versi terakhir. Pengulangan versi terakhir dengan isi sama berhasil. Perubahan isi pada versi yang sama atau versi lama menghasilkan 409. Akses lintas aplikasi menghasilkan 404. Waktu disimpan dengan presisi mikrodetik.

Penurunan jumlah akun menyimpan tenggat 72 jam sejak waktu efektif atau waktu penerimaan jika waktu efektif sudah lewat. Penegakan kuota, pilihan akun dan pengarsipan dilakukan pada tahap berikutnya.

### Reservasi akun Tahap 2B

`POST /tenants/{tenant}/accounts` menerima API key backend, satu header `Idempotency-Key` berisi 1–128 karakter ASCII yang terlihat, dan JSON `{"requested_by":"user-22"}`. Backend bertanggung jawab memeriksa kewenangan pengelola sebelum meminta reservasi.

Respons 201 memuat `account_id`, `tenant_id`, `state` bernilai `reserved` dan `reserved_until` dalam UTC. Reservasi berlaku lima menit. Ulangi permintaan yang sama dengan kunci yang sama untuk memperoleh UUID yang sama. Kunci yang dipakai dengan peminta berbeda atau reservasi yang sudah aktif menghasilkan 409. Kunci reservasi kedaluwarsa menghasilkan 409 dan tidak membuat reservasi baru. Kuota penuh juga menghasilkan 409.

Reservasi dan akun aktif memakai slot. Akun aktif yang terputus tetap memakai slot. Saat kuota turun, reservasi baru memakai batas efektif terbaru. Pengarsipan akun lama setelah tenggat menyusul. Nomor hanya dapat diaktifkan oleh adapter WhatsApp yang telah memverifikasi identitas nomor. Nomor aktif yang sudah terikat ditolak, termasuk jika koneksinya terputus.

### Pairing melalui backend Tahap 2D

Gunakan `POST /tenants/{tenant}/accounts/{account}/pairings` dengan API key, `Idempotency-Key`, dan badan seperti `{"requested_by":"user-22","method":"qr"}`. Untuk metode `code`, tambahkan `phone` dalam format E.164. Peminta harus sama dengan pemilik reservasi. Backend memeriksa izin pengguna sebelum memanggil gateway.

Respons 202 memuat `pairing_id` dan `expires_at`. Gunakan GET pada rute yang sama ditambah `/{pairing_id}`, dengan API key dan `X-Requested-By`. Status `qr` memuat data QR mentah yang berubah sesuai `code_expires_at`. Status `code` memuat kode tautan. Keduanya bersifat rahasia. Status akhir menghapus nilai tersebut. Pairing yang gagal atau kedaluwarsa dapat dimulai lagi dengan kunci baru selama reservasi berlaku.

Gateway mengaitkan perangkat yang berhasil dipasangkan ke akun setelah memeriksa nomor dari hasil whatsmeow dan batas kuota. Gateway menutup koneksi pairing setelah selesai. Pengelola sesi memulihkan koneksi akun aktif dari penyimpanan dan mencoba kembali ketika jaringan terputus. Akun dengan status `logged_out` dapat dipasangkan ulang oleh pemilik reservasi dengan nomor yang sama. Rute browser dengan JWT dan pengiriman status melalui WebSocket dijadwalkan untuk Tahap 3.

### Pengelolaan sesi Tahap 2E

`POST /tenants/{tenant}/accounts/{account}/disconnect` memakai API key backend dan header `X-Requested-By`. Backend wajib memeriksa izin pengelolaan akun. Gateway meminta pelepasan perangkat dan menyimpan status `logged_out` setelah berhasil. Riwayat akun tetap dipertahankan. Jika sesi tidak tersedia, respons 503.

`PUT /tenants/{tenant}/account-selection` menerima `version`, `requested_by` dan daftar UUID `account_ids` sesuai urutan pilihan pemilik. Pilihan berlaku untuk penurunan kuota yang masih dalam masa tenggang. Setelah tenggat, gateway memeriksa ulang paket dan mengarsipkan akun berlebih dalam transaksi. Tanpa pilihan, akun utama dipertahankan lebih dahulu, diikuti akun aktif tertua. Pengarsipan dicatat dalam `account_events`.

Pengelola koneksi memakai satu kunci advisory PostgreSQL per instalasi. Ketika koneksi pemilik kunci hilang, sesi lokal dihentikan dan kepemilikan diminta kembali setelah database pulih. Jalankan satu proses pengelola sesi per database.

### Contoh kirim chat manual

Gunakan `Authorization: Bearer <jwt>` dan `Idempotency-Key` unik per tindakan. Identitas pengirim berasal dari token. Contoh badan permintaan berikut mengacu pada percakapan yang sudah ada.

```json
{
  "conversation_id": "4b80a100-80c3-4b49-90b5-1d82b106a109",
  "type": "text",
  "text": "Servisan sudah bisa diambil."
}
```

Respons HTTP 202 berarti pekerjaan diterima. UI menunggu konfirmasi terpisah sebelum menampilkan status terkirim.

```json
{
  "message_id": "31421ff9-f2cb-4b91-9ee6-5f77808ae3ff",
  "status": "queued"
}
```

- Jika respons HTTP hilang, ulangi dengan kunci yang sama. Dalam lingkup aplikasi, akun dan aktor yang sama, permintaan identik mendapat ID pertama. Payload berbeda dengan kunci sama menghasilkan 409.
- Saat WhatsApp mungkin telah menerima pesan tetapi konfirmasi hilang, tandai `unknown`. Cocokkan event berdasarkan identitas pesan sebelum mengirim ulang. Tahan pengalihan ke wa.me agar pengguna tidak mengirim dua kali tanpa sadar.
- Status pekerjaan meliputi `scheduled`, `queued`, `sending`, `unknown`, `sent`, `failed`, `cancelled`, dan `expired`. Simpan tanda diterima dan dibaca terpisah per penerima. Status lama yang datang terlambat tidak boleh menurunkan status terbaru.
- Gunakan 401 untuk autentikasi gagal, 403 untuk aksi tanpa izin, 404 untuk objek di luar lingkup, 409 untuk konflik, 422 untuk data tidak valid dan 429 untuk pembatasan laju. Sertakan kode stabil dan ID permintaan tanpa isi pesan dalam kesalahan.

## WebSocket dan webhook

Hubungkan browser ke `wss://whatsapp.apderis.com/v1/realtime`. Event permanen membawa ID, waktu, lingkup, jenis, dan referensi objek. Contoh webhook minimal berikut dapat digunakan sebagai dasar event browser setelah penyaringan izin.

```json
{
  "event_id": "cef76cb5-26c8-4002-90dc-0116f8716924",
  "type": "message.status",
  "occurred_at": "2026-12-17T06:32:00Z",
  "tenant_id": "ebc02ba7-c9d7-4f45-93fa-c1fb9a32cb4e",
  "account_id": "17bfaeb2-0641-40bf-98a1-05d24d69cb54",
  "data": {
    "conversation_id": "4b80a100-80c3-4b49-90b5-1d82b106a109",
    "message_id": "31421ff9-f2cb-4b91-9ee6-5f77808ae3ff",
    "source": "apderis",
    "direction": "outbound",
    "actor_ref": "user-22",
    "is_history": false,
    "revision": 2,
    "business_at": "2026-12-17T06:31:59Z",
    "status": "sent"
  }
}
```

| Event | Tujuan | Dampak |
|---|---|---|
| account.connection | Keduanya | Perbarui kondisi sesi dan beri tahu pemilik bila perlu |
| message.created, message.status | Keduanya | Perbarui percakapan dan status pengiriman |
| message.edited, message.revoked, message.expired | Keduanya | Segarkan atau bersihkan tampilan dan cache |
| quota.warning, account.archived | Keduanya | Tampilkan batas dan hentikan tindakan yang tidak berlaku |
| typing.changed, read.cursor | WebSocket | Tampilkan aktivitas tim dan posisi baca sesuai izin |
| pairing.updated | WebSocket khusus peminta | Tampilkan QR atau kode sementara tanpa menulis ke log |

Saat WebSocket tersambung kembali, ambil perubahan lewat REST berdasarkan cursor sinkronisasi akun. Jika cursor sudah kedaluwarsa, muat ulang daftar dan percakapan aktif. Indikator mengetik hilang otomatis ketika tidak diperbarui.

Tujuan webhook didaftarkan per aplikasi. Usulan tanda tangan memakai HMAC-SHA256 dengan rahasia terpisah per tujuan atas timestamp pengiriman, titik, dan byte mentah badan permintaan. Kirim timestamp serta tanda tangan di header. Penerima menolak timestamp di luar toleransi, memverifikasi tanda tangan, lalu menyimpan ID event secara unik sebelum membalas 2xx. Setiap percobaan ulang memakai timestamp dan tanda tangan baru dengan ID event tetap.

Ulangi kegagalan jaringan, 429 dan 5xx dengan jeda bertambah. Hormati Retry-After bila ada. Tampilkan kegagalan tetap pada dashboard melalui ID event dan kode kesalahan tanpa isi payload. Pemrosesan ulang harus menggunakan ID asli.
