# Integrasi APDERISv2 dengan gateway

Halaman lokal APDERIS tersedia di `/whatsapp/gateway`. Integrasi memakai izin
`whatsapp.view`, `whatsapp.send`, `whatsapp.group`, `whatsapp.archive`, dan
`whatsapp.manage` dari PermissionService. Seeder izin tersedia di APDERIS.

## Konfigurasi

1. Terapkan migrasi gateway dan migrasi APDERIS
   `2026_12_17_000001_create_whatsapp_gateway_access_versions.php`,
   lalu migrasi event, layanan pelanggan, pengiriman bisnis, dan preferensi tautan
   sesuai urutan di log migrasi APDERIS.
   Ikuti daftar migrasi hosting di APDERIS. Aktifkan izin melalui seeder
   WhatsAppInboxPermissionSeeder sesuai prosedur deployment.
2. Buat pasangan kunci Ed25519 di lingkungan aman. Simpan seed privat
   32 byte atau secret key 64 byte dalam Base64 sebagai
   `WHATSAPP_GATEWAY_SIGNING_KEY` di APDERIS. Simpan kunci publik 32 byte
   dalam Base64 untuk konfigurasi gateway. Jangan commit kunci.
3. Atur `WHATSAPP_GATEWAY_URL` dan `WHATSAPP_GATEWAY_BROWSER_URL`
   ke basis API termasuk `/v1`. Atur `WHATSAPP_GATEWAY_API_KEY` dengan
   kunci aplikasi khusus APDERIS. Gunakan HTTPS untuk deployment.
4. Dengan API key backend, panggil `PUT /v1/browser-config` dengan
   `public_key`, daftar `origins` yang berisi origin HTTPS APDERIS,
   serta `introspection_url` berupa URL HTTPS lengkap
   `/api/whatsapp-gateway/introspect` pada APDERIS. Konfigurasi callback
   wajib diaktifkan untuk memeriksa izin APDERIS secara langsung.
5. Buka halaman gateway sebagai pemilik atau staf berizin. Hubungkan
   nomor uji melalui QR atau kode. Buka akun yang sama di dua sesi
   pengguna. Cabut izin salah satu pengguna dan pastikan koneksinya ditutup.

Konfigurasikan webhook event dan jadwal scheduler APDERIS. Untuk pengiriman
bisnis, panggil `PUT /v1/dispatch-config` dengan `authorization_url` berupa
URL HTTPS lengkap `/api/whatsapp-gateway/dispatch-authorization` pada APDERIS.
Gateway memeriksa persetujuan dan relevansi sebelum setiap upaya kirim.

JWT berlaku lima menit. Callback memakai HMAC-SHA256 dengan kunci berupa
hash SHA-256 biner dari API key aplikasi. Gateway menandatangani
`timestamp + "." + body`. APDERIS memeriksa izin dan versi terkini.
Jika callback gagal, akses ditolak. Rotasi kunci publik membatalkan token
dan koneksi yang memakai kunci lama.

## Batas verifikasi

Pengujian lokal mencakup isolasi, tanda tangan, pencabutan WebSocket,
idempotensi dan penyimpanan teks sintetis. Pairing serta pengiriman nyata
memerlukan nomor WhatsApp uji dan konektivitas ke WhatsApp.
