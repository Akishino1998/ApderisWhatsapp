# OWAFS WhatsApp Gateway

**Tahap 1E — verifikasi fondasi lokal.** [Panduan menjalankan proyek](../README.md) mencakup Go, PostgreSQL, Flyway, pemeriksaan kesehatan, log JSON dan pengujian otomatis. Q73 menempatkan data layanan pelanggan di APDERIS. Q74 menetapkan default operasional. Q75 mencatat peninjauan sebelum implementasi. Dua operasi tenant sudah tersedia. Operasi lain masih berupa draf. Belum ada deployment atau hasil benchmark.

## Urutan review

1. [Rancangan produk](rancangan.md) dan [glosarium](../CONTEXT.md) menjelaskan fitur dan batas akses.
2. [Blueprint](blueprint.md) memetakan ERD, modul, dan milestone. [Kebijakan](kebijakan.md) membedakan keputusan yang disetujui dari usulan penanganan kasus khusus.
3. [Integrasi APDERISv2](integrasi.md) memuat pemetaan ke kode lama, tabel layanan pelanggan, alur event dan perhitungan respons.
4. [Kontrak](kontrak.md) memuat REST, WebSocket dan webhook. [OpenAPI 3.0.3](api/openapi.json) dan [Postman Collection](api/owafs.postman_collection.json) mencakup 17 operasi HTTP inti.
5. [Skenario penerimaan](pengujian.md) dan [target operasional](operasional.md) menentukan bukti yang diperlukan sebelum rilis.

## Batas draf API

Koleksi Postman memakai alamat lokal contoh dan UUID sintetis. Nilai appKey dan jwt kosong. Setelah server tersedia, gunakan variabel privat sesuai lingkungan. Untuk mengulang tindakan yang sama, gunakan kembali Idempotency-Key pertama karena variabel dinamis Postman membuat nilai baru tiap pengiriman. Jangan menjalankan seluruh koleksi pada akun aktif karena ada operasi pencabutan dan pemutusan sesi.

Kontrak pengiriman baru mencakup teks. Operasi unggah media, pengelolaan grup, interaksi pesan Advanced, konfigurasi webhook dan kampanye perlu didefinisikan sebelum modul terkait dibangun. Swagger UI belum dijalankan. Target produk lengkap tetap tercantum di rancangan.

## Catatan keputusan arsitektur

- [0001 — Riwayat percakapan](adr/0001-riwayat-percakapan-di-gateway.md)
- [0002 — Akses langsung browser](adr/0002-akses-langsung-browser.md)
- [0003 — Isolasi aplikasi](adr/0003-isolasi-aplikasi.md)
- [0004 — Proses dan antrean](adr/0004-proses-dan-antrean.md)
- [0005 — Identitas tenant](adr/0005-identitas-tenant.md)
- [0006 — Layanan pelanggan](adr/0006-layanan-pelanggan-apderis.md)
