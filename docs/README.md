# OWAFS WhatsApp Gateway

[Status implementasi dan kesiapan rilis](status-implementasi.md) mencatat fitur yang tersedia dan pekerjaan tersisa. [Panduan menjalankan proyek](../README.md) mencakup Go, PostgreSQL, Flyway, whatsmeow dan pengujian otomatis. Q73 menempatkan data layanan pelanggan di APDERIS. Q74 menetapkan default operasional.

## Urutan review

1. [Rancangan produk](rancangan.md) dan [glosarium](../CONTEXT.md) menjelaskan fitur dan batas akses.
2. [Blueprint](blueprint.md) memetakan ERD, modul, dan milestone. [Kebijakan](kebijakan.md) membedakan keputusan yang disetujui dari usulan penanganan kasus khusus.
3. [Integrasi APDERISv2](integrasi.md) memuat pemetaan ke kode lama, tabel layanan pelanggan, alur event dan perhitungan respons.
4. [Kontrak](kontrak.md) memuat REST, WebSocket dan webhook. [OpenAPI](api/openapi.json), [Postman](api/owafs.postman_collection.json), dan [rute implementasi](api/implementasi.md) mencatat API yang tersedia.
5. [Skenario penerimaan](pengujian.md) dan [target operasional](operasional.md) menentukan bukti yang diperlukan sebelum rilis.

## Penggunaan lokal API

Koleksi Postman memakai alamat lokal dan variabel kredensial kosong. Jangan menjalankan seluruh koleksi pada akun aktif karena ada operasi pencabutan dan pemutusan sesi. Gunakan kembali kunci idempotensi untuk mengulang permintaan yang sama.

Kontrak pengiriman mencakup teks, balasan, dan penerusan teks. Unggah media dan pengelolaan grup masih memerlukan implementasi. Halaman Swagger UI tersedia di `/docs` pada gateway yang berjalan. Target produk lengkap tercantum di rancangan.

Periksa kesesuaian kontrak dengan `node scripts/sync-openapi.js --check` dan
`node scripts/sync-postman.js --check`. Setelah mengubah kontrak, jalankan
kedua skrip tanpa `--check` secara berurutan untuk memperbarui berkas.

## Catatan keputusan arsitektur

- [0001 — Riwayat percakapan](adr/0001-riwayat-percakapan-di-gateway.md)
- [0002 — Akses langsung browser](adr/0002-akses-langsung-browser.md)
- [0003 — Isolasi aplikasi](adr/0003-isolasi-aplikasi.md)
- [0004 — Proses dan antrean](adr/0004-proses-dan-antrean.md)
- [0005 — Identitas tenant](adr/0005-identitas-tenant.md)
- [0006 — Layanan pelanggan](adr/0006-layanan-pelanggan-apderis.md)
